package collector

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

func (c *Collector) pollFast(ctx context.Context) (bool, error) {
	om, err := c.client.GetOnlineMonitor(ctx)
	if err != nil {
		return false, err
	}
	degraded := false
	cnt, err := c.client.GetByteCounters(ctx)
	if err != nil {
		degraded = true
		c.log.Debug("byte counters unavailable", "err", err)
	}

	var totalRX, totalTX, deltaRX, deltaTX int64
	if err == nil {
		c.mu.Lock()
		if c.hasPrevCnt {
			if cnt.BytesReceived >= c.prevRX {
				deltaRX = cnt.BytesReceived - c.prevRX
			}
			if cnt.BytesSent >= c.prevTX {
				deltaTX = cnt.BytesSent - c.prevTX
			}
		}
		c.prevRX = cnt.BytesReceived
		c.prevTX = cnt.BytesSent
		c.hasPrevCnt = true
		totalRX = cnt.BytesReceived
		totalTX = cnt.BytesSent
		c.mu.Unlock()
	} else {
		// Preserve last known totals so cumulative columns do not dip to zero
		// while keeping deltas at 0 for this poll interval.
		c.mu.RLock()
		if c.hasPrevCnt {
			totalRX = c.prevRX
			totalTX = c.prevTX
		}
		c.mu.RUnlock()
	}

	now := time.Now().Unix()
	sample := store.TrafficSample{
		TS:                 now,
		DownBPS:            om.DownBPS,
		UpBPS:              om.UpBPS,
		MCBPS:              om.MulticastBPS,
		PrioRealtimeBPS:    om.PrioRealtimeBPS,
		PrioHighBPS:        om.PrioHighBPS,
		PrioDefaultBPS:     om.PrioDefaultBPS,
		PrioLowBPS:         om.PrioLowBPS,
		MaxDownBPS:         om.MaxDownBPS,
		MaxUpBPS:           om.MaxUpBPS,
		BytesReceivedTotal: totalRX,
		BytesSentTotal:     totalTX,
		BytesReceivedDelta: deltaRX,
		BytesSentDelta:     deltaTX,
	}
	if err := c.store.InsertTrafficSample(ctx, sample); err != nil {
		return degraded, err
	}

	dsUnicast := sample.DownBPS - sample.MCBPS
	if dsUnicast < 0 {
		dsUnicast = 0
	}
	payload, _ := json.Marshal(map[string]any{
		"ts":       now,
		"down_bps": sample.DownBPS,
		"up_bps":   sample.UpBPS,
		"mc_bps":   sample.MCBPS,
		"qos": map[string][]int64{
			"ds": {dsUnicast, sample.MCBPS},
			"us": {sample.PrioRealtimeBPS, sample.PrioHighBPS, sample.PrioDefaultBPS, sample.PrioLowBPS},
		},
	})
	c.hub.Publish(Event{Type: "traffic", Data: payload})
	return degraded, nil
}

