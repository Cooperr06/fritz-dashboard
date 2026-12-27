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

	var dev fritz.DeviceSnapshot
	s.loadJSONSnapshot(ctx, "device", &dev)
	powerline := dev.HomeplugDevices
	if powerline == nil {
		powerline = []fritz.HomeplugDevice{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"range":           rng,
		"topology":        topo,
		"presence_series": presence,
		"lan": map[string]any{
			"ports":      ld.Ports,
			"bytes_rx":   ld.BytesRX,
			"bytes_tx":   ld.BytesTX,
			"packets_rx": ld.PacketsRX,
			"packets_tx": ld.PacketsTX,
			"errors_rx":  ld.ErrorsRX,
			"errors_tx":  ld.ErrorsTX,
		},
		"dhcp": map[string]any{
			"enabled":     ld.DHCPEnable,
			"dhcp_relay":  ld.DHCPRelay,
			"dns_servers": ld.DNSServers,
			"min_ip":      ld.MinIP,
			"max_ip":      ld.MaxIP,
			"subnet_mask": ld.SubnetMask,
			"gateway":     ld.Gateway,
			"domain":      ld.Domain,
		},
		"powerline":   powerline,
		"hosts":       hosts,
		"transitions": transitions,
	})
}

type meshPeerDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	MAC  string `json:"mac"`
	IP   string `json:"ip"`
	Role string `json:"role,omitempty"`
}

type meshLinkDTO struct {
	Type          string `json:"type"`
	Band          string `json:"band"`
	RXMbps        int    `json:"rx_mbps"`
	TXMbps        int    `json:"tx_mbps"`
	SignalPercent int    `json:"signal_percent"`
}

type meshPathHopDTO struct {
	From          meshPeerDTO `json:"from"`
	To            meshPeerDTO `json:"to"`
	Type          string      `json:"type"`
	Band          string      `json:"band"`
	RXMbps        int         `json:"rx_mbps"`
	TXMbps        int         `json:"tx_mbps"`
	SignalPercent int         `json:"signal_percent"`
}

type meshChildDTO struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	MAC           string `json:"mac"`
	IP            string `json:"ip"`
	Type          string `json:"type"`
	Band          string `json:"band"`
	RXMbps        int    `json:"rx_mbps"`
	TXMbps        int    `json:"tx_mbps"`
	SignalPercent int    `json:"signal_percent"`
}

type deviceMeshDTO struct {
	InMesh          bool             `json:"in_mesh"`
	NodeID          string           `json:"node_id"`
	Name            string           `json:"name"`
	IP              string           `json:"ip"`
	Role            string           `json:"role"`
	Depth           int              `json:"depth"`
	Parent          *meshPeerDTO     `json:"parent"`
	Link            *meshLinkDTO     `json:"link"`
	Path            []meshPathHopDTO `json:"path"`
	HopCount        int              `json:"hop_count"`
	EffectiveRXMbps int              `json:"effective_rx_mbps"`
	EffectiveTXMbps int              `json:"effective_tx_mbps"`
	Children        []meshChildDTO   `json:"children"`
}

func traceMeshSummary(nodeID string, incomingByTarget map[string]collector.TopologyLink) (hopCount, effectiveRxMbps, effectiveTxMbps int) {
	const maxHops = 32
	visited := make(map[string]struct{})
	cur := nodeID
	for hopCount < maxHops {
		visited[cur] = struct{}{}
		lnk, ok := incomingByTarget[cur]
		if !ok {
			break
		}
		if _, seen := visited[lnk.Source]; seen {
			break
		}
		hopCount++
		if lnk.RXMbps > 0 && (effectiveRxMbps == 0 || lnk.RXMbps < effectiveRxMbps) {
			effectiveRxMbps = lnk.RXMbps
		}
		if lnk.TXMbps > 0 && (effectiveTxMbps == 0 || lnk.TXMbps < effectiveTxMbps) {
			effectiveTxMbps = lnk.TXMbps
		}
		cur = lnk.Source
	}
	return hopCount, effectiveRxMbps, effectiveTxMbps
}

func traceMeshPath(nodeID string, nodeByID map[string]collector.TopologyNode, links []collector.TopologyLink) ([]meshPathHopDTO, int, int, int) {
	incomingByTarget := make(map[string]collector.TopologyLink, len(links))
	for _, lnk := range links {
		if _, exists := incomingByTarget[lnk.Target]; !exists {
			incomingByTarget[lnk.Target] = lnk
		}
	}
	return traceMeshPathIndexed(nodeID, nodeByID, incomingByTarget)
}

