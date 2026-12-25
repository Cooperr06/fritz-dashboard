package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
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
	IPv6FirewallEnabled *bool               `json:"ipv6_firewall_enabled"`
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
	SignalPercent *int   `json:"signal_percent"`
	Guest         bool   `json:"guest"`
	VPN           bool   `json:"vpn"`
	FirstSeen     int64  `json:"first_seen,omitempty"`
	LastSeen      int64  `json:"last_seen"`
}

// StationSnapshot holds a WLAN station enriched with hostname/IP/band.
type StationSnapshot struct {
	MAC           string `json:"mac"`
	Name          string `json:"name"`
	IP            string `json:"ip"`
	Band          string `json:"band"`
	SignalPercent int    `json:"signal_percent"`
	SignalDBM     *int   `json:"signal_dbm"`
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
	ID    string `json:"id"`
	Name  string `json:"name"`
	Role  string `json:"role"`
	IP    string `json:"ip"`
	MAC   string `json:"mac"`
	Depth int    `json:"depth"`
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
	ErrorsRX   *int64    `json:"errors_rx"`
	ErrorsTX   *int64    `json:"errors_tx"`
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

	mu              sync.RWMutex
	health          map[string]TierHealth
	prevRX          int64
	prevTX          int64
	hasPrevCnt      bool
	prevWAN         *WANSnapshot
	prevHosts       map[string]EnrichedHost
	dslProbed       bool
	dslAvail        bool
	ecoAvail        bool
	ecoSkipped      bool
	ecoConsecErrs   int
	ecoBackoffUntil time.Time

	wg sync.WaitGroup
}

// New constructs a Collector instance. ecoStat may be nil when disabled.
func New(cfg *config.Config, client *fritz.Client, ecoStat *fritz.EcoStatClient, st *store.Store, hub *Hub, log *slog.Logger) *Collector {
	if log == nil {
		log = slog.Default()
	}
	fastInterval := cfg.PollFastIdleInterval
	if fastInterval <= 0 {
		fastInterval = 60 * time.Second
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
			"fast":   {Tier: "fast", IntervalSeconds: int(fastInterval.Seconds()), Status: "pending"},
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

	c.startAdaptiveFastTier(ctx)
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

func (c *Collector) fastInterval() time.Duration {
	if c.hub != nil && c.hub.SubscriberCount() > 0 {
		return c.cfg.PollFastInterval
	}
	if c.cfg.PollFastIdleInterval > 0 {
		return c.cfg.PollFastIdleInterval
	}
	return c.cfg.PollFastInterval
}

func (c *Collector) setTierInterval(name string, interval time.Duration) {
	secs := int(interval.Seconds())
	if secs < 1 && interval > 0 {
		secs = 1
	}
	c.mu.Lock()
	h := c.health[name]
	h.IntervalSeconds = secs
	c.health[name] = h
	c.mu.Unlock()
}

func (c *Collector) startAdaptiveFastTier(ctx context.Context) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		var lastRun time.Time
		runNow := func() {
			iv := c.fastInterval()
			c.setTierInterval("fast", iv)
			lastRun = time.Now()
			c.execTier(ctx, "fast", iv, c.pollFast)
		}

		runNow()

		timer := time.NewTimer(c.fastInterval())
		defer timer.Stop()

		var actCh <-chan struct{}
		if c.hub != nil {
			actCh = c.hub.ActivityChan()
		}

		resetTimer := func(d time.Duration) {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(d)
		}

		minCooldown := c.cfg.PollFastInterval / 4
		if minCooldown > 2*time.Second {
			minCooldown = 2 * time.Second
		}
		if minCooldown < 10*time.Millisecond {
			minCooldown = 10 * time.Millisecond
		}

		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				runNow()
				resetTimer(c.fastInterval())
			case <-actCh:
				iv := c.fastInterval()
				c.setTierInterval("fast", iv)
				elapsed := time.Since(lastRun)
				if c.hub != nil && c.hub.SubscriberCount() > 0 && elapsed >= c.cfg.PollFastInterval {
					runNow()
					resetTimer(c.fastInterval())
				} else {
					remaining := iv - elapsed
					if remaining < minCooldown {
						remaining = minCooldown
					}
					resetTimer(remaining)
				}
			}
		}
	}()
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

