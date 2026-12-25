package store

// TrafficSample represents a single fast-tier row in traffic_samples.
type TrafficSample struct {
	TS                 int64
	DownBPS            int64
	UpBPS              int64
	MCBPS              int64
	PrioRealtimeBPS    int64
	PrioHighBPS        int64
	PrioDefaultBPS     int64
	PrioLowBPS         int64
	MaxDownBPS         int64
	MaxUpBPS           int64
	BytesReceivedTotal int64
	BytesSentTotal     int64
	BytesReceivedDelta int64
	BytesSentDelta     int64
}

// TrafficPoint is a chart-ready point returned by QueryTrafficSeries.
type TrafficPoint struct {
	TS      int64 `json:"ts"`
	DownBPS int64 `json:"down_bps"`
	UpBPS   int64 `json:"up_bps"`
	MCBPS   int64 `json:"mc_bps"`
	DSTotal int64 `json:"ds_total"`
	USTotal int64 `json:"us_total"`
}

// DailyVolume holds aggregated rx/tx bytes per UTC day.
type DailyVolume struct {
	Day     string `json:"day"`
	RXBytes int64  `json:"rx_bytes"`
	TXBytes int64  `json:"tx_bytes"`
}

// DSLSample represents a row in dsl_samples.
type DSLSample struct {
	TS           int64   `json:"ts"`
	DownCurrKBPS int64   `json:"down_sync_kbps"`
	UpCurrKBPS   int64   `json:"up_sync_kbps"`
	DownMaxKBPS  int64   `json:"down_max_kbps"`
	UpMaxKBPS    int64   `json:"up_max_kbps"`
	SNRDownDB    float64 `json:"snr_down_db"`
	SNRUpDB      float64 `json:"snr_up_db"`
	AttnDownDB   float64 `json:"attenuation_down_db"`
	AttnUpDB     float64 `json:"attenuation_up_db"`
	PowerDownDBM float64 `json:"-"`
	PowerUpDBM   float64 `json:"-"`
	FECErrors    int64   `json:"fec_down"`
	CRCErrors    int64   `json:"crc_down"`
	ESErrors     int64   `json:"es_down"`
	SESErrors    int64   `json:"ses_down"`
	HECErrors    int64   `json:"hec_down"`
	Retrains     int64   `json:"retrains"`
}

// BoxResourceSample represents a row in box_resource_samples.
type BoxResourceSample struct {
	TS           int64    `json:"ts"`
	CPUPct       *float64 `json:"cpu_percent"`
	CPUTempC     *float64 `json:"temp_c"`
	RAMStrictPct *float64 `json:"ram_percent"`
	RAMCachePct  *float64 `json:"ram_cache_percent,omitempty"`
	RAMFreePct   *float64 `json:"ram_free_percent,omitempty"`
}

// ClientPresenceSample represents a row in client_presence_samples.
type ClientPresenceSample struct {
	TS           int64 `json:"ts"`
	TotalHosts   int   `json:"-"`
	ActiveHosts  int   `json:"total"`
	LANClients   int   `json:"lan"`
	WLANClients  int   `json:"wifi"`
	GuestClients int   `json:"guest"`
	VPNClients   int   `json:"vpn"`
}

// WLANSample represents a row in wlan_samples.
type WLANSample struct {
	TS          int64
	RadioIndex  int
	Band        string
	Channel     int
	Clients     int
	PacketsSent int64
	PacketsRecv int64
	Enabled     bool
}

// WLANAssociationPoint aggregates active Wi-Fi station counts per band at a timestamp.
type WLANAssociationPoint struct {
	TS     int64 `json:"ts"`
	Band24 int   `json:"band_24"`
	Band5  int   `json:"band_5"`
	Band6  int   `json:"band_6"`
	Guest  int   `json:"guest"`
}

// WANEvent represents a row in wan_events.
type WANEvent struct {
	TS        int64  `json:"ts"`
	EventType string `json:"type"`
	OldValue  string `json:"old_value"`
	NewValue  string `json:"new_value"`
}

// ClientEvent represents a row in client_events.
type ClientEvent struct {
	TS        int64  `json:"ts"`
	MAC       string `json:"mac"`
	Hostname  string `json:"name"`
	IP        string `json:"-"`
	EventType string `json:"state"`
	Details   string `json:"details,omitempty"`
	Interface string `json:"interface"`
}

// DeviceLogInput is passed to UpsertDeviceLogs.
type DeviceLogInput struct {
	TS       int64
	RawTime  string
	Category string
	Message  string
}

// DeviceLogRow represents a persisted log entry.
type DeviceLogRow struct {
	ID       int64  `json:"id"`
	TS       int64  `json:"ts"`
	Category string `json:"category"`
	Message  string `json:"message"`
}

// Session represents an authenticated dashboard session (hashed token only).
type Session struct {
	TokenHash string
	Username  string
	Rights    string
	CreatedAt int64
	LastSeen  int64
	ExpiresAt int64
}

// ClientState tracks persistent per-MAC first_seen / last_seen timestamps
// updated only when a host is genuinely reported active by the FRITZ!Box.
type ClientState struct {
	MAC       string
	FirstSeen int64
	LastSeen  int64
}

// ClientIPHistoryEntry represents a cached IP address observed for a MAC.
type ClientIPHistoryEntry struct {
	IP        string `json:"ip"`
	FirstSeen int64  `json:"first_seen"`
	LastSeen  int64  `json:"last_seen"`
	Current   bool   `json:"current"`
}
