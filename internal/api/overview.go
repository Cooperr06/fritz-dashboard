package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

func (s *Server) loadJSONSnapshot(ctx context.Context, key string, dst any) bool {
	raw, _, ok, err := s.store.LoadSnapshot(ctx, key)
	if err != nil {
		s.log.Warn("failed to load snapshot", "key", key, "err", err)
		return false
	}
	if !ok || len(raw) == 0 {
		return false
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		s.log.Warn("failed to decode snapshot", "key", key, "err", err)
		return false
	}
	return true
}

type dslMetaPayload struct {
	Available bool  `json:"available"`
	CRCUp     int64 `json:"crc_up"`
	FECUp     int64 `json:"fec_up"`
	HECUp     int64 `json:"hec_up"`
}

func (s *Server) dslAvailability(ctx context.Context) (bool, dslMetaPayload) {
	var meta dslMetaPayload
	avail := s.loadJSONSnapshot(ctx, "dsl", &meta) && meta.Available
	if s.collector != nil && s.collector.DSLAvailable() {
		avail = true
	}
	return avail, meta
}

func (s *Server) ecoStatAvailable(latest *store.BoxResourceSample, hasSeries bool, now int64) bool {
	fresh := latest != nil && (now-latest.TS) <= 600
	if s.collector != nil {
		return s.collector.EcoStatAvailable() && (fresh || hasSeries)
	}
	return fresh || hasSeries
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().Unix()

	var dev fritz.DeviceSnapshot
	s.loadJSONSnapshot(ctx, "device", &dev)

	var wan collector.WANSnapshot
	s.loadJSONSnapshot(ctx, "wan", &wan)
	sanitizeWANSnapshot(&wan)

	latestTraffic, err := s.store.GetLatestTraffic(ctx)
	if err != nil {
		s.log.Warn("failed to query latest traffic", "err", err)
	}
	recentTraffic, err := s.store.GetRecentTrafficSamples(ctx, 60)
	if err != nil {
		s.log.Warn("failed to query recent traffic", "err", err)
	}
	rx24h, tx24h, err := s.store.GetVolume24h(ctx, now)
	if err != nil {
		s.log.Warn("failed to query 24h traffic volume", "err", err)
	}

	historyOut := make([]map[string]any, 0, len(recentTraffic))
	for _, sample := range recentTraffic {
		dsUnicast := sample.DownBPS - sample.MCBPS
		if dsUnicast < 0 {
			dsUnicast = 0
		}
		historyOut = append(historyOut, map[string]any{
			"ts":       sample.TS,
			"down_bps": sample.DownBPS,
			"up_bps":   sample.UpBPS,
			"mc_bps":   sample.MCBPS,
			"qos": map[string][]int64{
				"ds": {dsUnicast, sample.MCBPS},
				"us": {sample.PrioRealtimeBPS, sample.PrioHighBPS, sample.PrioDefaultBPS, sample.PrioLowBPS},
			},
		})
	}

	trafficObj := map[string]any{
		"ts":                  int64(0),
		"down_bps":            int64(0),
		"up_bps":              int64(0),
		"mc_bps":              int64(0),
		"volume_24h_rx_bytes": rx24h,
		"volume_24h_tx_bytes": tx24h,
		"qos": map[string][]int64{
			"ds": {0, 0},
			"us": {0, 0, 0, 0},
		},
		"history": historyOut,
	}
	if latestTraffic != nil {
		dsUnicast := latestTraffic.DownBPS - latestTraffic.MCBPS
		if dsUnicast < 0 {
			dsUnicast = 0
		}
		trafficObj["ts"] = latestTraffic.TS
		trafficObj["down_bps"] = latestTraffic.DownBPS
		trafficObj["up_bps"] = latestTraffic.UpBPS
		trafficObj["mc_bps"] = latestTraffic.MCBPS
		trafficObj["qos"] = map[string][]int64{
			"ds": {dsUnicast, latestTraffic.MCBPS},
			"us": {latestTraffic.PrioRealtimeBPS, latestTraffic.PrioHighBPS, latestTraffic.PrioDefaultBPS, latestTraffic.PrioLowBPS},
		}
	}

	var hosts []collector.EnrichedHost
	s.loadJSONSnapshot(ctx, "hosts", &hosts)
	var cTotal, cLAN, c24, c5, c6, cWifiOther, cGuest, cVPN, cOther int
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
		case strings.EqualFold(h.Interface, "Wi-Fi"):
			cWifiOther++
		default:
			cOther++
		}
	}

	dslAvail, _ := s.dslAvailability(ctx)
	latestDSL, err := s.store.GetLatestDSL(ctx)
	if err != nil {
		s.log.Warn("failed to query latest DSL sample", "err", err)
	}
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

	latestRes, err := s.store.GetLatestResource(ctx)
	if err != nil {
		s.log.Warn("failed to query latest resource sample", "err", err)
	}
	sysAvail := s.ecoStatAvailable(latestRes, false, now)
	sysObj := map[string]any{
		"available":   sysAvail,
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

	recentLogs, _, err := s.store.QueryDeviceLogsSorted(ctx, "all", "", "ts", "desc", 8, 0)
	if err != nil {
		s.log.Warn("failed to query recent device logs", "err", err)
	}
	recentEvents := make([]map[string]any, 0, len(recentLogs))
	for _, l := range recentLogs {
		recentEvents = append(recentEvents, map[string]any{
			"ts":       l.TS,
			"category": l.Category,
			"message":  l.Message,
		})
	}

	wanEvents, err := s.store.GetRecentWANEvents(ctx, 8)
	if err != nil {
		s.log.Warn("failed to query recent wan events", "err", err)
	}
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
			"total":      cTotal,
			"lan":        cLAN,
			"wifi_24":    c24,
			"wifi_5":     c5,
			"wifi_6":     c6,
			"wifi_other": cWifiOther,
			"guest":      cGuest,
			"vpn":        cVPN,
			"other":      cOther,
		},
		"dsl":                dslObj,
		"system":             sysObj,
		"wifi_summary":       wifiSummary,
		"recent_events":      recentEvents,
		"recent_wan_changes": wanEvents,
	})
}
