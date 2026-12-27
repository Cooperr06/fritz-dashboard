package fritz

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	svcDeviceInfo   = "urn:dslforum-org:service:DeviceInfo:1"
	svcUserUI       = "urn:dslforum-org:service:UserInterface:1"
	svcTime         = "urn:dslforum-org:service:Time:1"
	svcWANCommon    = "urn:dslforum-org:service:WANCommonInterfaceConfig:1"
	svcWANDSL       = "urn:dslforum-org:service:WANDSLInterfaceConfig:1"
	svcWANPPP       = "urn:dslforum-org:service:WANPPPConnection:1"
	svcWANIP        = "urn:dslforum-org:service:WANIPConnection:1"
	svcHosts        = "urn:dslforum-org:service:Hosts:1"
	svcLANEthernet  = "urn:dslforum-org:service:LANEthernetInterfaceConfig:1"
	svcLANHostCfg   = "urn:dslforum-org:service:LANHostConfigManagement:1"
	svcRemoteAccess = "urn:dslforum-org:service:X_AVM-DE_RemoteAccess:1"
	svcMyFritz      = "urn:dslforum-org:service:X_AVM-DE_MyFritz:1"
	svcOnTel        = "urn:dslforum-org:service:X_AVM-DE_OnTel:1"
	svcVoIP         = "urn:dslforum-org:service:X_VoIP:1"
	svcDECT         = "urn:dslforum-org:service:X_AVM-DE_Dect:1"
	svcTAM          = "urn:dslforum-org:service:X_AVM-DE_TAM:1"
	svcHomeauto     = "urn:dslforum-org:service:X_AVM-DE_Homeauto:1"
	svcStorage      = "urn:dslforum-org:service:X_AVM-DE_Storage:1"
	svcUPnP         = "urn:dslforum-org:service:X_AVM-DE_UPnP:1"
	svcWebDAV       = "urn:dslforum-org:service:X_AVM-DE_WebDAVClient:1"
	svcAuth         = "urn:dslforum-org:service:X_AVM-DE_Auth:1"
	svcHomeplug     = "urn:dslforum-org:service:X_AVM-DE_Homeplug:1"
	svcMgmtServer   = "urn:dslforum-org:service:ManagementServer:1"
	svcWANEthLink   = "urn:dslforum-org:service:WANEthernetLinkConfig:1"

	svcIGDWANCommon = "urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1"
	svcIGD2WANIP    = "urn:schemas-upnp-org:service:WANIPConnection:2"
	svcIGD2IPv6FW   = "urn:schemas-upnp-org:service:WANIPv6FirewallControl:1"
)

func formatHostForURL(host string) string {
	h := strings.TrimSpace(host)
	if ip := net.ParseIP(h); ip != nil && ip.To4() == nil {
		return "[" + h + "]"
	}
	return h
}

// Client is the high-level strictly read-only FRITZ!Box API facade combining
// TR-064 SOAP, UPnP IGD/IGD2 SOAP, and secondary XML/JSON fetches.
type Client struct {
	TR064 *TR064Client
	IGD   *IGDClient
}

// NewClient wraps a TR064Client and IGDClient.
func NewClient(tr064 *TR064Client, igd *IGDClient) *Client {
	return &Client{TR064: tr064, IGD: igd}
}

// GetOnlineMonitor fetches instantaneous throughput and QoS rates.
func (c *Client) GetOnlineMonitor(ctx context.Context) (OnlineMonitor, error) {
	fields, err := c.TR064.Call(ctx, "/upnp/control/wancommonifconfig1", svcWANCommon, "X_AVM-DE_GetOnlineMonitor",
		SOAPArg{Name: "NewSyncGroupIndex", Value: "0"})
	if err != nil {
		return OnlineMonitor{}, err
	}
	return ParseOnlineMonitor(fields), nil
}

// ByteCounters holds 64-bit cumulative WAN byte counters.
type ByteCounters struct {
	BytesReceived int64
	BytesSent     int64
}

// GetByteCounters prefers IGD2 64-bit counters and falls back to TR-064 X_AVM-DE_GetAddonInfos.
func (c *Client) GetByteCounters(ctx context.Context) (ByteCounters, error) {
	fields, err := c.IGD.Call(ctx, "/igdupnp/control/WANCommonIFC1", svcIGDWANCommon, "GetAddonInfos")
	if err != nil {
		fields, err = c.TR064.Call(ctx, "/upnp/control/wancommonifconfig1", svcWANCommon, "X_AVM-DE_GetAddonInfos")
		if err != nil {
			return ByteCounters{}, err
		}
	}
	rx := parseInt64(fields["NewX_AVM_DE_TotalBytesReceived64"])
	tx := parseInt64(fields["NewX_AVM_DE_TotalBytesSent64"])
	if rx == 0 {
		rx = parseInt64(fields["NewTotalBytesReceived"])
	}
	if tx == 0 {
		tx = parseInt64(fields["NewTotalBytesSent"])
	}
	return ByteCounters{BytesReceived: rx, BytesSent: tx}, nil
}

// WANInfo holds active WAN connection metadata, addressing, DDNS, and MyFRITZ status.
type WANInfo struct {
	Status                    string
	ConnectionType            string
	AccessType                string
	PhysicalLinkStatus        string
	LastConnectionError       string
	NATEnabled                *bool
	DSLiteActive              *bool
	Provider                  string
	UptimeSeconds             int64
	IPv4                      string
	Gateway                   string
	DNSIPv4                   []string
	IPv6                      string
	IPv6Status                string
	IPv6UptimeSeconds         int64
	IPv6Prefix                string
	DNSIPv6                   []string
	IPv6FirewallEnabled       *bool
	IPv6InboundPinholeAllowed *bool
	DDNSEnabled               bool
	DDNSProvider              string
	DDNSDomain                string
	DDNSStatus                string
	DDNSStatusIPv4            string
	DDNSStatusIPv6            string
	DDNSMode                  string
	RemoteAccessEnabled       *bool
	RemoteAccessPort          int
	LetsEncryptEnabled        *bool
	LetsEncryptState          string
	MyFritzEnabled            bool
	MyFritzState              string
	MyFritzDynDNSName         string
	MyFritzRegistered         bool
	FallbackMode              string
	FallbackActive            bool
	FallbackPrimary           string
	FallbackSecondary         string
	PortMappings              []PortMapping
	SourceService             string
}