func traceMeshPathIndexed(nodeID string, nodeByID map[string]collector.TopologyNode, incomingByTarget map[string]collector.TopologyLink) ([]meshPathHopDTO, int, int, int) {
	const maxHops = 32
	rev := make([]meshPathHopDTO, 0)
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
		rev = append(rev, meshPathHopDTO{
			From: meshPeerDTO{
				ID:   fromNode.ID,
				Name: fromNode.Name,
				MAC:  fromNode.MAC,
				IP:   fromNode.IP,
				Role: fromNode.Role,
			},
			To: meshPeerDTO{
				ID:   toNode.ID,
				Name: toNode.Name,
				MAC:  toNode.MAC,
				IP:   toNode.IP,
				Role: toNode.Role,
			},
			Type:          lnk.Type,
			Band:          lnk.Band,
			RXMbps:        lnk.RXMbps,
			TXMbps:        lnk.TXMbps,
			SignalPercent: lnk.SignalPercent,
		})
		if lnk.RXMbps > 0 && (effRX == 0 || lnk.RXMbps < effRX) {
			effRX = lnk.RXMbps
		}
		if lnk.TXMbps > 0 && (effTX == 0 || lnk.TXMbps < effTX) {
			effTX = lnk.TXMbps
		}
		cur = lnk.Source
	}

	hops := make([]meshPathHopDTO, len(rev))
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
	indexNodeMAC := func(raw string, n collector.TopologyNode) {
		if mac := strings.ToUpper(strings.TrimSpace(raw)); mac != "" {
			if _, exists := nodeByMAC[mac]; !exists {
				nodeByMAC[mac] = n
			}
		}
	}
	for _, n := range topo.Nodes {
		nodeByID[n.ID] = n
		indexNodeMAC(n.MAC, n)
		for _, m := range n.MACs {
			indexNodeMAC(m, n)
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
				hopCount, effRX, effTX := traceMeshSummary(node.ID, incomingByTarget)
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

func topologyNodeHasMAC(n collector.TopologyNode, mac string) bool {
	if strings.EqualFold(strings.TrimSpace(n.MAC), mac) {
		return true
	}
	for _, m := range n.MACs {
		if strings.EqualFold(strings.TrimSpace(m), mac) {
			return true
		}
	}
	return false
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
		if meshNode == nil && topologyNodeHasMAC(n, mac) {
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

	now := time.Now().Unix()
	ipHistory, err := s.store.GetClientIPHistory(ctx, mac, now-30*86400, 50)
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

	active := (host != nil && host.Active) || station != nil || meshNode != nil
	if active && currentIP != "" {
		found := false
		for i := range ipHistory {
			if strings.EqualFold(strings.TrimSpace(ipHistory[i].IP), currentIP) {
				ipHistory[i].Current = true
				found = true
			}
		}
		if !found {
			entry := store.ClientIPHistoryEntry{
				IP:        currentIP,
				FirstSeen: now,
				LastSeen:  now,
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
	if currentIP != "" {
		for _, pm := range wan.PortMappings {
			if strings.EqualFold(strings.TrimSpace(pm.InternalClient), currentIP) {
				portMappings = append(portMappings, pm)
			}
		}
	}

	meshObj := deviceMeshDTO{
		Path:     []meshPathHopDTO{},
		Children: []meshChildDTO{},
	}
	if meshNode != nil {
		meshObj.InMesh = true
		meshObj.NodeID = meshNode.ID
		meshObj.Name = meshNode.Name
		meshObj.IP = meshNode.IP
		meshObj.Role = meshNode.Role
		meshObj.Depth = meshNode.Depth
		children := make([]meshChildDTO, 0)
		for _, lnk := range topo.Links {
			if lnk.Source == meshNode.ID {
				if cNode, ok := nodeByID[lnk.Target]; ok {
					children = append(children, meshChildDTO{
						ID:            cNode.ID,
						Name:          cNode.Name,
						MAC:           cNode.MAC,
						IP:            cNode.IP,
						Type:          lnk.Type,
						Band:          lnk.Band,
						RXMbps:        lnk.RXMbps,
						TXMbps:        lnk.TXMbps,
						SignalPercent: lnk.SignalPercent,
					})
				}
			}
		}
		meshObj.Children = children
		hops, hopCount, effRX, effTX := traceMeshPath(meshNode.ID, nodeByID, topo.Links)
		meshObj.Path = hops
		meshObj.HopCount = hopCount
		meshObj.EffectiveRXMbps = effRX
		meshObj.EffectiveTXMbps = effTX
		if len(hops) > 0 {
			last := hops[len(hops)-1]
			parent := last.From
			meshObj.Parent = &parent
			meshObj.Link = &meshLinkDTO{
				Type:          last.Type,
				Band:          last.Band,
				RXMbps:        last.RXMbps,
				TXMbps:        last.TXMbps,
				SignalPercent: last.SignalPercent,
			}
		}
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
			"id":                 rad.ID,
			"band":               band,
			"enabled":            rad.Enabled,
			"ssid":               rad.SSID,
			"bssid":              rad.BSSID,
			"channel":            rad.Channel,
			"auto_channel":       rad.AutoChannel,
			"standard":           rad.Standard,
			"security":           rad.Security,
			"max_bit_rate":       rad.MaxBitRate,
			"mac_filter_enabled": rad.MACFilterEnabled,
			"user_isolation":     rad.UserIsolation,
			"wps_mode":           rad.WPSMode,
			"wps_status":         rad.WPSStatus,
			"iptv_optimized":     rad.IPTVOptimized,
			"width_mhz":          rad.WidthMHz,
			"night_control":      rad.NightControl,
			"tx_packets":         rad.TXPackets,
			"rx_packets":         rad.RXPackets,
			"tx_errors":          rad.TXErrors,
			"rx_errors":          rad.RXErrors,
			"client_count":       rad.ClientCount,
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
