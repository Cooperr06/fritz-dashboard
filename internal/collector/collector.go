package collector

import (
	"context"
	"encoding/json"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"fritz-dashboard/internal/config"
	"fritz-dashboard/internal/store"
)

// Collector runs 4 independent fault-isolated polling tiers plus maintenance rollups/pruning.
type Collector struct {
	cfg     *config.Config
	client  FritzClient
	ecoStat EcoStatProvider
	store   CollectorStore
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

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return rv.IsNil()
	default:
		return false
	}
}

// New constructs a Collector instance. ecoStat may be nil when disabled.
func New(cfg *config.Config, client FritzClient, ecoStat EcoStatProvider, st CollectorStore, hub *Hub, log *slog.Logger) *Collector {
	if isNil(client) {
		client = nil
	}
	if isNil(ecoStat) {
		ecoStat = nil
	}
	if isNil(st) {
		st = nil
	}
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

func (c *Collector) publishSimple(eventType string, ts int64) {
	data, _ := json.Marshal(map[string]int64{"ts": ts})
	c.hub.Publish(Event{Type: eventType, Data: data})
}
