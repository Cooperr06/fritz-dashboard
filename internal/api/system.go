package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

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
	latestRes, err := s.store.GetLatestResource(ctx)
	if err != nil {
		s.log.Warn("failed to query latest resource sample", "err", err)
	}
	resAvail := s.ecoStatAvailable(latestRes, len(series) > 0, now)

	writeJSON(w, http.StatusOK, map[string]any{
		"range": rng,
		"device": map[string]any{
			"model":             dev.Model,
			"manufacturer":      dev.Manufacturer,
			"hardware_rev":      dev.HardwareRev,
			"fritz_os":          dev.FritzOS,
			"update_available":  dev.UpdateAvailable,
			"available_version": dev.AvailableVersion,
			"update_state":      dev.UpdateState,
			"auto_update_mode":  dev.AutoUpdateMode,
			"build_type":        dev.BuildType,
			"last_fw_version":   dev.LastFWVersion,
			"uptime_seconds":    dev.UptimeSeconds,
		},
		"time": map[string]any{
			"local_time":            dev.LocalTime,
			"timezone":              dev.Timezone,
			"ntp_server":            dev.NTPServer,
			"ntp_server_2":          dev.NTPServer2,
			"daylight_savings_used": dev.DaylightSavingsUsed,
		},
		"storage": map[string]any{
			"nas_enabled":      dev.NASEnabled,
			"ftp_enabled":      dev.FTPEnabled,
			"ftp_status":       dev.FTPStatus,
			"smb_enabled":      dev.SMBEnabled,
			"ftp_wan_enabled":  dev.FTPWANEnabled,
			"ftp_wan_ssl_only": dev.FTPWANSSLOnly,
			"ftp_wan_port":     dev.FTPWANPort,
			"devices":          []map[string]any{},
		},
		"services": map[string]any{
			"upnp_enabled":           dev.Services.UPnPEnabled,
			"upnp_media_server":      dev.Services.UPnPMediaServer,
			"webdav_enabled":         dev.Services.WebDAVEnabled,
			"webdav_mountpoint":      dev.Services.WebDAVMountpoint,
			"two_factor_enabled":     dev.Services.TwoFactorEnabled,
			"remote_access_enabled":  dev.Services.RemoteAccessEnabled,
			"lets_encrypt_enabled":   dev.Services.LetsEncryptEnabled,
			"lets_encrypt_state":     dev.Services.LetsEncryptState,
			"tr069_upgrades_managed": dev.Services.TR069UpgradesManaged,
			"tr069_periodic_inform":  dev.Services.TR069PeriodicInform,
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

	sortBy := strings.ToLower(strings.TrimSpace(q.Get("sort_by")))
	if sortBy == "" {
		sortBy = "ts"
	}
	switch sortBy {
	case "ts", "category", "message":
	default:
		writeError(w, http.StatusBadRequest, "invalid sort_by parameter", "invalid_sort")
		return
	}

	sortDir := strings.ToLower(strings.TrimSpace(q.Get("sort_dir")))
	if sortDir == "" {
		sortDir = "desc"
	}
	switch sortDir {
	case "asc", "desc":
	default:
		writeError(w, http.StatusBadRequest, "invalid sort_dir parameter", "invalid_sort")
		return
	}

	entries, total, err := s.store.QueryDeviceLogsSorted(r.Context(), cat, q.Get("q"), sortBy, sortDir, limit, offset)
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
	clients := tel.Clients
	if clients == nil {
		clients = []fritz.VoIPClient{}
	}
	deflections := tel.Deflections
	if deflections == nil {
		deflections = []fritz.CallDeflection{}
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
		"clients":       clients,
		"deflections":   deflections,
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
			"ain":              d.AIN,
			"name":             d.Name,
			"type":             d.Type,
			"product_name":     d.ProductName,
			"firmware_version": d.FirmwareVersion,
			"manufacturer":     d.Manufacturer,
			"present":          d.Present,
			"switch_state":     d.SwitchState,
			"switch_mode":      d.SwitchMode,
			"switch_lock":      d.SwitchLock,
			"power_w":          d.PowerW,
			"energy_kwh":       d.EnergyKWh,
			"temp_c":           d.TempC,
			"target_temp_c":    d.TargetTempC,
			"comfort_temp_c":   d.ComfortTempC,
			"eco_temp_c":       d.EcoTempC,
			"hkr_state":        d.HKRState,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"available": sh.Available,
		"devices":   devices,
	})
}
