export type TimeRange = '1h' | '6h' | '24h' | '7d' | '30d' | '90d';

export const TIME_RANGES: readonly TimeRange[] = ['1h', '6h', '24h', '7d', '30d', '90d'];

export interface ApiErrorBody {
  error: string;
  code?: string;
  retry_after_seconds?: number;
  block_time_seconds?: number;
}

export interface HealthResponse {
  status: string;
}

export interface AuthUser {
  username: string;
  rights: string[];
  expires_at?: string;
}

export interface LoginRequest {
  username: string;
  password: string;
}

export interface QosRates {
  ds: number[];
  us: number[];
}

export interface TrafficEventPayload {
  ts: number;
  down_bps: number;
  up_bps: number;
  mc_bps?: number;
  qos?: QosRates;
}

export interface OverviewResponse {
  device: {
    model: string;
    fritz_os: string;
    update_available: boolean;
    uptime_seconds: number;
  };
  internet: {
    status: string;
    provider: string;
    uptime_seconds: number;
    ipv4: string;
    ipv6_prefix: string;
  };
  traffic: {
    ts: number;
    down_bps: number;
    up_bps: number;
    mc_bps: number;
    volume_24h_rx_bytes: number;
    volume_24h_tx_bytes: number;
    qos: QosRates;
    history?: TrafficEventPayload[];
  };
  clients: {
    total: number;
    lan: number;
    wifi_24: number;
    wifi_5: number;
    wifi_6: number;
    wifi_other?: number;
    guest: number;
    vpn: number;
    other?: number;
  };
  dsl: {
    available: boolean;
    down_sync_kbps: number;
    up_sync_kbps: number;
    snr_down_db: number;
    snr_up_db: number;
  };
  system: {
    available: boolean;
    cpu_percent: number | null;
    ram_percent: number | null;
    temp_c: number | null;
  };
  wifi_summary: Array<{
    band: string;
    enabled: boolean;
    channel: number;
    clients: number;
  }>;
  recent_events: Array<{
    ts: number;
    category: string;
    message: string;
  }>;
  recent_wan_changes: Array<{
    ts: number;
    type: string;
    old_value: string;
    new_value: string;
  }>;
}

export interface InternetResponse {
  range: TimeRange;
  resolution: string;
  series: Array<{
    ts: number;
    down_bps: number;
    up_bps: number;
    mc_bps: number;
    ds_total: number;
    us_total: number;
  }>;
  daily_volume: Array<{
    day: string;
    rx_bytes: number;
    tx_bytes: number;
  }>;
  addressing: {
    ipv4: string;
    gateway: string;
    dns_ipv4: string[];
    ipv6: string;
    ipv6_prefix: string;
    dns_ipv6: string[];
    ipv6_firewall_enabled: boolean | null;
    connection_type?: string;
    access_type?: string;
    physical_link_status?: string;
    last_connection_error?: string;
    nat_enabled?: boolean | null;
    dslite_active?: boolean | null;
    ipv6_status?: string;
    ipv6_uptime_seconds?: number;
    ipv6_inbound_pinhole_allowed?: boolean | null;
    ddns: {
      enabled: boolean;
      provider: string;
      domain: string;
      status: string;
      status_ipv4?: string;
      status_ipv6?: string;
      mode?: string;
    };
    myfritz: {
      enabled: boolean;
      state: string;
      dyndns_name?: string;
      device_registered?: boolean;
    };
    remote_access?: {
      enabled?: boolean | null;
      port?: number;
      lets_encrypt_enabled?: boolean | null;
      lets_encrypt_state?: string;
    };
    fallback_protection?: {
      mode?: string;
      active?: boolean;
      primary_access?: string;
      secondary_access?: string;
    };
  };
  port_mappings: Array<{
    enabled: boolean;
    protocol: string;
    external_port: number;
    internal_client: string;
    internal_port: number;
    description: string;
    lease_duration: number;
    device_mac?: string;
    device_name?: string;
  }>;
  wan_history: Array<{
    ts: number;
    type: string;
    old_value: string;
    new_value: string;
  }>;
}

export interface DslSnapshot {
  down_sync_kbps: number;
  up_sync_kbps: number;
  down_max_kbps: number;
  up_max_kbps: number;
  snr_down_db: number;
  snr_up_db: number;
  attenuation_down_db: number;
  attenuation_up_db: number;
  crc_down: number;
  crc_up: number;
  fec_down: number;
  fec_up: number;
  hec_down: number;
  hec_up: number;
  es_down: number;
  ses_down: number;
  retrains: number;
  status?: string;
  modulation?: string;
  profile?: string;
  data_path?: string;
  power_down_dbm?: number;
  power_up_dbm?: number;
  atur_vendor?: string;
  atur_country?: string;
  diagnose_state?: string;
  cable_nok_distance?: number | null;
}