func (c *Collector) pollMedium(ctx context.Context) (bool, error) {
	now := time.Now().Unix()
	degraded := false

	wan, err := c.client.GetWANInfo(ctx)
	if err != nil {
		return false, err
	}
	snap := WANSnapshot{
		Status:                    wan.Status,
		ConnectionType:            wan.ConnectionType,
		AccessType:                wan.AccessType,
		PhysicalLinkStatus:        wan.PhysicalLinkStatus,
		LastConnectionError:       wan.LastConnectionError,
		NATEnabled:                wan.NATEnabled,
		DSLiteActive:              wan.DSLiteActive,
		Provider:                  wan.Provider,
		UptimeSeconds:             wan.UptimeSeconds,
		IPv4:                      wan.IPv4,
		Gateway:                   wan.Gateway,
		DNSIPv4:                   wan.DNSIPv4,
		IPv6:                      wan.IPv6,
		IPv6Status:                wan.IPv6Status,
		IPv6UptimeSeconds:         wan.IPv6UptimeSeconds,
		IPv6Prefix:                wan.IPv6Prefix,
		DNSIPv6:                   wan.DNSIPv6,
		IPv6FirewallEnabled:       wan.IPv6FirewallEnabled,
		IPv6InboundPinholeAllowed: wan.IPv6InboundPinholeAllowed,
		DDNSEnabled:               wan.DDNSEnabled,
		DDNSProvider:              wan.DDNSProvider,
		DDNSDomain:                wan.DDNSDomain,
		DDNSStatus:                wan.DDNSStatus,
		DDNSStatusIPv4:            wan.DDNSStatusIPv4,
		DDNSStatusIPv6:            wan.DDNSStatusIPv6,
		DDNSMode:                  wan.DDNSMode,
		RemoteAccessEnabled:       wan.RemoteAccessEnabled,
		RemoteAccessPort:          wan.RemoteAccessPort,
		LetsEncryptEnabled:        wan.LetsEncryptEnabled,
		LetsEncryptState:          wan.LetsEncryptState,
		MyFritzEnabled:            wan.MyFritzEnabled,
		MyFritzState:              wan.MyFritzState,
		MyFritzDynDNSName:         wan.MyFritzDynDNSName,
		MyFritzRegistered:         wan.MyFritzRegistered,
		FallbackMode:              wan.FallbackMode,
		FallbackActive:            wan.FallbackActive,
		FallbackPrimary:           wan.FallbackPrimary,
		FallbackSecondary:         wan.FallbackSecondary,
		PortMappings:              wan.PortMappings,
	}
	if snap.DNSIPv4 == nil {
		snap.DNSIPv4 = []string{}
	}
	if snap.DNSIPv6 == nil {
		snap.DNSIPv6 = []string{}
	}
	if snap.PortMappings == nil {
		snap.PortMappings = []fritz.PortMapping{}
	}

	c.diffWAN(ctx, now, &snap, &degraded)
	if raw, err := json.Marshal(snap); err == nil {
		if err := c.store.SaveSnapshot(ctx, "wan", raw, now); err != nil {
			degraded = true
			c.log.Warn("failed to save wan snapshot", "err", err)
		}
	}
	c.publishSimple("wan", now)

	// Optional DSL probing with graceful degradation on non-DSL routers.
	// Only permanently disable DSL polling on explicit unsupported SOAP faults.
	c.mu.RLock()
	shouldPollDSL := !c.dslProbed || c.dslAvail
	c.mu.RUnlock()
	if shouldPollDSL {
		dsl, err := c.client.GetDSLMetrics(ctx)
		if err != nil {
			if isUnsupportedDSL(err) {
				c.mu.Lock()
				c.dslProbed = true
				c.dslAvail = false
				c.mu.Unlock()
				c.log.Info("DSL service not available on this router; skipping future DSL polls")
				raw, _ := json.Marshal(map[string]bool{"available": false})
				if err := c.store.SaveSnapshot(ctx, "dsl", raw, now); err != nil {
					degraded = true
					c.log.Warn("failed to save dsl snapshot", "err", err)
				}
			} else {
				degraded = true
				c.log.Warn("transient DSL poll error; will re-probe", "err", err)
			}
		} else {
			avail := dsl.Enabled || dsl.DownCurrKBPS > 0 || dsl.UpCurrKBPS > 0 || strings.EqualFold(dsl.Status, "Up")
			c.mu.Lock()
			c.dslProbed = true
			c.dslAvail = avail
			c.mu.Unlock()
			dslMeta := map[string]any{
				"available": avail,
			}
			if avail {
				dslMeta["crc_up"] = dsl.ATUCCRCErrors
				dslMeta["fec_up"] = dsl.ATUCFECErrors
				dslMeta["hec_up"] = dsl.ATUCHECErrors
				dslMeta["status"] = dsl.Status
				dslMeta["modulation"] = dsl.ModulationType
				dslMeta["profile"] = dsl.CurrentProfile
				dslMeta["data_path"] = dsl.DataPath
				dslMeta["power_down_dbm"] = dsl.PowerDownDBM
				dslMeta["power_up_dbm"] = dsl.PowerUpDBM
				dslMeta["atur_vendor"] = dsl.ATURVendor
				dslMeta["atur_country"] = dsl.ATURCountry
				dslMeta["diagnose_state"] = dsl.DiagnoseState
				dslMeta["cable_nok_distance"] = dsl.CableNokDistance
			}
			raw, _ := json.Marshal(dslMeta)
			if err := c.store.SaveSnapshot(ctx, "dsl", raw, now); err != nil {
				degraded = true
				c.log.Warn("failed to save dsl snapshot", "err", err)
			}
			if avail {
				if err := c.store.InsertDSLSample(ctx, store.DSLSample{
					TS:           now,
					DownCurrKBPS: dsl.DownCurrKBPS,
					UpCurrKBPS:   dsl.UpCurrKBPS,
					DownMaxKBPS:  dsl.DownMaxKBPS,
					UpMaxKBPS:    dsl.UpMaxKBPS,
					SNRDownDB:    dsl.SNRDownDB,
					SNRUpDB:      dsl.SNRUpDB,
					AttnDownDB:   dsl.AttnDownDB,
					AttnUpDB:     dsl.AttnUpDB,
					PowerDownDBM: dsl.PowerDownDBM,
					PowerUpDBM:   dsl.PowerUpDBM,
					FECErrors:    dsl.FECErrors,
					CRCErrors:    dsl.CRCErrors,
					ESErrors:     dsl.ErroredSecs,
					SESErrors:    dsl.SeverelyErrSecs,
					HECErrors:    dsl.HECErrors,
					Retrains:     dsl.LinkRetrains,
				}); err != nil {
					degraded = true
					c.log.Warn("failed to insert dsl sample", "err", err)
				}
				c.publishSimple("dsl", now)
			}
		}
	}

	// Optional WebUI ecoStat metrics (CPU, RAM, temperature).
	if c.ecoStat != nil {
		c.mu.RLock()
		skipped := c.ecoSkipped
		backoffUntil := c.ecoBackoffUntil
		c.mu.RUnlock()
		if !skipped && time.Now().After(backoffUntil) {
			eco, err := c.ecoStat.FetchEcoStat(ctx)
			if err != nil {
				degraded = true
				var blocked *fritz.BlockedError
				c.mu.Lock()
				if errors.As(err, &blocked) {
					wait := time.Duration(blocked.BlockTime) * time.Second
					if wait < time.Minute {
						wait = time.Minute
					}
					c.ecoBackoffUntil = time.Now().Add(wait)
					c.log.Warn("ecoStat login blocked by FRITZ!Box; backing off", "backoff", wait)
				} else if isEcoAuthOrUnsupported(err) {
					c.ecoConsecErrs++
					if c.ecoConsecErrs >= 3 {
						c.ecoAvail = false
						c.ecoSkipped = true
						c.log.Info("ecoStat disabled after repeated auth/unsupported failures", "err", err)
					} else {
						c.ecoBackoffUntil = time.Now().Add(2 * time.Minute)
					}
				} else {
					c.ecoConsecErrs++
					if c.ecoConsecErrs >= 3 {
						c.ecoAvail = false
						c.log.Warn("ecoStat marked unavailable after consecutive errors", "consecutive_errors", c.ecoConsecErrs, "err", err)
					}
				}
				c.mu.Unlock()
				c.log.Debug("ecoStat unavailable", "err", err)
			} else if eco != nil {
				hasData := eco.CPUPct != nil || eco.CPUTempC != nil || eco.RAMStrict != nil
				c.mu.Lock()
				c.ecoAvail = hasData
				c.ecoConsecErrs = 0
				c.ecoBackoffUntil = time.Time{}
				c.mu.Unlock()
				if hasData {
					if err := c.store.InsertBoxResourceSample(ctx, store.BoxResourceSample{
						TS:           now,
						CPUPct:       eco.CPUPct,
						CPUTempC:     eco.CPUTempC,
						RAMStrictPct: eco.RAMStrict,
						RAMCachePct:  eco.RAMCache,
						RAMFreePct:   eco.RAMFree,
					}); err != nil {
						degraded = true
						c.log.Warn("failed to insert box resource sample", "err", err)
					}
					c.publishSimple("resources", now)
				}
			}
		}
	}

	return degraded, nil
}

