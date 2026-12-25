package collector

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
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
						Name:           "AP:5G:0",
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
						Name: "AP:2G:0",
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
					{
						Type: "LAN",
						Name: "LAN:1",
						NodeLinks: []fritz.MeshLink{
							{
								State:         "CONNECTED",
								Node1UID:      "lan-child",
								Node2UID:      "rep-1",
								CurDataRateRX: 1000000,
								CurDataRateTX: 1000000,
							},
						},
					},
				},
			},
			{
				UID:        "client-1",
				DeviceName: "Living Room TV",
				DeviceMAC:  "02:00:00:00:00:10",
			},
			{
				UID:        "lan-child",
				DeviceName: "Desktop PC",
				DeviceMAC:  "02:00:00:00:00:20",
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

	// Repeater uplink signal (82%) must apply to master->rep-1, NOT leak onto
	// rep-1->client-1 or rep-1->lan-child.
	wlanMetaMap := map[string]wlanMeta{
		"02:00:00:00:00:02": {band: "5GHz", signalPercent: 82},
		"02:00:00:00:00:10": {band: "2.4GHz", signalPercent: 60},
	}
	hosts := map[string]EnrichedHost{
		"02:00:00:00:00:01": {MAC: "02:00:00:00:00:01", IP: "192.0.2.1", Name: "FRITZ!Box Master"},
		"02:00:00:00:00:02": {MAC: "02:00:00:00:00:02", IP: "192.0.2.2", Name: "Repeater Living Room"},
		"02:00:00:00:00:10": {MAC: "02:00:00:00:00:10", IP: "192.0.2.10", Name: "Living Room TV"},
		"02:00:00:00:00:20": {MAC: "02:00:00:00:00:20", IP: "192.0.2.20", Name: "Desktop PC"},
	}

	topo := buildMeshTopology(mesh, wlanMetaMap, hosts)
	if !topo.Available {
		t.Fatalf("expected topology to be available")
	}
	if len(topo.Nodes) != 4 {
		t.Fatalf("got %d nodes, want 4 (disconnected ghost excluded): %+v", len(topo.Nodes), topo.Nodes)
	}

	byID := make(map[string]TopologyNode, len(topo.Nodes))
	for _, n := range topo.Nodes {
		byID[n.ID] = n
	}
	if byID["master"].Depth != 0 || byID["rep-1"].Depth != 1 || byID["client-1"].Depth != 2 || byID["lan-child"].Depth != 2 {
		t.Fatalf("unexpected depths: %+v", byID)
	}

	linkMap := make(map[string]TopologyLink)
	for _, l := range topo.Links {
		linkMap[l.Source+"->"+l.Target] = l
	}
	uplink := linkMap["master->rep-1"]
	if uplink.Type != "wifi" || uplink.Band != "5GHz" || uplink.SignalPercent != 82 {
		t.Fatalf("unexpected master->rep-1 link: %+v", uplink)
	}
	childWifi := linkMap["rep-1->client-1"]
	if childWifi.Type != "wifi" || childWifi.Band != "2.4GHz" || childWifi.SignalPercent != 0 {
		t.Fatalf("repeater uplink signal leaked onto rep-1->client-1: %+v", childWifi)
	}
	childLAN := linkMap["rep-1->lan-child"]
	if childLAN.Type != "lan" || childLAN.SignalPercent != 0 {
		t.Fatalf("repeater uplink signal leaked onto rep-1->lan-child: %+v", childLAN)
	}

	if got := bandFromMeshInterface(fritz.MeshInterface{Name: "AP:6G:0", Type: "WLAN"}); got != "6GHz" {
		t.Fatalf("bandFromMeshInterface AP:6G:0 = %q, want 6GHz", got)
	}
}

