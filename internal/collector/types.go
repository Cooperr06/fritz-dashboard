package collector

import "fritz-dashboard/internal/fritz"

// TierHealth reports operational status for a single collector tier.
type TierHealth struct {
	Tier              string `json:"tier"`
	IntervalSeconds   int    `json:"interval_seconds"`
	Status            string `json:"status"` // pending | ok | degraded | error
	LastRunTS         int64  `json:"last_run_ts"`
	LastOKTS          int64  `json:"last_ok_ts"`
	DurationMS        int64  `json:"duration_ms"`
	ConsecutiveErrors int    `json:"consecutive_errors"`
	LastError         string `json:"last_error"`
}

// WANSnapshot is the cached JSON representation of WAN/addressing/DDNS/port mappings.
type WANSnapshot struct {
	Status              string              `json:"status"`
	ConnectionType      string              `json:"connection_type"`
	Provider            string              `json:"provider"`
	UptimeSeconds       int64               `json:"uptime_seconds"`
	IPv4                string              `json:"ipv4"`
	Gateway             string              `json:"gateway"`
	DNSIPv4             []string            `json:"dns_ipv4"`
	IPv6                string              `json:"ipv6"`
	IPv6Prefix          string              `json:"ipv6_prefix"`
	DNSIPv6             []string            `json:"dns_ipv6"`
	IPv6FirewallEnabled *bool               `json:"ipv6_firewall_enabled"`
	DDNSEnabled         bool                `json:"ddns_enabled"`
	DDNSProvider        string              `json:"ddns_provider"`
	DDNSDomain          string              `json:"ddns_domain"`
	DDNSStatus          string              `json:"ddns_status"`
	MyFritzEnabled      bool                `json:"myfritz_enabled"`
	MyFritzState        string              `json:"myfritz_state"`
	PortMappings        []fritz.PortMapping `json:"port_mappings"`
}

// EnrichedHost combines hostlist.lua entries with WLAN station RSSI/speed/band details.
type EnrichedHost struct {
	MAC           string `json:"mac"`
	Name          string `json:"name"`
	IP            string `json:"ip"`
	Active        bool   `json:"active"`
	Interface     string `json:"interface"`
	Band          string `json:"band"`
	SpeedMbps     int    `json:"speed_mbps"`
	SignalDBM     *int   `json:"signal_dbm"`
	SignalPercent *int   `json:"signal_percent"`
	Guest         bool   `json:"guest"`
	VPN           bool   `json:"vpn"`
	FirstSeen     int64  `json:"first_seen,omitempty"`
	LastSeen      int64  `json:"last_seen"`
}

// StationSnapshot holds a WLAN station enriched with hostname/IP/band.
type StationSnapshot struct {
	MAC           string `json:"mac"`
	Name          string `json:"name"`
	IP            string `json:"ip"`
	Band          string `json:"band"`
	SignalPercent int    `json:"signal_percent"`
	SignalDBM     *int   `json:"signal_dbm"`
	RXMbps        int    `json:"rx_mbps"`
	TXMbps        int    `json:"tx_mbps"`
}

// WLANSnapshot holds radio configs and flattened station entries.
type WLANSnapshot struct {
	Radios   []fritz.WLANRadio `json:"radios"`
	Stations []StationSnapshot `json:"stations"`
}

// TopologyNode represents a node in the simplified mesh topology graph.
type TopologyNode struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Role  string   `json:"role"`
	IP    string   `json:"ip"`
	MAC   string   `json:"mac"`
	MACs  []string `json:"macs,omitempty"`
	Depth int      `json:"depth"`
}

// TopologyLink represents an edge in the simplified mesh topology graph.
type TopologyLink struct {
	Source        string `json:"source"`
	Target        string `json:"target"`
	Type          string `json:"type"`
	Band          string `json:"band"`
	RXMbps        int    `json:"rx_mbps"`
	TXMbps        int    `json:"tx_mbps"`
	SignalPercent int    `json:"signal_percent"`
}

// MeshTopology holds UI-ready topology data.
type MeshTopology struct {
	Available bool           `json:"available"`
	Nodes     []TopologyNode `json:"nodes"`
	Links     []TopologyLink `json:"links"`
}

// LANPort represents Ethernet port status.
type LANPort struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Status     string `json:"status"`
	MaxBitRate int    `json:"max_bit_rate"`
	DuplexMode string `json:"duplex_mode"`
	MAC        string `json:"mac"`
}

// LANDHCPSnapshot holds Ethernet stats and DHCP configuration.
type LANDHCPSnapshot struct {
	Ports      []LANPort `json:"ports"`
	BytesRX    int64     `json:"bytes_rx"`
	BytesTX    int64     `json:"bytes_tx"`
	ErrorsRX   *int64    `json:"errors_rx"`
	ErrorsTX   *int64    `json:"errors_tx"`
	DHCPEnable bool      `json:"dhcp_enabled"`
	MinIP      string    `json:"min_ip"`
	MaxIP      string    `json:"max_ip"`
	SubnetMask string    `json:"subnet_mask"`
	Gateway    string    `json:"gateway"`
	Domain     string    `json:"domain"`
}

// SmartHomeSnapshot holds Smart Home devices and availability.
type SmartHomeSnapshot struct {
	Available bool                   `json:"available"`
	Devices   []fritz.HomeautoDevice `json:"devices"`
}

type wlanMeta struct {
	band          string
	signalPercent int
	speedMbps     int
	guest         bool
}
