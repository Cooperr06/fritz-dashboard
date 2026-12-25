# UI & HTTP API Specification

This document defines the frontend architecture, visual design system, view-by-view specifications, and exact REST/SSE API contract for `fritz-dashboard`.

## Frontend Stack

| Layer | Choice | Notes |
| --- | --- | --- |
| UI Framework | React 19 | Functional components and hooks; strict rendering boundaries around auth state |
| Language | TypeScript (strict) | `strict: true`, `noUncheckedIndexedAccess: true` recommended |
| Build Tool | Vite 8 | Builds static bundle into `web/dist/`, copied into `internal/web/dist/` for `go:embed` |
| Styling | Tailwind CSS v4 | CSS-first `@theme` tokens with dark-first surface variables and light-mode overrides |
| Charting | Apache ECharts 6 | Time-series lines/areas, stacked QoS monitor, bar charts, dual-axis resource/DSL charts |
| Icons | Lucide (`lucide-react`) | Crisp monochrome iconography consistent across sidebar, badges, and tables |

All frontend assets are bundled locally and served by the Go binary. No external CDNs, analytics scripts, or third-party fonts are required at runtime.

---

## Visual Design System

The dashboard uses a **dark-first network operations console** aesthetic engineered for high information density, quick fault scanning, and minimal visual noise.

### Theme & Persistence

- **Default:** Dark mode (`data-theme="dark"` or `.dark` class on `<html>`).
- **Toggle:** Persisted in `localStorage` under `fritz-dashboard-theme` (`"dark"` | `"light"`). Defaults to dark unless a persisted value exists in `localStorage`.
- **Surfaces & Borders:**
  - Dark mode: deep slate canvas (`slate-950`), elevated cards (`slate-900`), inset wells/table headers (`slate-900/70` or `slate-800/60`), hairline borders (`border-slate-800`).
  - Light mode: cool off-white canvas (`slate-50`), crisp white cards (`white`), subtle inset wells (`slate-100`), hairline borders (`border-slate-200`).
- **Typography:**
  - Clean sans-serif UI stack for headings and labels.
  - Monospace/numeric discipline: apply `tabular-nums` (`font-variant-numeric: tabular-nums`) to **all** throughput rates, latencies, durations, IP addresses, MAC addresses, BSSIDs, frequencies, byte counters, SNR/attenuation readings, and timestamps.

### Telemetry Accent Palette

| Meaning | Accent | Typical Usage |
| --- | --- | --- |
| Downstream / Primary | **Cyan** (`cyan-400` / `cyan-500`) | Download throughput, LAN solid links, active nav highlight, primary chart series |
| Upstream / Healthy | **Emerald** (`emerald-400` / `emerald-500`) | Upload throughput, online/connected states, Wi-Fi dashed links, live SSE dot |
| Warning / Attenuation | **Amber** (`amber-400` / `amber-500`) | Degraded/reconnecting state, attenuation series, update available, retries/FEC/CRC warnings |
| Error / Offline | **Rose** (`rose-400` / `rose-500`) | Offline clients, collector failures, uncorrectable errors, auth failures, retrain events |
| Neutral / Metadata | **Slate** (`slate-400` / `slate-500`) | Secondary labels, inactive radios, gridlines, disabled states |

### Layout & Responsiveness

- **Desktop (`>= 1024px`):** Fixed left sidebar (`240px`) + sticky top bar + scrollable main content area (`max-w-[1600px]`, generous padding).
- **Tablet & Mobile (`< 1024px`):** Collapsible slide-over sidebar drawer triggered by a hamburger icon in the top bar, with translucent backdrop, Escape-key close, and auto-close on navigation.
- **Data Tables:** Universal sortable and searchable `DataTable` component featuring debounced/instant search filtering, column sorting indicators, horizontal scroll wrapper (`overflow-x-auto`), sticky header row on dense tables, and consistent `tabular-nums` alignment.
- **States:** Every view and panel explicitly renders:
  - Loading skeleton (subtle slate shimmer, no layout jump)
  - Empty state (icon + concise explanation, e.g., when DECT/Smart Home/DSL is absent)
  - Error state (inline banner or card retry cue without blanking sibling panels)
  - Stale/degraded indicator when a collector tier is failing or overdue

---

## Authentication Gate (`LoginView`)

While unauthenticated, the application renders **only** `LoginView`. No router telemetry, device model, FRITZ!OS version, hostname, IP address, client counts, or historical samples are fetched, rendered, or returned by the backend.

### Form & Behavior

- Centered card matching the active dark/light theme with project mark, subtle "Read-only FRITZ!Box Monitor" subtitle, username field, password field (with visibility toggle), and submit button.
- Submits `POST /api/auth/login` with JSON `{ "username": "...", "password": "..." }`.
- Backend verifies credentials live against the FRITZ!Box (`login_sid.lua?version=2` PBKDF2-HMAC-SHA256 with MD5 v1 fallback), validates `FRITZ_REQUIRED_RIGHTS` and `FRITZ_ALLOWED_USERS`, immediately logs out the temporary FRITZ!Box session, and issues an opaque `HttpOnly` session cookie.

