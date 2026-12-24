package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

func (s *Server) loadJSONSnapshot(ctx context.Context, key string, dst any) bool {
	raw, _, ok, err := s.store.LoadSnapshot(ctx, key)
	if err != nil || !ok || len(raw) == 0 {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().Unix()

	var dev fritz.DeviceSnapshot
	s.loadJSONSnapshot(ctx, "device", &dev)

	var wan collector.WANSnapshot
	s.loadJSONSnapshot(ctx, "wan", &wan)

	latestTraffic, _ := s.store.GetLatestTraffic(ctx)
	rx24h, tx24h, _ := s.store.GetVolume24h(ctx, now)

	trafficObj := map[string]any{
		"ts":                 int64(0),
		"down_bps":           int64(0),
		"up_bps":             int64(0),
		"mc_bps":             int64(0),
		"volume_24h_rx_bytes": rx24h,
		"volume_24h_tx_bytes": tx24h,
		"qos": map[string][]int64{
			"ds": {0, 0, 0, 0},
			"us": {0, 0, 0, 0},
		},
	}
	if latestTraffic != nil {
		qos := []int64{
			latestTraffic.PrioRealtimeBPS,
			latestTraffic.PrioHighBPS,
			latestTraffic.PrioDefaultBPS,
			latestTraffic.PrioLowBPS,
		}
		trafficObj["ts"] = latestTraffic.TS
		trafficObj["down_bps"] = latestTraffic.DownBPS
		trafficObj["up_bps"] = latestTraffic.UpBPS
		trafficObj["mc_bps"] = latestTraffic.MCBPS
		trafficObj["qos"] = map[string][]int64{
			"ds": qos,
			"us": qos,
		}
	}

	var hosts []collector.EnrichedHost
	s.loadJSONSnapshot(ctx, "hosts", &hosts)
	var cTotal, cLAN, c24, c5, c6, cGuest, cVPN int
	for _, h := range hosts {
		if !h.Active {
			continue
		}
		cTotal++
		switch {
		case h.VPN:
			cVPN++
		case h.Guest:
			cGuest++
		case strings.EqualFold(h.Interface, "LAN"):
			cLAN++
		case strings.Contains(h.Band, "6"):
			c6++
		case strings.Contains(h.Band, "5"):
			c5++
		case strings.Contains(h.Band, "2.4"):
			c24++
		default:
			cLAN++
		}
	}

	var dslMeta struct {
		Available bool `json:"available"`
	}
	dslAvail := s.loadJSONSnapshot(ctx, "dsl", &dslMeta) && dslMeta.Available
	latestDSL, _ := s.store.GetLatestDSL(ctx)
	dslObj := map[string]any{
		"available":      dslAvail,
		"down_sync_kbps": int64(0),
		"up_sync_kbps":   int64(0),
		"snr_down_db":    float64(0),
		"snr_up_db":      float64(0),
	}
	if latestDSL != nil && dslAvail {
		dslObj["down_sync_kbps"] = latestDSL.DownCurrKBPS
		dslObj["up_sync_kbps"] = latestDSL.UpCurrKBPS
		dslObj["snr_down_db"] = latestDSL.SNRDownDB
		dslObj["snr_up_db"] = latestDSL.SNRUpDB
	}

	latestRes, _ := s.store.GetLatestResource(ctx)
	sysObj := map[string]any{
		"available":   latestRes != nil,
		"cpu_percent": nil,
		"ram_percent": nil,
		"temp_c":      nil,
	}
	if latestRes != nil {
		sysObj["cpu_percent"] = latestRes.CPUPct
		sysObj["ram_percent"] = latestRes.RAMStrictPct
		sysObj["temp_c"] = latestRes.CPUTempC
	}

	var wlan collector.WLANSnapshot
	s.loadJSONSnapshot(ctx, "wlan", &wlan)
	wifiSummary := make([]map[string]any, 0, len(wlan.Radios))
	for _, rad := range wlan.Radios {
		band := rad.Band
		if rad.IsGuest {
			band = "Guest"
		}
		wifiSummary = append(wifiSummary, map[string]any{
			"band":    band,
			"enabled": rad.Enabled,
			"channel": rad.Channel,
			"clients": rad.ClientCount,
		})
	}

	recentLogs, _, _ := s.store.QueryDeviceLogs(ctx, "all", "", 8, 0)
	recentEvents := make([]map[string]any, 0, len(recentLogs))
	for _, l := range recentLogs {
		recentEvents = append(recentEvents, map[string]any{
			"ts":       l.TS,
			"category": l.Category,
			"message":  l.Message,
		})
	}

	wanEvents, _ := s.store.GetRecentWANEvents(ctx, 8)
	if wanEvents == nil {
		wanEvents = []store.WANEvent{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"device": map[string]any{
			"model":            dev.Model,
			"fritz_os":         dev.FritzOS,
			"update_available": dev.UpdateAvailable,
			"uptime_seconds":   dev.UptimeSeconds,
		},
		"internet": map[string]any{
			"status":         wan.Status,
			"provider":       wan.Provider,
			"uptime_seconds": wan.UptimeSeconds,
			"ipv4":           wan.IPv4,
			"ipv6_prefix":    wan.IPv6Prefix,
		},
		"traffic": trafficObj,
		"clients": map[string]int{
			"total":   cTotal,
			"lan":     cLAN,
			"wifi_24": c24,
			"wifi_5":  c5,
			"wifi_6":  c6,
			"guest":   cGuest,
			"vpn":     cVPN,
		},
		"dsl":                dslObj,
		"system":             sysObj,
		"wifi_summary":       wifiSummary,
		"recent_events":      recentEvents,
		"recent_wan_changes": wanEvents,
	})
}

func (s *Server) handleInternet(w http.ResponseWriter, r *http.Request) {
	rng, span, ok := parseRangeParam(r.URL.Query().Get("range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid range parameter", "invalid_range")
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()
	from := now - span

	series, res, err := s.store.QueryTrafficSeries(ctx, from, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query traffic series", "internal_error")
		return
	}
	if series == nil {
		series = []store.TrafficPoint{}
	}
	daily, err := s.store.QueryDailyVolume(ctx, from, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query daily volume", "internal_error")
		return
	}
	if daily == nil {
		daily = []store.DailyVolume{}
	}
	wanHistory, _ := s.store.GetRecentWANEvents(ctx, 50)
	if wanHistory == nil {
		wanHistory = []store.WANEvent{}
	}

	var wan collector.WANSnapshot
	s.loadJSONSnapshot(ctx, "wan", &wan)
	if wan.DNSIPv4 == nil {
		wan.DNSIPv4 = []string{}
	}
	if wan.DNSIPv6 == nil {
		wan.DNSIPv6 = []string{}
	}
	if wan.PortMappings == nil {
		wan.PortMappings = []fritz.PortMapping{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"range":        rng,
		"resolution":   res,
		"series":       series,
		"daily_volume": daily,
		"addressing": map[string]any{
			"ipv4":                  wan.IPv4,
			"gateway":               wan.Gateway,
			"dns_ipv4":              wan.DNSIPv4,
			"ipv6":                  wan.IPv6,
			"ipv6_prefix":           wan.IPv6Prefix,
			"dns_ipv6":              wan.DNSIPv6,
			"ipv6_firewall_enabled": wan.IPv6FirewallEnabled,
			"ddns": map[string]any{
				"enabled":  wan.DDNSEnabled,
				"provider": wan.DDNSProvider,
				"domain":   wan.DDNSDomain,
				"status":   wan.DDNSStatus,
			},
			"myfritz": map[string]any{
				"enabled": wan.MyFritzEnabled,
				"state":   wan.MyFritzState,
			},
		},
		"port_mappings": wan.PortMappings,
		"wan_history":   wanHistory,
	})
}

func (s *Server) handleDSL(w http.ResponseWriter, r *http.Request) {
	rng, span, ok := parseRangeParam(r.URL.Query().Get("range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid range parameter", "invalid_range")
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()

	var dslMeta struct {
		Available bool `json:"available"`
	}
	avail := s.loadJSONSnapshot(ctx, "dsl", &dslMeta) && dslMeta.Available
	if s.collector != nil && s.collector.DSLAvailable() {
		avail = true
	}

	latest, _ := s.store.GetLatestDSL(ctx)
	series, err := s.store.QueryDSLSeries(ctx, now-span, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query DSL series", "internal_error")
		return
	}
	if series == nil {
		series = []store.DSLSample{}
	}

	current := map[string]any{
		"down_sync_kbps":      int64(0),
		"up_sync_kbps":        int64(0),
		"down_max_kbps":       int64(0),
		"up_max_kbps":         int64(0),
		"snr_down_db":         float64(0),
		"snr_up_db":           float64(0),
		"attenuation_down_db": float64(0),
		"attenuation_up_db":   float64(0),
		"crc_down":            int64(0),
		"crc_up":              int64(0),
		"fec_down":            int64(0),
		"fec_up":              int64(0),
		"hec_down":            int64(0),
		"hec_up":              int64(0),
		"es_down":             int64(0),
		"ses_down":            int64(0),
		"retrains":            int64(0),
	}
	if latest != nil {
		current["down_sync_kbps"] = latest.DownCurrKBPS
		current["up_sync_kbps"] = latest.UpCurrKBPS
		current["down_max_kbps"] = latest.DownMaxKBPS
		current["up_max_kbps"] = latest.UpMaxKBPS
		current["snr_down_db"] = latest.SNRDownDB
		current["snr_up_db"] = latest.SNRUpDB
		current["attenuation_down_db"] = latest.AttnDownDB
		current["attenuation_up_db"] = latest.AttnUpDB
		current["crc_down"] = latest.CRCErrors
		current["fec_down"] = latest.FECErrors
		current["hec_down"] = latest.HECErrors
		current["es_down"] = latest.ESErrors
		current["ses_down"] = latest.SESErrors
		current["retrains"] = latest.Retrains
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"available": avail,
		"range":     rng,
		"current":   current,
		"series":    series,
	})
}

func (s *Server) handleNetwork(w http.ResponseWriter, r *http.Request) {
	rng, span, ok := parseRangeParam(r.URL.Query().Get("range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid range parameter", "invalid_range")
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()

	topo := collector.MeshTopology{
		Available: false,
		Nodes:     []collector.TopologyNode{},
		Links:     []collector.TopologyLink{},
	}
	s.loadJSONSnapshot(ctx, "mesh", &topo)
	if topo.Nodes == nil {
		topo.Nodes = []collector.TopologyNode{}
	}
	if topo.Links == nil {
		topo.Links = []collector.TopologyLink{}
	}

	presence, err := s.store.QueryPresenceSeries(ctx, now-span, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query presence series", "internal_error")
		return
	}
	if presence == nil {
		presence = []store.ClientPresenceSample{}
	}

	var ld collector.LANDHCPSnapshot
	s.loadJSONSnapshot(ctx, "lan_dhcp", &ld)
	if ld.Ports == nil {
		ld.Ports = []collector.LANPort{}
	}

	hosts := []collector.EnrichedHost{}
	s.loadJSONSnapshot(ctx, "hosts", &hosts)
	if hosts == nil {
		hosts = []collector.EnrichedHost{}
	}

	transitions, _ := s.store.GetRecentClientEvents(ctx, 50)
	if transitions == nil {
		transitions = []store.ClientEvent{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"range":           rng,
		"topology":        topo,
		"presence_series": presence,
		"lan": map[string]any{
			"ports":     ld.Ports,
			"bytes_rx":  ld.BytesRX,
			"bytes_tx":  ld.BytesTX,
			"errors_rx": ld.ErrorsRX,
			"errors_tx": ld.ErrorsTX,
		},
		"dhcp": map[string]any{
			"enabled":     ld.DHCPEnable,
			"min_ip":      ld.MinIP,
			"max_ip":      ld.MaxIP,
			"subnet_mask": ld.SubnetMask,
			"gateway":     ld.Gateway,
			"domain":      ld.Domain,
		},
		"hosts":       hosts,
		"transitions": transitions,
	})
}

func (s *Server) handleWiFi(w http.ResponseWriter, r *http.Request) {
	rng, span, ok := parseRangeParam(r.URL.Query().Get("range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid range parameter", "invalid_range")
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()

	wlan := collector.WLANSnapshot{
		Radios:   []fritz.WLANRadio{},
		Stations: []collector.StationSnapshot{},
	}
	s.loadJSONSnapshot(ctx, "wlan", &wlan)
	if wlan.Radios == nil {
		wlan.Radios = []fritz.WLANRadio{}
	}
	if wlan.Stations == nil {
		wlan.Stations = []collector.StationSnapshot{}
	}
	// Strip nested Stations from radio objects to match contract cleanly.
	radiosOut := make([]map[string]any, 0, len(wlan.Radios))
	for _, rad := range wlan.Radios {
		band := rad.Band
		if rad.IsGuest {
			band = "Guest"
		}
		radiosOut = append(radiosOut, map[string]any{
			"id":            rad.ID,
			"band":          band,
			"enabled":       rad.Enabled,
			"ssid":          rad.SSID,
			"bssid":         rad.BSSID,
			"channel":       rad.Channel,
			"auto_channel":  rad.AutoChannel,
			"standard":      rad.Standard,
			"security":      rad.Security,
			"width_mhz":     rad.WidthMHz,
			"night_control": rad.NightControl,
			"tx_packets":    rad.TXPackets,
			"rx_packets":    rad.RXPackets,
			"tx_errors":     rad.TXErrors,
			"rx_errors":     rad.RXErrors,
			"client_count":  rad.ClientCount,
		})
	}

	assocSeries, err := s.store.QueryWLANAssociationsSeries(ctx, now-span, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query WLAN associations", "internal_error")
		return
	}
	if assocSeries == nil {
		assocSeries = []store.WLANAssociationPoint{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"range":               rng,
		"radios":              radiosOut,
		"stations":            wlan.Stations,
		"associations_series": assocSeries,
	})
}

func (s *Server) handleSystem(w http.ResponseWriter, r *http.Request) {
	rng, span, ok := parseRangeParam(r.URL.Query().Get("range"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid range parameter", "invalid_range")
		return
	}
	ctx := r.Context()
	now := time.Now().Unix()

	var dev fritz.DeviceSnapshot
	s.loadJSONSnapshot(ctx, "device", &dev)

	collectors := []collector.TierHealth{}
	if s.collector != nil {
		collectors = s.collector.Health()
	}

	series, err := s.store.QueryResourceSeries(ctx, now-span, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query resource series", "internal_error")
		return
	}
	if series == nil {
		series = []store.BoxResourceSample{}
	}
	resAvail := len(series) > 0
	if s.collector != nil && s.collector.EcoStatAvailable() {
		resAvail = true
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"range": rng,
		"device": map[string]any{
			"model":            dev.Model,
			"hardware_rev":     dev.HardwareRev,
			"fritz_os":         dev.FritzOS,
			"update_available": dev.UpdateAvailable,
			"uptime_seconds":   dev.UptimeSeconds,
		},
		"time": map[string]any{
			"local_time": dev.LocalTime,
			"timezone":   dev.Timezone,
			"ntp_server": dev.NTPServer,
		},
		"storage": map[string]any{
			"nas_enabled": dev.NASEnabled,
			"devices":     []map[string]any{},
		},
		"collectors": collectors,
		"resources": map[string]any{
			"available": resAvail,
			"series":    series,
		},
	})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cat := strings.ToLower(strings.TrimSpace(q.Get("category")))
	if cat == "" {
		cat = "all"
	}
	switch cat {
	case "all", "internet", "system", "wifi", "telephony", "usb":
	default:
		writeError(w, http.StatusBadRequest, "invalid category parameter", "invalid_category")
		return
	}

	limit := 100
	if rawLim := strings.TrimSpace(q.Get("limit")); rawLim != "" {
		n, err := strconv.Atoi(rawLim)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "invalid limit parameter", "invalid_limit")
			return
		}
		if n > 500 {
			n = 500
		}
		limit = n
	}

	offset := 0
	if rawOff := strings.TrimSpace(q.Get("offset")); rawOff != "" {
		n, err := strconv.Atoi(rawOff)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "invalid offset parameter", "invalid_offset")
			return
		}
		offset = n
	}

	entries, total, err := s.store.QueryDeviceLogs(r.Context(), cat, q.Get("q"), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query device logs", "internal_error")
		return
	}
	if entries == nil {
		entries = []store.DeviceLogRow{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total":   total,
		"limit":   limit,
		"offset":  offset,
		"entries": entries,
	})
}