// PortMapping represents a read-only IPv4 port forwarding entry.
type PortMapping struct {
	Enabled        bool   `json:"enabled"`
	Protocol       string `json:"protocol"`
	ExternalPort   int    `json:"external_port"`
	InternalClient string `json:"internal_client"`
	InternalPort   int    `json:"internal_port"`
	Description    string `json:"description"`
	LeaseDuration  int    `json:"lease_duration"`
}

func parseNonZeroAddr(raw string) (netip.Addr, bool) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Addr{}, false
	}
	addr = addr.Unmap()
	if !addr.IsValid() || addr.IsUnspecified() {
		return netip.Addr{}, false
	}
	return addr, true
}

func appendUniqueStr(dst []string, val string) []string {
	if val == "" {
		return dst
	}
	for _, existing := range dst {
		if existing == val {
			return dst
		}
	}
	return append(dst, val)
}

func classifyDNS(raw string, dns4, dns6 *[]string) {
	for _, part := range strings.Split(raw, ",") {
		addr, ok := parseNonZeroAddr(part)
		if !ok {
			continue
		}
		if addr.Is4() {
			*dns4 = appendUniqueStr(*dns4, addr.String())
		} else if addr.Is6() {
			*dns6 = appendUniqueStr(*dns6, addr.String())
		}
	}
}

func boolPtrFromField(fields map[string]string, keys ...string) *bool {
	for _, k := range keys {
		if v := strings.TrimSpace(fields[k]); v != "" {
			b := parseBool(v)
			return &b
		}
	}
	return nil
}

func (c *Client) callIGD2WANIP(ctx context.Context, action string) (map[string]string, error) {
	fields, err := c.IGD.Call(ctx, "/igd2upnp/control/WANIPConn2", svcIGD2WANIP, action)
	if err == nil {
		return fields, nil
	}
	return c.IGD.Call(ctx, "/igd2upnp/control/WANIPConn1", svcIGD2WANIP, action)
}

func (c *Client) callIGDWANCommon(ctx context.Context, action string) (map[string]string, error) {
	fields, err := c.IGD.Call(ctx, "/igd2upnp/control/WANCommonIFC1", svcIGDWANCommon, action)
	if err == nil {
		return fields, nil
	}
	return c.IGD.Call(ctx, "/igdupnp/control/WANCommonIFC1", svcIGDWANCommon, action)
}

func (c *Client) callUserUI(ctx context.Context, action string) (map[string]string, error) {
	fields, err := c.TR064.Call(ctx, "/upnp/control/userif", svcUserUI, action)
	if err == nil {
		return fields, nil
	}
	return c.TR064.Call(ctx, "/upnp/control/userinterface", svcUserUI, action)
}