### Error Handling & Lockout Countdown

| HTTP Status | Condition | UI Presentation |
| --- | --- | --- |
| `400` | Missing username or password | Inline validation message on the form |
| `401` | Invalid FRITZ!Box credentials | Rose alert: invalid username or password (clear password field) |
| `403` | Valid credentials, missing required FRITZ!Box rights or not in allowlist | Amber/rose alert explaining insufficient permissions |
| `429` | FRITZ!Box `<BlockTime>` throttling active | Amber warning banner showing live **countdown timer** in seconds (`retry_after_seconds` / `block_time_seconds`); disable submit button until countdown reaches `0` |
| `502` | FRITZ!Box unreachable or unexpected upstream response | Rose alert stating the router could not be reached for authentication |

---

## App Shell & Top Bar

Displayed once `GET /api/auth/me` or `POST /api/auth/login` succeeds.

### Sidebar Navigation

Seven primary routes (client-side SPA routing with fallback to `/`), plus the device drill-down route:

1. **Overview** (`/`) — `LayoutDashboard` icon
2. **Internet & DSL** (`/internet`) — `Globe` icon
3. **Network & Mesh** (`/network`) — `Network` icon
4. **Devices** (`/devices`) — `Laptop` icon (drill-down: **Device Details** at `/devices/<mac>`, alias `/network/device/<mac>`)
5. **Wi-Fi** (`/wifi`) — `Wifi` icon
6. **System & Logs** (`/system`) — `Server` icon
7. **Telephony & Smart Home** (`/telephony`) — `Phone` icon

### Top Bar Controls

Left to right:

1. **Mobile Drawer Toggle** (hidden on `lg+`)
2. **Active View Title** (concise label)
3. **Router Model + FRITZ!OS Badge** (e.g., `FRITZ!Box 7590 · OS 8.02`, subtle amber dot if firmware update is available)
4. **Live SSE Indicator Pill:**
   - Connected: emerald pulsing dot + `Live`
   - Paused (hidden tab after `15s` grace period, allowing collector idle polling at `60s`): slate dot + `Idle` (resumes automatically when tab becomes visible)
   - Reconnecting / disconnected: amber/rose dot + `Reconnecting` (automatic exponential backoff reconnect)
5. **Global Time-Range Selector:** segmented control with `1h`, `6h`, `24h`, `7d`, `30d`, `90d`. Synced across all time-series views (`GET /api/*?range=...`).
6. **Theme Toggle:** Sun/Moon button persisting choice to `localStorage`.
7. **Signed-in Username + Logout Button:** displays `username` from `/api/auth/me` and calls `POST /api/auth/logout`, clearing client state and returning to `LoginView`.

---

## View Specifications

### 1. `OverviewPage` (`/`)

High-level operational snapshot powered by `GET /api/overview` plus live SSE `traffic` updates.

- **Hero Metric Cards (4-column responsive grid):**
  1. **Internet Status:** Connection state badge (Online / Connecting / Offline), ISP/provider label (if reported), and current WAN uptime (`tabular-nums`).
  2. **Throughput & 24h Volume:** Live downstream / upstream rate in Mbit/s (updated via SSE, cyan down / emerald up) plus total 24-hour received/sent volume.
  3. **Active Clients:** Total active client count with compact inline breakdown badges: `LAN`, `2.4G`, `5G`, `6G`, `Guest`, `VPN`.
  4. **DSL Sync & SNR (or System Fallback):** If DSL metrics are available, show downstream/upstream sync (Mbit/s) and SNR margin (dB). On non-DSL routers (Fiber/Cable/IP-Client), automatically fall back to **Box CPU / RAM / Temperature** (or a clean WAN link rate card if `ecoStat` is unavailable).
- **Live Online-Monitor Chart (ECharts):**
  - Rolling real-time downstream and upstream line/area chart updated directly on each SSE `traffic` event.
  - Toggleable **QoS Priority Stack** view breaking down Downstream (Unicast + Multicast: `down_bps`, `mc_bps`) and Upstream (4 `prio_*` queues: realtime, high, default, low).
  - Axis auto-scaling in Kbit/s or Mbit/s with crisp hover tooltip (`tabular-nums`).
- **Wi-Fi Bands Quick Summary:**
  - Compact row of cards/pills for detected bands (`2.4 GHz`, `5 GHz`, `6 GHz`, `Guest`): enabled state, channel, client count.
- **Connection Details Card:**
  - Current external IPv4 address, IPv6 address & delegated prefix, FRITZ!OS version with optional **Update available** badge, and router uptime.
- **Recent Events & WAN Changes:**
  - Condensed feed of the latest 5–10 event log entries and recent WAN IP / reconnect events with contextual links to `/system` and `/internet`.
