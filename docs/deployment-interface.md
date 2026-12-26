# Deployment Interface

This document defines the public container deployment contract for `fritz-dashboard`, including configuration environment variables, runtime hardening requirements, reverse-proxy guidance, and FRITZ!Box prerequisites.

## Environment Variable Reference

| Variable | Default | Required | Validation / Notes |
| --- | --- | --- | --- |
| `LISTEN_ADDR` | `:8080` | No | Valid Go `host:port` bind address (e.g., `:8080` or `127.0.0.1:8080`). |
| `DB_PATH` | `/data/fritz-dashboard.db` | No | Absolute path on a persistent writable volume; WAL sidecar files (`-wal`, `-shm`) are created alongside it. |
| `FRITZ_HOST` | `fritz.box` | No | Hostname or IP of the FRITZ!Box; used as the strict allowlist host for `FetchPath` SSRF validation. |
| `FRITZ_TR064_PORT` | `49443` | No | Integer `1`–`65535`; HTTPS TR-064 port. |
| `FRITZ_IGD_PORT` | `49000` | No | Integer `1`–`65535`; HTTP UPnP IGD/IGD2 port. |
| `FRITZ_WEBUI_URL` | `http://<FRITZ_HOST>` | No | Valid `http://` or `https://` base URL for `login_sid.lua` and optional read-only `ecoStat` polling. |
| `FRITZ_TLS_FINGERPRINT` | *(empty)* | No | Optional SHA-256 hex fingerprint of the FRITZ!Box leaf certificate (recommended). When set, certificate pinning is enforced for both TR-064 and HTTPS `FRITZ_WEBUI_URL` connections regardless of `FRITZ_TLS_INSECURE_SKIP_VERIFY`. Both ports must serve the same leaf certificate; rotating the router certificate affects both TR-064 and WebUI login/`ecoStat` until updated. |
| `FRITZ_TLS_INSECURE_SKIP_VERIFY` | `true` | No | Boolean (`true`/`false`). Only takes effect when `FRITZ_TLS_FINGERPRINT` is empty. Set to `false` if using a trusted CA certificate. |
| `FRITZ_COLLECTOR_USER` | *(empty)* | **Yes** | Non-empty FRITZ!Box username for background read-only polling. |
| `FRITZ_COLLECTOR_PASS` | *(empty)* | **Yes** | Non-empty FRITZ!Box password for background polling. Never logged or exposed via API. |
| `FRITZ_ENABLE_WEBUI_METRICS` | `true` | No | Boolean. Enables optional read-only `data.lua?page=ecoStat` polling for CPU, RAM, and temperature metrics. |
| `FRITZ_REQUIRED_RIGHTS` | `BoxAdmin,App` | No | Comma-separated AVM user rights with **any-of** semantics: a user must hold **at least one** listed right to sign in to the UI. Set empty to allow any valid FRITZ!Box user (not recommended). |
| `FRITZ_ALLOWED_USERS` | *(empty)* | No | Optional comma-separated username allowlist for UI login. Empty means any user meeting `FRITZ_REQUIRED_RIGHTS`. |
| `SESSION_SECRET` | *(empty)* | **Yes** | Secret key for HMAC-hashing session tokens. Minimum `32` characters; placeholder values (e.g., `change-me...`) are rejected at startup. Generate with `openssl rand -hex 32`. |
| `SESSION_IDLE_TTL` | `12h` | No | Go duration (`> 0`). Sliding idle timeout for authenticated sessions; must not exceed `SESSION_MAX_TTL`. |
| `SESSION_MAX_TTL` | `168h` | No | Go duration (`> 0`). Absolute maximum session lifetime regardless of activity. |
| `COOKIE_SECURE` | `auto` | No | One of `auto`, `true`, or `false`. In `auto` mode, sets `Secure` when TLS is detected or `X-Forwarded-Proto: https` arrives from a trusted proxy. |
| `TRUSTED_PROXIES` | *(empty)* | No | Optional comma-separated reverse-proxy IPs or CIDRs (e.g., `127.0.0.1,::1,10.0.0.0/8`). `X-Forwarded-For` and `X-Forwarded-Proto` are only trusted from these sources; when empty, forwarding headers are ignored. |
| `POLL_FAST_INTERVAL` | `10s` | No | Go duration (`>= 5s` recommended). Online monitor / live throughput tier when at least one dashboard tab is connected via SSE. |
| `POLL_FAST_IDLE_INTERVAL` | `60s` | No | Go duration (`>= POLL_FAST_INTERVAL`). Reduced online monitor polling interval when no dashboard viewers are connected. |
| `POLL_MEDIUM_INTERVAL` | `30s` | No | Go duration (`>= 10s` recommended). DSL statistics and optional `ecoStat` tier. |
| `POLL_SLOW_INTERVAL` | `60s` | No | Go duration (`>= 30s` recommended). Hosts, mesh topology, Wi-Fi, LAN/DHCP tier. |
| `POLL_RARE_INTERVAL` | `300s` | No | Go duration (`>= 60s` recommended). Event log, firmware/NTP/USB, telephony, Smart Home tier. |
| `RETENTION_RAW_DAYS` | `14` | No | Positive integer. Retention for raw DSL, resource, Wi-Fi association, and client presence rows. |
| `RETENTION_TRAFFIC_RAW_DAYS` | `7` | No | Positive integer. Retention for raw `fast`-tier traffic samples. |
| `RETENTION_ROLLUP_5M_DAYS` | `90` | No | Positive integer. Retention for 5-minute traffic rollups. |
| `RETENTION_ROLLUP_1H_DAYS` | `365` | No | Positive integer. Retention for 1-hour traffic rollups. |
| `RETENTION_LOG_DAYS` | `180` | No | Positive integer. Retention for deduplicated reboot-surviving event log entries. |
| `LOG_LEVEL` | `info` | No | One of `debug`, `info`, `warn`, `error`. Structured logger verbosity. |
| `TZ` | *(UTC)* | No | Optional IANA timezone name (e.g., `Europe/Berlin`) used for DST-accurate `DeviceLog` and `CallList` timestamp parsing inside distroless (embedded Go `tzdata`). |

