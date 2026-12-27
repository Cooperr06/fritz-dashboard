package api

import (
	"net/http"
	"net/netip"
	"strings"
	"time"

	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

type enrichedPortMapping struct {
	fritz.PortMapping
	DeviceMAC  string `json:"device_mac,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
}

func sanitizeWANSnapshot(wan *collector.WANSnapshot) {
	parseAddr := func(raw string) (netip.Addr, bool) {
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

	origIPv4 := wan.IPv4
	origIPv6 := wan.IPv6

	wan.IPv4 = ""
	wan.IPv6 = ""
	if addr, ok := parseAddr(origIPv4); ok {
		if addr.Is4() {
			wan.IPv4 = addr.String()
		} else if addr.Is6() {
			wan.IPv6 = addr.String()
		}
	}
	if addr, ok := parseAddr(origIPv6); ok {
		if addr.Is6() {
			wan.IPv6 = addr.String()
		} else if addr.Is4() && wan.IPv4 == "" {
			wan.IPv4 = addr.String()
		}
	}

	if gw, ok := parseAddr(wan.Gateway); ok && gw.Is4() {
		wan.Gateway = gw.String()
	} else {
		wan.Gateway = ""
	}

	appendUnique := func(dst []string, val string) []string {
		for _, existing := range dst {
			if existing == val {
				return dst
			}
		}
		return append(dst, val)
	}

	clean4 := []string{}
	clean6 := []string{}
	for _, list := range [][]string{wan.DNSIPv4, wan.DNSIPv6} {
		for _, entry := range list {
			for _, part := range strings.Split(entry, ",") {
				addr, ok := parseAddr(part)
				if !ok {
					continue
				}
				if addr.Is4() {
					clean4 = appendUnique(clean4, addr.String())
				} else if addr.Is6() {
					clean6 = appendUnique(clean6, addr.String())
				}
			}
		}
	}
	wan.DNSIPv4 = clean4
	wan.DNSIPv6 = clean6
	if wan.PortMappings == nil {
		wan.PortMappings = []fritz.PortMapping{}
	}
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
	wanHistory, err := s.store.GetWANEventsSince(ctx, from, 50)
	if err != nil {
		s.log.Warn("failed to query wan events", "err", err)
		writeError(w, http.StatusInternalServerError, "failed to query wan history", "internal_error")
		return
	}

	var wan collector.WANSnapshot
	s.loadJSONSnapshot(ctx, "wan", &wan)
	sanitizeWANSnapshot(&wan)

	var hosts []collector.EnrichedHost
	s.loadJSONSnapshot(ctx, "hosts", &hosts)
	type hostRef struct {
		mac    string
		name   string
		active bool
	}
	hostByIP := make(map[string]hostRef, len(hosts))
	for _, h := range hosts {
		ip := strings.ToLower(strings.TrimSpace(h.IP))
		if ip == "" {
			continue
		}
		if existing, ok := hostByIP[ip]; ok && existing.active && !h.Active {
			continue
		}
		hostByIP[ip] = hostRef{mac: h.MAC, name: h.Name, active: h.Active}
	}

	portMappings := make([]enrichedPortMapping, 0, len(wan.PortMappings))
	for _, pm := range wan.PortMappings {
		epm := enrichedPortMapping{PortMapping: pm}
		if ip := strings.ToLower(strings.TrimSpace(pm.InternalClient)); ip != "" {
			if ref, ok := hostByIP[ip]; ok {
				epm.DeviceMAC = ref.mac
				epm.DeviceName = ref.name
			}
		}
		portMappings = append(portMappings, epm)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"range":        rng,
		"resolution":   res,
		"series":       series,
		"daily_volume": daily,
		"addressing": map[string]any{
			"connection_type":              wan.ConnectionType,
			"access_type":                  wan.AccessType,
			"physical_link_status":         wan.PhysicalLinkStatus,
			"last_connection_error":        wan.LastConnectionError,
			"nat_enabled":                  wan.NATEnabled,
			"dslite_active":                wan.DSLiteActive,
			"ipv4":                         wan.IPv4,
			"gateway":                      wan.Gateway,
			"dns_ipv4":                     wan.DNSIPv4,
			"ipv6":                         wan.IPv6,
			"ipv6_status":                  wan.IPv6Status,
			"ipv6_uptime_seconds":          wan.IPv6UptimeSeconds,
			"ipv6_prefix":                  wan.IPv6Prefix,
			"dns_ipv6":                     wan.DNSIPv6,
			"ipv6_firewall_enabled":        wan.IPv6FirewallEnabled,
			"ipv6_inbound_pinhole_allowed": wan.IPv6InboundPinholeAllowed,
			"ddns": map[string]any{
				"enabled":     wan.DDNSEnabled,
				"provider":    wan.DDNSProvider,
				"domain":      wan.DDNSDomain,
				"status":      wan.DDNSStatus,
				"status_ipv4": wan.DDNSStatusIPv4,
				"status_ipv6": wan.DDNSStatusIPv6,
				"mode":        wan.DDNSMode,
			},
			"myfritz": map[string]any{
				"enabled":           wan.MyFritzEnabled,
				"state":             wan.MyFritzState,
				"dyndns_name":       wan.MyFritzDynDNSName,
				"device_registered": wan.MyFritzRegistered,
			},
			"remote_access": map[string]any{
				"enabled":              wan.RemoteAccessEnabled,
				"port":                 wan.RemoteAccessPort,
				"lets_encrypt_enabled": wan.LetsEncryptEnabled,
				"lets_encrypt_state":   wan.LetsEncryptState,
			},
			"fallback_protection": map[string]any{
				"mode":             wan.FallbackMode,
				"active":           wan.FallbackActive,
				"primary_access":   wan.FallbackPrimary,
				"secondary_access": wan.FallbackSecondary,
			},
		},
		"port_mappings": portMappings,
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

	avail, dslMeta := s.dslAvailability(ctx)
	var dslExtra struct {
		Status           string   `json:"status"`
		Modulation       string   `json:"modulation"`
		Profile          string   `json:"profile"`
		DataPath         string   `json:"data_path"`
		PowerDownDBM     *float64 `json:"power_down_dbm"`
		PowerUpDBM       *float64 `json:"power_up_dbm"`
		ATURVendor       string   `json:"atur_vendor"`
		ATURCountry      string   `json:"atur_country"`
		DiagnoseState    string   `json:"diagnose_state"`
		CableNokDistance *int     `json:"cable_nok_distance"`
	}
	s.loadJSONSnapshot(ctx, "dsl", &dslExtra)

	latest, err := s.store.GetLatestDSL(ctx)
	if err != nil {
		s.log.Warn("failed to query latest DSL sample", "err", err)
	}
	series, err := s.store.QueryDSLSeries(ctx, now-span, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query DSL series", "internal_error")
		return
	}
	if series == nil {
		series = []store.DSLSample{}
	}

	powerDownDBM := float64(0)
	powerUpDBM := float64(0)
	if dslExtra.PowerDownDBM != nil {
		powerDownDBM = *dslExtra.PowerDownDBM
	}
	if dslExtra.PowerUpDBM != nil {
		powerUpDBM = *dslExtra.PowerUpDBM
	}

	current := map[string]any{
		"status":              dslExtra.Status,
		"modulation":          dslExtra.Modulation,
		"profile":             dslExtra.Profile,
		"data_path":           dslExtra.DataPath,
		"power_down_dbm":      powerDownDBM,
		"power_up_dbm":        powerUpDBM,
		"atur_vendor":         dslExtra.ATURVendor,
		"atur_country":        dslExtra.ATURCountry,
		"diagnose_state":      dslExtra.DiagnoseState,
		"cable_nok_distance":  dslExtra.CableNokDistance,
		"down_sync_kbps":      int64(0),
		"up_sync_kbps":        int64(0),
		"down_max_kbps":       int64(0),
		"up_max_kbps":         int64(0),
		"snr_down_db":         float64(0),
		"snr_up_db":           float64(0),
		"attenuation_down_db": float64(0),
		"attenuation_up_db":   float64(0),
		"crc_down":            int64(0),
		"crc_up":              dslMeta.CRCUp,
		"fec_down":            int64(0),
		"fec_up":              dslMeta.FECUp,
		"hec_down":            int64(0),
		"hec_up":              dslMeta.HECUp,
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
		if dslExtra.PowerDownDBM == nil {
			current["power_down_dbm"] = latest.PowerDownDBM
		}
		if dslExtra.PowerUpDBM == nil {
			current["power_up_dbm"] = latest.PowerUpDBM
		}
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