- **Pervasive Contextual Links:** Hero cards and summaries link directly to their corresponding detail views (WAN status → `/internet`, active client breakdown → `/devices` & `/network`, Wi-Fi bands → `/wifi`, system health/logs → `/system`).

### 2. `InternetDslPage` (`/internet`)

Deep WAN, throughput, DSL line diagnostics, and addressing view powered by `GET /api/internet?range=` and `GET /api/dsl?range=`.

- **Throughput History Chart (ECharts):**
  - Full-width downstream (cyan) and upstream (emerald) chart spanning the global `range`.
  - Backend automatically selects resolution: raw (`<= 24h`: `1h`, `6h`, `24h`), `5m` rollup (`> 24h` and `<= 14d`: `7d`), or `1h` rollup (`> 14d`: `30d`, `90d`). Subtle badge indicates active resolution (`raw`, `5m`, `1h`).
- **Daily Transferred Volume Bar Chart (ECharts):**
  - Grouped or stacked daily received (cyan) and sent (emerald) volume (GB/MB).
- **DSL Summary & Diagnostics Section:**
  - If the router exposes DSL metrics:
    - **KPI Strip:** Sync rate vs. max DSLAM capacity (down/up), current SNR margin (dB), attenuation (dB), and modem mode/profile if available.
    - **Sync vs. Max Capacity Chart:** Time series comparing actual sync against attainable/max capacity.
    - **SNR Margin & Attenuation Chart:** Dual-series time series (emerald/cyan for SNR, amber for attenuation).
    - **DSL Error Counters Panel & Chart:** CRC, FEC, HEC, ES (Errored Seconds), SES (Severely Errored Seconds), and Retrains counters (current snapshot + delta trend over time). Highlight non-zero CRC/SES/retrains with amber/rose cues.
  - **Non-DSL Graceful Notice:** When the router is Fiber, Cable, LTE, or IP-Client without DSL services, replace the DSL charts with a clean informational card explaining that DSL line statistics are not exposed by this device.
- **Addressing & Security Metadata Grid:**
  - IPv4 address, gateway, DNS servers (primary/secondary).
  - IPv6 address, prefix, IPv6 DNS servers, and **IPv6 Firewall** status badge.
  - DDNS status / provider / hostname (if configured) and **MyFRITZ!** status.
- **Read-Only IPv4 Port Mappings Table (`DataTable`):**
  - Sortable, searchable table listing active and inactive mappings: Enabled badge, Description, Protocol (`TCP`/`UDP`), External Port(s), Internal Host/IP (contextual link to `/devices` / device detail when matched), Internal Port(s), Lease Duration.
  - Explicitly labeled read-only (no add/edit/delete controls).
- **WAN IP & Reconnect History Table (`DataTable`):**
  - Sortable, searchable chronological list of IP changes and reconnects: Timestamp, Change Type (`IPv4`, `IPv6 Prefix`, `Reconnect`), Previous Value, New Value.

### 3. `NetworkMeshPage` (`/network`)

LAN topology, client inventory, and presence history powered by `GET /api/network?range=`.

- **Interactive SVG Mesh Topology Diagram:**
  - Pure SVG graph laid out hierarchically: **Mesh Master (FRITZ!Box)** -> **Repeaters / Mesh Nodes** -> **Connected Clients** (grouped/collapsible if client count is high to preserve readability).
  - Supports **pan & zoom** controls and an **expandable in-page Mesh overlay** for inspecting dense topologies comfortably without leaving the SPA.
  - Edge encoding:
    - **LAN links:** solid cyan lines (`stroke` cyan)
    - **Wi-Fi links:** dashed emerald lines (`stroke-dasharray`, emerald)
  - Interaction: hover or click any node or link to highlight its path back to the Master and show a floating inspector pill/panel with interface, band, RX/TX link rate, signal quality (if Wi-Fi), IP/MAC, and a contextual link to `/devices/<mac>`.
  - Graceful fallback if `GetMeshListPath` is unavailable: build a flat topology tree from the host table or show a concise notice.
- **Active Clients Presence History Chart (ECharts):**
  - **Stacked bar chart** of active clients broken down by connection category (LAN, Wi-Fi, Guest, VPN) over the selected `range`.
- **LAN Ethernet & DHCP Summary Cards:**
  - Ethernet port statistics (link speed, state, received/sent bytes, packet errors if reported).
  - DHCP server summary (enabled badge, pool range, gateway, subnet mask, domain if reported).
- **Hosts Table (`DataTable`):**
  - Universal sortable and searchable table matching hostname, IPv4, IPv6, MAC, and vendor/interface.
  - Filter chips: `All`, `Active`, `LAN`, `Wi-Fi`, `Guest`, `VPN`.
  - Sortable columns: Name (links to `/devices/<mac>`), IP Address, Interface/Band, Link Speed, Signal (RSSI/quality), Status, Last Seen.
  - Monospace `tabular-nums` formatting for IP, MAC, speed, and signal.