func (c *Collector) pollSlow(ctx context.Context) (bool, error) {
	now := time.Now().Unix()
	degraded := false

	radios, wlanErr := c.client.GetWLANRadios(ctx)
	if wlanErr != nil {
		degraded = true
		c.log.Debug("WLAN poll failed", "err", wlanErr)
	}

	// Build MAC -> WLAN station enrichment map.
	wlanByMAC := make(map[string]wlanMeta)
	wlanSamples := make([]store.WLANSample, 0, len(radios))
	for _, r := range radios {
		bandLabel := r.Band
		if r.IsGuest {
			bandLabel = "Guest"
		}
		wlanSamples = append(wlanSamples, store.WLANSample{
			TS:          now,
			RadioIndex:  r.ID,
			Band:        bandLabel,
			Channel:     r.Channel,
			Clients:     r.ClientCount,
			PacketsSent: r.TXPackets,
			PacketsRecv: r.RXPackets,
			Enabled:     r.Enabled,
		})
		for _, st := range r.Stations {
			if st.MACAddress != "" {
				wlanByMAC[st.MACAddress] = wlanMeta{
					band:          bandLabel,
					signalPercent: st.SignalStrength,
					speedMbps:     st.Speed,
					guest:         r.IsGuest,
				}
			}
		}
	}
	if len(wlanSamples) > 0 {
		if err := c.store.InsertWLANSamples(ctx, wlanSamples); err != nil {
			degraded = true
			c.log.Warn("failed to insert wlan samples", "err", err)
		}
	}

	rawHosts, err := c.client.GetHostList(ctx)
	if err != nil {
		return degraded, err
	}

	clientStates, _ := c.store.LoadClientStates(ctx)
	activeMACs := make([]string, 0, len(rawHosts))
	activeMACIPs := make(map[string]string, len(rawHosts))

	var prevHostsSnapshot map[string]EnrichedHost
	if wlanErr != nil {
		c.mu.RLock()
		prevHostsSnapshot = c.prevHosts
		c.mu.RUnlock()
	}

	enriched := make([]EnrichedHost, 0, len(rawHosts))
	hostByMAC := make(map[string]EnrichedHost, len(rawHosts))
	var activeCount, lanCount, wlanCount, guestCount, vpnCount int

	for _, h := range rawHosts {
		name := h.FriendlyName
		if name == "" {
			name = h.HostName
		}
		if name == "" {
			name = h.MACAddress
		}
		macUpper := strings.ToUpper(strings.TrimSpace(h.MACAddress))
		cs := clientStates[macUpper]
		var firstSeen, lastSeen int64
		if h.Active {
			lastSeen = now
			if cs.FirstSeen > 0 {
				firstSeen = cs.FirstSeen
			} else {
				firstSeen = now
			}
			if macUpper != "" {
				activeMACs = append(activeMACs, macUpper)
				if ip := strings.TrimSpace(h.IPAddress); ip != "" {
					activeMACIPs[macUpper] = ip
				}
			}
		} else {
			firstSeen = cs.FirstSeen
			lastSeen = cs.LastSeen
		}
		iface := normalizeInterface(h.InterfaceType)
		eh := EnrichedHost{
			MAC:                h.MACAddress,
			Name:               name,
			IP:                 h.IPAddress,
			AddressSource:      h.AddressSource,
			LeaseTimeRemaining: h.LeaseTimeRemaining,
			Active:             h.Active,
			Interface:          iface,
			Port:               h.Port,
			SpeedMbps:          h.Speed,
			Guest:              h.Guest,
			VPN:                h.VPN,
			UpdateAvailable:    h.UpdateAvailable,
			WANBlocked:         h.Disallow,
			FirstSeen:          firstSeen,
			LastSeen:           lastSeen,
		}
		if meta, ok := wlanByMAC[h.MACAddress]; ok {
			eh.Band = meta.band
			if meta.signalPercent > 0 {
				sig := meta.signalPercent
				eh.SignalPercent = &sig
				dbm := signalPercentToDBM(meta.signalPercent)
				eh.SignalDBM = &dbm
			}
			if meta.speedMbps > eh.SpeedMbps {
				eh.SpeedMbps = meta.speedMbps
			}
			if meta.guest {
				eh.Guest = true
			}
			if eh.Interface == "" || eh.Interface == "Other" {
				eh.Interface = "Wi-Fi"
			}
		} else if wlanErr != nil && prevHostsSnapshot != nil {
			if ph, ok := prevHostsSnapshot[h.MACAddress]; ok {
				eh.Band = ph.Band
				eh.SignalPercent = ph.SignalPercent
				eh.SignalDBM = ph.SignalDBM
				if ph.Guest && !eh.Guest {
					eh.Guest = true
				}
				if (eh.Interface == "" || eh.Interface == "Other") && ph.Interface != "" {
					eh.Interface = ph.Interface
				}
			}
		}
		if eh.Active {
			activeCount++
			switch {
			case eh.VPN:
				vpnCount++
			case eh.Guest:
				guestCount++
			case strings.EqualFold(eh.Interface, "LAN"):
				lanCount++
			case strings.EqualFold(eh.Interface, "Wi-Fi"):
				wlanCount++
			}
		}
		enriched = append(enriched, eh)
		if eh.MAC != "" {
			hostByMAC[eh.MAC] = eh
		}
	}

	// Build flattened station snapshots.
	stations := make([]StationSnapshot, 0)
	for _, r := range radios {
		bandLabel := r.Band
		if r.IsGuest {
			bandLabel = "Guest"
		}
		for _, st := range r.Stations {
			name := st.MACAddress
			ip := st.IPAddress
			if h, ok := hostByMAC[st.MACAddress]; ok {
				if h.Name != "" {
					name = h.Name
				}
				if ip == "" {
					ip = h.IP
				}
			}
			var sigDBM *int
			if st.SignalStrength > 0 {
				d := signalPercentToDBM(st.SignalStrength)
				sigDBM = &d
			}
			rxMbps := st.SpeedRX
			if rxMbps <= 0 {
				rxMbps = st.Speed
			}
			stations = append(stations, StationSnapshot{
				MAC:           st.MACAddress,
				Name:          name,
				IP:            ip,
				Band:          bandLabel,
				SignalPercent: st.SignalStrength,
				SignalDBM:     sigDBM,
				RXMbps:        rxMbps,
				TXMbps:        st.Speed,
				ChannelWidth:  st.ChannelWidth,
			})
		}
	}

	if wlanErr == nil {
		if raw, err := json.Marshal(WLANSnapshot{Radios: radios, Stations: stations}); err == nil {
			if err := c.store.SaveSnapshot(ctx, "wlan", raw, now); err != nil {
				degraded = true
				c.log.Warn("failed to save wlan snapshot", "err", err)
			}
		}
	}
	if len(activeMACs) > 0 {
		if err := c.store.UpsertClientLastSeen(ctx, activeMACs, now); err != nil {
			degraded = true
			c.log.Warn("failed to persist client_state", "err", err)
		}
	}
	if len(activeMACIPs) > 0 {
		if err := c.store.UpsertClientIPs(ctx, activeMACIPs, now); err != nil {
			degraded = true
			c.log.Warn("failed to persist client_ip_history", "err", err)
		}
	}
	if raw, err := json.Marshal(enriched); err == nil {
		if err := c.store.SaveSnapshot(ctx, "hosts", raw, now); err != nil {
			degraded = true
			c.log.Warn("failed to save hosts snapshot", "err", err)
		}
	}
	if err := c.store.InsertClientPresenceSample(ctx, store.ClientPresenceSample{
		TS:           now,
		TotalHosts:   len(enriched),
		ActiveHosts:  activeCount,
		WLANClients:  wlanCount,
		LANClients:   lanCount,
		GuestClients: guestCount,
		VPNClients:   vpnCount,
	}); err != nil {
		degraded = true
		c.log.Warn("failed to insert client presence sample", "err", err)
	}
	c.diffHosts(ctx, now, hostByMAC, wlanErr != nil, &degraded)

	// Best-effort Mesh topology graph.
	if mesh, err := c.client.GetMeshList(ctx); err == nil && mesh != nil {
		topo := buildMeshTopology(mesh, wlanByMAC, hostByMAC)
		if raw, err := json.Marshal(topo); err == nil {
			if err := c.store.SaveSnapshot(ctx, "mesh", raw, now); err != nil {
				degraded = true
				c.log.Warn("failed to save mesh snapshot", "err", err)
			}
		}
	} else {
		degraded = true
	}

	// Best-effort LAN Ethernet and DHCP stats.
	if ethInfo, ethStats, dhcp, err := c.client.GetLANAndDHCP(ctx); err == nil {
		ld := LANDHCPSnapshot{
			Ports: []LANPort{},
		}
		if len(ethInfo) > 0 {
			ld.Ports = []LANPort{{
				Index:      1,
				Name:       "LAN",
				Enabled:    strings.EqualFold(ethInfo["NewEnable"], "1") || strings.EqualFold(ethInfo["NewEnable"], "true"),
				Status:     ethInfo["NewStatus"],
				MaxBitRate: int(parseInt64Safe(ethInfo["NewMaxBitRate"])),
				DuplexMode: ethInfo["NewDuplexMode"],
				MAC:        ethInfo["NewMACAddress"],
			}}
		}
		if ethStats != nil {
			ld.BytesRX = parseInt64Safe(ethStats["NewBytesReceived"])
			ld.BytesTX = parseInt64Safe(ethStats["NewBytesSent"])
			ld.PacketsRX = parseInt64Safe(ethStats["NewPacketsReceived"])
			ld.PacketsTX = parseInt64Safe(ethStats["NewPacketsSent"])
		}
		if dhcp != nil {
			ld.DHCPEnable = strings.EqualFold(dhcp["NewDHCPServerEnable"], "1") || strings.EqualFold(dhcp["NewDHCPServerEnable"], "true")
			ld.DHCPRelay = strings.EqualFold(dhcp["NewDHCPRelay"], "1") || strings.EqualFold(dhcp["NewDHCPRelay"], "true")
			ld.DNSServers = strings.TrimSpace(dhcp["NewDNSServers"])
			ld.MinIP = dhcp["NewMinAddress"]
			ld.MaxIP = dhcp["NewMaxAddress"]
			ld.SubnetMask = dhcp["NewSubnetMask"]
			ld.Gateway = dhcp["NewIPRouters"]
			ld.Domain = dhcp["NewDomainName"]
		}
		if raw, err := json.Marshal(ld); err == nil {
			if err := c.store.SaveSnapshot(ctx, "lan_dhcp", raw, now); err != nil {
				degraded = true
				c.log.Warn("failed to save lan_dhcp snapshot", "err", err)
			}
		}
	}

	c.publishSimple("clients", now)
	if wlanErr == nil {
		c.publishSimple("wlan", now)
	}
	return degraded, nil
}