// GetWANInfo fetches WAN connection info, preferring WANPPPConnection:1 when Connected
// and falling back to WANIPConnection:1 for Fiber/Cable/DHCP/IP-Client setups.
func (c *Client) GetWANInfo(ctx context.Context) (*WANInfo, error) {
	info := &WANInfo{
		DNSIPv4:      []string{},
		DNSIPv6:      []string{},
		PortMappings: []PortMapping{},
	}

	ctrl := "/upnp/control/wanpppconn1"
	svc := svcWANPPP
	fields, err := c.TR064.Call(ctx, ctrl, svc, "GetInfo")
	if err != nil || !strings.EqualFold(fields["NewConnectionStatus"], "Connected") {
		if ipFields, ipErr := c.TR064.Call(ctx, "/upnp/control/wanipconnection1", svcWANIP, "GetInfo"); ipErr == nil {
			if err != nil || strings.EqualFold(ipFields["NewConnectionStatus"], "Connected") {
				ctrl = "/upnp/control/wanipconnection1"
				svc = svcWANIP
				fields = ipFields
				err = nil
			}
		}
	}
	if err != nil {
		return nil, err
	}

	info.SourceService = svc
	info.Status = fields["NewConnectionStatus"]
	info.ConnectionType = fields["NewConnectionType"]
	info.LastConnectionError = strings.TrimSpace(fields["NewLastConnectionError"])
	info.NATEnabled = boolPtrFromField(fields, "NewNATEnabled")
	info.IPv6Status = strings.TrimSpace(fields["NewX_AVM-DE_IPv6ConnectionStatus"])
	info.IPv6UptimeSeconds = parseInt64(fields["NewX_AVM-DE_IPv6Uptime"])
	info.UptimeSeconds = parseInt64(fields["NewUptime"])
	if addr, ok := parseNonZeroAddr(fields["NewExternalIPAddress"]); ok {
		if addr.Is4() {
			info.IPv4 = addr.String()
		} else if addr.Is6() {
			info.IPv6 = addr.String()
		}
	}
	for _, gwKey := range []string{"NewDefaultGateway", "NewRemoteIPAddress"} {
		if gw, ok := parseNonZeroAddr(fields[gwKey]); ok && gw.Is4() {
			info.Gateway = gw.String()
			break
		}
	}
	classifyDNS(fields["NewDNSServers"], &info.DNSIPv4, &info.DNSIPv6)

	if prov, err := c.TR064.Call(ctx, "/upnp/control/wancommonifconfig1", svcWANCommon, "X_AVM-DE_GetActiveProvider"); err == nil {
		info.Provider = strings.TrimSpace(prov["NewX_AVM-DE_Provider"])
	}
	if clp, err := c.TR064.Call(ctx, "/upnp/control/wancommonifconfig1", svcWANCommon, "GetCommonLinkProperties"); err == nil {
		info.AccessType = strings.TrimSpace(clp["NewWANAccessType"])
		info.PhysicalLinkStatus = strings.TrimSpace(clp["NewPhysicalLinkStatus"])
	}
	if fb, err := c.TR064.Call(ctx, "/upnp/control/wancommonifconfig1", svcWANCommon, "X_AVM-DE_GetFallbackProtectionInfo"); err == nil {
		info.FallbackMode = strings.TrimSpace(fb["NewX_AVM-DE_FallbackMode"])
		info.FallbackActive = parseBool(fb["NewX_AVM-DE_FallbackActive"])
		info.FallbackPrimary = strings.TrimSpace(fb["NewX_AVM-DE_PrimaryAccess"])
		info.FallbackSecondary = strings.TrimSpace(fb["NewX_AVM-DE_SecondaryAccess"])
	}

	// Best-effort IGD2 IPv4 fallback (DS-Lite/PCP), IPv6 / DNS / firewall status
	// (preferring WANIPConn2 with WANIPConn1 fallback).
	if info.IPv4 == "" {
		if ext, err := c.callIGD2WANIP(ctx, "GetExternalIPAddress"); err == nil {
			if addr, ok := parseNonZeroAddr(ext["NewExternalIPAddress"]); ok && addr.Is4() {
				info.IPv4 = addr.String()
			}
		}
	}
	if v6, err := c.callIGD2WANIP(ctx, "X_AVM_DE_GetExternalIPv6Address"); err == nil {
		if addr, ok := parseNonZeroAddr(v6["NewExternalIPv6Address"]); ok && addr.Is6() {
			info.IPv6 = addr.String()
		}
	}
	if pfx, err := c.callIGD2WANIP(ctx, "X_AVM_DE_GetIPv6Prefix"); err == nil {
		addr := strings.TrimSpace(pfx["NewIPv6Prefix"])
		plen := strings.TrimSpace(pfx["NewPrefixLength"])
		if strings.Contains(addr, "/") {
			if p, err := netip.ParsePrefix(addr); err == nil && p.Addr().Is6() && !p.Addr().IsUnspecified() {
				info.IPv6Prefix = p.String()
			} else {
				info.IPv6Prefix = ""
			}
		} else if a, ok := parseNonZeroAddr(addr); ok && a.Is6() {
			if n, err := strconv.Atoi(plen); err == nil && n > 0 && n <= 128 {
				info.IPv6Prefix = a.String() + "/" + strconv.Itoa(n)
			} else {
				info.IPv6Prefix = a.String()
			}
		} else {
			info.IPv6Prefix = ""
		}
	}
	if dns4, err := c.callIGD2WANIP(ctx, "X_AVM_DE_GetDNSServer"); err == nil {
		igdDNS4 := []string{}
		classifyDNS(dns4["NewIPv4DNSServer1"], &igdDNS4, &info.DNSIPv6)
		classifyDNS(dns4["NewIPv4DNSServer2"], &igdDNS4, &info.DNSIPv6)
		if len(igdDNS4) > 0 {
			info.DNSIPv4 = igdDNS4
		}
	}
	if dns6, err := c.callIGD2WANIP(ctx, "X_AVM_DE_GetIPv6DNSServer"); err == nil {
		igdDNS6 := []string{}
		classifyDNS(dns6["NewIPv6DNSServer1"], &info.DNSIPv4, &igdDNS6)
		classifyDNS(dns6["NewIPv6DNSServer2"], &info.DNSIPv4, &igdDNS6)
		if len(igdDNS6) > 0 {
			info.DNSIPv6 = igdDNS6
		}
	}
	if len(info.DNSIPv4) == 0 {
		if addon, err := c.callIGDWANCommon(ctx, "GetAddonInfos"); err == nil {
			classifyDNS(addon["NewDNSServer1"], &info.DNSIPv4, &info.DNSIPv6)
			classifyDNS(addon["NewDNSServer2"], &info.DNSIPv4, &info.DNSIPv6)
			if info.AccessType == "" {
				info.AccessType = strings.TrimSpace(addon["NewX_AVM_DE_WANAccessType"])
			}
		}
	}
	if ds, err := c.callIGDWANCommon(ctx, "X_AVM_DE_GetDsliteStatus"); err == nil {
		info.DSLiteActive = boolPtrFromField(ds, "NewX_AVM_DE_DsliteStatus")
	}
	if info.DNSIPv4 == nil {
		info.DNSIPv4 = []string{}
	}
	if info.DNSIPv6 == nil {
		info.DNSIPv6 = []string{}
	}
	if fw, err := c.IGD.Call(ctx, "/igd2upnp/control/WANIPv6Firewall1", svcIGD2IPv6FW, "GetFirewallStatus"); err == nil {
		info.IPv6FirewallEnabled = boolPtrFromField(fw, "FirewallEnabled", "NewFirewallEnabled")
		info.IPv6InboundPinholeAllowed = boolPtrFromField(fw, "InboundPinholeAllowed", "NewInboundPinholeAllowed")
	}

	if ddns, err := c.TR064.Call(ctx, "/upnp/control/x_remote", svcRemoteAccess, "GetDDNSInfo"); err == nil {
		info.DDNSEnabled = parseBool(ddns["NewEnabled"])
		info.DDNSProvider = strings.TrimSpace(ddns["NewProviderName"])
		info.DDNSDomain = strings.TrimSpace(ddns["NewDomain"])
		info.DDNSStatusIPv4 = strings.TrimSpace(ddns["NewStatusIPv4"])
		info.DDNSStatusIPv6 = strings.TrimSpace(ddns["NewStatusIPv6"])
		info.DDNSMode = strings.TrimSpace(ddns["NewMode"])
		info.DDNSStatus = info.DDNSStatusIPv4
		if info.DDNSStatus == "" {
			info.DDNSStatus = info.DDNSStatusIPv6
		}
	}
	if ra, err := c.TR064.Call(ctx, "/upnp/control/x_remote", svcRemoteAccess, "GetInfo"); err == nil {
		info.RemoteAccessEnabled = boolPtrFromField(ra, "NewEnabled")
		info.RemoteAccessPort = parseInt(ra["NewPort"])
		info.LetsEncryptEnabled = boolPtrFromField(ra, "NewLetsEncryptEnabled")
		info.LetsEncryptState = strings.TrimSpace(ra["NewLetsEncryptState"])
	}
	if mf, err := c.TR064.Call(ctx, "/upnp/control/x_myfritz", svcMyFritz, "GetInfo"); err == nil {
		info.MyFritzEnabled = parseBool(mf["NewEnabled"])
		info.MyFritzState = strings.TrimSpace(mf["NewState"])
		info.MyFritzDynDNSName = strings.TrimSpace(mf["NewDynDNSName"])
		info.MyFritzRegistered = parseBool(mf["NewDeviceRegistered"])
	}

	if countFields, err := c.TR064.Call(ctx, ctrl, svc, "GetPortMappingNumberOfEntries"); err == nil {
		n := parseInt(countFields["NewPortMappingNumberOfEntries"])
		if n > 200 {
			n = 200
		}
		for i := 0; i < n; i++ {
			pm, err := c.TR064.Call(ctx, ctrl, svc, "GetGenericPortMappingEntry",
				SOAPArg{Name: "NewPortMappingIndex", Value: strconv.Itoa(i)})
			if err != nil {
				// Fault 713 indicates end of array; stop on any other error as well.
				break
			}
			info.PortMappings = append(info.PortMappings, PortMapping{
				Enabled:        parseBool(pm["NewEnabled"]),
				Protocol:       strings.TrimSpace(pm["NewProtocol"]),
				ExternalPort:   parseInt(pm["NewExternalPort"]),
				InternalClient: strings.TrimSpace(pm["NewInternalClient"]),
				InternalPort:   parseInt(pm["NewInternalPort"]),
				Description:    strings.TrimSpace(pm["NewPortMappingDescription"]),
				LeaseDuration:  parseInt(pm["NewLeaseDuration"]),
			})
		}
	}

	return info, nil
}

