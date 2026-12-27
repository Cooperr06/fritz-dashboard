package fritz

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// OnlineMonitor holds instantaneous throughput and QoS rates in bits/s.
type OnlineMonitor struct {
	MaxDownBPS      int64
	MaxUpBPS        int64
	DownBPS         int64
	UpBPS           int64
	MulticastBPS    int64
	PrioRealtimeBPS int64
	PrioHighBPS     int64
	PrioDefaultBPS  int64
	PrioLowBPS      int64
	SyncGroupName   string
	SyncGroupMode   string
}

// ParseOnlineMonitor parses X_AVM-DE_GetOnlineMonitor output fields.
// FRITZ!Box reports comma-separated byte/s series with the newest sample at index 0.
func ParseOnlineMonitor(fields map[string]string) OnlineMonitor {
	return OnlineMonitor{
		MaxDownBPS:      parseFirstInt64(fields["Newmax_ds"]) * 8,
		MaxUpBPS:        parseFirstInt64(fields["Newmax_us"]) * 8,
		DownBPS:         parseFirstInt64(fields["Newds_current_bps"]) * 8,
		UpBPS:           parseFirstInt64(fields["Newus_current_bps"]) * 8,
		MulticastBPS:    parseFirstInt64(fields["Newmc_current_bps"]) * 8,
		PrioRealtimeBPS: parseFirstInt64(fields["Newprio_realtime_bps"]) * 8,
		PrioHighBPS:     parseFirstInt64(fields["Newprio_high_bps"]) * 8,
		PrioDefaultBPS:  parseFirstInt64(fields["Newprio_default_bps"]) * 8,
		PrioLowBPS:      parseFirstInt64(fields["Newprio_low_bps"]) * 8,
		SyncGroupName:   fields["NewSyncGroupName"],
		SyncGroupMode:   fields["NewSyncGroupMode"],
	}
}

func parseFirstInt64(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	if idx := strings.IndexByte(s, ','); idx != -1 {
		s = s[:idx]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		// Some firmware emits floating point numbers in rare cases.
		f, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil || f < 0 {
			return 0
		}
		return int64(f)
	}
	if v < 0 {
		return 0
	}
	return v
}

func parseInt64(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func parseInt(raw string) int {
	return int(parseInt64(raw))
}

func parseBool(raw string) bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	return s == "1" || s == "true" || s == "yes" || s == "on"
}

// DSLInfo holds scaled DSL line parameters (SNR/attenuation/power in dB/dBm).
type DSLInfo struct {
	Enabled          bool
	Status           string
	ModulationType   string
	CurrentProfile   string
	DataPath         string
	ATURVendor       string
	ATURCountry      string
	DiagnoseState    string
	CableNokDistance *int
	DownCurrKBPS     int64
	UpCurrKBPS       int64
	DownMaxKBPS      int64
	UpMaxKBPS        int64
	SNRDownDB        float64
	SNRUpDB          float64
	AttnDownDB       float64
	AttnUpDB         float64
	PowerDownDBM     float64
	PowerUpDBM       float64
	FECErrors        int64
	CRCErrors        int64
	ATUCCRCErrors    int64
	ATUCFECErrors    int64
	HECErrors        int64
	ATUCHECErrors    int64
	ErroredSecs      int64
	SeverelyErrSecs  int64
	LinkRetrains     int64
}

