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

func traceMeshPath(nodeID string, nodeByID map[string]collector.TopologyNode, links []collector.TopologyLink) ([]map[string]any, int, int, int) {
	incomingByTarget := make(map[string]collector.TopologyLink, len(links))
	for _, lnk := range links {
		if _, exists := incomingByTarget[lnk.Target]; !exists {
			incomingByTarget[lnk.Target] = lnk
		}
	}
	return traceMeshPathIndexed(nodeID, nodeByID, incomingByTarget)
}

func traceMeshPathIndexed(nodeID string, nodeByID map[string]collector.TopologyNode, incomingByTarget map[string]collector.TopologyLink) ([]map[string]any, int, int, int) {
	const maxHops = 32
	rev := make([]map[string]any, 0)
	visited := make(map[string]struct{})
	var effRX, effTX int

	cur := nodeID
	for len(rev) < maxHops {
		visited[cur] = struct{}{}
		lnk, ok := incomingByTarget[cur]
		if !ok {
			break
		}
		if _, seen := visited[lnk.Source]; seen {
			break
		}
		fromNode, okFrom := nodeByID[lnk.Source]
		toNode, okTo := nodeByID[cur]
		if !okFrom || !okTo {
			break
		}
		rev = append(rev, map[string]any{
			"from": map[string]any{
				"id":   fromNode.ID,
				"name": fromNode.Name,
				"mac":  fromNode.MAC,
				"ip":   fromNode.IP,
				"role": fromNode.Role,
			},
			"to": map[string]any{
				"id":   toNode.ID,
				"name": toNode.Name,
				"mac":  toNode.MAC,
				"ip":   toNode.IP,
				"role": toNode.Role,
			},
			"type":           lnk.Type,
			"band":           lnk.Band,
			"rx_mbps":        lnk.RXMbps,
			"tx_mbps":        lnk.TXMbps,
			"signal_percent": lnk.SignalPercent,
		})
		if lnk.RXMbps > 0 && (effRX == 0 || lnk.RXMbps < effRX) {
			effRX = lnk.RXMbps
		}
		if lnk.TXMbps > 0 && (effTX == 0 || lnk.TXMbps < effTX) {
			effTX = lnk.TXMbps
		}
		cur = lnk.Source
	}

	hops := make([]map[string]any, len(rev))
	for i := range rev {
		hops[i] = rev[len(rev)-1-i]
	}
	return hops, len(hops), effRX, effTX
}