// GetDSLMetrics fetches combined DSL line info and cumulative error counters.
func (c *Client) GetDSLMetrics(ctx context.Context) (DSLInfo, error) {
	infoFields, err := c.TR064.Call(ctx, "/upnp/control/wandslifconfig1", svcWANDSL, "GetInfo")
	if err != nil {
		return DSLInfo{}, err
	}
	info := ParseDSLInfo(infoFields)

	if ext, err := c.TR064.Call(ctx, "/upnp/control/wandslifconfig1", svcWANDSL, "X_AVM-DE_GetDSLInfo"); err == nil {
		extInfo := ParseDSLInfo(ext)
		if info.ModulationType == "" {
			info.ModulationType = extInfo.ModulationType
		}
		if info.CurrentProfile == "" {
			info.CurrentProfile = extInfo.CurrentProfile
		}
		if info.DataPath == "" {
			info.DataPath = extInfo.DataPath
		}
		if info.ATURVendor == "" {
			info.ATURVendor = extInfo.ATURVendor
		}
		if info.ATURCountry == "" {
			info.ATURCountry = extInfo.ATURCountry
		}
		if info.SNRDownDB == 0 {
			info.SNRDownDB = extInfo.SNRDownDB
		}
		if info.SNRUpDB == 0 {
			info.SNRUpDB = extInfo.SNRUpDB
		}
		if info.AttnDownDB == 0 {
			info.AttnDownDB = extInfo.AttnDownDB
		}
		if info.AttnUpDB == 0 {
			info.AttnUpDB = extInfo.AttnUpDB
		}
		if info.PowerDownDBM == 0 {
			info.PowerDownDBM = extInfo.PowerDownDBM
		}
		if info.PowerUpDBM == 0 {
			info.PowerUpDBM = extInfo.PowerUpDBM
		}
		if info.FECErrors == 0 {
			info.FECErrors = extInfo.FECErrors
		}
		if info.CRCErrors == 0 {
			info.CRCErrors = extInfo.CRCErrors
		}
	}

	if statsFields, err := c.TR064.Call(ctx, "/upnp/control/wandslifconfig1", svcWANDSL, "GetStatisticsTotal"); err == nil {
		st := ParseDSLStats(statsFields)
		info.LinkRetrains = st.LinkRetrains
		info.ErroredSecs = st.ErroredSecs
		info.SeverelyErrSecs = st.SeverelyErrSecs
		info.FECErrors = st.FECErrors
		info.ATUCFECErrors = st.ATUCFECErrors
		info.HECErrors = st.HECErrors
		info.ATUCHECErrors = st.ATUCHECErrors
		info.CRCErrors = st.CRCErrors
		info.ATUCCRCErrors = st.ATUCCRCErrors
	}

	if diag, err := c.TR064.Call(ctx, "/upnp/control/wandslifconfig1", svcWANDSL, "X_AVM-DE_GetDSLDiagnoseInfo"); err == nil {
		info.DiagnoseState = strings.TrimSpace(diag["NewX_AVM-DE_DSLDiagnoseState"])
		if rawDist := strings.TrimSpace(diag["NewX_AVM-DE_CableNokDistance"]); rawDist != "" {
			if dist, err := strconv.Atoi(rawDist); err == nil && dist >= 0 {
				info.CableNokDistance = &dist
			}
		}
	}
	return info, nil
}

// GetHostList fetches and parses the full host inventory via hostlist.lua.
func (c *Client) GetHostList(ctx context.Context) ([]HostEntry, error) {
	fields, err := c.TR064.Call(ctx, "/upnp/control/hosts", svcHosts, "X_AVM-DE_GetHostListPath")
	if err != nil {
		return nil, err
	}
	p := strings.TrimSpace(fields["NewX_AVM-DE_HostListPath"])
	if p == "" {
		return []HostEntry{}, nil
	}
	data, err := c.TR064.FetchPath(ctx, p)
	if err != nil {
		return nil, err
	}
	return ParseHostListXML(data)
}

// GetMeshList fetches and parses the mesh topology graph via meshlist.lua.
func (c *Client) GetMeshList(ctx context.Context) (*MeshList, error) {
	fields, err := c.TR064.Call(ctx, "/upnp/control/hosts", svcHosts, "X_AVM-DE_GetMeshListPath")
	if err != nil {
		return nil, err
	}
	p := strings.TrimSpace(fields["NewX_AVM-DE_MeshListPath"])
	if p == "" {
		return &MeshList{Nodes: []MeshNode{}}, nil
	}
	data, err := c.TR064.FetchPath(ctx, p)
	if err != nil {
		return nil, err
	}
	return ParseMeshListJSON(data)
}