- **Online / Offline Client Timeline:**
  - Recent connect/disconnect transitions ordered newest first, with client name (contextual link to `/devices/<mac>`), interface badge, transition arrow (Online emerald / Offline slate/rose), and timestamp.

### 4. `DevicesPage` (`/devices`)

Enriched, snapshot-backed device inventory powered by `GET /api/devices`.

- **Summary KPI Strip:** Clickable count pills/cards for `Total`, `Active`, `Offline`, `LAN`, `Wi-Fi`, `Guest`, and `VPN`.
- **Filter Chips:** `All`, `Active`, `Offline`, `LAN`, `Wi-Fi`, `Guest`, `VPN`.
- **Devices Table (`DataTable`):**
  - Universal sortable and searchable table covering hostname, MAC, IPv4, vendor/interface, and uplink node.
  - Columns: Name / MAC, Status, IP Address, Interface / Band, Via (parent uplink node + hop count badge), Effective RX/TX (bottleneck throughput along the mesh path), Signal, Last Seen.
  - Clicking a device row or name navigates to `/devices/<mac>`. Contextual links also jump to `/network` and `/wifi`.

### 4a. `DeviceDetailPage` (`/devices/<mac>`, alias `/network/device/<mac>`)

Drill-down detail view for a single LAN/Wi-Fi/Mesh client reached from Overview, Network & Mesh, Devices, Wi-Fi, or Internet port mappings, powered by `GET /api/network/device?mac=`.

- **Device Header Card:** Hostname, MAC address, IPv4/IPv6 addresses, active/offline status pill, interface/band badge, and contextual navigation back to `/devices`, `/network`, and `/wifi`.
- **Multi-Hop Connection Path & Bottleneck Throughput:**
  - Displays the ordered hop-by-hop path (`mesh.path`) from the Mesh Master to this device, including hop count (`mesh.hop_count`), link type/band, per-hop RX/TX link rate, and signal quality. Intermediate and parent nodes are clickable links to `/devices/<mac>`.
  - Highlights **effective bottleneck throughput** (`mesh.effective_rx_mbps` / `mesh.effective_tx_mbps`) computed as the minimum non-zero RX/TX rate across all hops on the path.
- **Wi-Fi Station Telemetry (when connected via WLAN):** Signal quality (`%` / dBm), RX/TX link speeds, band/radio details.
- **Mesh Topology Position:** Indicates whether the device is present in the mesh graph, its depth, parent uplink node (clickable to navigate to parent device), link rate/type, and downstream child nodes (when the device is a repeater/switch).
- **30-Day IP History (`ip_history`):** Lists observed IP addresses for this MAC over the last 30 days with `first_seen`, `last_seen`, and a `Current` badge on the active address.
- **Port Mappings (Read-Only):** Active/inactive IPv4 port forwards targeting this device's IP address, with a contextual link to `/internet`.
- **Recent Transitions Timeline:** Chronological online/offline, IP-change, and interface-change events scoped to this MAC address.

### 5. `WifiPage` (`/wifi`)

Radio configuration, wireless clients, and association trends powered by `GET /api/wifi?range=`.

- **Per-Radio Summary Cards:**
  - Dynamically renders one card per detected radio (typically `2.4 GHz`, `5 GHz`, `6 GHz`, and `Guest`).
  - Displays: Enabled/disabled pill, SSID, BSSID (`tabular-nums`), Channel + `Auto` channel flag badge, Wi-Fi standard (e.g., Wi-Fi 6 / 802.11ax), Security/Encryption, Channel Width (MHz), Night Control / schedule status (when reported), RX/TX packet & error counters, and connected client count.
- **Connected Wi-Fi Stations Table (`DataTable`):**
  - Universal sortable and searchable table filterable by band (`All`, `2.4 GHz`, `5 GHz`, `6 GHz`, `Guest`).
  - Columns: Hostname / MAC (links to `/devices/<mac>`), Band badge, Signal quality bars (with numeric dBm / % readout), RX link speed, TX link speed, IP address.
- **Associations Over Time Chart (ECharts):**
  - **Stacked bar chart** showing connected station counts per radio (`2.4 GHz`, `5 GHz`, `6 GHz`, `Guest`) over the selected `range`.

### 6. `SystemLogsPage` (`/system`)

Device diagnostics, collector observability, resource trends, and persistent event logs powered by `GET /api/system?range=` and `GET /api/logs?category=&q=&sort_by=&sort_dir=&limit=&offset=`.

- **Device & Firmware Card:**
  - Model name, hardware revision, FRITZ!OS version, uptime, and firmware update availability badge (amber when update is available).
- **Time / NTP & USB / NAS Storage Card:**
  - Router clock, timezone, configured NTP server and sync status.
  - USB/NAS summary: storage enabled state, connected USB devices, capacity and used space bar (clean empty state when no USB storage is attached).