export interface DslSeriesPoint extends DslSnapshot {
  ts: number;
}

export interface DslResponse {
  available: boolean;
  range: TimeRange;
  current: DslSnapshot;
  series: DslSeriesPoint[];
}

export interface MeshNode {
  id: string;
  name: string;
  role: string;
  ip: string;
  mac: string;
  depth?: number;
}

export interface MeshLink {
  source: string;
  target: string;
  type: string;
  band: string;
  rx_mbps: number;
  tx_mbps: number;
  signal_percent?: number | null;
}

export interface NetworkHost {
  mac: string;
  name: string;
  ip: string;
  active: boolean;
  interface: string;
  band: string;
  speed_mbps: number;
  signal_dbm: number | null;
  signal_percent?: number | null;
  guest?: boolean;
  vpn?: boolean;
  first_seen?: number;
  last_seen: number;
  address_source?: string;
  lease_time_remaining?: number;
  port?: number;
  update_available?: boolean;
  wan_blocked?: boolean;
}

export interface NetworkResponse {
  range: TimeRange;
  topology: {
    available: boolean;
    nodes: MeshNode[];
    links: MeshLink[];
  };
  presence_series: Array<{
    ts: number;
    total: number;
    lan: number;
    wifi: number;
    guest: number;
    vpn: number;
  }>;
  lan: {
    ports: Array<{
      index: number;
      name: string;
      enabled: boolean;
      status: string;
      max_bit_rate: number;
      duplex_mode: string;
      mac: string;
    }>;
    bytes_rx: number;
    bytes_tx: number;
    packets_rx?: number;
    packets_tx?: number;
    errors_rx: number | null;
    errors_tx: number | null;
  };
  dhcp: {
    enabled: boolean;
    min_ip: string;
    max_ip: string;
    subnet_mask: string;
    gateway: string;
    domain: string;
    dns_servers?: string;
    dhcp_relay?: boolean;
  };
  powerline?: Array<{
    mac: string;
    active: boolean;
    name: string;
    model: string;
    update_available?: boolean;
  }>;
  hosts: NetworkHost[];
  transitions: Array<{
    ts: number;
    mac: string;
    name: string;
    state: string;
    interface: string;
    details?: string;
  }>;
}

export interface WifiRadio {
  id: number;
  band: string;
  enabled: boolean;
  ssid: string;
  bssid: string;
  channel: number;
  auto_channel: boolean;
  standard: string;
  security: string;
  width_mhz: number | null;
  night_control: boolean;
  tx_packets: number;
  rx_packets: number;
  tx_errors: number | null;
  rx_errors: number | null;
  client_count: number;
  max_bit_rate?: string;
  mac_filter_enabled?: boolean;
  user_isolation?: boolean;
  wps_mode?: string;
  wps_status?: string;
  iptv_optimized?: boolean;
}

export interface WifiStation {
  mac: string;
  name: string;
  ip: string;
  band: string;
  signal_percent: number;
  signal_dbm: number | null;
  rx_mbps: number;
  tx_mbps: number;
  channel_width?: number;
}

export interface WifiResponse {
  range: TimeRange;
  radios: WifiRadio[];
  stations: WifiStation[];
  associations_series: Array<{
    ts: number;
    band_24: number;
    band_5: number;
    band_6: number;
    guest: number;
  }>;
}

export interface SystemResponse {
  range: TimeRange;
  device: {
    model: string;
    hardware_rev: string;
    fritz_os: string;
    update_available: boolean;
    uptime_seconds: number;
    manufacturer?: string;
    available_version?: string;
    update_state?: string;
    auto_update_mode?: string;
    build_type?: string;
    last_fw_version?: string;
  };
  time: {
    local_time: string;
    timezone: string;
    ntp_server: string;
    ntp_server_2?: string;
    daylight_savings_used?: boolean;
  };
  storage: {
    nas_enabled: boolean;
    ftp_enabled?: boolean;
    ftp_status?: string;
    smb_enabled?: boolean;
    ftp_wan_enabled?: boolean;
    ftp_wan_ssl_only?: boolean;
    ftp_wan_port?: number;
    devices: Array<{
      name: string;
      type: string;
      status: string;
      capacity_bytes?: number;
      used_bytes?: number;
    }>;
  };
  services?: {
    upnp_enabled?: boolean | null;
    upnp_media_server?: boolean | null;
    webdav_enabled?: boolean | null;
    webdav_mountpoint?: string;
    two_factor_enabled?: boolean | null;
    remote_access_enabled?: boolean | null;
    lets_encrypt_enabled?: boolean | null;
    lets_encrypt_state?: string;
    tr069_upgrades_managed?: boolean | null;
    tr069_periodic_inform?: boolean | null;
  };
  collectors: Array<{
    tier: string;
    interval_seconds: number;
    status: string;
    last_run_ts: number;
    last_ok_ts: number;
    duration_ms: number;
    consecutive_errors: number;
    last_error: string;
  }>;
  resources: {
    available: boolean;
    series: Array<{
      ts: number;
      cpu_percent: number | null;
      ram_percent: number | null;
      ram_cache_percent?: number | null;
      ram_free_percent?: number | null;
      temp_c: number | null;
    }>;
  };
}

