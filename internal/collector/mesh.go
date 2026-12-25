package collector

import (
	"strings"

	"fritz-dashboard/internal/fritz"
)

func bandFromMeshInterface(iface fritz.MeshInterface) string {
	low := strings.ToLower(iface.Name + " " + iface.Type)
	switch {
	case strings.Contains(low, "6g") || strings.Contains(low, "6 g") || strings.Contains(low, ":6g:"):
		return "6GHz"
	case strings.Contains(low, "5g") || strings.Contains(low, "5 g") || strings.Contains(low, ":5g:"):
		return "5GHz"
	case strings.Contains(low, "2.4") || strings.Contains(low, "24g") || strings.Contains(low, "2g") || strings.Contains(low, ":2g:"):
		return "2.4GHz"
	}
	if iface.CurrentChannel > 0 {
		if iface.CurrentChannel >= 32 {
			return "5GHz"
		}
		return "2.4GHz"
	}
	return ""
}

func collectNodeMACs(n fritz.MeshNode) []string {
	seen := make(map[string]struct{}, 1+len(n.NodeInterfaces))
	out := make([]string, 0, 1+len(n.NodeInterfaces))
	add := func(raw string) {
		mac := fritz.NormalizeMAC(raw)
		if mac == "" {
			return
		}
		if _, exists := seen[mac]; exists {
			return
		}
		seen[mac] = struct{}{}
		out = append(out, mac)
	}
	add(n.DeviceMAC)
	for _, iface := range n.NodeInterfaces {
		add(iface.MACAddress)
	}
	return out
}