// WLANRadio represents a single WLAN radio (2.4 / 5 / 6 GHz / Guest).
type WLANRadio struct {
	ID               int          `json:"id"`
	Band             string       `json:"band"`
	Enabled          bool         `json:"enabled"`
	SSID             string       `json:"ssid"`
	BSSID            string       `json:"bssid"`
	Channel          int          `json:"channel"`
	AutoChannel      bool         `json:"auto_channel"`
	Standard         string       `json:"standard"`
	Security         string       `json:"security"`
	MaxBitRate       string       `json:"max_bit_rate,omitempty"`
	MACFilterEnabled bool         `json:"mac_filter_enabled"`
	UserIsolation    bool         `json:"user_isolation"`
	WPSMode          string       `json:"wps_mode,omitempty"`
	WPSStatus        string       `json:"wps_status,omitempty"`
	IPTVOptimized    bool         `json:"iptv_optimized"`
	WidthMHz         *int         `json:"width_mhz"`
	NightControl     bool         `json:"night_control"`
	TXPackets        int64        `json:"tx_packets"`
	RXPackets        int64        `json:"rx_packets"`
	TXErrors         *int64       `json:"tx_errors"`
	RXErrors         *int64       `json:"rx_errors"`
	ClientCount      int          `json:"client_count"`
	IsGuest          bool         `json:"is_guest"`
	Stations         []WLANDevice `json:"stations,omitempty"`
}

// GetWLANRadios probes WLANConfiguration:1..4 and returns all discovered radios and stations.
// If every probed radio fails with a non-404/non-unsupported error, that error is returned so
// callers do not overwrite a valid cached snapshot on transient failures.
func (c *Client) GetWLANRadios(ctx context.Context) ([]WLANRadio, error) {
	radios := make([]WLANRadio, 0, 4)
	var transientErrs int
	var lastErr error
	for i := 1; i <= 4; i++ {
		svc := fmt.Sprintf("urn:dslforum-org:service:WLANConfiguration:%d", i)
		ctrl := fmt.Sprintf("/upnp/control/wlanconfig%d", i)
		info, err := c.TR064.Call(ctx, ctrl, svc, "GetInfo")
		if err != nil {
			if !isUnsupportedSOAPError(err) {
				transientErrs++
				lastErr = err
			}
			continue
		}
		rawBand := info["NewX_AVM-DE_FrequencyBand"]
		if rawBand == "" {
			rawBand = info["NewFrequencyBand"]
		}
		radio := WLANRadio{
			ID:               i,
			Band:             normalizeWLANBand(i, rawBand, info["NewChannel"]),
			Enabled:          parseBool(info["NewEnable"]),
			SSID:             strings.TrimSpace(info["NewSSID"]),
			BSSID:            strings.ToUpper(strings.TrimSpace(info["NewBSSID"])),
			Channel:          parseInt(info["NewChannel"]),
			Standard:         strings.TrimSpace(info["NewStandard"]),
			Security:         strings.TrimSpace(info["NewBeaconType"]),
			MaxBitRate:       strings.TrimSpace(info["NewMaxBitRate"]),
			MACFilterEnabled: parseBool(info["NewMACAddressControlEnabled"]),
		}
		if ch, err := c.TR064.Call(ctx, ctrl, svc, "GetChannelInfo"); err == nil {
			radio.AutoChannel = parseBool(ch["NewX_AVM-DE_AutoChannelEnabled"])
			if ch["NewChannel"] != "" {
				radio.Channel = parseInt(ch["NewChannel"])
			}
			if fb := ch["NewX_AVM-DE_FrequencyBand"]; fb != "" {
				radio.Band = normalizeWLANBand(i, fb, strconv.Itoa(radio.Channel))
			}
		}
		if stats, err := c.TR064.Call(ctx, ctrl, svc, "GetPacketStatistics"); err == nil {
			radio.TXPackets = parseInt64(stats["NewTotalPacketsSent"])
			radio.RXPackets = parseInt64(stats["NewTotalPacketsReceived"])
		}
		if ext, err := c.TR064.Call(ctx, ctrl, svc, "X_AVM-DE_GetWLANExtInfo"); err == nil {
			if radio.Security == "" {
				sec := strings.TrimSpace(ext["NewX_AVM-DE_EncryptionMode"])
				if sec == "" {
					sec = strings.TrimSpace(ext["NewX_AVM-DE_EncryptionModes"])
				}
				radio.Security = sec
			}
			if fb := ext["NewX_AVM-DE_FrequencyBand"]; fb != "" {
				radio.Band = normalizeWLANBand(i, fb, strconv.Itoa(radio.Channel))
			}
			radio.UserIsolation = parseBool(ext["NewX_AVM-DE_UserIsolation"])
			if radio.UserIsolation || strings.EqualFold(strings.TrimSpace(ext["NewX_AVM-DE_APType"]), "guest") {
				radio.IsGuest = true
			}
		}
		if wps, err := c.TR064.Call(ctx, ctrl, svc, "X_AVM-DE_GetWPSInfo"); err == nil {
			radio.WPSMode = strings.TrimSpace(wps["NewX_AVM-DE_WPSMode"])
			radio.WPSStatus = strings.TrimSpace(wps["NewX_AVM-DE_WPSStatus"])
		}
		if iptv, err := c.TR064.Call(ctx, ctrl, svc, "X_AVM-DE_GetIPTVOptimized"); err == nil {
			radio.IPTVOptimized = parseBool(iptv["NewX_AVM-DE_IPTVoptimize"])
		}
		if nc, err := c.TR064.Call(ctx, ctrl, svc, "X_AVM-DE_GetNightControl"); err == nil {
			radio.NightControl = parseBool(nc["NewNightControl"])
		}
		if assoc, err := c.TR064.Call(ctx, ctrl, svc, "GetTotalAssociations"); err == nil {
			radio.ClientCount = parseInt(assoc["NewTotalAssociations"])
		}
		if radio.Enabled {
			if pathFields, err := c.TR064.Call(ctx, ctrl, svc, "X_AVM-DE_GetWLANDeviceListPath"); err == nil {
				if p := strings.TrimSpace(pathFields["NewX_AVM-DE_WLANDeviceListPath"]); p != "" {
					if data, err := c.TR064.FetchPath(ctx, p); err == nil {
						if stations, err := ParseWLANDeviceListXML(data); err == nil {
							radio.Stations = stations
							if radio.ClientCount == 0 {
								radio.ClientCount = len(stations)
							}
							var maxWidth int
							for _, st := range stations {
								if st.ChannelWidth > maxWidth {
									maxWidth = st.ChannelWidth
								}
							}
							if maxWidth > 0 {
								w := maxWidth
								radio.WidthMHz = &w
							}
						}
					}
				}
			}
		}
		radios = append(radios, radio)
	}
	if len(radios) == 0 && transientErrs > 0 {
		return nil, lastErr
	}
	return radios, nil
}

