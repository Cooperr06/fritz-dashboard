# System Architecture

`fritz-dashboard` is a lightweight, strictly read-only observability dashboard for AVM FRITZ!Box routers. It runs as a single stateless container image backed by a local SQLite database and requires no external message broker, time-series database, or runtime sidecar.

## High-Level Topology

```mermaid
flowchart LR
    Browser["Browser (React + TS + ECharts)"]
    Proxy["Optional HTTPS Reverse Proxy"]

    subgraph Container["fritz-dashboard container (distroless static, nonroot)"]
        HTTP["HTTP Server + Embedded SPA\n(go:embed all:dist)"]
        Auth["Auth & Session Manager\n(HMAC-SHA256 tokens)"]
        Hub["SSE Broadcast Hub\n(GET /api/stream)"]
        Collector["4-Tier Read-Only Collector\n(10s active / 60s idle, 30s / 60s / 300s)"]
        Store["SQLite Store\n(modernc.org/sqlite, WAL)"]
    end

    Data[("/data volume\n(SQLite DB)")]

    subgraph Router["FRITZ!Box (fritz.box / <lan-ip>)"]
        TR064["TR-064 SOAP over HTTPS\n(:49443, Digest Auth)"]
        IGD["UPnP IGD/IGD2 SOAP over HTTP\n(:49000)"]
        WebUI["WebUI HTTP Endpoints\n(:80 login_sid.lua, optional ecoStat)"]
    end

    Browser -->|"HTTP / HTTPS + SSE"| Proxy
    Proxy -->|"HTTP"| HTTP
    Browser -.->|"Direct LAN HTTP + SSE"| HTTP

    HTTP --> Auth
    HTTP --> Hub
    HTTP --> Store
    Collector --> Hub
    Collector --> Store
    Store --> Data

    Auth -->|"login_sid.lua?version=2\n(verify + immediate logout)"| WebUI
    Collector -->|"Allowlisted read-only actions"| TR064
    Collector -->|"Allowlisted read-only actions"| IGD
    Collector -.->|"Optional ecoStat\n(single reused SID)"| WebUI
```

## Runtime Packaging & Lifecycle

### Single Static Binary & Embedded Frontend

- Built with **Go `1.27`** and `CGO_ENABLED=0` (`-trimpath -ldflags="-s -w"`).
- Embeds the compiled React/TypeScript/ECharts SPA directly into the binary via `//go:embed all:dist` inside `internal/web`.
- `internal/web/dist/.gitkeep` remains tracked in Git so `go test ./...` and `go vet ./...` succeed even before a frontend build runs.
- Packaged into `gcr.io/distroless/static-debian13:nonroot`, resulting in a minimal attack surface and roughly **25 MB RAM** typical footprint.

### Health Check & Graceful Shutdown

- Passing `-healthcheck` makes the binary perform an internal `GET http://127.0.0.1:<port>/api/healthz` with a **3-second timeout** and exit `0` on HTTP `200` (non-zero otherwise). This enables native Docker `HEALTHCHECK` probes inside distroless images without a shell, `curl`, or `wget`.
- On `SIGINT` or `SIGTERM`, the server performs an ordered shutdown:
  1. Cancels the collector context and waits for in-flight tier polls to stop.
  2. Logs out the reused WebUI SID (if `ecoStat` polling is enabled and holds an active SID).
  3. Closes the SSE broadcast hub (`Hub.Close()`) and drains active HTTP connections gracefully within a bounded shutdown timeout.
  4. Closes the SQLite database handle cleanly (flushing WAL state).

### Container Hardening

Recommended production container posture:

- `read_only: true` (immutable root filesystem)
- `cap_drop: [ALL]`
- `security_opt: [no-new-privileges:true]`
- Non-root user (`nonroot` UID/GID `65532` in distroless)
- Writable bind mount or volume solely at `/data` for SQLite storage (`DB_PATH=/data/fritz-dashboard.db`)
- `tmpfs: [/tmp]` for temporary runtime files

## SQLite Storage Design

`fritz-dashboard` uses the pure-Go driver **`modernc.org/sqlite`** (zero CGO, fully static builds).

### Connection Pragmas & Pool Settings