---

## Container Security & Runtime Contract

| Property | Requirement |
| --- | --- |
| Read-only rootfs | `read_only: true` |
| Capabilities | `cap_drop: [ALL]` |
| Privilege escalation | `security_opt: ["no-new-privileges:true"]` |
| Runtime user | Non-root user (`65532:65532` on `distroless/static-debian13:nonroot`, or configured host-matched UID/GID with write access to `/data`) |
| Persistent storage | Bind mount or volume at `/data` owned by the container's non-root UID/GID |
| Ephemeral tempfs | `tmpfs: [/tmp]` |
| Exposed port | `8080` (TCP) |
| Healthcheck command | `["/fritz-dashboard", "-healthcheck"]` (probes `http://127.0.0.1:<port>/api/healthz` and exits `0` on `200`) |
| Supported architectures | `linux/amd64, linux/arm64, linux/arm/v7, linux/riscv64, linux/ppc64le, linux/s390x` |

---

## Generic `docker-compose.yml` Example

```yaml
services:
  fritz-dashboard:
    image: ghcr.io/<owner>/fritz-dashboard:latest
    container_name: fritz-dashboard
    restart: unless-stopped
    read_only: true
    cap_drop:
      - ALL
    security_opt:
      - no-new-privileges:true
    env_file:
      - .env
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - ./data:/data
    tmpfs:
      - /tmp
    healthcheck:
      test: ["/fritz-dashboard", "-healthcheck"]
      interval: 30s
      timeout: 5s
      retries: 3
      start_period: 10s
```

Ensure `./data` exists and is writable by the container's non-root UID before running `docker compose up -d`:

```sh
mkdir -p data
chown 65532:65532 data
```

(If you run a custom `user:` override in Compose, match the ownership of `./data` to that UID/GID.)

---

## Reverse-Proxy Guidance

> **Exposure boundary:** Always bind `fritz-dashboard` to `127.0.0.1`, a private LAN interface, or a VPN overlay behind an authenticated/TLS reverse proxy. Do not expose it directly to the public internet.

### SSE Streaming (`/api/stream`)

Server-Sent Events require buffering to be disabled so `traffic` events and 25-second `: heartbeat` comments flush immediately to the browser.

- **Traefik:** Configure a short `flushInterval` (e.g., `100ms`) on the `serversTransport` / service forwarding to `fritz-dashboard`, and avoid compression middlewares that buffer `text/event-stream`.
  ```yaml
  http:
    services:
      fritz-dashboard:
        loadBalancer:
          responseForwarding:
            flushInterval: 100ms
          servers:
            - url: http://127.0.0.1:8080
  ```
- **Nginx:**
  ```nginx
  location /api/stream {
      proxy_pass http://127.0.0.1:8080;
      proxy_http_version 1.1;
      proxy_set_header Connection "";
      proxy_set_header Host $host;
      proxy_set_header X-Forwarded-Proto $scheme;
      proxy_buffering off;
      proxy_cache off;
      proxy_read_timeout 3600s;
      chunked_transfer_encoding off;
  }
  ```

### Forwarded Protocol & Cookies

- Forward `X-Forwarded-Proto: https` when terminating TLS at the reverse proxy and using `COOKIE_SECURE=auto`, **and** configure `TRUSTED_PROXIES` with the reverse proxy's IP or CIDR (otherwise `X-Forwarded-Proto` is ignored).
- For HTTPS-only deployments, explicitly setting `COOKIE_SECURE=true` is recommended so session cookies are never sent over plaintext HTTP.

---

## FRITZ!Box Prerequisites

1. **Enable TR-064 ("Access for Applications"):**
   - In the FRITZ!Box UI, go to **Home Network → Network → Network Settings** (`Heimnetz → Netzwerk → Netzwerkeinstellungen`).
   - Enable **Allow access for applications** (`Zugriff für Anwendungen zulassen`) so HTTPS TR-064 on port `:49443` accepts connections.
2. **Create a dedicated collector user:**
   - Go to **System → FRITZ!Box Users** (`System → FRITZ!Box-Benutzer`).
   - Add a dedicated technical user with minimal read-only permissions needed for monitoring (no external internet access required).
   - Configure `FRITZ_COLLECTOR_USER` and `FRITZ_COLLECTOR_PASS` in `.env`.
3. **Optional (recommended): Pin the FRITZ!Box TLS certificate fingerprint:**
   Extract the SHA-256 leaf certificate fingerprint from your router:
   ```sh
   openssl s_client -connect fritz.box:49443 </dev/null 2>/dev/null \
     | openssl x509 -noout -fingerprint -sha256
   ```
   Copy the SHA-256 hex value into `FRITZ_TLS_FINGERPRINT` in `.env`. When `FRITZ_WEBUI_URL` uses `https://`, both TR-064 (`:49443`) and the HTTPS WebUI port must serve the same leaf certificate, and rotating the router certificate affects both TR-064 and WebUI login/`ecoStat` until `FRITZ_TLS_FINGERPRINT` is updated.