func isUnsupportedSOAPError(err error) bool {
	var fault *SOAPFaultError
	if !errors.As(err, &fault) {
		return false
	}
	return fault.HTTPStatus == 404 ||
		fault.UPnPErrorCode == 401 ||
		fault.UPnPErrorCode == 501 ||
		fault.UPnPErrorCode == 602
}

func normalizeWLANBand(idx int, rawBand, rawChannel string) string {
	low := strings.ToLower(strings.TrimSpace(rawBand))
	switch {
	case strings.Contains(low, "6"):
		return "6GHz"
	case strings.Contains(low, "5"):
		return "5GHz"
	case strings.Contains(low, "2.4") || strings.Contains(low, "2,4") || strings.Contains(low, "24"):
		return "2.4GHz"
	}
	ch := parseInt(rawChannel)
	if ch >= 1 && ch <= 14 {
		return "2.4GHz"
	}
	if ch >= 36 && ch <= 177 {
		return "5GHz"
	}
	switch idx {
	case 1:
		return "2.4GHz"
	case 2:
		return "5GHz"
	default:
		return ""
	}
}

// GetLANAndDHCP fetches Ethernet interface info/stats and DHCP server configuration.
// Returns nil error if either Ethernet info or DHCP configuration succeeds.
func (c *Client) GetLANAndDHCP(ctx context.Context) (ethInfo map[string]string, ethStats map[string]string, dhcp map[string]string, err error) {
	var ethErr error
	ethInfo, ethErr = c.TR064.Call(ctx, "/upnp/control/lanethernetifcfg", svcLANEthernet, "GetInfo")
	if ethErr != nil {
		ethInfo, ethErr = c.TR064.Call(ctx, "/upnp/control/lanethernetifconfig", svcLANEthernet, "GetInfo")
	}
	if ethErr == nil {
		ethStats, err = c.TR064.Call(ctx, "/upnp/control/lanethernetifcfg", svcLANEthernet, "GetStatistics")
		if err != nil {
			ethStats, _ = c.TR064.Call(ctx, "/upnp/control/lanethernetifconfig", svcLANEthernet, "GetStatistics")
		}
	}
	var dhcpErr error
	dhcp, dhcpErr = c.TR064.Call(ctx, "/upnp/control/lanhostconfigmgm", svcLANHostCfg, "GetInfo")
	if ethInfo == nil && dhcp == nil {
		if ethErr != nil {
			return nil, nil, nil, ethErr
		}
		return nil, nil, nil, dhcpErr
	}
	return ethInfo, ethStats, dhcp, nil
}

// RouterServicesSnapshot holds read-only service toggles without credentials or private URLs.
type RouterServicesSnapshot struct {
	UPnPEnabled          *bool  `json:"upnp_enabled"`
	UPnPMediaServer      *bool  `json:"upnp_media_server"`
	WebDAVEnabled        *bool  `json:"webdav_enabled"`
	WebDAVMountpoint     string `json:"webdav_mountpoint"`
	TwoFactorEnabled     *bool  `json:"two_factor_enabled"`
	RemoteAccessEnabled  *bool  `json:"remote_access_enabled"`
	LetsEncryptEnabled   *bool  `json:"lets_encrypt_enabled"`
	LetsEncryptState     string `json:"lets_encrypt_state"`
	TR069UpgradesManaged *bool  `json:"tr069_upgrades_managed"`
	TR069PeriodicInform  *bool  `json:"tr069_periodic_inform"`
}

// HomeplugDevice represents a paired Powerline adapter from X_AVM-DE_Homeplug:1.
type HomeplugDevice struct {
	MAC             string `json:"mac"`
	Active          bool   `json:"active"`
	Name            string `json:"name"`
	Model           string `json:"model"`
	UpdateAvailable bool   `json:"update_available"`
}

// DeviceSnapshot holds router metadata, firmware status, time/NTP, USB/NAS, services, and Powerline status.
type DeviceSnapshot struct {
	Model               string                 `json:"model"`
	Manufacturer        string                 `json:"manufacturer,omitempty"`
	HardwareRev         string                 `json:"hardware_rev"`
	FritzOS             string                 `json:"fritz_os"`
	UpdateAvailable     bool                   `json:"update_available"`
	AvailableVersion    string                 `json:"available_version,omitempty"`
	UpdateState         string                 `json:"update_state,omitempty"`
	AutoUpdateMode      string                 `json:"auto_update_mode,omitempty"`
	BuildType           string                 `json:"build_type,omitempty"`
	LastFWVersion       string                 `json:"last_fw_version,omitempty"`
	UptimeSeconds       int64                  `json:"uptime_seconds"`
	LocalTime           string                 `json:"local_time"`
	Timezone            string                 `json:"timezone"`
	NTPServer           string                 `json:"ntp_server"`
	NTPServer2          string                 `json:"ntp_server_2,omitempty"`
	DaylightSavingsUsed bool                   `json:"daylight_savings_used"`
	NASEnabled          bool                   `json:"nas_enabled"`
	FTPEnabled          bool                   `json:"ftp_enabled"`
	FTPStatus           string                 `json:"ftp_status,omitempty"`
	SMBEnabled          bool                   `json:"smb_enabled"`
	FTPWANEnabled       bool                   `json:"ftp_wan_enabled"`
	FTPWANSSLOnly       bool                   `json:"ftp_wan_ssl_only"`
	FTPWANPort          int                    `json:"ftp_wan_port,omitempty"`
	Services            RouterServicesSnapshot `json:"services,omitempty"`
	HomeplugDevices     []HomeplugDevice       `json:"homeplug_devices,omitempty"`
}