- Connection pool restricted to **`SetMaxOpenConns(1)`** to serialize writers inside the process and eliminate `SQLITE_BUSY` contention.
- Applied on startup:
  - `PRAGMA journal_mode = WAL;`
  - `PRAGMA busy_timeout = 5000;`
  - `PRAGMA synchronous = NORMAL;`
  - `PRAGMA foreign_keys = ON;`

### Schema (14 Tables)

```sql
-- 1. Raw fast-tier traffic samples (10s interval)
CREATE TABLE IF NOT EXISTS traffic_samples (
    ts                    INTEGER PRIMARY KEY, -- Unix epoch seconds
    down_bps              INTEGER NOT NULL DEFAULT 0,
    up_bps                INTEGER NOT NULL DEFAULT 0,
    mc_bps                INTEGER NOT NULL DEFAULT 0,
    prio_realtime_bps     INTEGER NOT NULL DEFAULT 0,
    prio_high_bps         INTEGER NOT NULL DEFAULT 0,
    prio_default_bps      INTEGER NOT NULL DEFAULT 0,
    prio_low_bps          INTEGER NOT NULL DEFAULT 0,
    max_down_bps          INTEGER NOT NULL DEFAULT 0,
    max_up_bps            INTEGER NOT NULL DEFAULT 0,
    bytes_received_total  INTEGER NOT NULL DEFAULT 0,
    bytes_sent_total      INTEGER NOT NULL DEFAULT 0,
    bytes_received_delta  INTEGER NOT NULL DEFAULT 0,
    bytes_sent_delta      INTEGER NOT NULL DEFAULT 0
);

-- 2. 5-minute traffic rollups
CREATE TABLE IF NOT EXISTS traffic_rollups_5m (
    bucket_ts             INTEGER PRIMARY KEY, -- Floor(ts / 300) * 300
    sample_count          INTEGER NOT NULL,
    down_bps_avg          INTEGER NOT NULL,
    down_bps_max          INTEGER NOT NULL,
    up_bps_avg            INTEGER NOT NULL,
    up_bps_max            INTEGER NOT NULL,
    mc_bps_avg            INTEGER NOT NULL,
    prio_realtime_bps_avg INTEGER NOT NULL,
    prio_high_bps_avg     INTEGER NOT NULL,
    prio_default_bps_avg  INTEGER NOT NULL,
    prio_low_bps_avg      INTEGER NOT NULL,
    bytes_received_delta  INTEGER NOT NULL,
    bytes_sent_delta      INTEGER NOT NULL
);

-- 3. 1-hour traffic rollups
CREATE TABLE IF NOT EXISTS traffic_rollups_1h (
    bucket_ts             INTEGER PRIMARY KEY, -- Floor(ts / 3600) * 3600
    sample_count          INTEGER NOT NULL,
    down_bps_avg          INTEGER NOT NULL,
    down_bps_max          INTEGER NOT NULL,
    up_bps_avg            INTEGER NOT NULL,
    up_bps_max            INTEGER NOT NULL,
    mc_bps_avg            INTEGER NOT NULL,
    prio_realtime_bps_avg INTEGER NOT NULL,
    prio_high_bps_avg     INTEGER NOT NULL,
    prio_default_bps_avg  INTEGER NOT NULL,
    prio_low_bps_avg      INTEGER NOT NULL,
    bytes_received_delta  INTEGER NOT NULL,
    bytes_sent_delta      INTEGER NOT NULL
);

-- 4. Optional DSL line metrics (30s interval; omitted on Fiber/Cable/IP-Client)
CREATE TABLE IF NOT EXISTS dsl_samples (
    ts                INTEGER PRIMARY KEY,
    down_curr_kbps    INTEGER NOT NULL DEFAULT 0,
    up_curr_kbps      INTEGER NOT NULL DEFAULT 0,
    down_max_kbps     INTEGER NOT NULL DEFAULT 0,
    up_max_kbps       INTEGER NOT NULL DEFAULT 0,
    snr_down_db       REAL    NOT NULL DEFAULT 0,
    snr_up_db         REAL    NOT NULL DEFAULT 0,
    attn_down_db      REAL    NOT NULL DEFAULT 0,
    attn_up_db        REAL    NOT NULL DEFAULT 0,
    power_down_dbm    REAL    NOT NULL DEFAULT 0,
    power_up_dbm      REAL    NOT NULL DEFAULT 0,
    fec_errors        INTEGER NOT NULL DEFAULT 0,
    crc_errors        INTEGER NOT NULL DEFAULT 0,
    es_errors         INTEGER NOT NULL DEFAULT 0,
    ses_errors        INTEGER NOT NULL DEFAULT 0,
    hec_errors        INTEGER NOT NULL DEFAULT 0,
    retrains          INTEGER NOT NULL DEFAULT 0
);

-- 5. Optional FRITZ!Box hardware utilization samples from ecoStat (30s interval)
CREATE TABLE IF NOT EXISTS box_resource_samples (
    ts              INTEGER PRIMARY KEY,
    cpu_pct         REAL,
    cpu_temp_c      REAL,
    ram_strict_pct  REAL,
    ram_cache_pct   REAL,
    ram_free_pct    REAL
);

-- 6. Client presence & count timeline (60s interval)
CREATE TABLE IF NOT EXISTS client_presence_samples (
    ts            INTEGER PRIMARY KEY,
    total_hosts   INTEGER NOT NULL,
    active_hosts  INTEGER NOT NULL,
    wlan_clients  INTEGER NOT NULL,
    lan_clients   INTEGER NOT NULL,
    guest_clients INTEGER NOT NULL,
    vpn_clients   INTEGER NOT NULL DEFAULT 0
);

-- 7. Per-radio WLAN statistics (60s interval)
CREATE TABLE IF NOT EXISTS wlan_samples (
    ts              INTEGER NOT NULL,
    radio_index     INTEGER NOT NULL,
    band            TEXT    NOT NULL,
    channel         INTEGER NOT NULL,
    clients         INTEGER NOT NULL,
    packets_sent    INTEGER NOT NULL DEFAULT 0,
    packets_recv    INTEGER NOT NULL DEFAULT 0,
    enabled         INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (ts, radio_index)
);

-- 8. WAN IP/prefix/connection state transition events
CREATE TABLE IF NOT EXISTS wan_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ts          INTEGER NOT NULL,
    event_type  TEXT    NOT NULL, -- status_change, ipv4_change, ipv6_change, prefix_change
    old_value   TEXT    NOT NULL DEFAULT '',
    new_value   TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_wan_events_ts
    ON wan_events (ts DESC);

-- 9. Client join/leave/IP-change transition events
CREATE TABLE IF NOT EXISTS client_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ts          INTEGER NOT NULL,
    mac         TEXT    NOT NULL,
    hostname    TEXT    NOT NULL DEFAULT '',
    ip          TEXT    NOT NULL DEFAULT '',
    event_type  TEXT    NOT NULL, -- online, offline, ip_change, iface_change
    details     TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_client_events_ts
    ON client_events (ts DESC);
CREATE INDEX IF NOT EXISTS idx_client_events_mac_ts
    ON client_events (mac, ts DESC);

-- 10. Reboot-surviving FRITZ!Box DeviceLog (SHA-256 deduplicated)
CREATE TABLE IF NOT EXISTS device_logs (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    hash        TEXT    NOT NULL UNIQUE, -- SHA-256 of normalized timestamp + category + message
    ts          INTEGER NOT NULL,        -- Parsed event time (Unix epoch seconds)
    raw_time    TEXT    NOT NULL,        -- Original DD.MM.YY HH:MM:SS string
    category    TEXT    NOT NULL,        -- internet, wifi, telephony, usb, system
    message     TEXT    NOT NULL,
    first_seen  INTEGER NOT NULL,
    last_seen   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_device_logs_ts
    ON device_logs (ts DESC);
CREATE INDEX IF NOT EXISTS idx_device_logs_category_ts
    ON device_logs (category, ts DESC);

-- 11. Latest JSON payload cache per collector section (fast restart hydration)
CREATE TABLE IF NOT EXISTS snapshots (
    key         TEXT    PRIMARY KEY, -- e.g. wan, dsl, hosts, wlan, mesh, device, telephony, smarthome
    updated_at  INTEGER NOT NULL,
    payload     TEXT    NOT NULL
);

-- 12. Authenticated dashboard sessions (hashed tokens only)
CREATE TABLE IF NOT EXISTS sessions (
    token_hash  TEXT    PRIMARY KEY, -- hex(HMAC-SHA256(SESSION_SECRET, random32BToken))
    username    TEXT    NOT NULL,
    rights      TEXT    NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    last_seen   INTEGER NOT NULL,
    expires_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at
    ON sessions (expires_at);

-- 13. Persistent per-MAC first_seen / last_seen (updated only when active)
CREATE TABLE IF NOT EXISTS client_state (
    mac        TEXT PRIMARY KEY,
    first_seen INTEGER NOT NULL DEFAULT 0,
    last_seen  INTEGER NOT NULL DEFAULT 0
);

-- 14. Per-MAC cached IP history (backfilled idempotently from client_events)
CREATE TABLE IF NOT EXISTS client_ip_history (
    mac        TEXT    NOT NULL,
    ip         TEXT    NOT NULL,
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    PRIMARY KEY (mac, ip)
);
CREATE INDEX IF NOT EXISTS idx_client_ip_history_mac_last_seen
    ON client_ip_history (mac, last_seen DESC);
```