// ParseDSLInfo parses WANDSLInterfaceConfig:1 GetInfo or X_AVM-DE_GetDSLInfo output.
// Noise margin, attenuation, and transmit power integers are divided by 10.0.
func ParseDSLInfo(fields map[string]string) DSLInfo {
	info := DSLInfo{
		Enabled:        parseBool(fields["NewEnable"]),
		Status:         fields["NewStatus"],
		ModulationType: fields["NewModulationType"],
		CurrentProfile: fields["NewCurrentProfile"],
		DataPath:       strings.TrimSpace(fields["NewDataPath"]),
		ATURVendor:     strings.TrimSpace(fields["NewATURVendor"]),
		ATURCountry:    strings.TrimSpace(fields["NewATURCountry"]),
		DownCurrKBPS:   parseInt64(fields["NewDownstreamCurrRate"]),
		UpCurrKBPS:     parseInt64(fields["NewUpstreamCurrRate"]),
		DownMaxKBPS:    parseInt64(fields["NewDownstreamMaxRate"]),
		UpMaxKBPS:      parseInt64(fields["NewUpstreamMaxRate"]),
		SNRDownDB:      float64(parseInt64(fields["NewDownstreamNoiseMargin"])) / 10.0,
		SNRUpDB:        float64(parseInt64(fields["NewUpstreamNoiseMargin"])) / 10.0,
		AttnDownDB:     float64(parseInt64(fields["NewDownstreamAttenuation"])) / 10.0,
		AttnUpDB:       float64(parseInt64(fields["NewUpstreamAttenuation"])) / 10.0,
		PowerDownDBM:   float64(parseInt64(fields["NewDownstreamPower"])) / 10.0,
		PowerUpDBM:     float64(parseInt64(fields["NewUpstreamPower"])) / 10.0,
		FECErrors:      parseInt64(fields["NewFECErrors"]),
		CRCErrors:      parseInt64(fields["NewCRCErrors"]),
	}
	if info.Status == "" {
		info.Status = fields["NewLinkStatus"]
	}
	// Fallback to X_AVM-DE_GetDSLInfo LATN/SNR fields when generic fields are missing.
	if info.AttnDownDB == 0 && fields["NewLATNds"] != "" {
		info.AttnDownDB = float64(parseInt64(fields["NewLATNds"])) / 10.0
	}
	if info.AttnUpDB == 0 && fields["NewLATNus"] != "" {
		info.AttnUpDB = float64(parseInt64(fields["NewLATNus"])) / 10.0
	}
	if info.SNRDownDB == 0 && fields["NewSNRGds"] != "" {
		info.SNRDownDB = float64(parseInt64(fields["NewSNRGds"])) / 10.0
	}
	if info.SNRUpDB == 0 && fields["NewSNRGus"] != "" {
		info.SNRUpDB = float64(parseInt64(fields["NewSNRGus"])) / 10.0
	}
	return info
}

// DSLStats holds cumulative DSL error counters from GetStatisticsTotal.
type DSLStats struct {
	LinkRetrains    int64
	ErroredSecs     int64
	SeverelyErrSecs int64
	FECErrors       int64
	ATUCFECErrors   int64
	HECErrors       int64
	ATUCHECErrors   int64
	CRCErrors       int64
	ATUCCRCErrors   int64
}

// ParseDSLStats parses WANDSLInterfaceConfig:1 GetStatisticsTotal fields.
func ParseDSLStats(fields map[string]string) DSLStats {
	return DSLStats{
		LinkRetrains:    parseInt64(fields["NewLinkRetrain"]),
		ErroredSecs:     parseInt64(fields["NewErroredSecs"]),
		SeverelyErrSecs: parseInt64(fields["NewSeverelyErroredSecs"]),
		FECErrors:       parseInt64(fields["NewFECErrors"]),
		ATUCFECErrors:   parseInt64(fields["NewATUCFECErrors"]),
		HECErrors:       parseInt64(fields["NewHECErrors"]),
		ATUCHECErrors:   parseInt64(fields["NewATUCHECErrors"]),
		CRCErrors:       parseInt64(fields["NewCRCErrors"]),
		ATUCCRCErrors:   parseInt64(fields["NewATUCCRCErrors"]),
	}
}

// HostEntry represents a LAN/WLAN/VPN host from hostlist.lua.
type HostEntry struct {
	Index              int    `json:"index"`
	IPAddress          string `json:"ip"`
	AddressSource      string `json:"address_source"`
	LeaseTimeRemaining int    `json:"lease_time_remaining"`
	MACAddress         string `json:"mac"`
	InterfaceType      string `json:"interface_type"`
	Active             bool   `json:"active"`
	HostName           string `json:"hostname"`
	FriendlyName       string `json:"friendly_name"`
	Guest              bool   `json:"guest"`
	VPN                bool   `json:"vpn"`
	Port               int    `json:"port"`
	Speed              int    `json:"speed"`
	UpdateAvailable    bool   `json:"update_available"`
	Disallow           bool   `json:"disallow"`
}

