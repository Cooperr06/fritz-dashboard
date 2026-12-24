package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"fritz-dashboard/internal/config"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

// TierHealth reports operational status for a single collector tier.
type TierHealth struct {
	Tier              string `json:"tier"`
	IntervalSeconds   int    `json:"interval_seconds"`
	Status            string `json:"status"` // pending | ok | degraded | error
	LastRunTS         int64  `json:"last_run_ts"`
	LastOKTS          int64  `json:"last_ok_ts"`
	DurationMS        int64  `json:"duration_ms"`
	ConsecutiveErrors int    `json:"consecutive_errors"`
	LastError         string `json:"last_error"`
}

// WANSnapshot is the cached JSON representation of WAN/addressing/DDNS/port mappings.
type WANSnapshot struct {
	Status              string              `json:"status"`
	ConnectionType      string              `json:"connection_type"`
	Provider            string              `json:"provider"`
	UptimeSeconds       int64               `json:"uptime_seconds"`
	IPv4                string              `json:"ipv4"`
	Gateway             string              `json:"gateway"`
	DNSIPv4             []string            `json:"dns_ipv4"`
	IPv6                string              `json:"ipv6"`
	IPv6Prefix          string              `json:"ipv6_prefix"`
	DNSIPv6             []string            `json:"dns_ipv6"`
	IPv6FirewallEnabled bool                `json:"ipv6_firewall_enabled"`
	DDNSEnabled         bool                `json:"ddns_enabled"`
	DDNSProvider        string              `json:"ddns_provider"`
	DDNSDomain          string              `json:"ddns_domain"`
	DDNSStatus          string              `json:"ddns_status"`
	MyFritzEnabled      bool                `json:"myfritz_enabled"`
	MyFritzState        string              `json:"myfritz_state"`
	PortMappings        []fritz.PortMapping `json:"port_mappings"`
}

// EnrichedHost combines hostlist.lua entries with WLAN station RSSI/speed/band details.
type EnrichedHost struct {
	MAC           string `json:"mac"`
	Name          string `json:"name"`
	IP            string `json:"ip"`
	Active        bool   `json:"active"`
	Interface     string `json:"interface"`
	Band          string `json:"band"`
	SpeedMbps     int    `json:"speed_mbps"`
	SignalDBM     *int   `json:"signal_dbm"`
	SignalPercent int    `json:"signal_percent"`
	Guest         bool   `json:"guest"`
	VPN           bool   `json:"vpn"`
	LastSeen      int64  `json:"last_seen"`
}

// StationSnapshot holds a WLAN station enriched with hostname/IP/band.
type StationSnapshot struct {
	MAC           string `json:"mac"`
	Name          string `json:"name"`
	IP            string `json:"ip"`
	Band          string `json:"band"`
	SignalPercent int    `json:"signal_percent"`
	SignalDBM     int    `json:"signal_dbm"`
	RXMbps        int    `json:"rx_mbps"`
	TXMbps        int    `json:"tx_mbps"`
}

// WLANSnapshot holds radio configs and flattened station entries.
type WLANSnapshot struct {
	Radios   []fritz.WLANRadio `json:"radios"`
	Stations []StationSnapshot `json:"stations"`
}

// TopologyNode represents a node in the simplified mesh topology graph.
type TopologyNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
}

// TopologyLink represents an edge in the simplified mesh topology graph.
type TopologyLink struct {
	Source        string `json:"source"`
	Target        string `json:"target"`
	Type          string `json:"type"`
	Band          string `json:"band"`
	RXMbps        int    `json:"rx_mbps"`
	TXMbps        int    `json:"tx_mbps"`
	SignalPercent int    `json:"signal_percent"`
}

// MeshTopology holds UI-ready topology data.
type MeshTopology struct {
	Available bool           `json:"available"`
	Nodes     []TopologyNode `json:"nodes"`
	Links     []TopologyLink `json:"links"`
}