export type LogCategory = 'all' | 'internet' | 'system' | 'wifi' | 'telephony' | 'usb';

export interface LogsResponse {
  total: number;
  limit: number;
  offset: number;
  entries: Array<{
    id: number;
    ts: number;
    category: string;
    message: string;
    source?: string;
  }>;
}

export interface TelephonyResponse {
  available: boolean;
  numbers: Array<{
    number: string;
    provider: string;
    status: string;
  }>;
  dect_handsets: Array<{
    id: number;
    name: string;
    model: string;
    status: string;
    update_available?: boolean;
  }>;
  clients?: Array<{
    phone_name: string;
    internal_number: string;
    external_registration?: boolean;
  }>;
  deflections?: Array<{
    id: number;
    enabled: boolean;
    type: string;
    number: string;
    deflection_to_number: string;
    mode: string;
  }>;
  tam: Array<{
    index: number;
    name: string;
    enabled: boolean;
    messages: number;
  }>;
  calls: Array<{
    id: number;
    type: string;
    ts: number;
    name: string;
    number: string;
    duration: string;
    device: string;
  }>;
}

export interface SmartHomeResponse {
  available: boolean;
  devices: Array<{
    ain: string;
    name: string;
    type: string;
    product_name?: string;
    present: boolean;
    switch_state: string;
    power_w: number | null;
    energy_kwh: number | null;
    temp_c: number | null;
    target_temp_c: number | null;
    hkr_state?: string;
    firmware_version?: string;
    manufacturer?: string;
    switch_mode?: string;
    switch_lock?: boolean;
    comfort_temp_c?: number | null;
    eco_temp_c?: number | null;
  }>;
}

export interface DeviceMeshPeer {
  id: string;
  name: string;
  mac: string;
  ip: string;
  role?: string;
}

export interface DeviceMeshChild extends DeviceMeshPeer {
  type: string;
  band: string;
  rx_mbps: number;
  tx_mbps: number;
  signal_percent?: number | null;
}

export interface DeviceMeshLinkInfo {
  type: string;
  band: string;
  rx_mbps: number;
  tx_mbps: number;
  signal_percent?: number | null;
}

export interface DeviceIPHistoryEntry {
  ip: string;
  first_seen: number;
  last_seen: number;
  current: boolean;
}

export interface DeviceMeshPathHop {
  from: DeviceMeshPeer;
  to: DeviceMeshPeer;
  type: string;
  band: string;
  rx_mbps: number;
  tx_mbps: number;
  signal_percent?: number | null;
}

export interface DevicesListHost extends NetworkHost {
  via_name?: string;
  via_mac?: string;
  via_role?: string;
  hop_count?: number;
  effective_rx_mbps?: number;
  effective_tx_mbps?: number;
}

export interface DevicesResponse {
  hosts: DevicesListHost[];
  summary: {
    total: number;
    active: number;
    offline: number;
    lan: number;
    wifi: number;
    guest: number;
    vpn: number;
  };
}

export interface DeviceDetailResponse {
  mac: string;
  host: NetworkHost | null;
  station: WifiStation | null;
  ip_history?: DeviceIPHistoryEntry[];
  mesh: {
    in_mesh: boolean;
    node_id: string;
    name?: string;
    ip?: string;
    role?: string;
    depth: number;
    parent: DeviceMeshPeer | null;
    link: DeviceMeshLinkInfo | null;
    children: DeviceMeshChild[];
    path?: DeviceMeshPathHop[];
    hop_count?: number;
    effective_rx_mbps?: number;
    effective_tx_mbps?: number;
  };
  port_mappings: Array<{
    enabled: boolean;
    protocol: string;
    external_port: number;
    internal_client: string;
    internal_port: number;
    description: string;
    lease_duration: number;
    device_mac?: string;
    device_name?: string;
  }>;
  transitions: Array<{
    ts: number;
    mac: string;
    name: string;
    state: string;
    interface: string;
    details?: string;
  }>;
}
