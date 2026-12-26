# Implementation Plan

This playbook outlines how to build, test, package, and release `fritz-dashboard` from the blueprint documents into a production container image.

## Parallel Subagent Breakdown

Once the blueprint specifications (`docs/architecture.md`, `docs/fritzbox-api-spec.md`, `docs/ui-spec.md`, `docs/deployment-interface.md`) are agreed upon, work splits cleanly into three parallel tracks with minimal merge conflict:

| Track | Scope | Owned Paths | Depends On |
| --- | --- | --- | --- |
| **Track A — Go Backend** | Config loader, FRITZ!Box TR-064 / IGD / WebUI clients, read-only SOAP allowlist, SQLite schema/rollups/retention, 4-tier collector, auth/session middleware, REST & SSE HTTP server, unit/integration tests | `cmd/`, `internal/config/`, `internal/fritz/`, `internal/store/`, `internal/collector/`, `internal/auth/`, `internal/api/`, `internal/web/embed.go`, `go.mod`, `go.sum` | `docs/fritzbox-api-spec.md`, `docs/ui-spec.md`, `docs/deployment-interface.md` |
| **Track B — React Frontend** | Vite 8 + React 19 + TS strict + Tailwind v4 + ECharts 6 + Lucide app shell, `LoginView`, theme toggle, SSE client, all 6 dashboard views, responsive drawer, empty/error states | `web/` | `docs/ui-spec.md` |
| **Track C — Packaging & CI** | Multi-stage hardened `Dockerfile`, generic `docker-compose.yml`, `.env.example`, GitHub Actions CI (`ci.yml`), placeholder `internal/web/dist/.gitkeep` | `Dockerfile`, `docker-compose.yml`, `.env.example`, `.github/workflows/ci.yml`, `internal/web/dist/.gitkeep` | `docs/deployment-interface.md` |

### Coordination Order

1. Start **Track A**, **Track B**, and **Track C** in parallel against the frozen API contract and environment-variable table.
2. Run frontend build (`web/dist/*`) and copy assets into `internal/web/dist/`.
3. Run Go unit/race tests, Docker build, and read-only non-root container smoke test.
4. Run the mandatory privacy grep check across the entire repository.
5. Commit, create/push the GitHub repository, and verify GitHub Actions CI + GHCR image publication.

---

## Target Directory Layout

```text
fritz-dashboard/
├── .dockerignore
├── .env.example
├── .github/
│   └── workflows/
│       └── ci.yml
├── .gitignore
├── AGENTS.md
├── Dockerfile
├── LICENSE
├── NOTICE
├── README.md
├── docker-compose.yml
├── go.mod
├── go.sum
├── cmd/
│   └── fritz-dashboard/
│       └── main.go
├── docs/
│   ├── architecture.md
│   ├── deployment-interface.md
│   ├── fritzbox-api-spec.md
│   ├── implementation-plan.md
│   └── ui-spec.md
├── internal/
│   ├── api/            # Modularized HTTP router, handlers, DIP interfaces, SSE broker, static SPA serving
│   ├── auth/           # Session store, HMAC token hashing, middleware, login lockout
│   ├── collector/      # 4-tier scheduler (fast/medium/slow/rare), modularized tiers/diff/mesh, DIP interfaces & health tracker
│   ├── config/         # Environment parsing & validation
│   ├── fritz/          # TR-064 Digest SOAP, IGD, login_sid.lua, ecoStat, FetchPath SSRF guard
│   ├── store/          # Pure-Go SQLite (WAL), migrations, modularized domain queries, rollups, dedup, retention pruning
│   └── web/
│       ├── embed.go    # //go:embed all:dist
│       └── dist/
│           └── .gitkeep
└── web/
    ├── index.html
    ├── package.json
    ├── package-lock.json
    ├── tsconfig.json
    ├── vite.config.ts
    ├── public/
    │   └── theme-init.js   # CSP-safe dark/light bootstrap script
    └── src/
        ├── api/            # Typed fetch client + SSE hook
        ├── components/     # Sidebar, TopBar, charts, cards, tables, Mesh SVG
        ├── pages/          # LoginView, DeviceDetailPage.tsx, and 6 dashboard views
        ├── types/          # TypeScript interfaces matching docs/ui-spec.md
        └── utils/          # Formatters, theme storage, mesh layout (meshLayout.ts), and Vitest unit tests (*.test.ts)
```