### Rollups, Range Resolution & Retention

- **Automatic Rollup Aggregation:** A background maintenance ticker aggregates completed 5-minute buckets from `traffic_samples` into `traffic_rollups_5m` (`INSERT OR IGNORE`), and completed 1-hour buckets from `traffic_rollups_5m` into `traffic_rollups_1h` (`INSERT OR IGNORE`).
- **Range-Resolution Selection:** Time-series query endpoints automatically choose the optimal source table:
  - Requested span `<= 24h`: query raw `traffic_samples`.
  - Requested span `> 24h` and `<= 14d`: query `traffic_rollups_5m` (falling back to raw `traffic_samples` if no rollup rows exist yet after a fresh install).
  - Requested span `> 14d`: query `traffic_rollups_1h` (falling back to `traffic_rollups_5m`, then raw `traffic_samples`, before the first completed rollup).
- **Downsampling:** Responses returned to chart endpoints are bucket-downsampled to at most **`480` data points** per series so browser rendering stays fast over multi-week or multi-month windows.
- **Retention Pruning:** Configurable retention windows prune expired rows from raw samples, rollups, events, device logs, and expired `sessions` rows periodically (default keeps raw samples shorter than `5m` rollups, and `1h` rollups longest). `client_ip_history` is retained for **`max(30, RETENTION_RAW_DAYS)`** days so Device Details consistently retains at least a 30-day IP history window.
- **Client IP History Backfill:** On startup migration, `client_ip_history` is idempotently backfilled (`INSERT OR IGNORE`) from existing `client_events` rows containing both a non-empty MAC and IP address, grouping by `(UPPER(mac), ip)` to preserve `first_seen`/`last_seen`.
- **Reboot-Surviving Device Logs:** Because the FRITZ!Box clears its in-memory `DeviceLog` on reboot, every rare-tier poll normalizes each log line (`raw_time | category | message`), computes a **SHA-256** digest, and upserts it into `device_logs` (`UNIQUE(hash)`), updating `last_seen` for existing entries while preserving historical entries across router restarts.