// ParseHostListXML decodes the XML payload returned by hostlist.lua.
func ParseHostListXML(data []byte) ([]HostEntry, error) {
	var raw struct {
		Items []struct {
			Index              string `xml:"Index"`
			IPAddress          string `xml:"IPAddress"`
			AddressSource      string `xml:"AddressSource"`
			LeaseTimeRemaining string `xml:"LeaseTimeRemaining"`
			MACAddress         string `xml:"MACAddress"`
			InterfaceType      string `xml:"InterfaceType"`
			Active             string `xml:"Active"`
			HostName           string `xml:"HostName"`
			FriendlyName       string `xml:"X_AVM-DE_FriendlyName"`
			Guest              string `xml:"X_AVM-DE_Guest"`
			VPN                string `xml:"X_AVM-DE_VPN"`
			Port               string `xml:"X_AVM-DE_Port"`
			Speed              string `xml:"X_AVM-DE_Speed"`
			UpdateAvailable    string `xml:"X_AVM-DE_UpdateAvailable"`
			Disallow           string `xml:"X_AVM-DE_Disallow"`
		} `xml:"Item"`
	}
	dec := NewXMLDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]HostEntry, 0, len(raw.Items))
	for _, it := range raw.Items {
		out = append(out, HostEntry{
			Index:              parseInt(it.Index),
			IPAddress:          strings.TrimSpace(it.IPAddress),
			AddressSource:      strings.TrimSpace(it.AddressSource),
			LeaseTimeRemaining: parseInt(it.LeaseTimeRemaining),
			MACAddress:         strings.ToUpper(strings.TrimSpace(it.MACAddress)),
			InterfaceType:      strings.TrimSpace(it.InterfaceType),
			Active:             parseBool(it.Active),
			HostName:           strings.TrimSpace(it.HostName),
			FriendlyName:       strings.TrimSpace(it.FriendlyName),
			Guest:              parseBool(it.Guest),
			VPN:                parseBool(it.VPN),
			Port:               parseInt(it.Port),
			Speed:              parseInt(it.Speed),
			UpdateAvailable:    parseBool(it.UpdateAvailable),
			Disallow:           parseBool(it.Disallow),
		})
	}
	return out, nil
}

// MeshList represents the parsed JSON graph from meshlist.lua.
type MeshList struct {
	SchemaVersion string     `json:"schema_version"`
	Nodes         []MeshNode `json:"nodes"`
}

// NormalizeMAC normalizes a MAC address string to uppercase colon-separated
// AA:BB:CC:DD:EE:FF format. Empty strings, "0", all-zero MACs, and invalid
// values return "".
func NormalizeMAC(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || s == "0" {
		return ""
	}
	var hexBuf [12]byte
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == ':' || c == '-' {
			continue
		}
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex || n >= 12 {
			return ""
		}
		if c >= 'a' && c <= 'f' {
			c -= 'a' - 'A'
		}
		hexBuf[n] = c
		n++
	}
	if n != 12 {
		return ""
	}
	allZero := true
	for _, b := range hexBuf {
		if b != '0' {
			allZero = false
			break
		}
	}
	if allZero {
		return ""
	}
	return string([]byte{
		hexBuf[0], hexBuf[1], ':',
		hexBuf[2], hexBuf[3], ':',
		hexBuf[4], hexBuf[5], ':',
		hexBuf[6], hexBuf[7], ':',
		hexBuf[8], hexBuf[9], ':',
		hexBuf[10], hexBuf[11],
	})
}

// MeshNode represents a node in the FRITZ!Mesh graph.
type MeshNode struct {
	UID                string          `json:"uid"`
	DeviceName         string          `json:"device_name"`
	DeviceFriendlyName string          `json:"device_friendly_name"`
	VendorClassID      string          `json:"device_vendor_class_id"`
	DeviceModel        string          `json:"device_model"`
	DeviceMAC          string          `json:"device_mac"`
	IPAddress          string          `json:"ip_address"`
	IsMeshed           bool            `json:"is_meshed"`
	MeshRole           string          `json:"mesh_role"`
	NodeInterfaces     []MeshInterface `json:"node_interfaces"`
}