// LANPort represents Ethernet port status.
type LANPort struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Status     string `json:"status"`
	MaxBitRate int    `json:"max_bit_rate"`
	DuplexMode string `json:"duplex_mode"`
	MAC        string `json:"mac"`
}

// LANDHCPSnapshot holds Ethernet stats and DHCP configuration.
type LANDHCPSnapshot struct {
	Ports      []LANPort `json:"ports"`
	BytesRX    int64     `json:"bytes_rx"`
	BytesTX    int64     `json:"bytes_tx"`
	ErrorsRX   int64     `json:"errors_rx"`
	ErrorsTX   int64     `json:"errors_tx"`
	DHCPEnable bool      `json:"dhcp_enabled"`
	MinIP      string    `json:"min_ip"`
	MaxIP      string    `json:"max_ip"`
	SubnetMask string    `json:"subnet_mask"`
	Gateway    string    `json:"gateway"`
	Domain     string    `json:"domain"`
}

// SmartHomeSnapshot holds Smart Home devices and availability.
type SmartHomeSnapshot struct {
	Available bool                   `json:"available"`
	Devices   []fritz.HomeautoDevice `json:"devices"`
}

// Collector runs 4 independent fault-isolated polling tiers plus maintenance rollups/pruning.
type Collector struct {
	cfg     *config.Config
	client  *fritz.Client
	ecoStat *fritz.EcoStatClient
	store   *store.Store
	hub     *Hub
	log     *slog.Logger

	mu         sync.RWMutex
	health     map[string]TierHealth
	prevRX     int64
	prevTX     int64
	hasPrevCnt bool
	prevWAN    *WANSnapshot
	prevHosts  map[string]EnrichedHost
	dslProbed  bool
	dslAvail   bool
	ecoAvail   bool
	ecoSkipped bool

	wg sync.WaitGroup
}

// New constructs a Collector instance. ecoStat may be nil when disabled.
func New(cfg *config.Config, client *fritz.Client, ecoStat *fritz.EcoStatClient, st *store.Store, hub *Hub, log *slog.Logger) *Collector {
	if log == nil {
		log = slog.Default()
	}
	c := &Collector{
		cfg:      cfg,
		client:   client,
		ecoStat:  ecoStat,
		store:    st,
		hub:      hub,
		log:      log,
		ecoAvail: ecoStat != nil,
		health: map[string]TierHealth{
			"fast":   {Tier: "fast", IntervalSeconds: int(cfg.PollFastInterval.Seconds()), Status: "pending"},
			"medium": {Tier: "medium", IntervalSeconds: int(cfg.PollMediumInterval.Seconds()), Status: "pending"},
			"slow":   {Tier: "slow", IntervalSeconds: int(cfg.PollSlowInterval.Seconds()), Status: "pending"},
			"rare":   {Tier: "rare", IntervalSeconds: int(cfg.PollRareInterval.Seconds()), Status: "pending"},
		},
	}
	return c
}

// Start hydrates previous snapshots from SQLite and launches the 4 tier loops
// plus the 5-minute rollup/retention maintenance loop asynchronously.
func (c *Collector) Start(ctx context.Context) {
	c.hydrateSnapshots(ctx)

	c.startTier(ctx, "fast", c.cfg.PollFastInterval, c.pollFast)
	c.startTier(ctx, "medium", c.cfg.PollMediumInterval, c.pollMedium)
	c.startTier(ctx, "slow", c.cfg.PollSlowInterval, c.pollSlow)
	c.startTier(ctx, "rare", c.cfg.PollRareInterval, c.pollRare)

	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.runMaintenance(ctx)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.runMaintenance(ctx)
			}
		}
	}()
}

// Wait blocks until all collector goroutines have exited.
func (c *Collector) Wait() {
	c.wg.Wait()
}

// Health returns a deterministic slice of TierHealth ordered fast, medium, slow, rare.
func (c *Collector) Health() []TierHealth {
	c.mu.RLock()
	defer c.mu.RUnlock()
	order := []string{"fast", "medium", "slow", "rare"}
	out := make([]TierHealth, 0, len(order))
	for _, k := range order {
		out = append(out, c.health[k])
	}
	return out
}

