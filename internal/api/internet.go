package api

import (
	"net/http"
	"time"

	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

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

	avail, dslMeta := s.dslAvailability(ctx)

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