func (c *Collector) pollRare(ctx context.Context) (bool, error) {
	now := time.Now().Unix()
	degraded := false

	devSnap, rawLog, err := c.client.GetDeviceSnapshot(ctx)
	if err != nil {
		return false, err
	}
	if raw, err := json.Marshal(devSnap); err == nil {
		if err := c.store.SaveSnapshot(ctx, "device", raw, now); err != nil {
			degraded = true
			c.log.Warn("failed to save device snapshot", "err", err)
		}
	}
	if rawLog != "" {
		loc := fritz.ResolveRouterLocation(devSnap.LocalTime)
		parsed := fritz.ParseDeviceLogInLocation(rawLog, loc)
		if len(parsed) > 0 {
			inputs := make([]store.DeviceLogInput, 0, len(parsed))
			for _, e := range parsed {
				inputs = append(inputs, store.DeviceLogInput{
					TS:       e.Timestamp,
					RawTime:  e.RawTime,
					Category: e.Category,
					Message:  e.Message,
				})
			}
			if _, err := c.store.UpsertDeviceLogs(ctx, inputs, now); err != nil {
				degraded = true
				c.log.Warn("failed to upsert device logs", "err", err)
			} else {
				c.publishSimple("logs", now)
			}
		}
	}

	tel := c.client.GetTelephonyWithLocalTime(ctx, devSnap.LocalTime)
	if tel.Available {
		if raw, err := json.Marshal(tel); err == nil {
			if err := c.store.SaveSnapshot(ctx, "telephony", raw, now); err != nil {
				degraded = true
				c.log.Warn("failed to save telephony snapshot", "err", err)
			}
		}
	} else if _, _, exists, _ := c.store.LoadSnapshot(ctx, "telephony"); !exists {
		if raw, err := json.Marshal(tel); err == nil {
			if err := c.store.SaveSnapshot(ctx, "telephony", raw, now); err != nil {
				degraded = true
				c.log.Warn("failed to save telephony snapshot", "err", err)
			}
		}
	}

	shDevices, shAvail, shErr := c.client.GetHomeautoDevices(ctx)
	if shErr != nil {
		degraded = true
		c.log.Debug("smart home unavailable", "err", shErr)
	} else {
		shSnap := SmartHomeSnapshot{
			Available: shAvail,
			Devices:   shDevices,
		}
		if shSnap.Devices == nil {
			shSnap.Devices = []fritz.HomeautoDevice{}
		}
		if raw, err := json.Marshal(shSnap); err == nil {
			if err := c.store.SaveSnapshot(ctx, "smarthome", raw, now); err != nil {
				degraded = true
				c.log.Warn("failed to save smarthome snapshot", "err", err)
			}
		}
	}

	c.publishSimple("device", now)
	return degraded, nil
}