// DSLAvailable reports whether DSL metrics are currently considered available.
func (c *Collector) DSLAvailable() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.dslAvail
}

// EcoStatAvailable reports whether optional ecoStat metrics are available.
func (c *Collector) EcoStatAvailable() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.ecoAvail
}

func (c *Collector) hydrateSnapshots(ctx context.Context) {
	if raw, _, ok, err := c.store.LoadSnapshot(ctx, "wan"); err == nil && ok {
		var w WANSnapshot
		if json.Unmarshal(raw, &w) == nil {
			c.prevWAN = &w
		}
	}
	if raw, _, ok, err := c.store.LoadSnapshot(ctx, "hosts"); err == nil && ok {
		var hosts []EnrichedHost
		if json.Unmarshal(raw, &hosts) == nil {
			m := make(map[string]EnrichedHost, len(hosts))
			for _, h := range hosts {
				if h.MAC != "" {
					m[h.MAC] = h
				}
			}
			c.prevHosts = m
		}
	}
	if raw, _, ok, err := c.store.LoadSnapshot(ctx, "dsl"); err == nil && ok {
		var d struct {
			Available bool `json:"available"`
		}
		if json.Unmarshal(raw, &d) == nil {
			c.dslAvail = d.Available
			c.dslProbed = true
		}
	}
	if t, err := c.store.GetLatestTraffic(ctx); err == nil && t != nil && (t.BytesReceivedTotal > 0 || t.BytesSentTotal > 0) {
		c.prevRX = t.BytesReceivedTotal
		c.prevTX = t.BytesSentTotal
		c.hasPrevCnt = true
	}
}

func (c *Collector) startTier(ctx context.Context, name string, interval time.Duration, fn func(context.Context) (bool, error)) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.execTier(ctx, name, interval, fn)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.execTier(ctx, name, interval, fn)
			}
		}
	}()
}

