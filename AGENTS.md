# Working Conventions

- Communicate with the owner in German using informal address ("du").
- Write all repository code, documentation, configuration files, comments, and commit messages in English.
- Treat this repository as a **public open-source project**. Never commit or mention personal or private infrastructure details: no real domains, LAN/WAN/overlay IPs, usernames, serial numbers, MAC addresses, credentials, `.env` files, or private VPN/DNS/GitOps references. Use generic placeholders such as `fritz.box`, `router.local`, `<owner>`, and `<lan-ip>`.
- Keep the project generic across FRITZ!Box models and topologies: DSL/PPPoE as well as Fiber, Cable, and IP-Client setups; dual-band or tri-band Wi-Fi; optional DECT and Smart Home devices.
- Distinguish verified observations from assumptions, proposals, and accepted decisions.
- Update affected documentation in the same change as code, configuration, or API behavior.

# Strict Read-Only Policy

`fritz-dashboard` is a strictly **read-only** observability dashboard.

- Every TR-064 and UPnP IGD/IGD2 SOAP call must pass through a compile-time read-only action allowlist.
- Never add, invoke, or expose mutating actions anywhere in backend code, API routes, CLI tools, or UI controls (for example: reboot, factory reset, Wi-Fi toggle, key/password changes, reconnect/disconnect, port-mapping writes, or Wake-on-LAN).
- Never persist user passwords. Session authentication verifies credentials live against the FRITZ!Box and immediately invalidates the temporary router session ID (`logout=1`).

# Local Toolchain Notes (macOS)

- Available locally: `node` (`v25+`), `npm`, `docker`, and `gh`.
- `go` is **not** installed natively on the workstation. Run Go commands via Docker:
  - Race-enabled tests (requires `gcc`/CGO):
    `docker run --rm -v "$PWD:/src" -w /src golang:1.27 go test -race -v ./...`
  - Dependency tidying, static checks, non-race tests, and static binary builds (`CGO_ENABLED=0`):
    `docker run --rm -v "$PWD:/src" -w /src -e CGO_ENABLED=0 golang:1.27-alpine go mod tidy`
    `docker run --rm -v "$PWD:/src" -w /src -e CGO_ENABLED=0 golang:1.27-alpine go vet ./...`
    `docker run --rm -v "$PWD:/src" -w /src -e CGO_ENABLED=0 golang:1.27-alpine go test ./...`
    `docker run --rm -v "$PWD:/src" -w /src -e CGO_ENABLED=0 golang:1.27-alpine go build -trimpath -ldflags="-s -w" -o fritz-dashboard ./cmd/fritz-dashboard`

# Git Signing (macOS)

- Commits are SSH-signed. Prefix `git commit` and `git push` with:
  `SSH_AUTH_SOCK="$HOME/.bitwarden-ssh-agent.sock"`

# Architecture & Key References

- [System Architecture](docs/architecture.md) — runtime topology, single static Go binary with embedded SPA, SQLite schema (12 tables), 4-tier collector, SSE stream, auth flow, and container hardening.
- [FRITZ!Box API Specification](docs/fritzbox-api-spec.md) — verified read-only TR-064 and UPnP IGD/IGD2 allowlists, secondary XML/JSON endpoints, authentication protocol, optional `ecoStat` metrics, and known parser gotchas.

# Orchestration & Pre-Push Verification

- For larger changes, split independent tracks across parallel subagents when helpful:
  1. Backend Go services, SQLite store, SOAP clients, and unit tests.
  2. Frontend React/TypeScript UI and ECharts visualizations.
  3. Container build, CI workflows, and GHCR publishing.
- Before pushing:
  1. Run a privacy scan (grep check) across the repository to confirm zero personal domains, IPs, usernames, MACs, serial numbers, or credentials leaked into tracked files.
  2. Run Go vet/tests and frontend typecheck/build.
  3. Perform a non-root, read-only container smoke test (`--read-only --cap-drop=ALL --security-opt no-new-privileges --tmpfs /tmp -v <tmp-data>:/data`) and verify `-healthcheck` / `GET /api/healthz`.