- **Collector Health Matrix:**
  - 4-row/card matrix for collector tiers: `fast`, `medium`, `slow`, `rare`.
  - Per tier: Status pill (`ok` emerald, `degraded` amber, `error` rose, `pending` slate), configured interval, last run timestamp, last success timestamp, execution duration (`ms`, `tabular-nums`), consecutive error count, and last error message (truncated with expand/title).
- **Box CPU / RAM / Temperature Chart (ECharts):**
  - Dual-axis time-series chart: CPU % and RAM % (0–100% left axis) + CPU temperature (°C right axis, amber).
  - If `FRITZ_ENABLE_WEBUI_METRICS=false` or the FRITZ!Box does not return `ecoStat` data, display a clean explanatory notice without throwing errors.
- **Persistent Reboot-Surviving Event Log (server-paginated, server-sorted table — not client-side `DataTable`):**
  - Category filter tabs: `All`, `Internet`, `System`, `Wi-Fi`, `Telephony`, `USB`.
  - Debounced (~300 ms) full-text cross-column search input querying `q` server-side across `message`, `category`, and raw timestamp (`raw_time`).
  - Server-side sortable columns (`sort_by=ts|category|message`, `sort_dir=asc|desc`).
  - Server-paginated list/table (`limit`, `offset`) showing timestamp, category pill, and message text. Deduplicated in SQLite so historical events survive router restarts.

### 7. `TelephonySmartHomePage` (`/telephony`)

Combined telephony and smart-home view powered by `GET /api/telephony` and `GET /api/smarthome`. Both sections degrade cleanly with informative empty states when hardware or permissions are absent.

- **Telephony Section:**
  - **VoIP Numbers Card:** List of registered numbers, provider/registrar, and registration status badge.
  - **DECT Handsets Card:** Connected handsets with name, model/product (if exposed), and status.
  - **Answering Machines (TAM) Card:** Configured TAM instances with name, enabled state, and message count (when reported).
  - **Call List Table:**
    - Type filter pills: `All`, `Incoming` (`in`), `Outgoing` (`out`), `Missed` (`missed`).
    - Columns: Direction icon/badge, Timestamp, Caller/Name, Number, Duration (`tabular-nums`), Line/Device.
- **FRITZ!Smart Home Section:**
  - Responsive card grid showing each device (smart plugs, radiator thermostats, sensors, buttons, bulbs):
    - Device name, AIN/type badge, online/present dot.
    - Conditional telemetry tiles based on device capabilities: **Power** (`W`), **Energy** (`kWh`), **Temperature** (`°C`, target vs. measured for thermostats), **Switch / Thermostat State** badge.
  - Clean empty state when no Smart Home devices are paired or Homeauto fault `713` / unavailable service occurs.

---

## REST & SSE API Contract

All endpoints live under `/api`. Responses are UTF-8 JSON (`application/json`) except `/api/stream` (`text/event-stream`).

### Authentication & Exposure Rules

- **Unauthenticated endpoints (ONLY these four):**
  - `GET /api/healthz`
  - `POST /api/auth/login`
  - `GET /api/auth/me`
  - `POST /api/auth/logout` (idempotent; clears the session cookie even if expired or missing)
- **All other `/api/*` endpoints require a valid session cookie.** Unauthenticated requests return `401 Unauthorized` with zero router data.
- **Read-only guarantee:** Every authenticated endpoint is strictly `GET`. The only mutating HTTP methods are auth lifecycle endpoints (`POST /api/auth/login` and idempotent `POST /api/auth/logout`).
- **Standard error envelope:**
  ```json
  {
    "error": "Human-readable error description",
    "code": "optional_machine_code",
    "retry_after_seconds": 0
  }
  ```
- **Allowed `range` query values:** `1h`, `6h`, `24h`, `7d`, `30d`, `90d` (default: `24h`; unknown values return `400`).

### Endpoint Summary Table