type deviceListItem struct {
	collector.EnrichedHost
	ViaName         string `json:"via_name,omitempty"`
	ViaMAC          string `json:"via_mac,omitempty"`
	ViaRole         string `json:"via_role,omitempty"`
	HopCount        *int   `json:"hop_count,omitempty"`
	EffectiveRXMbps int    `json:"effective_rx_mbps,omitempty"`
	EffectiveTXMbps int    `json:"effective_tx_mbps,omitempty"`
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	hosts := []collector.EnrichedHost{}
	s.loadJSONSnapshot(ctx, "hosts", &hosts)
	if hosts == nil {
		hosts = []collector.EnrichedHost{}
	}

	var topo collector.MeshTopology
	s.loadJSONSnapshot(ctx, "mesh", &topo)

	nodeByID := make(map[string]collector.TopologyNode, len(topo.Nodes))
	nodeByMAC := make(map[string]collector.TopologyNode, len(topo.Nodes))
	for _, n := range topo.Nodes {
		nodeByID[n.ID] = n
		if mac := strings.ToUpper(strings.TrimSpace(n.MAC)); mac != "" {
			nodeByMAC[mac] = n
		}
	}
	incomingByTarget := make(map[string]collector.TopologyLink, len(topo.Links))
	for _, lnk := range topo.Links {
		if _, exists := incomingByTarget[lnk.Target]; !exists {
			incomingByTarget[lnk.Target] = lnk
		}
	}

	out := make([]deviceListItem, 0, len(hosts))
	var active, offline, lan, wifi, guest, vpn int
	for _, h := range hosts {
		item := deviceListItem{EnrichedHost: h}
		if mac := strings.ToUpper(strings.TrimSpace(h.MAC)); mac != "" {
			if node, ok := nodeByMAC[mac]; ok {
				if lnk, hasParent := incomingByTarget[node.ID]; hasParent {
					if parent, okP := nodeByID[lnk.Source]; okP {
						item.ViaName = parent.Name
						item.ViaMAC = parent.MAC
						item.ViaRole = parent.Role
					}
				}
				_, hopCount, effRX, effTX := traceMeshPathIndexed(node.ID, nodeByID, incomingByTarget)
				hc := hopCount
				item.HopCount = &hc
				if effRX > 0 {
					item.EffectiveRXMbps = effRX
				}
				if effTX > 0 {
					item.EffectiveTXMbps = effTX
				}
			}
		}
		out = append(out, item)

		if !h.Active {
			offline++
			continue
		}
		active++
		switch {
		case h.VPN:
			vpn++
		case h.Guest:
			guest++
		case strings.EqualFold(h.Interface, "LAN"):
			lan++
		case strings.EqualFold(h.Interface, "Wi-Fi"):
			wifi++
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"hosts": out,
		"summary": map[string]int{
			"total":   len(hosts),
			"active":  active,
			"offline": offline,
			"lan":     lan,
			"wifi":    wifi,
			"guest":   guest,
			"vpn":     vpn,
		},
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

	ipHistory, err := s.store.GetClientIPHistory(ctx, mac, time.Now().Unix()-30*86400, 50)
	if err != nil {
		s.log.Warn("failed to query client IP history", "mac", mac, "err", err)
		ipHistory = []store.ClientIPHistoryEntry{}
	}
	if ipHistory == nil {
		ipHistory = []store.ClientIPHistoryEntry{}
	}

	currentIP := ""
	if host != nil && strings.TrimSpace(host.IP) != "" {
		currentIP = strings.TrimSpace(host.IP)
	} else if station != nil && strings.TrimSpace(station.IP) != "" {
		currentIP = strings.TrimSpace(station.IP)
	} else if meshNode != nil && strings.TrimSpace(meshNode.IP) != "" {
		currentIP = strings.TrimSpace(meshNode.IP)
	}

	if currentIP != "" {
		found := false
		for i := range ipHistory {
			if strings.EqualFold(strings.TrimSpace(ipHistory[i].IP), currentIP) {
				ipHistory[i].Current = true
				found = true
			}
		}
		if !found {
			var firstSeen, lastSeen int64
			if host != nil {
				firstSeen = host.FirstSeen
				lastSeen = host.LastSeen
			}
			entry := store.ClientIPHistoryEntry{
				IP:        currentIP,
				FirstSeen: firstSeen,
				LastSeen:  lastSeen,
				Current:   true,
			}
			ipHistory = append([]store.ClientIPHistoryEntry{entry}, ipHistory...)
		}
	}

	if host == nil && station == nil && meshNode == nil && len(transitions) == 0 && len(ipHistory) == 0 {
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
		"in_mesh":           false,
		"node_id":           "",
		"name":              "",
		"ip":                "",
		"role":              "",
		"depth":             0,
		"parent":            nil,
		"link":              nil,
		"children":          []map[string]any{},
		"path":              []map[string]any{},
		"hop_count":         0,
		"effective_rx_mbps": 0,
		"effective_tx_mbps": 0,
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
		hops, hopCount, effRX, effTX := traceMeshPath(meshNode.ID, nodeByID, topo.Links)
		meshObj["path"] = hops
		meshObj["hop_count"] = hopCount
		meshObj["effective_rx_mbps"] = effRX
		meshObj["effective_tx_mbps"] = effTX
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mac":           mac,
		"host":          host,
		"station":       station,
		"mesh":          meshObj,
		"port_mappings": portMappings,
		"transitions":   transitions,
		"ip_history":    ipHistory,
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