func buildMeshTopology(mesh *fritz.MeshList, wlanByMAC map[string]wlanMeta, hostByMAC map[string]EnrichedHost) MeshTopology {
	topo := MeshTopology{
		Available: len(mesh.Nodes) > 0,
		Nodes:     make([]TopologyNode, 0, len(mesh.Nodes)),
		Links:     make([]TopologyLink, 0),
	}
	if len(mesh.Nodes) == 0 {
		return topo
	}

	nodeByID := make(map[string]fritz.MeshNode, len(mesh.Nodes))
	macsByID := make(map[string][]string, len(mesh.Nodes))
	hostUpper := make(map[string]EnrichedHost, len(hostByMAC))
	for mac, h := range hostByMAC {
		hostUpper[strings.ToUpper(strings.TrimSpace(mac))] = h
	}
	wlanUpper := make(map[string]wlanMeta, len(wlanByMAC))
	for mac, m := range wlanByMAC {
		wlanUpper[strings.ToUpper(strings.TrimSpace(mac))] = m
	}

	var masterID string
	var fallbackMeshedID string
	for _, n := range mesh.Nodes {
		if n.UID == "" {
			continue
		}
		nodeByID[n.UID] = n
		macsByID[n.UID] = collectNodeMACs(n)
		role := strings.ToLower(strings.TrimSpace(n.MeshRole))
		if masterID == "" && strings.Contains(role, "master") {
			masterID = n.UID
		}
		if fallbackMeshedID == "" && n.IsMeshed {
			fallbackMeshedID = n.UID
		}
	}
	if masterID == "" {
		if fallbackMeshedID != "" {
			masterID = fallbackMeshedID
		} else {
			masterID = mesh.Nodes[0].UID
		}
	}
	if _, ok := nodeByID[masterID]; !ok {
		return topo
	}

	// Build undirected adjacency graph from CONNECTED links only.
	type edgeInfo struct {
		linkType      string
		band          string
		rxMbps        int
		txMbps        int
		signalPercent int
	}
	pairEdge := make(map[string]edgeInfo)
	adj := make(map[string][]string)

	pairKey := func(a, b string) string {
		if a < b {
			return a + "|" + b
		}
		return b + "|" + a
	}

	for _, n := range mesh.Nodes {
		for _, iface := range n.NodeInterfaces {
			linkType := "lan"
			lowType := strings.ToLower(iface.Type)
			if strings.Contains(lowType, "wlan") || strings.Contains(lowType, "wifi") {
				linkType = "wifi"
			}
			ifaceBand := bandFromMeshInterface(iface)

			for _, lnk := range iface.NodeLinks {
				if lnk.Node1UID == "" || lnk.Node2UID == "" || lnk.Node1UID == lnk.Node2UID {
					continue
				}
				// Ignore disconnected or inactive links so ghost edges don't flatten or pollute the tree.
				if lnk.State != "" && !strings.EqualFold(lnk.State, "CONNECTED") {
					continue
				}
				n1, ok1 := nodeByID[lnk.Node1UID]
				n2, ok2 := nodeByID[lnk.Node2UID]
				if !ok1 || !ok2 {
					continue
				}

				band := ifaceBand
				sig := 0
				// Only enrich from the Mesh Master's WLAN station table when this is a
				// Wi-Fi link directly connected to the Master, looking up strictly the
				// non-master endpoint's MAC so a repeater's uplink signal never leaks
				// onto its child links.
				if linkType == "wifi" && (lnk.Node1UID == masterID || lnk.Node2UID == masterID) {
					peerNode := n1
					if lnk.Node1UID == masterID {
						peerNode = n2
					}
					for _, pm := range macsByID[peerNode.UID] {
						if m, ok := wlanUpper[pm]; ok {
							if band == "" {
								band = m.band
							}
							if m.signalPercent > sig {
								sig = m.signalPercent
							}
						}
					}
				}
				rxMbps := lnk.CurDataRateRX / 1000
				txMbps := lnk.CurDataRateTX / 1000

				k := pairKey(lnk.Node1UID, lnk.Node2UID)
				if existing, exists := pairEdge[k]; exists {
					// Prefer richer metadata (Wi-Fi band / non-zero speed / signal).
					if existing.linkType == "lan" && linkType == "wifi" && (existing.rxMbps == 0 && existing.txMbps == 0) {
						existing.linkType = linkType
					}
					if existing.band == "" && band != "" {
						existing.band = band
					}
					if rxMbps > existing.rxMbps {
						existing.rxMbps = rxMbps
					}
					if txMbps > existing.txMbps {
						existing.txMbps = txMbps
					}
					if sig > existing.signalPercent {
						existing.signalPercent = sig
					}
					pairEdge[k] = existing
					continue
				}
				pairEdge[k] = edgeInfo{
					linkType:      linkType,
					band:          band,
					rxMbps:        rxMbps,
					txMbps:        txMbps,
					signalPercent: sig,
				}
				adj[lnk.Node1UID] = append(adj[lnk.Node1UID], lnk.Node2UID)
				adj[lnk.Node2UID] = append(adj[lnk.Node2UID], lnk.Node1UID)
			}
		}
	}

	// BFS from Mesh Master to orient every edge parent -> child and assign true depth.
	depthByID := map[string]int{masterID: 0}
	parentByID := make(map[string]string)
	queue := []string{masterID}
	order := []string{masterID}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, nxt := range adj[cur] {
			if _, seen := depthByID[nxt]; seen {
				continue
			}
			depthByID[nxt] = depthByID[cur] + 1
			parentByID[nxt] = cur
			queue = append(queue, nxt)
			order = append(order, nxt)
		}
	}

	for _, id := range order {
		n := nodeByID[id]
		macs := macsByID[id]
		var mac string
		var host EnrichedHost
		var matchedHost bool
		for _, candidate := range macs {
			if h, ok := hostUpper[candidate]; ok {
				mac = candidate
				host = h
				matchedHost = true
				break
			}
		}
		if !matchedHost && len(macs) > 0 {
			mac = macs[0]
		}
		ip := strings.TrimSpace(host.IP)
		if ip == "" {
			ip = strings.TrimSpace(n.IPAddress)
		}
		role := strings.ToLower(strings.TrimSpace(n.MeshRole))
		if id == masterID {
			role = "master"
		} else if role == "" || role == "unknown" {
			if n.IsMeshed {
				role = "repeater"
			} else {
				role = "client"
			}
		}
		name := strings.TrimSpace(n.DeviceName)
		if name == "" {
			name = strings.TrimSpace(n.DeviceFriendlyName)
		}
		if name == "" {
			name = strings.TrimSpace(host.Name)
		}
		if name == "" {
			name = strings.TrimSpace(n.DeviceModel)
		}
		if name == "" {
			name = mac
		}
		node := TopologyNode{
			ID:    id,
			Name:  name,
			Role:  role,
			IP:    ip,
			MAC:   mac,
			Depth: depthByID[id],
		}
		if len(macs) > 1 {
			node.MACs = macs
		}
		topo.Nodes = append(topo.Nodes, node)
		if pid, hasParent := parentByID[id]; hasParent {
			info := pairEdge[pairKey(pid, id)]
			topo.Links = append(topo.Links, TopologyLink{
				Source:        pid,
				Target:        id,
				Type:          info.linkType,
				Band:          info.band,
				RXMbps:        info.rxMbps,
				TXMbps:        info.txMbps,
				SignalPercent: info.signalPercent,
			})
		}
	}
	return topo
}