// GetDeviceSnapshot fetches DeviceInfo, UserInterface, Time, Storage, Services, and Homeplug info.
func (c *Client) GetDeviceSnapshot(ctx context.Context) (*DeviceSnapshot, string, error) {
	dev, err := c.TR064.Call(ctx, "/upnp/control/deviceinfo", svcDeviceInfo, "GetInfo")
	if err != nil {
		return nil, "", err
	}
	snap := &DeviceSnapshot{
		Model:         strings.TrimSpace(dev["NewModelName"]),
		Manufacturer:  strings.TrimSpace(dev["NewManufacturerName"]),
		HardwareRev:   strings.TrimSpace(dev["NewHardwareVersion"]),
		FritzOS:       cleanFritzOS(dev["NewSoftwareVersion"]),
		UptimeSeconds: parseInt64(dev["NewUpTime"]),
	}
	rawLog := dev["NewDeviceLog"]
	if rawLog == "" {
		if logFields, err := c.TR064.Call(ctx, "/upnp/control/deviceinfo", svcDeviceInfo, "GetDeviceLog"); err == nil {
			rawLog = logFields["NewDeviceLog"]
		}
	}
	if ui, err := c.callUserUI(ctx, "GetInfo"); err == nil {
		snap.UpdateAvailable = parseBool(ui["NewUpgradeAvailable"])
		snap.AvailableVersion = strings.TrimSpace(ui["NewX_AVM-DE_Version"])
		snap.UpdateState = strings.TrimSpace(ui["NewX_AVM-DE_UpdateState"])
		snap.BuildType = strings.TrimSpace(ui["NewX_AVM-DE_BuildType"])
	}
	if uiExt, err := c.callUserUI(ctx, "X_AVM-DE_GetInfo"); err == nil {
		snap.AutoUpdateMode = strings.TrimSpace(uiExt["NewX_AVM-DE_AutoUpdateMode"])
		snap.LastFWVersion = strings.TrimSpace(uiExt["NewX_AVM-DE_LastFwVersion"])
	}
	if ti, err := c.TR064.Call(ctx, "/upnp/control/time", svcTime, "GetInfo"); err == nil {
		snap.LocalTime = strings.TrimSpace(ti["NewCurrentLocalTime"])
		snap.Timezone = strings.TrimSpace(ti["NewLocalTimeZoneName"])
		if snap.Timezone == "" {
			snap.Timezone = strings.TrimSpace(ti["NewLocalTimeZone"])
		}
		snap.NTPServer = strings.TrimSpace(ti["NewNTPServer1"])
		snap.NTPServer2 = strings.TrimSpace(ti["NewNTPServer2"])
		snap.DaylightSavingsUsed = parseBool(ti["NewDaylightSavingsUsed"])
	}
	if st, err := c.TR064.Call(ctx, "/upnp/control/x_storage", svcStorage, "GetInfo"); err == nil {
		snap.FTPEnabled = parseBool(st["NewFTPEnable"])
		snap.FTPStatus = strings.TrimSpace(st["NewFTPStatus"])
		snap.SMBEnabled = parseBool(st["NewSMBEnable"])
		snap.FTPWANEnabled = parseBool(st["NewFTPWANEnable"])
		snap.FTPWANSSLOnly = parseBool(st["NewFTPWANSSLOnly"])
		snap.FTPWANPort = parseInt(st["NewFTPWANPort"])
		snap.NASEnabled = snap.FTPEnabled || snap.SMBEnabled
	}
	if upnp, err := c.TR064.Call(ctx, "/upnp/control/x_upnp", svcUPnP, "GetInfo"); err == nil {
		snap.Services.UPnPEnabled = boolPtrFromField(upnp, "NewEnable")
		snap.Services.UPnPMediaServer = boolPtrFromField(upnp, "NewUPnPMediaServer")
	}
	if webdav, err := c.TR064.Call(ctx, "/upnp/control/x_webdav", svcWebDAV, "GetInfo"); err == nil {
		snap.Services.WebDAVEnabled = boolPtrFromField(webdav, "NewEnable")
		snap.Services.WebDAVMountpoint = strings.TrimSpace(webdav["NewMountpointName"])
	}
	if auth, err := c.TR064.Call(ctx, "/upnp/control/x_auth", svcAuth, "GetInfo"); err == nil {
		snap.Services.TwoFactorEnabled = boolPtrFromField(auth, "NewEnabled")
	}
	if ra, err := c.TR064.Call(ctx, "/upnp/control/x_remote", svcRemoteAccess, "GetInfo"); err == nil {
		snap.Services.RemoteAccessEnabled = boolPtrFromField(ra, "NewEnabled")
		snap.Services.LetsEncryptEnabled = boolPtrFromField(ra, "NewLetsEncryptEnabled")
		snap.Services.LetsEncryptState = strings.TrimSpace(ra["NewLetsEncryptState"])
	}
	if mgmt, err := c.TR064.Call(ctx, "/upnp/control/mgmsrv", svcMgmtServer, "GetInfo"); err == nil {
		snap.Services.TR069UpgradesManaged = boolPtrFromField(mgmt, "NewUpgradesManaged")
		snap.Services.TR069PeriodicInform = boolPtrFromField(mgmt, "NewPeriodicInformEnable")
	}
	if hpCount, err := c.TR064.Call(ctx, "/upnp/control/x_homeplug", svcHomeplug, "GetNumberOfDeviceEntries"); err == nil {
		n := parseInt(hpCount["NewNumberOfEntries"])
		if n > 32 {
			n = 32
		}
		devs := make([]HomeplugDevice, 0, n)
		for i := 0; i < n; i++ {
			entry, err := c.TR064.Call(ctx, "/upnp/control/x_homeplug", svcHomeplug, "GetGenericDeviceEntry",
				SOAPArg{Name: "NewIndex", Value: strconv.Itoa(i)})
			if err != nil {
				break
			}
			devs = append(devs, HomeplugDevice{
				MAC:             NormalizeMAC(entry["NewMACAddress"]),
				Active:          parseBool(entry["NewActive"]),
				Name:            strings.TrimSpace(entry["NewDeviceName"]),
				Model:           strings.TrimSpace(entry["NewModel"]),
				UpdateAvailable: parseBool(entry["NewUpdateAvailable"]),
			})
		}
		snap.HomeplugDevices = devs
	}
	return snap, rawLog, nil
}

func cleanFritzOS(raw string) string {
	s := strings.TrimSpace(raw)
	// Strip leading build prefix like "259.08.55" -> "8.55" while preserving unusual strings.
	parts := strings.Split(s, ".")
	if len(parts) == 3 {
		major := strings.TrimLeft(parts[1], "0")
		if major == "" {
			major = "0"
		}
		return major + "." + parts[2]
	}
	return s
}

// DECTHandset represents a paired DECT handset.
type DECTHandset struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	Model           string `json:"model"`
	Status          string `json:"status"`
	UpdateAvailable bool   `json:"update_available"`
}