func (c *Collector) execTier(ctx context.Context, name string, interval time.Duration, fn func(context.Context) (bool, error)) {
	if ctx.Err() != nil {
		return
	}
	timeout := interval
	if timeout < 10*time.Second {
		timeout = 10 * time.Second
	}
	if timeout > 60*time.Second {
		timeout = 60 * time.Second
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	degraded, err := fn(tctx)
	dur := time.Since(start).Milliseconds()
	now := time.Now().Unix()

	c.mu.Lock()
	h := c.health[name]
	h.LastRunTS = now
	h.DurationMS = dur
	if err != nil {
		h.ConsecutiveErrors++
		h.LastError = err.Error()
		if h.ConsecutiveErrors >= 3 {
			h.Status = "error"
		} else {
			h.Status = "degraded"
		}
		c.log.Warn("collector tier error", "tier", name, "err", err, "consecutive_errors", h.ConsecutiveErrors)
	} else {
		h.LastOKTS = now
		h.ConsecutiveErrors = 0
		h.LastError = ""
		if degraded {
			h.Status = "degraded"
		} else {
			h.Status = "ok"
		}
	}
	c.health[name] = h
	c.mu.Unlock()
}

func (c *Collector) runMaintenance(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	mctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	now := time.Now().Unix()
	if err := c.store.ComputeRollups(mctx, now); err != nil {
		c.log.Warn("rollup computation failed", "err", err)
	}
	if err := c.store.PruneRetention(mctx, now, store.RetentionConfig{
		RawDays:        c.cfg.RetentionRawDays,
		TrafficRawDays: c.cfg.RetentionTrafficRawDays,
		Rollup5mDays:   c.cfg.RetentionRollup5mDays,
		Rollup1hDays:   c.cfg.RetentionRollup1hDays,
		LogDays:        c.cfg.RetentionLogDays,
	}); err != nil {
		c.log.Warn("retention pruning failed", "err", err)
	}
}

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

	var deltaRX, deltaTX int64
	if err == nil {
		c.mu.Lock()
		if c.hasPrevCnt && cnt.BytesReceived >= c.prevRX && cnt.BytesSent >= c.prevTX {
			deltaRX = cnt.BytesReceived - c.prevRX
			deltaTX = cnt.BytesSent - c.prevTX
		}
		c.prevRX = cnt.BytesReceived
		c.prevTX = cnt.BytesSent
		c.hasPrevCnt = true
		c.mu.Unlock()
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
		BytesReceivedTotal: cnt.BytesReceived,
		BytesSentTotal:     cnt.BytesSent,
		BytesReceivedDelta: deltaRX,
		BytesSentDelta:     deltaTX,
	}
	if err := c.store.InsertTrafficSample(ctx, sample); err != nil {
		return degraded, err
	}

	payload, _ := json.Marshal(map[string]any{
		"ts":       now,
		"down_bps": sample.DownBPS,
		"up_bps":   sample.UpBPS,
		"mc_bps":   sample.MCBPS,
		"qos": map[string][]int64{
			"ds": {sample.PrioRealtimeBPS, sample.PrioHighBPS, sample.PrioDefaultBPS, sample.PrioLowBPS},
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
		Status:              wan.Status,
		ConnectionType:      wan.ConnectionType,
		Provider:            wan.Provider,
		UptimeSeconds:       wan.UptimeSeconds,
		IPv4:                wan.IPv4,
		Gateway:             wan.Gateway,
		DNSIPv4:             wan.DNSIPv4,
		IPv6:                wan.IPv6,
		IPv6Prefix:          wan.IPv6Prefix,
		DNSIPv6:             wan.DNSIPv6,
		IPv6FirewallEnabled: wan.IPv6FirewallEnabled,
		DDNSEnabled:         wan.DDNSEnabled,
		DDNSProvider:        wan.DDNSProvider,
		DDNSDomain:          wan.DDNSDomain,
		DDNSStatus:          wan.DDNSStatus,
		MyFritzEnabled:      wan.MyFritzEnabled,
		MyFritzState:        wan.MyFritzState,
		PortMappings:        wan.PortMappings,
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

	c.diffWAN(ctx, now, &snap)
	if raw, err := json.Marshal(snap); err == nil {
		_ = c.store.SaveSnapshot(ctx, "wan", raw, now)
	}
	c.publishSimple("wan", now)

	// Optional DSL probing with graceful degradation on non-DSL routers.
	c.mu.RLock()
	shouldPollDSL := !c.dslProbed || c.dslAvail
	c.mu.RUnlock()
	if shouldPollDSL {
		dsl, err := c.client.GetDSLMetrics(ctx)
		if err != nil {
			c.mu.Lock()
			if !c.dslProbed {
				c.dslProbed = true
				c.dslAvail = false
				c.log.Info("DSL service not available on this router; skipping future DSL polls")
			} else {
				degraded = true
			}
			c.mu.Unlock()
			raw, _ := json.Marshal(map[string]bool{"available": false})
			_ = c.store.SaveSnapshot(ctx, "dsl", raw, now)
		} else {
			c.mu.Lock()
			c.dslProbed = true
			c.dslAvail = dsl.Enabled || dsl.DownCurrKBPS > 0 || dsl.UpCurrKBPS > 0 || strings.EqualFold(dsl.Status, "Up")
			avail := c.dslAvail
			c.mu.Unlock()
			raw, _ := json.Marshal(map[string]bool{"available": avail})
			_ = c.store.SaveSnapshot(ctx, "dsl", raw, now)
			if avail {
				_ = c.store.InsertDSLSample(ctx, store.DSLSample{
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
				})
				c.publishSimple("dsl", now)
			}
		}
	}

	// Optional WebUI ecoStat metrics (CPU, RAM, temperature).
	if c.ecoStat != nil {
		c.mu.RLock()
		skipped := c.ecoSkipped
		c.mu.RUnlock()
		if !skipped {
			eco, err := c.ecoStat.FetchEcoStat(ctx)
			if err != nil {
				c.mu.Lock()
				c.ecoAvail = false
				c.mu.Unlock()
				c.log.Debug("ecoStat unavailable", "err", err)
			} else if eco != nil {
				hasData := eco.CPUPct != nil || eco.CPUTempC != nil || eco.RAMStrict != nil
				c.mu.Lock()
				c.ecoAvail = hasData
				c.mu.Unlock()
				if hasData {
					_ = c.store.InsertBoxResourceSample(ctx, store.BoxResourceSample{
						TS:           now,
						CPUPct:       eco.CPUPct,
						CPUTempC:     eco.CPUTempC,
						RAMStrictPct: eco.RAMStrict,
						RAMCachePct:  eco.RAMCache,
						RAMFreePct:   eco.RAMFree,
					})
					c.publishSimple("resources", now)
				}
			}
		}
	}

	return degraded, nil
}

func (c *Collector) diffWAN(ctx context.Context, now int64, curr *WANSnapshot) {
	c.mu.Lock()
	prev := c.prevWAN
	copyCurr := *curr
	c.prevWAN = &copyCurr
	c.mu.Unlock()

	if prev == nil {
		return
	}
	checks := []struct {
		typ  string
		oldV string
		newV string
	}{
		{"status_change", prev.Status, curr.Status},
		{"ipv4_change", prev.IPv4, curr.IPv4},
		{"ipv6_change", prev.IPv6, curr.IPv6},
		{"prefix_change", prev.IPv6Prefix, curr.IPv6Prefix},
	}
	for _, ch := range checks {
		if ch.oldV != ch.newV && (ch.oldV != "" || ch.newV != "") {
			_ = c.store.InsertWANEvent(ctx, store.WANEvent{
				TS:        now,
				EventType: ch.typ,
				OldValue:  ch.oldV,
				NewValue:  ch.newV,
			})
		}
	}
}

type wlanMeta struct {
	band          string
	signalPercent int
	speedMbps     int
	guest         bool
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
		_ = c.store.InsertWLANSamples(ctx, wlanSamples)
	}

	rawHosts, err := c.client.GetHostList(ctx)
	if err != nil {
		return degraded, err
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
		iface := normalizeInterface(h.InterfaceType)
		eh := EnrichedHost{
			MAC:       h.MACAddress,
			Name:      name,
			IP:        h.IPAddress,
			Active:    h.Active,
			Interface: iface,
			SpeedMbps: h.Speed,
			Guest:     h.Guest,
			VPN:       h.VPN,
			LastSeen:  now,
		}
		if meta, ok := wlanByMAC[h.MACAddress]; ok {
			eh.Band = meta.band
			eh.SignalPercent = meta.signalPercent
			if meta.signalPercent > 0 {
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
			default:
				lanCount++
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
			stations = append(stations, StationSnapshot{
				MAC:           st.MACAddress,
				Name:          name,
				IP:            ip,
				Band:          bandLabel,
				SignalPercent: st.SignalStrength,
				SignalDBM:     signalPercentToDBM(st.SignalStrength),
				RXMbps:        st.Speed,
				TXMbps:        st.Speed,
			})
		}
	}

	if raw, err := json.Marshal(WLANSnapshot{Radios: radios, Stations: stations}); err == nil {
		_ = c.store.SaveSnapshot(ctx, "wlan", raw, now)
	}
	if raw, err := json.Marshal(enriched); err == nil {
		_ = c.store.SaveSnapshot(ctx, "hosts", raw, now)
	}
	_ = c.store.InsertClientPresenceSample(ctx, store.ClientPresenceSample{
		TS:           now,
		TotalHosts:   len(enriched),
		ActiveHosts:  activeCount,
		WLANClients:  wlanCount,
		LANClients:   lanCount,
		GuestClients: guestCount,
		VPNClients:   vpnCount,
	})
	c.diffHosts(ctx, now, hostByMAC)

	// Best-effort Mesh topology graph.
	if mesh, err := c.client.GetMeshList(ctx); err == nil && mesh != nil {
		topo := buildMeshTopology(mesh, wlanByMAC)
		if raw, err := json.Marshal(topo); err == nil {
			_ = c.store.SaveSnapshot(ctx, "mesh", raw, now)
		}
	} else {
		degraded = true
	}

	// Best-effort LAN Ethernet and DHCP stats.
	if ethInfo, ethStats, dhcp, err := c.client.GetLANAndDHCP(ctx); err == nil {
		ld := LANDHCPSnapshot{
			Ports: []LANPort{{
				Index:      1,
				Name:       "LAN",
				Enabled:    strings.EqualFold(ethInfo["NewEnable"], "1") || strings.EqualFold(ethInfo["NewEnable"], "true"),
				Status:     ethInfo["NewStatus"],
				MaxBitRate: int(parseInt64Safe(ethInfo["NewMaxBitRate"])),
				DuplexMode: ethInfo["NewDuplexMode"],
				MAC:        ethInfo["NewMACAddress"],
			}},
		}
		if ethStats != nil {
			ld.BytesRX = parseInt64Safe(ethStats["NewBytesReceived"])
			ld.BytesTX = parseInt64Safe(ethStats["NewBytesSent"])
		}
		if dhcp != nil {
			ld.DHCPEnable = strings.EqualFold(dhcp["NewDHCPServerEnable"], "1") || strings.EqualFold(dhcp["NewDHCPServerEnable"], "true")
			ld.MinIP = dhcp["NewMinAddress"]
			ld.MaxIP = dhcp["NewMaxAddress"]
			ld.SubnetMask = dhcp["NewSubnetMask"]
			ld.Gateway = dhcp["NewIPRouters"]
			ld.Domain = dhcp["NewDomainName"]
		}
		if raw, err := json.Marshal(ld); err == nil {
			_ = c.store.SaveSnapshot(ctx, "lan_dhcp", raw, now)
		}
	}

	c.publishSimple("clients", now)
	c.publishSimple("wlan", now)
	return degraded, nil
}

func (c *Collector) diffHosts(ctx context.Context, now int64, curr map[string]EnrichedHost) {
	c.mu.Lock()
	prev := c.prevHosts
	c.prevHosts = curr
	c.mu.Unlock()

	if prev == nil {
		return
	}
	for mac, ch := range curr {
		ph, existed := prev[mac]
		if !existed {
			if ch.Active {
				_ = c.store.InsertClientEvent(ctx, store.ClientEvent{
					TS: now, MAC: mac, Hostname: ch.Name, IP: ch.IP, EventType: "online", Interface: ch.Interface, Details: ch.Interface,
				})
			}
			continue
		}
		if !ph.Active && ch.Active {
			_ = c.store.InsertClientEvent(ctx, store.ClientEvent{
				TS: now, MAC: mac, Hostname: ch.Name, IP: ch.IP, EventType: "online", Interface: ch.Interface, Details: ch.Interface,
			})
		} else if ph.Active && !ch.Active {
			_ = c.store.InsertClientEvent(ctx, store.ClientEvent{
				TS: now, MAC: mac, Hostname: ch.Name, IP: ph.IP, EventType: "offline", Interface: ph.Interface, Details: ph.Interface,
			})
		} else if ph.IP != ch.IP && ch.IP != "" {
			_ = c.store.InsertClientEvent(ctx, store.ClientEvent{
				TS: now, MAC: mac, Hostname: ch.Name, IP: ch.IP, EventType: "ip_change", Interface: ch.Interface, Details: fmt.Sprintf("%s -> %s", ph.IP, ch.IP),
			})
		} else if ph.Interface != ch.Interface && ch.Active {
			_ = c.store.InsertClientEvent(ctx, store.ClientEvent{
				TS: now, MAC: mac, Hostname: ch.Name, IP: ch.IP, EventType: "iface_change", Interface: ch.Interface, Details: fmt.Sprintf("%s -> %s", ph.Interface, ch.Interface),
			})
		}
	}
}

func (c *Collector) pollRare(ctx context.Context) (bool, error) {
	now := time.Now().Unix()
	degraded := false

	devSnap, rawLog, err := c.client.GetDeviceSnapshot(ctx)
	if err != nil {
		return false, err
	}
	if raw, err := json.Marshal(devSnap); err == nil {
		_ = c.store.SaveSnapshot(ctx, "device", raw, now)
	}
	if rawLog != "" {
		parsed := fritz.ParseDeviceLog(rawLog)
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
			} else {
				c.publishSimple("logs", now)
			}
		}
	}

	tel := c.client.GetTelephony(ctx)
	if raw, err := json.Marshal(tel); err == nil {
		_ = c.store.SaveSnapshot(ctx, "telephony", raw, now)
	}

	shDevices, shAvail, shErr := c.client.GetHomeautoDevices(ctx)
	if shErr != nil {
		c.log.Debug("smart home unavailable", "err", shErr)
	}
	shSnap := SmartHomeSnapshot{
		Available: shAvail,
		Devices:   shDevices,
	}
	if shSnap.Devices == nil {
		shSnap.Devices = []fritz.HomeautoDevice{}
	}
	if raw, err := json.Marshal(shSnap); err == nil {
		_ = c.store.SaveSnapshot(ctx, "smarthome", raw, now)
	}

	c.publishSimple("device", now)
	return degraded, nil
}

func (c *Collector) publishSimple(eventType string, ts int64) {
	data, _ := json.Marshal(map[string]int64{"ts": ts})
	c.hub.Publish(Event{Type: eventType, Data: data})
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

func buildMeshTopology(mesh *fritz.MeshList, wlanByMAC map[string]wlanMeta) MeshTopology {
	topo := MeshTopology{
		Available: len(mesh.Nodes) > 0,
		Nodes:     make([]TopologyNode, 0, len(mesh.Nodes)),
		Links:     make([]TopologyLink, 0),
	}
	seenLinks := make(map[string]struct{})
	for _, n := range mesh.Nodes {
		role := strings.ToLower(strings.TrimSpace(n.MeshRole))
		if role == "" {
			if n.IsMeshed {
				role = "repeater"
			} else {
				role = "client"
			}
		}
		topo.Nodes = append(topo.Nodes, TopologyNode{
			ID:   n.UID,
			Name: n.DeviceName,
			Role: role,
			MAC:  strings.ToUpper(n.DeviceMAC),
		})
		for _, iface := range n.NodeInterfaces {
			linkType := "lan"
			if strings.Contains(strings.ToLower(iface.Type), "wlan") || strings.Contains(strings.ToLower(iface.Type), "wifi") {
				linkType = "wifi"
			}
			for _, lnk := range iface.NodeLinks {
				if lnk.Node1UID == "" || lnk.Node2UID == "" {
					continue
				}
				key := lnk.Node1UID + "->" + lnk.Node2UID
				rev := lnk.Node2UID + "->" + lnk.Node1UID
				if _, ok := seenLinks[key]; ok {
					continue
				}
				if _, ok := seenLinks[rev]; ok {
					continue
				}
				seenLinks[key] = struct{}{}
				var sig int
				var band string
				if meta, ok := wlanByMAC[strings.ToUpper(n.DeviceMAC)]; ok {
					sig = meta.signalPercent
					band = meta.band
				}
				topo.Links = append(topo.Links, TopologyLink{
					Source:        lnk.Node1UID,
					Target:        lnk.Node2UID,
					Type:          linkType,
					Band:          band,
					RXMbps:        lnk.CurDataRateRX / 1000,
					TXMbps:        lnk.CurDataRateTX / 1000,
					SignalPercent: sig,
				})
			}
		}
	}
	return topo
}

func parseInt64Safe(s string) int64 {
	var v int64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			v = v*10 + int64(c-'0')
		}
	}
	return v
}