// UnmarshalJSON decodes FRITZ!OS 8.x meshlist.lua fields (device_mac_address,
// ip_address) as well as legacy aliases (device_mac, device_ip_address) and
// canonicalizes all MAC addresses.
func (n *MeshNode) UnmarshalJSON(data []byte) error {
	type meshNodeAlias MeshNode
	var raw struct {
		meshNodeAlias
		DeviceMACAddress string `json:"device_mac_address"`
		LegacyDeviceMAC  string `json:"device_mac"`
		DeviceIPAddress  string `json:"device_ip_address"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*n = MeshNode(raw.meshNodeAlias)
	if mac := NormalizeMAC(raw.DeviceMACAddress); mac != "" {
		n.DeviceMAC = mac
	} else {
		n.DeviceMAC = NormalizeMAC(raw.LegacyDeviceMAC)
	}
	if ip := strings.TrimSpace(raw.IPAddress); ip != "" {
		n.IPAddress = ip
	} else {
		n.IPAddress = strings.TrimSpace(raw.DeviceIPAddress)
	}
	for i := range n.NodeInterfaces {
		n.NodeInterfaces[i].MACAddress = NormalizeMAC(n.NodeInterfaces[i].MACAddress)
	}
	return nil
}

// MeshInterface represents a network interface on a MeshNode.
type MeshInterface struct {
	UID            string     `json:"uid"`
	Type           string     `json:"type"`
	Name           string     `json:"name"`
	MACAddress     string     `json:"mac_address"`
	OpMode         string     `json:"op_mode"`
	CurrentChannel int        `json:"current_channel,omitempty"`
	NodeLinks      []MeshLink `json:"node_links"`
}

// MeshLink represents a connection between two mesh node interfaces.
type MeshLink struct {
	State          string `json:"state"`
	Node1UID       string `json:"node_1_uid"`
	Node2UID       string `json:"node_2_uid"`
	NodeInterface1 string `json:"node_interface_1_uid"`
	NodeInterface2 string `json:"node_interface_2_uid"`
	CurDataRateRX  int    `json:"cur_data_rate_rx"`
	CurDataRateTX  int    `json:"cur_data_rate_tx"`
	MaxDataRateRX  int    `json:"max_data_rate_rx"`
	MaxDataRateTX  int    `json:"max_data_rate_tx"`
}

// ParseMeshListJSON decodes the JSON topology graph returned by meshlist.lua.
func ParseMeshListJSON(data []byte) (*MeshList, error) {
	var raw struct {
		SchemaVersion any        `json:"schema_version"`
		Nodes         []MeshNode `json:"nodes"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	ml := &MeshList{
		Nodes: raw.Nodes,
	}
	if ml.Nodes == nil {
		ml.Nodes = []MeshNode{}
	}
	switch v := raw.SchemaVersion.(type) {
	case string:
		ml.SchemaVersion = v
	case float64:
		ml.SchemaVersion = strconv.FormatFloat(v, 'f', -1, 64)
	}
	return ml, nil
}

// WLANDevice represents an associated wireless station from wlan_list.lua.
type WLANDevice struct {
	Index          int    `json:"index"`
	MACAddress     string `json:"mac"`
	IPAddress      string `json:"ip"`
	Speed          int    `json:"speed"`
	SpeedRX        int    `json:"speed_rx,omitempty"`
	ChannelWidth   int    `json:"channel_width,omitempty"`
	SignalStrength int    `json:"signal_strength"`
}

// ParseWLANDeviceListXML decodes the XML payload returned by wlan_list.lua.
func ParseWLANDeviceListXML(data []byte) ([]WLANDevice, error) {
	var raw struct {
		Items []struct {
			Index          string `xml:"AssociatedDeviceIndex"`
			MACAddress     string `xml:"AssociatedDeviceMACAddress"`
			IPAddress      string `xml:"AssociatedDeviceIPAddress"`
			Speed          string `xml:"X_AVM-DE_Speed"`
			SpeedRX        string `xml:"X_AVM-DE_SpeedRX"`
			ChannelWidth   string `xml:"X_AVM-DE_ChannelWidth"`
			SignalStrength string `xml:"X_AVM-DE_SignalStrength"`
		} `xml:"Item"`
	}
	dec := NewXMLDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]WLANDevice, 0, len(raw.Items))
	for _, it := range raw.Items {
		out = append(out, WLANDevice{
			Index:          parseInt(it.Index),
			MACAddress:     strings.ToUpper(strings.TrimSpace(it.MACAddress)),
			IPAddress:      strings.TrimSpace(it.IPAddress),
			Speed:          parseInt(it.Speed),
			SpeedRX:        parseInt(it.SpeedRX),
			ChannelWidth:   parseInt(it.ChannelWidth),
			SignalStrength: parseInt(it.SignalStrength),
		})
	}
	return out, nil
}

// CallEntry represents a single call from calllist.lua.
type CallEntry struct {
	ID           int    `json:"id"`
	Type         int    `json:"type"`
	Caller       string `json:"caller"`
	Called       string `json:"called"`
	CalledNumber string `json:"called_number"`
	Name         string `json:"name"`
	NumberType   string `json:"number_type"`
	Device       string `json:"device"`
	Port         string `json:"port"`
	Date         string `json:"date"`
	Timestamp    int64  `json:"ts"`
	Duration     string `json:"duration"`
}

// ParseCallListXML decodes the XML call history returned by calllist.lua using time.Local.
func ParseCallListXML(data []byte) ([]CallEntry, error) {
	return ParseCallListXMLInLocation(data, time.Local)
}

