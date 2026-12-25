package collector

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"fritz-dashboard/internal/config"
	"fritz-dashboard/internal/fritz"
	"fritz-dashboard/internal/store"
)

func TestBuildMeshTopologyMultiLevelBFS(t *testing.T) {
	mesh := &fritz.MeshList{
		Nodes: []fritz.MeshNode{
			{
				UID:        "master",
				DeviceName: "FRITZ!Box Master",
				DeviceMAC:  "02:00:00:00:00:01",
				MeshRole:   "master",
				IsMeshed:   true,
			},
			{
				UID:        "rep-1",
				DeviceName: "Repeater Living Room",
				DeviceMAC:  "02:00:00:00:00:02",
				MeshRole:   "slave",
				IsMeshed:   true,
				NodeInterfaces: []fritz.MeshInterface{
					{
						Type:           "WLAN",
						Name:           "5GHz",
						CurrentChannel: 36,
						NodeLinks: []fritz.MeshLink{
							// Intentionally reversed (node_1_uid is child, node_2_uid is parent).
							{
								State:         "CONNECTED",
								Node1UID:      "rep-1",
								Node2UID:      "master",
								CurDataRateRX: 866000,
								CurDataRateTX: 780000,
							},
						},
					},
					{
						Type: "WLAN",
						Name: "2.4GHz",
						NodeLinks: []fritz.MeshLink{
							{
								State:         "CONNECTED",
								Node1UID:      "client-1",
								Node2UID:      "rep-1",
								CurDataRateRX: 144000,
								CurDataRateTX: 130000,
							},
						},
					},
				},
			},
			{
				UID:        "client-1",
				DeviceName: "Living Room TV",
				DeviceMAC:  "02:00:00:00:00:10",
				MeshRole:   "",
				IsMeshed:   false,
			},
			{
				UID:        "ghost-disconnected",
				DeviceName: "Old Phone",
				DeviceMAC:  "02:00:00:00:00:99",
				NodeInterfaces: []fritz.MeshInterface{
					{
						Type: "WLAN",
						NodeLinks: []fritz.MeshLink{
							{
								State:    "DISCONNECTED",
								Node1UID: "ghost-disconnected",
								Node2UID: "master",
							},
						},
					},
				},
			},
		},
	}

	wlanMetaMap := map[string]wlanMeta{
		"02:00:00:00:00:10": {band: "5GHz", signalPercent: 78},
	}
	hosts := map[string]EnrichedHost{
		"02:00:00:00:00:01": {MAC: "02:00:00:00:00:01", IP: "192.0.2.1", Name: "FRITZ!Box Master"},
		"02:00:00:00:00:02": {MAC: "02:00:00:00:00:02", IP: "192.0.2.2", Name: "Repeater Living Room"},
		"02:00:00:00:00:10": {MAC: "02:00:00:00:00:10", IP: "192.0.2.10", Name: "Living Room TV"},
	}

	topo := buildMeshTopology(mesh, wlanMetaMap, hosts)
	if !topo.Available {
		t.Fatalf("expected topology to be available")
	}
	if len(topo.Nodes) != 3 {
		t.Fatalf("got %d nodes, want 3 (disconnected ghost excluded): %+v", len(topo.Nodes), topo.Nodes)
	}

	byID := make(map[string]TopologyNode, len(topo.Nodes))
	for _, n := range topo.Nodes {
		byID[n.ID] = n
	}
	if byID["master"].Depth != 0 || byID["rep-1"].Depth != 1 || byID["client-1"].Depth != 2 {
		t.Fatalf("unexpected depths: master=%d rep-1=%d client-1=%d",
			byID["master"].Depth, byID["rep-1"].Depth, byID["client-1"].Depth)
	}
	if byID["client-1"].IP != "192.0.2.10" || byID["rep-1"].IP != "192.0.2.2" {
		t.Fatalf("expected host IP enrichment: %+v", byID)
	}

	if len(topo.Links) != 2 {
		t.Fatalf("got %d links, want 2: %+v", len(topo.Links), topo.Links)
	}
	linkMap := make(map[string]TopologyLink)
	for _, l := range topo.Links {
		linkMap[l.Source+"->"+l.Target] = l
	}
	if _, ok := linkMap["master->rep-1"]; !ok {
		t.Fatalf("expected master->rep-1 oriented edge, got %+v", topo.Links)
	}
	clientLink, ok := linkMap["rep-1->client-1"]
	if !ok {
		t.Fatalf("expected rep-1->client-1 oriented edge, got %+v", topo.Links)
	}
	if clientLink.Type != "wifi" || clientLink.SignalPercent != 78 || clientLink.RXMbps != 144 {
		t.Fatalf("unexpected client link metadata: %+v", clientLink)
	}
}

func TestAdaptiveFastTierSwitchesOnSubscriber(t *testing.T) {
	hub := NewHub()
	cfg := &config.Config{
		PollFastInterval:     60 * time.Millisecond,
		PollFastIdleInterval: 5 * time.Second,
		PollMediumInterval:   time.Hour,
		PollSlowInterval:     time.Hour,
		PollRareInterval:     time.Hour,
	}
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	col := New(cfg, nil, nil, st, hub, nil)
	if col.fastInterval() != cfg.PollFastIdleInterval {
		t.Fatalf("expected idle interval when no subscribers, got %s", col.fastInterval())
	}

	var calls atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	col.wg.Add(1)
	go func() {
		defer col.wg.Done()
		var lastRun time.Time
		run := func() {
			lastRun = time.Now()
			calls.Add(1)
			col.setTierInterval("fast", col.fastInterval())
		}
		run()
		timer := time.NewTimer(col.fastInterval())
		defer timer.Stop()
		reset := func(d time.Duration) {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(d)
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				run()
				reset(col.fastInterval())
			case <-hub.ActivityChan():
				iv := col.fastInterval()
				col.setTierInterval("fast", iv)
				if hub.SubscriberCount() > 0 && time.Since(lastRun) >= cfg.PollFastInterval {
					run()
				}
				reset(iv)
			}
		}
	}()

	time.Sleep(150 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("idle calls = %d, want 1", got)
	}

	_, unsub := hub.Subscribe()
	time.Sleep(160 * time.Millisecond)
	unsub()
	if got := calls.Load(); got < 3 {
		t.Fatalf("expected accelerated polls while subscribed, got %d", got)
	}
	if col.fastInterval() != cfg.PollFastIdleInterval {
		t.Fatalf("expected return to idle interval after unsubscribe, got %s", col.fastInterval())
	}
	cancel()
	col.Wait()
}