## 4-Tier Fault-Isolated Collector

The collector runs four independent loops, each with its own context timeout and error isolation so a slow or unsupported service never blocks other tiers:

| Tier | Default Interval | Collected Data | Persistence & Streaming |
| --- | --- | --- | --- |
| **Fast** | Adaptive: `10s` active / `60s` idle (`POLL_FAST_IDLE_INTERVAL`) | `X_AVM-DE_GetOnlineMonitor` + IGD2 64-bit byte counters (`GetAddonInfos`) | `traffic_samples` + SSE `traffic` event |
| **Medium** | `30s` | Optional `WANDSLInterfaceConfig`, WAN PPP/IP info, IPv6 address & prefix, DNS servers, DDNS, MyFRITZ, port mappings, IPv6 firewall status, optional WebUI `ecoStat` (CPU/RAM/temp) | `dsl_samples`, `box_resource_samples`, `wan_events`, `snapshots` + SSE `wan` / `dsl` / `resources` events |
| **Slow** | `60s` | `WLANConfiguration:1..4` radios & associated stations, Hosts list (enriched with WLAN RSSI/speed/band), Mesh graph, LAN Ethernet stats, DHCP info | `client_presence_samples`, `wlan_samples`, `client_events`, `client_ip_history`, `snapshots` + SSE `clients` / `wlan` events |
| **Rare** | `300s` | DeviceInfo, FirmwareInfo, TimeInfo, StorageInfo, `DeviceLog`, Telephony (numbers, DECT handsets, TAM, call list), Smart Home devices | `device_logs`, `snapshots` + SSE `device` / `logs` events |