func (s *Server) handleTelephony(w http.ResponseWriter, r *http.Request) {
	var tel fritz.TelephonySnapshot
	s.loadJSONSnapshot(r.Context(), "telephony", &tel)

	numbers := make([]map[string]any, 0, len(tel.Numbers))
	for _, n := range tel.Numbers {
		numbers = append(numbers, map[string]any{
			"number":   n.Number,
			"provider": n.Provider,
			"status":   n.Status,
		})
	}
	handsets := tel.DECTHandsets
	if handsets == nil {
		handsets = []fritz.DECTHandset{}
	}
	tams := make([]map[string]any, 0, len(tel.TAM))
	for _, t := range tel.TAM {
		tams = append(tams, map[string]any{
			"index":    t.Index,
			"name":     t.Name,
			"enabled":  t.Enabled,
			"messages": t.Messages,
		})
	}
	calls := make([]map[string]any, 0, len(tel.Calls))
	for _, c := range tel.Calls {
		callType := "in"
		number := c.Caller
		switch c.Type {
		case 2, 10:
			callType = "missed"
		case 3, 11:
			callType = "out"
			number = c.Called
			if number == "" {
				number = c.CalledNumber
			}
		}
		calls = append(calls, map[string]any{
			"id":       c.ID,
			"type":     callType,
			"ts":       c.Timestamp,
			"name":     c.Name,
			"number":   number,
			"duration": c.Duration,
			"device":   c.Device,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"available":     tel.Available,
		"numbers":       numbers,
		"dect_handsets": handsets,
		"tam":           tams,
		"calls":         calls,
	})
}

func (s *Server) handleSmartHome(w http.ResponseWriter, r *http.Request) {
	sh := collector.SmartHomeSnapshot{
		Available: false,
		Devices:   []fritz.HomeautoDevice{},
	}
	s.loadJSONSnapshot(r.Context(), "smarthome", &sh)
	if sh.Devices == nil {
		sh.Devices = []fritz.HomeautoDevice{}
	}

	devices := make([]map[string]any, 0, len(sh.Devices))
	for _, d := range sh.Devices {
		devices = append(devices, map[string]any{
			"ain":           d.AIN,
			"name":          d.Name,
			"type":          d.Type,
			"present":       d.Present,
			"switch_state":  d.SwitchState,
			"power_w":       d.PowerW,
			"energy_kwh":    d.EnergyKWh,
			"temp_c":        d.TempC,
			"target_temp_c": d.TargetTempC,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"available": sh.Available,
		"devices":   devices,
	})
}