func isUnsupportedDSL(err error) bool {
	var fault *fritz.SOAPFaultError
	if !errors.As(err, &fault) {
		return false
	}
	return fault.HTTPStatus == 404 ||
		fault.UPnPErrorCode == 401 ||
		fault.UPnPErrorCode == 501 ||
		fault.UPnPErrorCode == 602
}

func isEcoAuthOrUnsupported(err error) bool {
	if errors.Is(err, fritz.ErrInvalidCredentials) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unauthorized") ||
		strings.Contains(msg, "http 401") ||
		strings.Contains(msg, "http 403") ||
		strings.Contains(msg, "http 404") ||
		strings.Contains(msg, "invalid session")
}

func normalizeInterface(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(low, "802.11") || strings.Contains(low, "wlan") || strings.Contains(low, "wifi"):
		return "Wi-Fi"
	case strings.Contains(low, "ethernet") || strings.Contains(low, "lan"):
		return "LAN"
	case strings.Contains(low, "plc") || strings.Contains(low, "powerline"):
		return "Powerline"
	case raw == "":
		return "Other"
	default:
		return raw
	}
}

func signalPercentToDBM(pct int) int {
	if pct <= 0 {
		return -100
	}
	if pct >= 100 {
		return -30
	}
	// Linear approximation commonly used for Wi-Fi quality % -> dBm display.
	return -100 + (pct*70)/100
}

func parseInt64Safe(s string) int64 {
	trimmed := strings.TrimSpace(s)
	end := 0
	for end < len(trimmed) && trimmed[end] >= '0' && trimmed[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	v, err := strconv.ParseInt(trimmed[:end], 10, 64)
	if err != nil {
		return 0
	}
	return v
}
