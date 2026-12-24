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
	Enabled         bool
	Status          string
	ModulationType  string
	CurrentProfile  string
	DownCurrKBPS    int64
	UpCurrKBPS      int64
	DownMaxKBPS     int64
	UpMaxKBPS       int64
	SNRDownDB       float64
	SNRUpDB         float64
	AttnDownDB      float64
	AttnUpDB        float64
	PowerDownDBM    float64
	PowerUpDBM      float64
	FECErrors       int64
	CRCErrors       int64
	ATUCCRCErrors   int64
	ATUCFECErrors   int64
	HECErrors       int64
	ATUCHECErrors   int64
	ErroredSecs     int64
	SeverelyErrSecs int64
	LinkRetrains    int64
}

// ParseDSLInfo parses WANDSLInterfaceConfig:1 GetInfo or X_AVM-DE_GetDSLInfo output.
// Noise margin, attenuation, and transmit power integers are divided by 10.0.
func ParseDSLInfo(fields map[string]string) DSLInfo {
	info := DSLInfo{
		Enabled:        parseBool(fields["NewEnable"]),
		Status:         fields["NewStatus"],
		ModulationType: fields["NewModulationType"],
		CurrentProfile: fields["NewCurrentProfile"],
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

// MeshNode represents a node in the FRITZ!Mesh graph.
type MeshNode struct {
	UID            string          `json:"uid"`
	DeviceName     string          `json:"device_name"`
	VendorClassID  string          `json:"device_vendor_class_id"`
	DeviceModel    string          `json:"device_model"`
	DeviceMAC      string          `json:"device_mac"`
	IsMeshed       bool            `json:"is_meshed"`
	MeshRole       string          `json:"mesh_role"`
	NodeInterfaces []MeshInterface `json:"node_interfaces"`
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
	AuthState      bool   `json:"auth_state"`
	Speed          int    `json:"speed"`
	SignalStrength int    `json:"signal_strength"`
}

// ParseWLANDeviceListXML decodes the XML payload returned by wlan_list.lua.
func ParseWLANDeviceListXML(data []byte) ([]WLANDevice, error) {
	var raw struct {
		Items []struct {
			Index          string `xml:"AssociatedDeviceIndex"`
			MACAddress     string `xml:"AssociatedDeviceMACAddress"`
			IPAddress      string `xml:"AssociatedDeviceIPAddress"`
			AuthState      string `xml:"AssociatedDeviceAuthState"`
			Speed          string `xml:"X_AVM-DE_Speed"`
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
			AuthState:      parseBool(it.AuthState),
			Speed:          parseInt(it.Speed),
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

// ParseCallListXML decodes the XML call history returned by calllist.lua.
func ParseCallListXML(data []byte) ([]CallEntry, error) {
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
		if t, err := time.ParseInLocation("02.01.06 15:04", dateStr, time.Local); err == nil {
			ts = t.Unix()
		} else if t, err := time.ParseInLocation("02.01.06 15:04:05", dateStr, time.Local); err == nil {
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
		if status == "" {
			status = "registered"
		}
		out = append(out, VoIPNumber{
			Number:   strings.TrimSpace(it.Number),
			Type:     strings.TrimSpace(it.Type),
			Provider: prov,
			Status:   status,
		})
	}
	return out, nil
}

// VoIPClient represents a registered IP phone/VoIP client.
type VoIPClient struct {
	Index           int    `json:"index"`
	Registrar       string `json:"registrar"`
	UserName        string `json:"username"`
	PhoneName       string `json:"phone_name"`
	OutGoingNumber  string `json:"outgoing_number"`
	ExternalAllowed bool   `json:"external_allowed"`
}

// ParseVoIPClientsXML parses NewX_AVM-DE_ClientList XML from X_VoIP:1#X_AVM-DE_GetClients.
func ParseVoIPClientsXML(rawXML string) ([]VoIPClient, error) {
	if strings.TrimSpace(rawXML) == "" {
		return []VoIPClient{}, nil
	}
	var raw struct {
		Items []struct {
			Index           string `xml:"X_AVM-DE_ClientIndex"`
			Registrar       string `xml:"X_AVM-DE_ClientRegistrar"`
			UserName        string `xml:"X_AVM-DE_ClientUsername"`
			PhoneName       string `xml:"X_AVM-DE_PhoneName"`
			OutGoingNumber  string `xml:"X_AVM-DE_OutGoingNumber"`
			ExternalAllowed string `xml:"X_AVM-DE_ExternalRegistration"`
		} `xml:"Item"`
	}
	dec := NewXMLDecoder(strings.NewReader(rawXML))
	if err := dec.Decode(&raw); err != nil {
		return nil, err
	}
	out := make([]VoIPClient, 0, len(raw.Items))
	for _, it := range raw.Items {
		out = append(out, VoIPClient{
			Index:           parseInt(it.Index),
			Registrar:       strings.TrimSpace(it.Registrar),
			UserName:        strings.TrimSpace(it.UserName),
			PhoneName:       strings.TrimSpace(it.PhoneName),
			OutGoingNumber:  strings.TrimSpace(it.OutGoingNumber),
			ExternalAllowed: parseBool(it.ExternalAllowed),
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
	AIN         string   `json:"ain"`
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	ProductName string   `json:"product_name,omitempty"`
	Present     bool     `json:"present"`
	SwitchState string   `json:"switch_state,omitempty"`
	PowerW      *float64 `json:"power_w"`
	EnergyKWh   *float64 `json:"energy_kwh"`
	TempC       *float64 `json:"temp_c"`
	TargetTempC *float64 `json:"target_temp_c"`
	HKRState    string   `json:"hkr_state,omitempty"`
}

// ParseHomeautoDevice parses X_AVM-DE_Homeauto:1#GetGenericDeviceInfos fields.
// Scaling:
//   - Multimeter power: integer / 100.0 (W; FRITZ!Box TR-064 reports 0.01 W units)
//   - Multimeter energy: integer / 1000.0 (kWh; Wh -> kWh)
//   - Temperature: integer / 10.0 (°C)
//   - HKR target temp: 16..56 -> / 2.0 (°C), 253 -> OFF, 254 -> ON
func ParseHomeautoDevice(fields map[string]string) HomeautoDevice {
	dev := HomeautoDevice{
		AIN:         strings.TrimSpace(fields["NewAIN"]),
		Name:        strings.TrimSpace(fields["NewDeviceName"]),
		ProductName: strings.TrimSpace(fields["NewProductName"]),
		Present:     strings.EqualFold(strings.TrimSpace(fields["NewPresent"]), "CONNECTED") || parseBool(fields["NewPresent"]),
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
		st := strings.ToLower(strings.TrimSpace(fields["NewSwitchState"]))
		switch st {
		case "on", "off":
			dev.SwitchState = st
		default:
			dev.SwitchState = st
		}
	}

	if mmEnabled {
		if raw := strings.TrimSpace(fields["NewMultimeterPower"]); raw != "" && raw != "0" {
			v := float64(parseInt64(raw)) / 100.0
			dev.PowerW = &v
		} else if raw == "0" {
			v := 0.0
			dev.PowerW = &v
		}
		if raw := strings.TrimSpace(fields["NewMultimeterEnergy"]); raw != "" {
			v := float64(parseInt64(raw)) / 1000.0
			dev.EnergyKWh = &v
		}
	}

	if tempEnabled {
		if raw := strings.TrimSpace(fields["NewTemperatureCelsius"]); raw != "" {
			v := float64(parseInt64(raw)) / 10.0
			dev.TempC = &v
		}
	}

	if hkrEnabled {
		if dev.TempC == nil {
			if raw := strings.TrimSpace(fields["NewHkrIsTemperature"]); raw != "" {
				n := parseInt(raw)
				if n >= 16 && n <= 56 {
					v := float64(n) / 2.0
					dev.TempC = &v
				}
			}
		}
		if raw := strings.TrimSpace(fields["NewHkrSetTemperature"]); raw != "" {
			n := parseInt(raw)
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
	}

	return dev
}

// DeviceLogEntry represents a single parsed line from DeviceInfo:1#GetDeviceLog.
type DeviceLogEntry struct {
	RawTime   string
	Timestamp int64
	Category  string
	Message   string
}

// ParseDeviceLog parses FRITZ!Box DeviceLog lines ("DD.MM.YY HH:MM:SS <message>")
// and classifies each message into internet, wifi, telephony, usb, or system.
func ParseDeviceLog(raw string) []DeviceLogEntry {
	lines := strings.Split(raw, "\n")
	out := make([]DeviceLogEntry, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if len(line) < 18 {
			continue
		}
		rawTime := line[:17]
		t, err := time.ParseInLocation("02.01.06 15:04:05", rawTime, time.Local)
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
	switch {
	case containsAny(low, "wlan", "wi-fi", "wifi", "repeater", "mesh", "funkkanal", "radarerkennung", "radar", "anmeldung", "abmeldung", "wireless"):
		// Distinguish Wi-Fi registration from VPN/GUI user logins.
		if containsAny(low, "anmeldung", "abmeldung") && !containsAny(low, "wlan", "wi-fi", "wifi", "ghz", "mac", "station") {
			return "system"
		}
		return "wifi"
	case containsAny(low, "telefon", "telephony", "voip", "dect", "sip", "rufnummer", "anruf", "fax", "anrufbeantworter", "internettelefonie", "call"):
		return "telephony"
	case containsAny(low, "internet", "dsl", "pppoe", "ipv6", "ipv4", "präfix", "prefix", "dns", "vpn", "wireguard", "ipsec", "myfritz", "dyndns", "ddns", "verbindung getrennt", "verbindung hergestellt", "synchronisierung", "breitband", "fiber", "glasfaser", "kabel"):
		return "internet"
	case containsAny(low, "usb", "nas", "speicher", "storage", "festplatte", "flash", "smb", "ftp"):
		return "usb"
	default:
		return "system"
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