// ParseCallListXMLInLocation decodes the XML call history returned by calllist.lua using loc.
func ParseCallListXMLInLocation(data []byte, loc *time.Location) ([]CallEntry, error) {
	if loc == nil {
		loc = time.Local
	}
	var raw struct {
		Calls []struct {
			ID           string `xml:"Id"`
			Type         string `xml:"Type"`
			Caller       string `xml:"Caller"`
			Called       string `xml:"Called"`
			CalledNumber string `xml:"CalledNumber"`
			Name         string `xml:"Name"`
			NumberType   string `xml:"Numbertype"`
			Device       string `xml:"Device"`
			Port         string `xml:"Port"`
			Date         string `xml:"Date"`
			Duration     string `xml:"Duration"`
		} `xml:"Call"`
	}
	dec := NewXMLDecoder(bytes.NewReader(data))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]CallEntry, 0, len(raw.Calls))
	for _, c := range raw.Calls {
		dateStr := strings.TrimSpace(c.Date)
		var ts int64
		if t, err := time.ParseInLocation("02.01.06 15:04", dateStr, loc); err == nil {
			ts = t.Unix()
		} else if t, err := time.ParseInLocation("02.01.06 15:04:05", dateStr, loc); err == nil {
			ts = t.Unix()
		}
		out = append(out, CallEntry{
			ID:           parseInt(c.ID),
			Type:         parseInt(c.Type),
			Caller:       strings.TrimSpace(c.Caller),
			Called:       strings.TrimSpace(c.Called),
			CalledNumber: strings.TrimSpace(c.CalledNumber),
			Name:         strings.TrimSpace(c.Name),
			NumberType:   strings.TrimSpace(c.NumberType),
			Device:       strings.TrimSpace(c.Device),
			Port:         strings.TrimSpace(c.Port),
			Date:         dateStr,
			Timestamp:    ts,
			Duration:     strings.TrimSpace(c.Duration),
		})
	}
	return out, nil
}

// VoIPNumber represents a configured telephony number.
type VoIPNumber struct {
	Number   string `json:"number"`
	Type     string `json:"type,omitempty"`
	Provider string `json:"provider,omitempty"`
	Status   string `json:"status,omitempty"`
}

// ParseVoIPNumbersXML parses NewNumberList XML from X_VoIP:1#X_AVM-DE_GetNumbers.
func ParseVoIPNumbersXML(rawXML string) ([]VoIPNumber, error) {
	if strings.TrimSpace(rawXML) == "" {
		return []VoIPNumber{}, nil
	}
	var raw struct {
		Items []struct {
			Number   string `xml:"Number"`
			Type     string `xml:"Type"`
			Provider string `xml:"Provider"`
			Name     string `xml:"Name"`
			Status   string `xml:"Status"`
		} `xml:"Item"`
	}
	dec := NewXMLDecoder(strings.NewReader(rawXML))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]VoIPNumber, 0, len(raw.Items))
	for _, it := range raw.Items {
		prov := strings.TrimSpace(it.Provider)
		if prov == "" {
			prov = strings.TrimSpace(it.Type)
		}
		status := strings.TrimSpace(it.Status)
		out = append(out, VoIPNumber{
			Number:   strings.TrimSpace(it.Number),
			Type:     strings.TrimSpace(it.Type),
			Provider: prov,
			Status:   status,
		})
	}
	return out, nil
}

// VoIPClient represents a registered IP telephone / VoIP client without secrets.
type VoIPClient struct {
	PhoneName            string `json:"phone_name"`
	InternalNumber       string `json:"internal_number"`
	ExternalRegistration string `json:"external_registration"`
}

// ParseVoIPClientsXML parses NewX_AVM-DE_ClientList XML from X_VoIP:1#X_AVM-DE_GetClients.
// Credentials such as client usernames and passwords are intentionally ignored.
func ParseVoIPClientsXML(rawXML string) ([]VoIPClient, error) {
	if strings.TrimSpace(rawXML) == "" {
		return []VoIPClient{}, nil
	}
	type clientItem struct {
		XPhoneName       string `xml:"X_AVM-DE_PhoneName"`
		PhoneName        string `xml:"PhoneName"`
		PhoneNameAttr    string `xml:"PhoneName,attr"`
		XInternalNum     string `xml:"X_AVM-DE_InternalNumber"`
		InternalNum      string `xml:"InternalNumber"`
		InternalNumAttr  string `xml:"InternalNumber,attr"`
		XExternalReg     string `xml:"X_AVM-DE_ExternalRegistration"`
		ExternalReg      string `xml:"ExternalRegistration"`
		ExternalRegAttr  string `xml:"ExternalRegistration,attr"`
		XPhoneNameAttr   string `xml:"X_AVM-DE_PhoneName,attr"`
		XInternalNumAttr string `xml:"X_AVM-DE_InternalNumber,attr"`
		XExternalRegAttr string `xml:"X_AVM-DE_ExternalRegistration,attr"`
	}
	var raw struct {
		Items   []clientItem `xml:"Item"`
		Clients []clientItem `xml:"Client"`
	}
	dec := NewXMLDecoder(strings.NewReader(rawXML))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	firstNonEmpty := func(vals ...string) string {
		for _, v := range vals {
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		}
		return ""
	}
	src := raw.Items
	if len(src) == 0 {
		src = raw.Clients
	}
	out := make([]VoIPClient, 0, len(src))
	for _, it := range src {
		out = append(out, VoIPClient{
			PhoneName:            firstNonEmpty(it.XPhoneName, it.PhoneName, it.XPhoneNameAttr, it.PhoneNameAttr),
			InternalNumber:       firstNonEmpty(it.XInternalNum, it.InternalNum, it.XInternalNumAttr, it.InternalNumAttr),
			ExternalRegistration: firstNonEmpty(it.XExternalReg, it.ExternalReg, it.XExternalRegAttr, it.ExternalRegAttr),
		})
	}
	return out, nil
}

