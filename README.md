# fritz-dashboard

A lightweight, **strictly read-only** observability dashboard for AVM FRITZ!Box routers powered by TR-064, UPnP IGD/IGD2, and optional read-only `ecoStat` WebUI metrics.

It ships as a single static Go binary with an embedded React SPA and a WAL-mode SQLite store — no external database, message broker, or sidecar required.

## Features

- **Strict Read-Only Policy:** Every TR-064 and UPnP IGD/IGD2 SOAP call passes through a compile-time read-only action allowlist. Mutating actions (reboot, reconnect, Wi-Fi toggles, credential changes, port-mapping writes, Wake-on-LAN) are never implemented or exposed.
- **FRITZ!Box-Backed Authentication:** Verifies UI logins live via `login_sid.lua?version=2` PBKDF2-HMAC-SHA256 (with MD5 v1 fallback), respects `<BlockTime>` throttling, enforces `FRITZ_REQUIRED_RIGHTS` and optional `FRITZ_ALLOWED_USERS`, and immediately invalidates the temporary router session (`logout=1`). No user passwords are ever persisted.
- **4-Tier Fault-Isolated Collector:** Polls independently across `fast` (adaptive `10s` active / `60s` idle), `medium` (`30s`), `slow` (`60s`), and `rare` (`300s`) tiers with graceful degradation when optional services are unavailable.
- **Persistent History & Rollups:** Stores telemetry in pure-Go SQLite (`modernc.org/sqlite`, WAL mode) with automatic `5m` and `1h` traffic rollups, configurable retention pruning, and deduplicated event logs that survive router reboots.
- **Real-Time Dark-First UI:** Seven views (**Overview**, **Internet & DSL**, **Network & Mesh**, **Devices** + **Device Details**, **Wi-Fi**, **System & Logs**, **Telephony & Smart Home**) with live visibility-aware Server-Sent Events (`/api/stream`, auto-pausing hidden tabs after a `15s` grace period so the collector drops to `60s` idle polling), stacked bar charts for Active Clients Presence & Wi-Fi Associations, pan/zoom/expandable in-page Mesh overlay, universal sortable/searchable `DataTable`, multi-hop connection path + bottleneck throughput + 30-day IP history on Device Details, pervasive contextual links across views, global time-range selection (`1h`–`90d`), light/dark theme toggle, and responsive mobile drawer.
- **Hardened Single Container:** Multi-stage `gcr.io/distroless/static-debian13:nonroot` image (`65532:65532`), read-only root filesystem, `cap_drop: [ALL]`, `no-new-privileges:true`, and built-in `-healthcheck` flag.

## Supported Topologies

- **WAN types:** DSL/PPPoE, Fiber, Cable, and IP-Client setups
- **Wi-Fi:** Dual-band or tri-band (`2.4 GHz`, `5 GHz`, `6 GHz`) plus guest Wi-Fi
- **Optional modules:** DECT/Telephony, Smart Home (homeauto), and `ecoStat` CPU/RAM/temperature metrics degrade gracefully when absent or unsupported by your FRITZ!Box model

## Quick Start (Docker Compose)

1. Copy `.env.example` to `.env` and fill in your values (at minimum `FRITZ_COLLECTOR_USER`, `FRITZ_COLLECTOR_PASS`, and `SESSION_SECRET`; optionally set `TZ` for DST-accurate log/call timestamps and `TRUSTED_PROXIES` when running behind a reverse proxy):

   ```sh
   cp .env.example .env
   openssl rand -hex 32   # paste into SESSION_SECRET
   ```

2. Create the persistent data directory owned by the non-root container UID (`65532`):

   ```sh
   mkdir -p data
   chown 65532:65532 data
   ```

3. Pull and start using [`docker-compose.yml`](docker-compose.yml) (replace `<owner>` with the GHCR repository owner, or build locally from source):

   ```sh
   docker compose up -d
   ```

4. Open `http://127.0.0.1:8080` (or access via your authenticated HTTPS reverse proxy).

See [`docs/deployment-interface.md`](docs/deployment-interface.md) for the complete environment variable reference and container hardening contract.

## FRITZ!Box Prerequisites

1. **Enable TR-064 ("Access for Applications"):**
   In the FRITZ!Box UI, open **Home Network → Network → Network Settings** (`Heimnetz → Netzwerk → Netzwerkeinstellungen`) and enable **Allow access for applications** (`Zugriff für Anwendungen zulassen`) so HTTPS TR-064 on port `:49443` is accessible.
2. **Create a dedicated collector user:**
   Under **System → FRITZ!Box Users** (`System → FRITZ!Box-Benutzer`), create a technical user with minimal read-only permissions (no external internet access required) and configure `FRITZ_COLLECTOR_USER` and `FRITZ_COLLECTOR_PASS`.
