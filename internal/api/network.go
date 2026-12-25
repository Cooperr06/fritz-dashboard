package api

import (
	"net/http"
	"strings"
	"time"

	"fritz-dashboard/internal/collector"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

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

	transitions, err := s.store.GetRecentClientEvents(ctx, 50)
	if err != nil {
		s.log.Warn("failed to query recent client events", "err", err)
	}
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

func (s *Server) handleNetworkDevice(w http.ResponseWriter, r *http.Request) {
	mac := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("mac")))
	if mac == "" {
		writeError(w, http.StatusBadRequest, "missing mac parameter", "invalid_mac")
		return
	}
	ctx := r.Context()

	var hosts []collector.EnrichedHost
	s.loadJSONSnapshot(ctx, "hosts", &hosts)
	var host *collector.EnrichedHost
	for i := range hosts {
		if strings.EqualFold(hosts[i].MAC, mac) {
			h := hosts[i]
			host = &h
			break
		}
	}

	var wlan collector.WLANSnapshot
	s.loadJSONSnapshot(ctx, "wlan", &wlan)
	var station *collector.StationSnapshot
	for i := range wlan.Stations {
		if strings.EqualFold(wlan.Stations[i].MAC, mac) {
			st := wlan.Stations[i]
			station = &st
			break
		}
	}

	var topo collector.MeshTopology
	s.loadJSONSnapshot(ctx, "mesh", &topo)
	nodeByID := make(map[string]collector.TopologyNode, len(topo.Nodes))
	var meshNode *collector.TopologyNode
	for i := range topo.Nodes {
		n := topo.Nodes[i]
		nodeByID[n.ID] = n
		if strings.EqualFold(n.MAC, mac) {
			cp := n
			meshNode = &cp
		}
	}

	transitions, err := s.store.GetClientEventsByMAC(ctx, mac, 50)
	if err != nil {
		s.log.Error("failed to query client events by mac", "mac", mac, "err", err)
		writeError(w, http.StatusInternalServerError, "failed to query device history", "internal_error")
		return
	}
	if transitions == nil {
		transitions = []store.ClientEvent{}
	}

	if host == nil && station == nil && meshNode == nil && len(transitions) == 0 {
		writeError(w, http.StatusNotFound, "device not found", "device_not_found")
		return
	}

	var wan collector.WANSnapshot
	s.loadJSONSnapshot(ctx, "wan", &wan)
	portMappings := make([]fritz.PortMapping, 0)
	if host != nil && host.IP != "" {
		for _, pm := range wan.PortMappings {
			if strings.EqualFold(strings.TrimSpace(pm.InternalClient), strings.TrimSpace(host.IP)) {
				portMappings = append(portMappings, pm)
			}
		}
	}

	meshObj := map[string]any{
		"in_mesh":  false,
		"node_id":  "",
		"name":     "",
		"ip":       "",
		"role":     "",
		"depth":    0,
		"parent":   nil,
		"link":     nil,
		"children": []map[string]any{},
	}
	if meshNode != nil {
		meshObj["in_mesh"] = true
		meshObj["node_id"] = meshNode.ID
		meshObj["name"] = meshNode.Name
		meshObj["ip"] = meshNode.IP
		meshObj["role"] = meshNode.Role
		meshObj["depth"] = meshNode.Depth
		children := make([]map[string]any, 0)
		for _, lnk := range topo.Links {
			if lnk.Target == meshNode.ID {
				if pNode, ok := nodeByID[lnk.Source]; ok {
					meshObj["parent"] = map[string]any{
						"id":   pNode.ID,
						"name": pNode.Name,
						"mac":  pNode.MAC,
						"ip":   pNode.IP,
						"role": pNode.Role,
					}
				}
				meshObj["link"] = map[string]any{
					"type":           lnk.Type,
					"band":           lnk.Band,
					"rx_mbps":        lnk.RXMbps,
					"tx_mbps":        lnk.TXMbps,
					"signal_percent": lnk.SignalPercent,
				}
			} else if lnk.Source == meshNode.ID {
				if cNode, ok := nodeByID[lnk.Target]; ok {
					children = append(children, map[string]any{
						"id":             cNode.ID,
						"name":           cNode.Name,
						"mac":            cNode.MAC,
						"ip":             cNode.IP,
						"type":           lnk.Type,
						"band":           lnk.Band,
						"rx_mbps":        lnk.RXMbps,
						"tx_mbps":        lnk.TXMbps,
						"signal_percent": lnk.SignalPercent,
					})
				}
			}
		}
		meshObj["children"] = children
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mac":           mac,
		"host":          host,
		"station":       station,
		"mesh":          meshObj,
		"port_mappings": portMappings,
		"transitions":   transitions,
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