// CallDeflection represents a call forwarding rule from X_AVM-DE_OnTel:1#GetDeflections.
type CallDeflection struct {
	ID                 int    `json:"id"`
	Enabled            bool   `json:"enabled"`
	Type               string `json:"type"`
	Number             string `json:"number"`
	DeflectionToNumber string `json:"deflection_to_number"`
	Mode               string `json:"mode"`
}

// ParseDeflectionsXML parses NewDeflectionList XML from X_AVM-DE_OnTel:1#GetDeflections.
func ParseDeflectionsXML(rawXML string) ([]CallDeflection, error) {
	if strings.TrimSpace(rawXML) == "" {
		return []CallDeflection{}, nil
	}
	var raw struct {
		Items []struct {
			DeflectionID       string `xml:"DeflectionId"`
			ID                 string `xml:"Id"`
			Enable             string `xml:"Enable"`
			Type               string `xml:"Type"`
			Number             string `xml:"Number"`
			DeflectionToNumber string `xml:"DeflectionToNumber"`
			Mode               string `xml:"Mode"`
		} `xml:"Item"`
	}
	dec := NewXMLDecoder(strings.NewReader(rawXML))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]CallDeflection, 0, len(raw.Items))
	for _, it := range raw.Items {
		idStr := strings.TrimSpace(it.DeflectionID)
		if idStr == "" {
			idStr = strings.TrimSpace(it.ID)
		}
		out = append(out, CallDeflection{
			ID:                 parseInt(idStr),
			Enabled:            parseBool(it.Enable),
			Type:               strings.TrimSpace(it.Type),
			Number:             strings.TrimSpace(it.Number),
			DeflectionToNumber: strings.TrimSpace(it.DeflectionToNumber),
			Mode:               strings.TrimSpace(it.Mode),
		})
	}
	return out, nil
}

// TAMEntry represents a Telephone Answering Machine instance.
type TAMEntry struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Display  bool   `json:"display"`
	Messages int    `json:"messages"`
}

// ParseTAMListXML parses NewTAMList XML from X_AVM-DE_TAM:1#GetList.
func ParseTAMListXML(rawXML string) ([]TAMEntry, error) {
	if strings.TrimSpace(rawXML) == "" {
		return []TAMEntry{}, nil
	}
	var raw struct {
		Items []struct {
			Index    string `xml:"Index"`
			Display  string `xml:"Display"`
			Enable   string `xml:"Enable"`
			Name     string `xml:"Name"`
			Messages string `xml:"MessageCount"`
		} `xml:"Item"`
	}
	dec := NewXMLDecoder(strings.NewReader(rawXML))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]TAMEntry, 0, len(raw.Items))
	for _, it := range raw.Items {
		out = append(out, TAMEntry{
			Index:    parseInt(it.Index),
			Name:     strings.TrimSpace(it.Name),
			Enabled:  parseBool(it.Enable),
			Display:  parseBool(it.Display),
			Messages: parseInt(it.Messages),
		})
	}
	return out, nil
}

// FilterProfile represents a parental/host filter profile.
type FilterProfile struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
}

// ParseFilterProfilesXML parses NewProfileList XML from X_AVM-DE_HostFilter:1#GetFilterProfiles.
func ParseFilterProfilesXML(rawXML string) ([]FilterProfile, error) {
	if strings.TrimSpace(rawXML) == "" {
		return []FilterProfile{}, nil
	}
	var raw struct {
		Profiles []struct {
			UID  string `xml:"UID,attr"`
			Name string `xml:"Name"`
		} `xml:"Profile"`
		Items []struct {
			UID  string `xml:"UID"`
			Name string `xml:"Name"`
		} `xml:"Item"`
	}
	dec := NewXMLDecoder(strings.NewReader(rawXML))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]FilterProfile, 0, len(raw.Profiles)+len(raw.Items))
	for _, p := range raw.Profiles {
		out = append(out, FilterProfile{UID: strings.TrimSpace(p.UID), Name: strings.TrimSpace(p.Name)})
	}
	for _, it := range raw.Items {
		out = append(out, FilterProfile{UID: strings.TrimSpace(it.UID), Name: strings.TrimSpace(it.Name)})
	}
	return out, nil
}