// TelephonySnapshot holds numbers, DECT handsets, VoIP clients, deflections, TAM, and call history.
type TelephonySnapshot struct {
	Available    bool             `json:"available"`
	Numbers      []VoIPNumber     `json:"numbers"`
	DECTHandsets []DECTHandset    `json:"dect_handsets"`
	Clients      []VoIPClient     `json:"clients"`
	Deflections  []CallDeflection `json:"deflections"`
	TAM          []TAMEntry       `json:"tam"`
	Calls        []CallEntry      `json:"calls"`
}

// ResolveRouterLocation determines the timezone location for parsing router-local timestamps.
// When TZ is explicitly configured in the process environment, time.Local is returned so
// embedded tzdata provides full DST rules; otherwise an offset parsed from Time:1#GetInfo
// NewCurrentLocalTime is used, falling back to time.Local.
func ResolveRouterLocation(localTimeStr string) *time.Location {
	if strings.TrimSpace(os.Getenv("TZ")) != "" {
		return time.Local
	}
	s := strings.TrimSpace(localTimeStr)
	if s != "" {
		for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05-07:00", "2006-01-02T15:04:05Z0700"} {
			if t, err := time.Parse(layout, s); err == nil {
				_, offset := t.Zone()
				return time.FixedZone("router", offset)
			}
		}
	}
	return time.Local
}

// GetTelephony fetches optional telephony resources cleanly without failing when absent.
func (c *Client) GetTelephony(ctx context.Context) *TelephonySnapshot {
	return c.GetTelephonyWithLocalTime(ctx, "")
}

// GetTelephonyWithLocalTime fetches optional telephony resources using localTime
// (from DeviceSnapshot.LocalTime) when provided to avoid duplicate Time:1#GetInfo calls.
func (c *Client) GetTelephonyWithLocalTime(ctx context.Context, localTime string) *TelephonySnapshot {
	snap := &TelephonySnapshot{
		Numbers:      []VoIPNumber{},
		DECTHandsets: []DECTHandset{},
		Clients:      []VoIPClient{},
		Deflections:  []CallDeflection{},
		TAM:          []TAMEntry{},
		Calls:        []CallEntry{},
	}

	loc := time.Local
	if strings.TrimSpace(localTime) != "" {
		loc = ResolveRouterLocation(localTime)
	} else if ti, err := c.TR064.Call(ctx, "/upnp/control/time", svcTime, "GetInfo"); err == nil {
		loc = ResolveRouterLocation(ti["NewCurrentLocalTime"])
	}

	if numFields, err := c.TR064.Call(ctx, "/upnp/control/x_voip", svcVoIP, "X_AVM-DE_GetNumbers"); err == nil {
		if nums, err := ParseVoIPNumbersXML(numFields["NewNumberList"]); err == nil {
			snap.Numbers = nums
			snap.Available = true
		}
	}
	if countFields, err := c.TR064.Call(ctx, "/upnp/control/x_dect", svcDECT, "GetNumberOfDectEntries"); err == nil {
		snap.Available = true
		n := parseInt(countFields["NewNumberOfEntries"])
		if n > 32 {
			n = 32
		}
		for i := 0; i < n; i++ {
			entry, err := c.TR064.Call(ctx, "/upnp/control/x_dect", svcDECT, "GetGenericDectEntry",
				SOAPArg{Name: "NewIndex", Value: strconv.Itoa(i)})
			if err != nil {
				// Fault 713 indicates end of array; stop on any other error as well.
				break
			}
			status := "offline"
			if parseBool(entry["NewActive"]) {
				status = "connected"
			}
			snap.DECTHandsets = append(snap.DECTHandsets, DECTHandset{
				ID:              parseInt(entry["NewID"]),
				Name:            strings.TrimSpace(entry["NewName"]),
				Model:           strings.TrimSpace(entry["NewModel"]),
				Status:          status,
				UpdateAvailable: parseBool(entry["NewUpdateAvailable"]),
			})
		}
	}
	if clFields, err := c.TR064.Call(ctx, "/upnp/control/x_voip", svcVoIP, "X_AVM-DE_GetClients"); err == nil {
		if clients, err := ParseVoIPClientsXML(clFields["NewX_AVM-DE_ClientList"]); err == nil {
			snap.Clients = clients
			snap.Available = true
		}
	}
	if defFields, err := c.TR064.Call(ctx, "/upnp/control/x_contact", svcOnTel, "GetDeflections"); err == nil {
		if defs, err := ParseDeflectionsXML(defFields["NewDeflectionList"]); err == nil {
			snap.Deflections = defs
			snap.Available = true
		}
	}
	if tamFields, err := c.TR064.Call(ctx, "/upnp/control/x_tam", svcTAM, "GetList"); err == nil {
		if tams, err := ParseTAMListXML(tamFields["NewTAMList"]); err == nil {
			snap.TAM = tams
			snap.Available = true
		}
	}
	if clFields, err := c.TR064.Call(ctx, "/upnp/control/x_contact", svcOnTel, "GetCallList"); err == nil {
		if u := strings.TrimSpace(clFields["NewCallListURL"]); u != "" {
			if data, err := c.TR064.FetchPath(ctx, u); err == nil {
				if calls, err := ParseCallListXMLInLocation(data, loc); err == nil {
					snap.Calls = calls
					snap.Available = true
				}
			}
		}
	}
	return snap
}

// GetHomeautoDevices iterates X_AVM-DE_Homeauto:1#GetGenericDeviceInfos until UPnP fault 713.
// Fault 713 at index 0 cleanly returns (empty, false, nil) indicating zero devices paired.
// Non-713 errors at any index are returned so callers do not silently overwrite cached snapshots.
func (c *Client) GetHomeautoDevices(ctx context.Context) ([]HomeautoDevice, bool, error) {
	devices := make([]HomeautoDevice, 0)
	for i := 0; i < 128; i++ {
		fields, err := c.TR064.Call(ctx, "/upnp/control/x_homeauto", svcHomeauto, "GetGenericDeviceInfos",
			SOAPArg{Name: "NewIndex", Value: strconv.Itoa(i)})
		if err != nil {
			if IsUPnPError(err, 713) {
				// Clean end of list (including empty list when i == 0).
				return devices, len(devices) > 0, nil
			}
			return devices, len(devices) > 0, err
		}
		devices = append(devices, ParseHomeautoDevice(fields))
	}
	return devices, len(devices) > 0, nil
}