| Method | Path | Auth | Status Codes | Purpose |
| --- | --- | --- | --- | --- |
| `GET` | `/api/healthz` | Public | `200` | Liveness probe (`{"status":"ok"}`) |
| `POST` | `/api/auth/login` | Public | `200`, `400`, `401`, `403`, `429`, `502` | Live FRITZ!Box login & session cookie creation |
| `GET` | `/api/auth/me` | Public | `200`, `401` | Current session identity check |
| `POST` | `/api/auth/logout` | Public (idempotent) | `200` | Destroy session (if present) and always clear cookie |
| `GET` | `/api/overview` | Required | `200`, `401`, `500` | Overview KPIs, Wi-Fi summary, recent events, latest traffic + recent `traffic.history` |
| `GET` | `/api/internet?range=` | Required | `200`, `400`, `401`, `500` | Throughput series, daily volume, addressing, port mappings, WAN history |
| `GET` | `/api/dsl?range=` | Required | `200`, `400`, `401`, `500` | DSL availability flag, sync/capacity, SNR/attenuation, error counters |
| `GET` | `/api/network?range=` | Required | `200`, `400`, `401`, `500` | Mesh topology, hosts, presence history, LAN/DHCP stats, online/offline timeline |
| `GET` | `/api/devices` | Required | `200`, `401`, `500` | Snapshot-backed enriched device inventory with uplink/hop/bottleneck metrics and summary counts |
| `GET` | `/api/network/device?mac=` | Required | `200`, `400`, `401`, `404`, `500` | Single-device detail view (host, WLAN station, multi-hop mesh path + bottleneck rate, 30-day IP history, port forwards, transitions) |
| `GET` | `/api/wifi?range=` | Required | `200`, `400`, `401`, `500` | Radio cards, connected stations, associations over time |
| `GET` | `/api/system?range=` | Required | `200`, `400`, `401`, `500` | Device/firmware, NTP, USB/NAS, collector health, `ecoStat` history |
| `GET` | `/api/logs?category=&q=&sort_by=&sort_dir=&limit=&offset=` | Required | `200`, `400`, `401`, `500` | Paginated, sortable, filterable, cross-column searchable reboot-surviving event log |
| `GET` | `/api/telephony` | Required | `200`, `401`, `500` | VoIP numbers, DECT handsets, TAM, call list |
| `GET` | `/api/smarthome` | Required | `200`, `401`, `500` | Smart Home device list and measurements |
| `GET` | `/api/stream` | Required | `200`, `401` | Server-Sent Events stream for live updates |

### Concise Payload Outlines

#### `GET /api/healthz`
```json
{ "status": "ok" }
```

#### `POST /api/auth/login`
Request:
```json
{ "username": "admin", "password": "secret" }
```
Response (`200`): sets `HttpOnly`, `SameSite=Strict` (and `Secure` per `COOKIE_SECURE`) cookie; body:
```json
{ "username": "admin", "rights": ["BoxAdmin", "App"] }
```
Response (`429`): includes `Retry-After` header and:
```json
{ "error": "FRITZ!Box login throttled", "code": "blocked", "retry_after_seconds": 12 }
```

#### `GET /api/auth/me`
Response (`200`):
```json
{ "username": "admin", "rights": ["BoxAdmin", "App"], "expires_at": "2026-01-01T12:00:00Z" }
```
Response (`401`):
```json
{ "error": "unauthorized" }
```

#### `POST /api/auth/logout`
Idempotent: destroys the session row if a valid session cookie is present and always clears the cookie, even if the session is expired or missing. Response (`200`): `{ "status": "ok" }`.

#### `GET /api/overview`
```json
{
  "device": { "model": "FRITZ!Box 7590", "fritz_os": "8.02", "update_available": false, "uptime_seconds": 86400 },
  "internet": { "status": "Connected", "provider": "ISP", "uptime_seconds": 43200, "ipv4": "198.51.100.1", "ipv6_prefix": "2001:db8::/56" },
  "traffic": {
    "ts": 1735000000, "down_bps": 12500000, "up_bps": 2100000, "mc_bps": 0,
    "volume_24h_rx_bytes": 0, "volume_24h_tx_bytes": 0,
    "qos": { "ds": [0, 0, 0, 0], "us": [0, 0, 0, 0] },
    "history": [{ "ts": 1735000000, "down_bps": 12500000, "up_bps": 2100000, "mc_bps": 0, "qos": { "ds": [0, 0, 0, 0], "us": [0, 0, 0, 0] } }]
  },
  "clients": { "total": 18, "lan": 6, "wifi_24": 4, "wifi_5": 7, "wifi_6": 0, "guest": 1, "vpn": 0 },
  "dsl": { "available": true, "down_sync_kbps": 100000, "up_sync_kbps": 40000, "snr_down_db": 9.0, "snr_up_db": 8.0 },
  "system": { "available": true, "cpu_percent": 14, "ram_percent": 42, "temp_c": 58 },
  "wifi_summary": [{ "band": "2.4GHz", "enabled": true, "channel": 6, "clients": 4 }],
  "recent_events": [{ "ts": 1735000000, "category": "internet", "message": "Internet connection established" }],
  "recent_wan_changes": [{ "ts": 1735000000, "type": "ipv4", "old_value": "198.51.100.2", "new_value": "198.51.100.1" }]
}
```