func (c *Collector) diffWAN(ctx context.Context, now int64, curr *WANSnapshot, degraded *bool) {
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
			if err := c.store.InsertWANEvent(ctx, store.WANEvent{
				TS:        now,
				EventType: ch.typ,
				OldValue:  ch.oldV,
				NewValue:  ch.newV,
			}); err != nil {
				*degraded = true
				c.log.Warn("failed to insert wan event", "err", err)
			}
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
			}
		} else {
			firstSeen = cs.FirstSeen
			lastSeen = cs.LastSeen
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
			FirstSeen: firstSeen,
			LastSeen:  lastSeen,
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
			stations = append(stations, StationSnapshot{
				MAC:           st.MACAddress,
				Name:          name,
				IP:            ip,
				Band:          bandLabel,
				SignalPercent: st.SignalStrength,
				SignalDBM:     sigDBM,
				RXMbps:        st.Speed,
				TXMbps:        st.Speed,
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

func (c *Collector) diffHosts(ctx context.Context, now int64, curr map[string]EnrichedHost, skipIfaceChange bool, degraded *bool) {
	c.mu.Lock()
	prev := c.prevHosts
	c.prevHosts = curr
	c.mu.Unlock()

	if prev == nil {
		return
	}
	insertEv := func(ev store.ClientEvent) {
		if err := c.store.InsertClientEvent(ctx, ev); err != nil {
			*degraded = true
			c.log.Warn("failed to insert client event", "err", err)
		}
	}
	for mac, ch := range curr {
		ph, existed := prev[mac]
		if !existed {
			if ch.Active {
				insertEv(store.ClientEvent{
					TS: now, MAC: mac, Hostname: ch.Name, IP: ch.IP, EventType: "online", Interface: ch.Interface, Details: ch.Interface,
				})
			}
			continue
		}
		if !ph.Active && ch.Active {
			insertEv(store.ClientEvent{
				TS: now, MAC: mac, Hostname: ch.Name, IP: ch.IP, EventType: "online", Interface: ch.Interface, Details: ch.Interface,
			})
		} else if ph.Active && !ch.Active {
			insertEv(store.ClientEvent{
				TS: now, MAC: mac, Hostname: ch.Name, IP: ph.IP, EventType: "offline", Interface: ph.Interface, Details: ph.Interface,
			})
		} else if ch.Active && ph.IP != ch.IP && ch.IP != "" {
			insertEv(store.ClientEvent{
				TS: now, MAC: mac, Hostname: ch.Name, IP: ch.IP, EventType: "ip_change", Details: fmt.Sprintf("%s -> %s", ph.IP, ch.IP),
			})
		} else if !skipIfaceChange && ph.Interface != ch.Interface && ch.Active {
			insertEv(store.ClientEvent{
				TS: now, MAC: mac, Hostname: ch.Name, IP: ch.IP, EventType: "iface_change", Details: fmt.Sprintf("%s -> %s", ph.Interface, ch.Interface),
			})
		}
	}
	// Detect active hosts that vanished completely from hostlist.lua.
	for mac, ph := range prev {
		if !ph.Active {
			continue
		}
		if _, stillPresent := curr[mac]; !stillPresent {
			insertEv(store.ClientEvent{
				TS: now, MAC: mac, Hostname: ph.Name, IP: ph.IP, EventType: "offline", Interface: ph.Interface, Details: ph.Interface,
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
					if m, ok := wlanUpper[strings.ToUpper(peerNode.DeviceMAC)]; ok {
						if band == "" {
							band = m.band
						}
						if m.signalPercent > sig {
							sig = m.signalPercent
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
		mac := strings.ToUpper(strings.TrimSpace(n.DeviceMAC))
		host := hostUpper[mac]
		role := strings.ToLower(strings.TrimSpace(n.MeshRole))
		if id == masterID {
			role = "master"
		} else if role == "" {
			if n.IsMeshed {
				role = "repeater"
			} else {
				role = "client"
			}
		}
		name := strings.TrimSpace(n.DeviceName)
		if name == "" {
			name = host.Name
		}
		if name == "" {
			name = strings.TrimSpace(n.DeviceModel)
		}
		if name == "" {
			name = mac
		}
		topo.Nodes = append(topo.Nodes, TopologyNode{
			ID:    id,
			Name:  name,
			Role:  role,
			IP:    host.IP,
			MAC:   mac,
			Depth: depthByID[id],
		})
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