func TestAdaptiveFastTierSwitchesOnSubscriber(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sa := r.Header.Get("SOAPAction")
		if strings.Contains(sa, "X_AVM-DE_GetOnlineMonitor") {
			hits.Add(1)
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:X_AVM-DE_GetOnlineMonitorResponse xmlns:u="urn:test"><Newds_current_bps>1000</Newds_current_bps><Newus_current_bps>500</Newus_current_bps></u:X_AVM-DE_GetOnlineMonitorResponse></s:Body></s:Envelope>`))
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:X_AVM-DE_GetAddonInfosResponse xmlns:u="urn:test"><NewX_AVM_DE_TotalBytesReceived64>100</NewX_AVM_DE_TotalBytesReceived64><NewX_AVM_DE_TotalBytesSent64>50</NewX_AVM_DE_TotalBytesSent64></u:X_AVM-DE_GetAddonInfosResponse></s:Body></s:Envelope>`))
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	tr := fritz.NewTR064Client(u.Hostname(), port, "u", "p", "", true, 2*time.Second)
	igd := fritz.NewIGDClient(u.Hostname(), port, 2*time.Second)
	client := fritz.NewClient(tr, igd)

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

	col := New(cfg, client, nil, st, hub, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	col.startAdaptiveFastTier(ctx)

	time.Sleep(150 * time.Millisecond)
	if got := hits.Load(); got != 1 {
		t.Fatalf("idle hits = %d, want 1", got)
	}

	_, unsub := hub.Subscribe()
	time.Sleep(170 * time.Millisecond)
	unsub()
	if got := hits.Load(); got < 3 {
		t.Fatalf("expected accelerated polls from actual startAdaptiveFastTier while subscribed, got %d", got)
	}
	if col.fastInterval() != cfg.PollFastIdleInterval {
		t.Fatalf("expected return to idle interval after unsubscribe, got %s", col.fastInterval())
	}

	cancel()
	col.Wait()
}

func TestDiffHostsVanishedActiveAndParseInt64Safe(t *testing.T) {
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "diff.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	cfg := &config.Config{
		PollFastInterval:     10 * time.Second,
		PollFastIdleInterval: 60 * time.Second,
		PollMediumInterval:   30 * time.Second,
		PollSlowInterval:     60 * time.Second,
		PollRareInterval:     300 * time.Second,
	}
	col := New(cfg, nil, nil, st, NewHub(), nil)

	ctx := context.Background()
	degraded := false
	col.diffHosts(ctx, 1000, map[string]EnrichedHost{
		"02:00:00:00:00:11": {MAC: "02:00:00:00:00:11", Name: "vanisher", IP: "192.0.2.11", Active: true, Interface: "Wi-Fi"},
		"02:00:00:00:00:12": {MAC: "02:00:00:00:00:12", Name: "dormant", IP: "192.0.2.12", Active: false, Interface: "LAN"},
	}, &degraded)
	// Vanish active host; change IP on inactive host (must NOT emit ip_change).
	col.diffHosts(ctx, 1060, map[string]EnrichedHost{
		"02:00:00:00:00:12": {MAC: "02:00:00:00:00:12", Name: "dormant", IP: "192.0.2.99", Active: false, Interface: "LAN"},
	}, &degraded)

	if degraded {
		t.Fatalf("unexpected degraded flag")
	}
	evs, err := st.GetRecentClientEvents(ctx, 10)
	if err != nil {
		t.Fatalf("GetRecentClientEvents: %v", err)
	}
	if len(evs) != 1 || evs[0].MAC != "02:00:00:00:00:11" || evs[0].EventType != "offline" {
		t.Fatalf("expected single offline event for vanished active host, got %+v", evs)
	}

	if got := parseInt64Safe("1000 Mbit/s"); got != 1000 {
		t.Fatalf("parseInt64Safe(1000 Mbit/s) = %d, want 1000", got)
	}
	if got := parseInt64Safe("100 Mbit 200"); got != 100 {
		t.Fatalf("parseInt64Safe(100 Mbit 200) = %d, want 100 (must not concatenate digits)", got)
	}
	if got := parseInt64Safe(fmt.Sprintf("%d", 42)); got != 42 {
		t.Fatalf("unexpected parse result: %d", got)
	}
}