#### `GET /api/internet?range=24h`
```json
{
  "range": "24h",
  "resolution": "raw",
  "series": [{ "ts": 1735000000, "down_bps": 12500000, "up_bps": 2100000, "ds_total": 12500000, "us_total": 2100000 }],
  "daily_volume": [{ "day": "2026-01-01", "rx_bytes": 10737418240, "tx_bytes": 2147483648 }],
  "addressing": {
    "ipv4": "198.51.100.1", "gateway": "198.51.100.254", "dns_ipv4": ["192.0.2.1", "192.0.2.2"],
    "ipv6": "2001:db8::1", "ipv6_prefix": "2001:db8::/56", "dns_ipv6": [], "ipv6_firewall_enabled": true,
    "ddns": { "enabled": false, "provider": "", "domain": "", "status": "" },
    "myfritz": { "enabled": false, "state": "" }
  },
  "port_mappings": [{ "enabled": true, "protocol": "TCP", "external_port": 443, "internal_client": "192.0.2.10", "internal_port": 443, "description": "HTTPS", "lease_duration": 0, "device_mac": "02:00:00:00:00:10", "device_name": "workstation" }],
  "wan_history": [{ "ts": 1735000000, "type": "reconnect", "old_value": "198.51.100.2", "new_value": "198.51.100.1" }]
}
```
`device_mac` and `device_name` on `port_mappings` entries are optional (`omitempty`) and included when a matching LAN host is found for `internal_client`.

#### `GET /api/dsl?range=24h`
```json
{
  "available": true,
  "range": "24h",
  "current": {
    "down_sync_kbps": 100000, "up_sync_kbps": 40000, "down_max_kbps": 115000, "up_max_kbps": 42000,
    "snr_down_db": 9.0, "snr_up_db": 8.0, "attenuation_down_db": 12.0, "attenuation_up_db": 14.0,
    "crc_down": 0, "crc_up": 0, "fec_down": 12, "fec_up": 3, "hec_down": 0, "hec_up": 0,
    "es_down": 0, "ses_down": 0, "retrains": 0
  },
  "series": [{ "ts": 1735000000, "down_sync_kbps": 100000, "up_sync_kbps": 40000, "down_max_kbps": 115000, "up_max_kbps": 42000, "snr_down_db": 9.0, "snr_up_db": 8.0, "attenuation_down_db": 12.0, "attenuation_up_db": 14.0, "crc_down": 0, "fec_down": 12 }]
}
```

#### `GET /api/network?range=24h`
```json
{
  "range": "24h",
  "topology": {
    "available": true,
    "nodes": [{ "id": "node-1", "name": "FRITZ!Box 7590", "role": "master", "ip": "192.0.2.1", "mac": "02:00:00:00:00:01" }],
    "links": [{ "source": "node-1", "target": "client-1", "type": "wifi", "band": "5GHz", "rx_mbps": 866, "tx_mbps": 780 }]
  },
  "presence_series": [{ "ts": 1735000000, "total": 18, "lan": 6, "wifi": 11, "guest": 1, "vpn": 0 }],
  "lan": { "ports": [], "bytes_rx": 0, "bytes_tx": 0, "errors_rx": 0, "errors_tx": 0 },
  "dhcp": { "enabled": true, "min_ip": "192.0.2.20", "max_ip": "192.0.2.200", "subnet_mask": "255.255.255.0", "gateway": "192.0.2.1" },
  "hosts": [{ "mac": "02:00:00:00:00:10", "name": "workstation", "ip": "192.0.2.20", "active": true, "interface": "LAN", "band": "", "speed_mbps": 1000, "signal_dbm": null, "last_seen": 1735000000 }],
  "transitions": [{ "ts": 1735000000, "mac": "02:00:00:00:00:10", "name": "workstation", "state": "online", "interface": "LAN" }]
}
```

#### `GET /api/devices`
Snapshot-backed inventory combining cached `hosts` and `mesh` snapshots with per-device uplink, hop count, and bottleneck rates.
```json
{
  "hosts": [
    {
      "mac": "02:00:00:00:00:10", "name": "workstation", "ip": "192.0.2.20", "active": true,
      "interface": "LAN", "band": "", "speed_mbps": 1000, "signal_dbm": null, "last_seen": 1735000000,
      "via_name": "FRITZ!Box 7590", "via_mac": "02:00:00:00:00:01", "via_role": "master",
      "hop_count": 1, "effective_rx_mbps": 1000, "effective_tx_mbps": 1000
    }
  ],
  "summary": { "total": 18, "active": 12, "offline": 6, "lan": 5, "wifi": 6, "guest": 1, "vpn": 0 }
}
```

#### `GET /api/network/device?mac=02:00:00:00:00:10`
Returns `400` when `mac` is missing, `404` when no host, station, mesh node, client transition, or `ip_history` entry matches the MAC address.
```json
{
  "mac": "02:00:00:00:00:10",
  "host": { "mac": "02:00:00:00:00:10", "name": "workstation", "ip": "192.0.2.20", "active": true, "interface": "LAN", "band": "", "speed_mbps": 1000, "signal_dbm": null, "last_seen": 1735000000 },
  "station": null,
  "mesh": {
    "in_mesh": true,
    "node_id": "client-1",
    "depth": 1,
    "parent": { "id": "node-1", "name": "FRITZ!Box 7590", "mac": "02:00:00:00:00:01", "ip": "192.0.2.1", "role": "master" },
    "link": { "type": "lan", "band": "", "rx_mbps": 1000, "tx_mbps": 1000, "signal_percent": 0 },
    "children": [],
    "path": [
      {
        "from": { "id": "node-1", "name": "FRITZ!Box 7590", "mac": "02:00:00:00:00:01", "ip": "192.0.2.1", "role": "master" },
        "to": { "id": "client-1", "name": "workstation", "mac": "02:00:00:00:00:10", "ip": "192.0.2.20", "role": "client" },
        "type": "lan", "band": "", "rx_mbps": 1000, "tx_mbps": 1000, "signal_percent": 0
      }
    ],
    "hop_count": 1,
    "effective_rx_mbps": 1000,
    "effective_tx_mbps": 1000
  },
  "port_mappings": [],
  "transitions": [{ "ts": 1735000000, "mac": "02:00:00:00:00:10", "name": "workstation", "state": "online", "interface": "LAN" }],
  "ip_history": [{ "ip": "192.0.2.20", "first_seen": 1734000000, "last_seen": 1735000000, "current": true }]
}
```