---

## Build & Verification Checklist

### 1. Frontend Build & Typecheck

Generate and commit `web/package-lock.json` on first setup, then run clean CI-equivalent builds:

```sh
# First-time setup (commit the resulting package-lock.json)
cd web && npm install

# Verification build
npm ci && npm test && npx tsc --noEmit && npm run build
```

Verify that:
- `npm test` runs the Vitest unit test suite (`meshLayout.ts`, `format.ts`, `transitions.ts`, `api/client.ts`) and exits `0`.
- `npx tsc --noEmit` exits `0` with zero type errors.
- `npm run build` outputs bundled assets to `web/dist/`.

### 2. Embed Static Assets for Go

Keep `internal/web/dist/.gitkeep` tracked in Git so `//go:embed all:dist` compiles cleanly even before the frontend has been built:

```sh
rm -rf internal/web/dist/*
touch internal/web/dist/.gitkeep
cp -r web/dist/* internal/web/dist/
```

### 3. Backend Verification via Docker

On workstations without a native Go toolchain (e.g., macOS), run Go tooling inside official Go 1.27 containers:

```sh
# Tidy modules, vet, and run CGO-free unit tests
docker run --rm -v "$PWD:/src" -w /src golang:1.27-alpine \
  sh -c "go mod tidy && go vet ./... && CGO_ENABLED=0 go test -v ./..."

# Run tests with the race detector (Debian image includes gcc for CGO -race)
docker run --rm -v "$PWD:/src" -w /src golang:1.27 \
  sh -c "go test -race -v ./..."
```

#### Required Backend Test Coverage

Ensure automated unit/integration tests explicitly cover:

- **`X_AVM-DE_GetOnlineMonitor` parsing:** comma-separated byte/s strings parsed accurately, extracting **index `0`** as the latest sample (plus graceful handling of malformed/short lists).
- **HTTP Digest Auth:** both `MD5` and `SHA-256` algorithms, covering `qop="auth"` **and** legacy no-`qop` challenges, plus nonce-count handling.
- **FRITZ!Box `login_sid.lua` authentication:** `version=2` PBKDF2-HMAC-SHA256 challenge-response, `version=1` MD5 fallback, `<BlockTime>` throttling propagation, and **immediate session logout** after verification.
- **SSRF protection in `FetchPath`:** rejects paths resolving to a host other than `FRITZ_HOST`, rejects unsafe schemes, and rejects cross-host HTTP redirects.
- **Character decoding:** `ISO-8859-1` XML payloads (e.g., hostnames, device logs, call lists with umlauts) decoded cleanly to UTF-8.
- **Homeauto fault `713`:** handled gracefully as an empty/unavailable Smart Home state without crashing or poisoning collector health.
- **Read-only SOAP allowlist:** any mutating or unlisted SOAP service/action is rejected **before** dispatching an HTTP request.
- **SQLite storage:** WAL mode enabled, `5m` and `1h` traffic rollups computed accurately, event log deduplication across repeated polls (surviving simulated router restarts), retention pruning deletes expired rows, and session creation/expiry/deletion works properly.
- **Auth middleware & API contract:** unauthenticated requests to every protected endpoint (all `/api/*` except `/api/healthz`, `/api/auth/login`, `/api/auth/me`, and idempotent `/api/auth/logout`) return `401` with zero telemetry; `GET /api/healthz` returns `200 {"status":"ok"}`.

### 4. Production Docker Build & Read-Only Non-Root Smoke Test

Build the multi-stage container image and test it under the full hardened runtime constraints:

```sh
docker build -t fritz-dashboard:test .

TMPDATA="$(mktemp -d)"
docker run -d --name fritz-smoke \
  --read-only \
  --cap-drop ALL \
  --security-opt no-new-privileges:true \
  --tmpfs /tmp \
  -v "$TMPDATA:/data" \
  -p 127.0.0.1:18080:8080 \
  -e FRITZ_HOST=127.0.0.1 \
  -e FRITZ_COLLECTOR_USER=test \
  -e FRITZ_COLLECTOR_PASS=test \
  -e SESSION_SECRET=0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef \
  fritz-dashboard:test
```

