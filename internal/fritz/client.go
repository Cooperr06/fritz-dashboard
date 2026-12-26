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
	Status              string
	ConnectionType      string
	Provider            string
	UptimeSeconds       int64
	IPv4                string
	Gateway             string
	DNSIPv4             []string
	IPv6                string
	IPv6Prefix          string
	DNSIPv6             []string
	IPv6FirewallEnabled *bool
	DDNSEnabled         bool
	DDNSProvider        string
	DDNSDomain          string
	DDNSStatus          string
	MyFritzEnabled      bool
	MyFritzState        string
	PortMappings        []PortMapping
	SourceService       string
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

func (c *Client) callIGD2WANIP(ctx context.Context, action string) (map[string]string, error) {
	fields, err := c.IGD.Call(ctx, "/igd2upnp/control/WANIPConn1", svcIGD2WANIP, action)
	if err == nil {
		return fields, nil
	}
	return c.IGD.Call(ctx, "/igd2upnp/control/WANIPConn2", svcIGD2WANIP, action)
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

	// Best-effort IGD2 IPv6 / DNS / firewall status (preferring WANIPConn1 with WANIPConn2 fallback).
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
		if addon, err := c.TR064.Call(ctx, "/upnp/control/wancommonifconfig1", svcWANCommon, "X_AVM-DE_GetAddonInfos"); err == nil {
			classifyDNS(addon["NewDNSServer1"], &info.DNSIPv4, &info.DNSIPv6)
			classifyDNS(addon["NewDNSServer2"], &info.DNSIPv4, &info.DNSIPv6)
		}
	}
	if info.DNSIPv4 == nil {
		info.DNSIPv4 = []string{}
	}
	if info.DNSIPv6 == nil {
		info.DNSIPv6 = []string{}
	}
	if fw, err := c.IGD.Call(ctx, "/igd2upnp/control/WANIPv6Firewall1", svcIGD2IPv6FW, "GetFirewallStatus"); err == nil {
		enabled := parseBool(fw["NewFirewallEnabled"])
		info.IPv6FirewallEnabled = &enabled
	}

	if ddns, err := c.TR064.Call(ctx, "/upnp/control/x_remote", svcRemoteAccess, "GetDDNSInfo"); err == nil {
		info.DDNSEnabled = parseBool(ddns["NewEnabled"])
		info.DDNSProvider = strings.TrimSpace(ddns["NewProviderName"])
		info.DDNSDomain = strings.TrimSpace(ddns["NewDomain"])
		info.DDNSStatus = strings.TrimSpace(ddns["NewStatusIPv4"])
		if info.DDNSStatus == "" {
			info.DDNSStatus = strings.TrimSpace(ddns["NewStatusIPv6"])
		}
	}
	if mf, err := c.TR064.Call(ctx, "/upnp/control/x_myfritz", svcMyFritz, "GetInfo"); err == nil {
		info.MyFritzEnabled = parseBool(mf["NewEnabled"])
		info.MyFritzState = strings.TrimSpace(mf["NewState"])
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
	ID           int          `json:"id"`
	Band         string       `json:"band"`
	Enabled      bool         `json:"enabled"`
	SSID         string       `json:"ssid"`
	BSSID        string       `json:"bssid"`
	Channel      int          `json:"channel"`
	AutoChannel  bool         `json:"auto_channel"`
	Standard     string       `json:"standard"`
	Security     string       `json:"security"`
	WidthMHz     *int         `json:"width_mhz"`
	NightControl bool         `json:"night_control"`
	TXPackets    int64        `json:"tx_packets"`
	RXPackets    int64        `json:"rx_packets"`
	TXErrors     *int64       `json:"tx_errors"`
	RXErrors     *int64       `json:"rx_errors"`
	ClientCount  int          `json:"client_count"`
	IsGuest      bool         `json:"is_guest"`
	Stations     []WLANDevice `json:"stations,omitempty"`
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
		radio := WLANRadio{
			ID:       i,
			Band:     normalizeWLANBand(i, info["NewFrequencyBand"], info["NewChannel"]),
			Enabled:  parseBool(info["NewEnable"]),
			SSID:     strings.TrimSpace(info["NewSSID"]),
			BSSID:    strings.ToUpper(strings.TrimSpace(info["NewBSSID"])),
			Channel:  parseInt(info["NewChannel"]),
			Standard: strings.TrimSpace(info["NewStandard"]),
			Security: strings.TrimSpace(info["NewBeaconType"]),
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
				radio.Security = strings.TrimSpace(ext["NewX_AVM-DE_EncryptionModes"])
			}
			if strings.EqualFold(ext["NewX_AVM-DE_UserIsolation"], "1") ||
				strings.EqualFold(strings.TrimSpace(ext["NewX_AVM-DE_APType"]), "guest") {
				radio.IsGuest = true
			}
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
func (c *Client) GetLANAndDHCP(ctx context.Context) (ethInfo map[string]string, ethStats map[string]string, dhcp map[string]string, err error) {
	ethInfo, err = c.TR064.Call(ctx, "/upnp/control/lanethernetifconfig", svcLANEthernet, "GetInfo")
	if err != nil {
		return nil, nil, nil, err
	}
	ethStats, _ = c.TR064.Call(ctx, "/upnp/control/lanethernetifconfig", svcLANEthernet, "GetStatistics")
	dhcp, _ = c.TR064.Call(ctx, "/upnp/control/lanhostconfigmgm", svcLANHostCfg, "GetInfo")
	return ethInfo, ethStats, dhcp, nil
}

// DeviceSnapshot holds router metadata, firmware status, time/NTP, and USB/NAS status.
type DeviceSnapshot struct {
	Model           string `json:"model"`
	HardwareRev     string `json:"hardware_rev"`
	FritzOS         string `json:"fritz_os"`
	UpdateAvailable bool   `json:"update_available"`
	UptimeSeconds   int64  `json:"uptime_seconds"`
	LocalTime       string `json:"local_time"`
	Timezone        string `json:"timezone"`
	NTPServer       string `json:"ntp_server"`
	NASEnabled      bool   `json:"nas_enabled"`
	FTPEnabled      bool   `json:"ftp_enabled"`
	SMBEnabled      bool   `json:"smb_enabled"`
}

// GetDeviceSnapshot fetches DeviceInfo, UserInterface, Time, and Storage info.
func (c *Client) GetDeviceSnapshot(ctx context.Context) (*DeviceSnapshot, string, error) {
	dev, err := c.TR064.Call(ctx, "/upnp/control/deviceinfo", svcDeviceInfo, "GetInfo")
	if err != nil {
		return nil, "", err
	}
	snap := &DeviceSnapshot{
		Model:         strings.TrimSpace(dev["NewModelName"]),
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
	if ui, err := c.TR064.Call(ctx, "/upnp/control/userinterface", svcUserUI, "GetInfo"); err == nil {
		snap.UpdateAvailable = parseBool(ui["NewUpgradeAvailable"])
	}
	if ti, err := c.TR064.Call(ctx, "/upnp/control/time", svcTime, "GetInfo"); err == nil {
		snap.LocalTime = strings.TrimSpace(ti["NewCurrentLocalTime"])
		snap.Timezone = strings.TrimSpace(ti["NewLocalTimeZoneName"])
		if snap.Timezone == "" {
			snap.Timezone = strings.TrimSpace(ti["NewLocalTimeZone"])
		}
		snap.NTPServer = strings.TrimSpace(ti["NewNTPServer1"])
	}
	if st, err := c.TR064.Call(ctx, "/upnp/control/x_storage", svcStorage, "GetInfo"); err == nil {
		snap.FTPEnabled = parseBool(st["NewFTPEnable"])
		snap.SMBEnabled = parseBool(st["NewSMBEnable"])
		snap.NASEnabled = snap.FTPEnabled || snap.SMBEnabled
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
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Model  string `json:"model"`
	Status string `json:"status"`
}

// TelephonySnapshot holds numbers, DECT handsets, TAM, and call history.
type TelephonySnapshot struct {
	Available    bool          `json:"available"`
	Numbers      []VoIPNumber  `json:"numbers"`
	DECTHandsets []DECTHandset `json:"dect_handsets"`
	TAM          []TAMEntry    `json:"tam"`
	Calls        []CallEntry   `json:"calls"`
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
				ID:     parseInt(entry["NewID"]),
				Name:   strings.TrimSpace(entry["NewName"]),
				Model:  strings.TrimSpace(entry["NewModel"]),
				Status: status,
			})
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