### Key Collector Behaviors

- **Graceful Degradation:** Missing optional services (such as `WANDSLInterfaceConfig` on Fiber/Cable/IP-Client routers, DECT, Smart Home, or disabled `ecoStat`) are probed once, marked unavailable without spamming errors, and skipped cleanly in subsequent ticks.
- **64-Bit Byte-Counter Deltas:** `bytes_received_delta` and `bytes_sent_delta` are computed as `curr - prev` from IGD2 64-bit counters. If `prev` is unknown (first sample) or `curr < prev` (counter reset or router reboot), delta is recorded safely as `0` (never negative or wrapping).
- **Transition Diffing:**
  - *WAN diffing:* compares `ConnectionStatus`, IPv4 address, IPv6 address, and IPv6 prefix against the previous snapshot and appends rows to `wan_events` on change.
  - *Client diffing:* compares MAC presence, IP address, and interface type (`LAN`/`WLAN`/guest) against the previous host map and appends rows to `client_events` on join, leave, or address change.
- **SSE Broadcast Hub (`GET /api/stream`) & Visibility-Aware Pause/Resume:** Maintains per-subscriber buffered channels. Publishing uses non-blocking sends (`select { case ch <- msg: default: }`) so a slow or stalled browser tab never blocks the collector or other clients. In the browser, `useEventStream` applies a **15-second grace period** after `document.visibilityState` transitions to `hidden` before closing the `EventSource` and marking the indicator `paused` (it also closes immediately on `pagehide`). Once no active subscribers remain, the collector drops its `fast` tier from `10s` active polling to `60s` idle polling (`POLL_FAST_IDLE_INTERVAL`). When the tab returns to `visible`, the grace timer is cancelled (or the stream reconnects immediately and triggers a revision refresh across views).
- **Snapshot Caching:** Every tier persists its latest serialized JSON payload in `snapshots`, allowing immediate dashboard hydration after a container restart before the first full poll cycle completes.

### Key Read API Behaviors

- **`GET /api/devices`:** Snapshot-backed enriched device inventory combining the cached `hosts` and `mesh` snapshots. Each device is augmented with uplink metadata (`via_name`, `via_mac`, `via_role`), `hop_count`, and bottleneck `effective_rx_mbps`/`effective_tx_mbps`, alongside summary counts (`total`, `active`, `offline`, `lan`, `wifi`, `guest`, `vpn`).
- **`GET /api/network/device?mac=`:** Merges host, WLAN station, mesh node, port-mapping, and transition data with:
  - multi-hop `mesh.path` (ordered hops from Mesh Master to target device, traced with cycle protection up to 32 hops) and `mesh.hop_count`;
  - bottleneck `mesh.effective_rx_mbps` and `mesh.effective_tx_mbps` (minimum non-zero RX/TX link rate across all hops on the path);
  - 30-day `ip_history` loaded from `client_ip_history` with a `current` flag marking the active IP address.
- **`GET /api/logs`:** Supports allowlisted server-side sorting via `sort_by` (`ts`, `category`, `message`) and `sort_dir` (`asc`, `desc`) plus cross-category substring search (`q` matched safely with `LIKE ... ESCAPE '\'` across both `message` and `category`).

## Authentication & Session Flow

Dashboard access is authenticated live against the FRITZ!Box with **zero stored user passwords**:

```mermaid
sequenceDiagram
    participant B as Browser
    participant D as fritz-dashboard
    participant DB as SQLite (sessions)
    participant F as FRITZ!Box (:80 login_sid.lua)

    B->>D: POST /api/auth/login {username, password}
    D->>D: Check per-IP rate limit (10 attempts / 5m)
    D->>F: GET /login_sid.lua?version=2
    F-->>D: Challenge + BlockTime
    alt BlockTime > 0
        D-->>B: 429 Too Many Requests (retry_after_seconds)
    else Challenge ready
        D->>D: Compute PBKDF2-HMAC-SHA256 v2 (or MD5 v1 fallback)
        D->>F: POST /login_sid.lua?version=2 (username, response)
        F-->>D: SID + Rights XML
        D->>F: GET /login_sid.lua?version=2&logout=1&sid=<SID>
        D->>D: Enforce FRITZ_REQUIRED_RIGHTS & FRITZ_ALLOWED_USERS
        D->>D: Generate 32B random token & HMAC-SHA256 hash
        D->>DB: INSERT sessions (token_hash, username, rights, timestamps)
        D-->>B: 200 OK + Set-Cookie: fritz_dash_session=<token>
    end
```

### Session & Cookie Controls

- **Authorization Checks:**
  - `FRITZ_REQUIRED_RIGHTS` (default: `BoxAdmin,App`) — user must hold at least one required right granted by the FRITZ!Box.
  - `FRITZ_ALLOWED_USERS` (optional comma-separated allowlist) — restricts login to specific router usernames when set.
- **Immediate Router Logout:** After verifying the SID and rights, `logout=1&sid=<sid>` is called immediately so interactive dashboard logins never exhaust the FRITZ!Box's small concurrent WebUI session limit.
- **Token Storage:** Only `hex(HMAC-SHA256(SESSION_SECRET, random32BToken))` is stored in `sessions`. The raw 32-byte token lives exclusively in the client cookie.
- **Cookie Flags:** `fritz_dash_session` uses `HttpOnly`, `SameSite=Strict`, and `Path=/`. `Secure` is controlled by `COOKIE_SECURE=auto|true|false` (`auto` sets `Secure` when served over direct TLS or when `X-Forwarded-Proto: https` arrives from a source matching `TRUSTED_PROXIES`).
- **Rate Limiting & Brute-Force Protection:** A sliding-window failed-login limiter caps invalid attempts to **10 per IP per 5 minutes** and **30 globally per 5 minutes** (with a bounded map capped at **4,096 keys**). When the router itself returns a non-zero `<BlockTime>`, the delay is surfaced directly to the client.
- **Expiration & Logout:** Sessions enforce both an **idle TTL** (updating `last_seen`) and a **maximum absolute TTL**. `POST /api/auth/logout` is idempotent: it deletes the row from `sessions` when present and always clears the cookie, even if the session is expired or missing.

## Security Boundaries

1. **Zero Stored User Passwords:** Dashboard user credentials exist only in memory during the `login_sid.lua` handshake and are never persisted or logged. (The optional read-only collector service account used for TR-064/`ecoStat` is supplied via environment variables or mounted secrets.)
2. **Compile-Time SOAP Allowlist:** The TR-064 and UPnP SOAP clients reject any `(serviceType, action)` tuple not present in an immutable compile-time map.
3. **SSRF Protection (`FetchPath`):** Secondary XML/JSON paths returned by TR-064 (e.g., host list, mesh list, WLAN device list, call list) are fetched strictly through a guarded helper that verifies the target host matches `FRITZ_HOST` (including briefly cached DNS-resolved IPs of `FRITZ_HOST`), validates scheme/port/no-downgrade rules, forbids userinfo, and allows at most **3** same-host redirects matching the same policy.
4. **TLS Certificate Pinning (Optional):** `FRITZ_TLS_FINGERPRINT` enables SHA-256 leaf-certificate pinning for the FRITZ!Box's self-signed `:49443` HTTPS endpoint.
5. **HTTP Response Security Headers:** All responses set:
   - `Content-Security-Policy` (restricting scripts, styles, connections, and framing to same-origin assets; inline theme bootstrap moved to `/theme-init.js`)
   - `X-Content-Type-Options: nosniff`
   - `X-Frame-Options: DENY`
   - `Referrer-Policy: strict-origin-when-cross-origin`
   - `Cache-Control: no-store` on all `/api/*` endpoints, except `GET /api/stream` which sets `Cache-Control: no-cache` for SSE streaming