// HomeautoDevice represents a FRITZ!Smart Home device from X_AVM-DE_Homeauto:1.
type HomeautoDevice struct {
	AIN             string   `json:"ain"`
	Name            string   `json:"name"`
	Type            string   `json:"type"`
	ProductName     string   `json:"product_name,omitempty"`
	FirmwareVersion string   `json:"firmware_version,omitempty"`
	Manufacturer    string   `json:"manufacturer,omitempty"`
	Present         bool     `json:"present"`
	SwitchState     string   `json:"switch_state,omitempty"`
	SwitchMode      string   `json:"switch_mode,omitempty"`
	SwitchLock      bool     `json:"switch_lock"`
	PowerW          *float64 `json:"power_w"`
	EnergyKWh       *float64 `json:"energy_kwh"`
	TempC           *float64 `json:"temp_c"`
	TargetTempC     *float64 `json:"target_temp_c"`
	ComfortTempC    *float64 `json:"comfort_temp_c"`
	EcoTempC        *float64 `json:"eco_temp_c"`
	HKRState        string   `json:"hkr_state,omitempty"`
}

// ParseHomeautoDevice parses X_AVM-DE_Homeauto:1#GetGenericDeviceInfos fields.
// Scaling:
//   - Multimeter power: integer / 100.0 (W; FRITZ!Box TR-064 reports 0.01 W units)
//   - Multimeter energy: integer / 1000.0 (kWh; Wh -> kWh)
//   - Temperature: integer / 10.0 (°C)
//   - HKR target/comfort/eco temp: 16..56 -> / 2.0 (°C), 253 -> OFF, 254 -> ON
func ParseHomeautoDevice(fields map[string]string) HomeautoDevice {
	dev := HomeautoDevice{
		AIN:             strings.TrimSpace(fields["NewAIN"]),
		Name:            strings.TrimSpace(fields["NewDeviceName"]),
		ProductName:     strings.TrimSpace(fields["NewProductName"]),
		FirmwareVersion: strings.TrimSpace(fields["NewFirmwareVersion"]),
		Manufacturer:    strings.TrimSpace(fields["NewManufacturer"]),
		Present:         strings.EqualFold(strings.TrimSpace(fields["NewPresent"]), "CONNECTED") || parseBool(fields["NewPresent"]),
	}

	switchEnabled := strings.EqualFold(strings.TrimSpace(fields["NewSwitchIsEnabled"]), "ENABLED")
	hkrEnabled := strings.EqualFold(strings.TrimSpace(fields["NewHkrIsEnabled"]), "ENABLED")
	mmEnabled := strings.EqualFold(strings.TrimSpace(fields["NewMultimeterIsEnabled"]), "ENABLED")
	tempEnabled := strings.EqualFold(strings.TrimSpace(fields["NewTemperatureIsEnabled"]), "ENABLED")

	switch {
	case hkrEnabled:
		dev.Type = "thermostat"
	case switchEnabled:
		dev.Type = "switch"
	case mmEnabled:
		dev.Type = "meter"
	case tempEnabled:
		dev.Type = "sensor"
	default:
		dev.Type = "device"
	}

	if switchEnabled {
		dev.SwitchState = strings.ToLower(strings.TrimSpace(fields["NewSwitchState"]))
		if mode := strings.TrimSpace(fields["NewSwitchMode"]); mode != "" && !strings.EqualFold(mode, "INVALID") {
			dev.SwitchMode = mode
		}
		dev.SwitchLock = parseBool(fields["NewSwitchLock"])
	}

	if mmEnabled {
		if n, ok := parseOptionalInt64(fields["NewMultimeterPower"]); ok {
			v := float64(n) / 100.0
			dev.PowerW = &v
		}
		if n, ok := parseOptionalInt64(fields["NewMultimeterEnergy"]); ok {
			v := float64(n) / 1000.0
			dev.EnergyKWh = &v
		}
	}

	if tempEnabled {
		if n, ok := parseOptionalInt64(fields["NewTemperatureCelsius"]); ok {
			v := float64(n) / 10.0
			dev.TempC = &v
		}
	}

	if hkrEnabled {
		if dev.TempC == nil {
			if n, ok := parseOptionalInt64(fields["NewHkrIsTemperature"]); ok && n >= 16 && n <= 56 {
				v := float64(n) / 2.0
				dev.TempC = &v
			}
		}
		if n, ok := parseOptionalInt64(fields["NewHkrSetTemperature"]); ok {
			switch {
			case n >= 16 && n <= 56:
				v := float64(n) / 2.0
				dev.TargetTempC = &v
				dev.SwitchState = "on"
			case n == 253:
				dev.HKRState = "OFF"
				dev.SwitchState = "off"
			case n == 254:
				dev.HKRState = "ON"
				dev.SwitchState = "on"
			}
		}
		if n, ok := parseOptionalInt64(fields["NewHkrComfortTemperature"]); ok && n >= 16 && n <= 56 {
			v := float64(n) / 2.0
			dev.ComfortTempC = &v
		}
		if n, ok := parseOptionalInt64(fields["NewHkrReduceTemperature"]); ok && n >= 16 && n <= 56 {
			v := float64(n) / 2.0
			dev.EcoTempC = &v
		}
	}

	return dev
}