3. **Optional (recommended): Pin the TR-064 TLS certificate fingerprint:**
   ```sh
   openssl s_client -connect fritz.box:49443 </dev/null 2>/dev/null \
     | openssl x509 -noout -fingerprint -sha256
   ```
   Paste the SHA-256 hex fingerprint into `FRITZ_TLS_FINGERPRINT` in `.env`. Re-check if your FRITZ!Box regenerates its certificate.

## Reverse Proxy & SSE

Bind `fritz-dashboard` to `127.0.0.1`, a private LAN interface, or a VPN overlay behind an authenticated HTTPS reverse proxy rather than exposing it directly to the public internet.

Server-Sent Events on `GET /api/stream` require response buffering to be disabled so `traffic` events and 25-second `: heartbeat` comments reach the browser immediately. Copy-paste configurations for **Traefik** and **Nginx**, plus `X-Forwarded-Proto` / `COOKIE_SECURE` notes, are documented in [`docs/deployment-interface.md#reverse-proxy-guidance`](docs/deployment-interface.md#reverse-proxy-guidance).

## Architecture & Stack

| Layer | Technology |
| --- | --- |
| Backend | Go 1.27, static `CGO_ENABLED=0` binary with `//go:embed all:dist` |
| Storage | SQLite via pure-Go `modernc.org/sqlite` (WAL mode, 14 tables) |
| Protocols | TR-064 SOAP over HTTPS (`:49443`, Digest Auth), UPnP IGD/IGD2 (`:49000`), `login_sid.lua`, optional `ecoStat` |
| Frontend | React 19, TypeScript (strict), Vite 8, Tailwind CSS v4, Apache ECharts 6, Lucide icons |
| Container | Multi-stage `gcr.io/distroless/static-debian13:nonroot`, multi-arch `linux/amd64, linux/arm64, linux/arm/v7, linux/riscv64, linux/ppc64le, linux/s390x` |

## Local Development & Testing

### Frontend

```sh
cd web
npm ci
npx tsc --noEmit
npm test
npm run build
```

To embed the compiled assets for Go builds:

```sh
rm -rf internal/web/dist/*
touch internal/web/dist/.gitkeep
cp -r web/dist/* internal/web/dist/
```

### Backend (Go via Docker)

If Go 1.27 is not installed natively (for example on macOS), run checks inside the official Go container images:

```sh
# Vet and unit tests (CGO-free)
docker run --rm -v "$PWD:/src" -w /src -e CGO_ENABLED=0 golang:1.27-alpine \
  sh -c "go vet ./... && go test ./..."

# Race-enabled tests (requires gcc/CGO)
docker run --rm -v "$PWD:/src" -w /src golang:1.27 \
  go test -race -v ./...
```

### Container Build & Hardened Smoke Test

```sh
docker build -t fritz-dashboard:test .
```

See [`docs/implementation-plan.md`](docs/implementation-plan.md#4-production-docker-build--read-only-non-root-smoke-test) for the full read-only non-root container smoke test commands.

## Documentation

| Document | Contents |
| --- | --- |
| [`AGENTS.md`](AGENTS.md) | Repository conventions, read-only policy, and toolchain notes |
| [`docs/architecture.md`](docs/architecture.md) | System architecture, SQLite schema, 4-tier collector, SSE hub, and security model |
| [`docs/fritzbox-api-spec.md`](docs/fritzbox-api-spec.md) | Read-only TR-064, UPnP IGD/IGD2, `login_sid.lua`, and `ecoStat` protocol specification |
| [`docs/ui-spec.md`](docs/ui-spec.md) | Visual design system, `LoginView`, all 7 views (+ Device Details), and REST/SSE API contract |
| [`docs/implementation-plan.md`](docs/implementation-plan.md) | Parallel build tracks, directory layout, test checklist, and CI/GHCR release plan |
| [`docs/deployment-interface.md`](docs/deployment-interface.md) | Full environment variable reference, container security contract, Compose example, reverse-proxy SSE config, and FRITZ!Box setup |

## License

Copyright (C) 2026 fritz-dashboard contributors

Licensed under the **GNU Affero General Public License v3.0 (`AGPL-3.0-only`)** — see [`LICENSE`](LICENSE) and [`NOTICE`](NOTICE).

You may use, modify, and redistribute this software under the terms of AGPL-3.0, provided that:

- all copyright and author attribution notices referencing the **fritz-dashboard contributors** are preserved,
- any modifications are prominently marked, and
- modified or network-accessible (hosted/SaaS) versions make their complete corresponding source code available under AGPL-3.0.