Note: ensure `$TMPDATA` is writable by the container's non-root UID before starting.

Verify all four smoke checks:

```sh
# 1. Built-in healthcheck binary flag exits 0
docker exec fritz-smoke /fritz-dashboard -healthcheck

# 2. Public healthz returns 200 {"status":"ok"}
curl -fsS http://127.0.0.1:18080/api/healthz

# 3. Protected endpoint returns 401 when unauthenticated
test "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/api/overview)" = "401"

# 4. SPA root returns HTML with HTTP 200
test "$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/)" = "200"

# Cleanup
docker rm -f fritz-smoke
rm -rf "$TMPDATA"
```

### 5. Mandatory Privacy Hygiene Check

Before creating or pushing to a public GitHub repository, scan the entire tracked workspace and commit history to confirm zero personal domains, LAN/overlay/VPS IPs, usernames, MAC addresses, serial numbers, real credentials, or private infrastructure names are present:

```sh
# Replace each placeholder token with your own private strings locally; never commit them
git grep -nEi '<personal-domain>|<lan-subnet>|<username>|<mac-prefix>|<serial>|<overlay-prefix>|<vps-ip>|<private-infra-names>' || echo "Clean"
```

Also review `git status` and `git diff --cached` to confirm `.env`, `*.db`, `data/`, and local build artifacts are never staged.

### 6. GitHub Actions CI & GHCR Release

Create `.github/workflows/ci.yml` with all GitHub Actions pinned to verified commit SHAs and three jobs:

1. **`test` job (`ubuntu-24.04`):**
   - Check out repository.
   - Set up **Node 26** (`npm ci && npx tsc --noEmit && npm test && npm run build` inside `web/`).
   - Copy `web/dist/*` into `internal/web/dist/` while preserving `.gitkeep`.
   - Set up **Go 1.27**.
   - Check formatting with `test -z "$(gofmt -l cmd internal)"`, run `go vet ./...`, and run `go test -race -v ./...`.
2. **`container-smoke` job (`ubuntu-24.04`, depends on `test`, runs on both `pull_request` and `push`):**
   - Build `fritz-dashboard:ci-smoke` locally with Docker Buildx and GitHub Actions cache (`load: true`, `push: false`).
   - Run with `--read-only --cap-drop ALL --security-opt no-new-privileges:true --tmpfs /tmp`, writable `/data` volume, and `TZ=Europe/Berlin`.
   - Verify `-healthcheck`, `GET /api/healthz` (`200`), unauthenticated `401` on `/api/overview` and `/api/network/device?mac=...`, `GET /` (`200` + `Content-Security-Policy` header), `GET /theme-init.js` (`200`), and clean `docker stop -t 5` shutdown (`ExitCode == 0`).
   - Always remove the smoke container and temporary data directory.
3. **`image` job (`Build & Push Image (multi-arch)`, `ubuntu-24.04`, depends on `test` and `container-smoke`):**
   - Runs on pushes to `main` (and version tags `v*`).
   - Uses native `$BUILDPLATFORM` cross-compilation in Docker Buildx (no QEMU required) to build and push multi-arch **`linux/amd64,linux/arm64,linux/arm/v7,linux/riscv64,linux/ppc64le,linux/s390x`** images to `ghcr.io/${{ github.repository }}` (`latest`, `<sha>`, and semver tags) with scoped GHA layer caching (`scope=smoke` and `scope=image`).
   - Attaches standard OCI image labels (`org.opencontainers.image.source`, `revision`, `version`, `licenses`, `title`, `description`).
   - Authenticates to GHCR with `GITHUB_TOKEN` (`permissions: contents: read, packages: write`).

### Local Git & GitHub CLI Note

On macOS workstations using Bitwarden's SSH agent for commit signing and pushes, prefix Git and GitHub CLI commands with:

```sh
SSH_AUTH_SOCK="$HOME/.bitwarden-ssh-agent.sock" git commit -m "..."
SSH_AUTH_SOCK="$HOME/.bitwarden-ssh-agent.sock" git push
SSH_AUTH_SOCK="$HOME/.bitwarden-ssh-agent.sock" gh repo create ...
```