func parseOptionalInt64(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "INVALID") {
		return 0, false
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// DeviceLogEntry represents a single parsed line from DeviceInfo:1#GetDeviceLog.
type DeviceLogEntry struct {
	RawTime   string
	Timestamp int64
	Category  string
	Message   string
}

// ParseDeviceLog parses FRITZ!Box DeviceLog lines ("DD.MM.YY HH:MM:SS <message>")
// using time.Local and classifies each message into internet, wifi, telephony, usb, or system.
func ParseDeviceLog(raw string) []DeviceLogEntry {
	return ParseDeviceLogInLocation(raw, time.Local)
}

// ParseDeviceLogInLocation parses FRITZ!Box DeviceLog lines using loc.
func ParseDeviceLogInLocation(raw string, loc *time.Location) []DeviceLogEntry {
	if loc == nil {
		loc = time.Local
	}
	lines := strings.Split(raw, "\n")
	out := make([]DeviceLogEntry, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if len(line) < 18 {
			continue
		}
		rawTime := line[:17]
		t, err := time.ParseInLocation("02.01.06 15:04:05", rawTime, loc)
		if err != nil {
			continue
		}
		msg := strings.TrimSpace(line[17:])
		if msg == "" {
			continue
		}
		out = append(out, DeviceLogEntry{
			RawTime:   rawTime,
			Timestamp: t.Unix(),
			Category:  ClassifyLogCategory(msg),
			Message:   msg,
		})
	}
	return out
}

// ClassifyLogCategory classifies German and English FRITZ!Box log messages.
func ClassifyLogCategory(msg string) string {
	low := strings.ToLower(msg)

	// Disambiguate German "Anmeldung"/"Abmeldung" first so telephony and WLAN
	// registrations are classified accurately instead of falling into system.
	if containsAny(low, "anmeldung", "abmeldung") {
		if containsAny(low, "voip", "sip", "telefonie", "telefon", "rufnummer", "isdn", "dect", "fax") {
			return "telephony"
		}
		if containsAny(low, "wlan", "wi-fi", "wifi", "repeater", "wps", "5-ghz", "2,4-ghz", "2.4-ghz", "6-ghz", "mac", "station", "mesh") {
			return "wifi"
		}
		return "system"
	}

	switch {
	case containsAny(low, "wlan", "wi-fi", "wifi", "repeater", "mesh", "funkkanal", "radarerkennung", "radar", "wps", "wireless"):
		return "wifi"
	case containsAny(low, "telefon", "telephony", "voip", "dect", "sip", "rufnummer", "anruf", "fax", "anrufbeantworter", "internettelefonie", "isdn") ||
		containsWord(low, "call") || containsWord(low, "calls"):
		return "telephony"
	case containsAny(low, "internet", "dsl", "pppoe", "ipv6", "ipv4", "präfix", "prefix", "dns", "vpn", "wireguard", "ipsec", "myfritz", "dyndns", "ddns", "verbindung getrennt", "verbindung hergestellt", "synchronisierung", "breitband", "fiber", "glasfaser", "kabel"):
		return "internet"
	case containsAny(low, "usb", "nas", "speicher", "storage", "festplatte", "flash", "smb", "ftp"):
		return "usb"
	default:
		return "system"
	}
}

func containsWord(s, word string) bool {
	n := len(word)
	for i := 0; i <= len(s)-n; i++ {
		if s[i:i+n] != word {
			continue
		}
		leftOK := i == 0 || !isWordChar(s[i-1])
		rightOK := i+n == len(s) || !isWordChar(s[i+n])
		if leftOK && rightOK {
			return true
		}
	}
	return false
}

func isWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
