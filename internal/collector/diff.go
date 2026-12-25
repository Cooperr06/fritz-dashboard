package collector

import (
	"context"
	"fmt"

	"fritz-dashboard/internal/store"
)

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