#### `GET /api/wifi?range=24h`
```json
{
  "range": "24h",
  "radios": [{ "id": 1, "band": "2.4GHz", "enabled": true, "ssid": "HomeNet", "bssid": "02:00:00:00:00:02", "channel": 6, "auto_channel": true, "standard": "802.11ax", "security": "WPA2+WPA3", "width_mhz": 20, "night_control": false, "tx_packets": 0, "rx_packets": 0, "tx_errors": 0, "rx_errors": 0, "client_count": 4 }],
  "stations": [{ "mac": "02:00:00:00:00:11", "name": "phone", "ip": "192.0.2.21", "band": "5GHz", "signal_percent": 82, "signal_dbm": -58, "rx_mbps": 866, "tx_mbps": 780 }],
  "associations_series": [{ "ts": 1735000000, "band_24": 4, "band_5": 7, "band_6": 0, "guest": 1 }]
}
```

#### `GET /api/system?range=24h`
```json
{
  "range": "24h",
  "device": { "model": "FRITZ!Box 7590", "hardware_rev": "226", "fritz_os": "8.02", "update_available": false, "uptime_seconds": 86400 },
  "time": { "local_time": "2026-01-01T12:00:00+01:00", "timezone": "CET", "ntp_server": "pool.ntp.org" },
  "storage": { "nas_enabled": false, "devices": [] },
  "collectors": [{ "tier": "fast", "interval_seconds": 10, "status": "ok", "last_run_ts": 1735000000, "last_ok_ts": 1735000000, "duration_ms": 48, "consecutive_errors": 0, "last_error": "" }],
  "resources": {
    "available": true,
    "series": [{ "ts": 1735000000, "cpu_percent": 14, "ram_percent": 42, "temp_c": 58 }]
  }
}
```

#### `GET /api/logs?category=all&q=&sort_by=ts&sort_dir=desc&limit=100&offset=0`
Allowed `category` values: `all`, `internet`, `system`, `wifi`, `telephony`, `usb`. Allowed `sort_by` values: `ts`, `category`, `message` (default `ts`). Allowed `sort_dir` values: `asc`, `desc` (default `desc`). `q` performs a cross-column substring search across `message`, `category`, and raw timestamp (`raw_time`). `limit` max `500` (default `100`).
```json
{
  "total": 420,
  "limit": 100,
  "offset": 0,
  "entries": [{ "id": 1, "ts": 1735000000, "category": "internet", "message": "Internet connection established" }]
}
```

#### `GET /api/telephony`
```json
{
  "available": true,
  "numbers": [{ "number": "03000000", "provider": "VoIP", "status": "registered" }],
  "dect_handsets": [{ "id": 1, "name": "Handset 1", "model": "FRITZ!Fon", "status": "connected" }],
  "tam": [{ "index": 0, "name": "Answering Machine 1", "enabled": true, "messages": 0 }],
  "calls": [{ "id": 1, "type": "in", "ts": 1735000000, "name": "Caller", "number": "03000001", "duration": "00:02:15", "device": "Handset 1" }]
}
```

#### `GET /api/smarthome`
```json
{
  "available": true,
  "devices": [{ "ain": "00000 0000001", "name": "Living Room Plug", "type": "switch", "present": true, "switch_state": "on", "power_w": 12.4, "energy_kwh": 42.1, "temp_c": 22.5, "target_temp_c": null }]
}
```

#### `GET /api/stream` (SSE)
Response headers:
- `Content-Type: text/event-stream`
- `Cache-Control: no-cache`
- `Connection: keep-alive`
- `X-Accel-Buffering: no`

Wire format:
```text
event: connected
data: {"ts":1735000000}

event: traffic
data: {"ts":1735000010,"down_bps":12500000,"up_bps":2100000,"qos":{"ds":[12500000],"us":[2100000]}}

: heartbeat
```

- `connected` is emitted immediately upon stream open.
- `traffic` is broadcast whenever the `fast` collector records a new online-monitor sample.
- `: heartbeat` comment frame is sent every **25 seconds** so reverse proxies and browsers keep the connection alive.
