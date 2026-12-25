package collector

import (
	"context"
	"encoding/json"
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
		PollFastInterval:     50 * time.Millisecond,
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

	// Wait for the initial idle poll to complete.
	deadline := time.Now().Add(2 * time.Second)
	for hits.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("idle hits = %d, want 1", got)
	}

	_, unsub := hub.Subscribe()
	// Poll until at least 3 total hits occur under the accelerated interval.
	accelDeadline := time.Now().Add(2 * time.Second)
	for hits.Load() < 3 && time.Now().Before(accelDeadline) {
		time.Sleep(10 * time.Millisecond)
	}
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
	}, false, &degraded)
	// Vanish active host; change IP on inactive host (must NOT emit ip_change).
	col.diffHosts(ctx, 1060, map[string]EnrichedHost{
		"02:00:00:00:00:12": {MAC: "02:00:00:00:00:12", Name: "dormant", IP: "192.0.2.99", Active: false, Interface: "LAN"},
	}, false, &degraded)
	// When skipIfaceChange is true, interface flip must NOT emit iface_change.
	col.diffHosts(ctx, 1120, map[string]EnrichedHost{
		"02:00:00:00:00:12": {MAC: "02:00:00:00:00:12", Name: "dormant", IP: "192.0.2.99", Active: true, Interface: "Wi-Fi"},
	}, false, &degraded)
	col.diffHosts(ctx, 1180, map[string]EnrichedHost{
		"02:00:00:00:00:12": {MAC: "02:00:00:00:00:12", Name: "dormant", IP: "192.0.2.99", Active: true, Interface: "Other"},
	}, true, &degraded)

	if degraded {
		t.Fatalf("unexpected degraded flag")
	}
	evs, err := st.GetRecentClientEvents(ctx, 10)
	if err != nil {
		t.Fatalf("GetRecentClientEvents: %v", err)
	}
	if len(evs) != 2 {
		t.Fatalf("expected 2 events (offline + online, no bogus iface_change), got %+v", evs)
	}
	for _, ev := range evs {
		if ev.EventType == "iface_change" {
			t.Fatalf("unexpected iface_change event when skipIfaceChange=true: %+v", ev)
		}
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

func TestPollFastPreservesTotalsOnByteCounterError(t *testing.T) {
	var failCounters atomic.Bool
	var rxTotal atomic.Int64
	rxTotal.Store(1000)
	var txTotal atomic.Int64
	txTotal.Store(500)

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sa := r.Header.Get("SOAPAction")
		if strings.Contains(sa, "X_AVM-DE_GetOnlineMonitor") {
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:X_AVM-DE_GetOnlineMonitorResponse xmlns:u="urn:test"><Newds_current_bps>1000</Newds_current_bps><Newus_current_bps>500</Newus_current_bps></u:X_AVM-DE_GetOnlineMonitorResponse></s:Body></s:Envelope>`))
			return
		}
		if failCounters.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, `<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:X_AVM-DE_GetAddonInfosResponse xmlns:u="urn:test"><NewX_AVM_DE_TotalBytesReceived64>%d</NewX_AVM_DE_TotalBytesReceived64><NewX_AVM_DE_TotalBytesSent64>%d</NewX_AVM_DE_TotalBytesSent64></u:X_AVM-DE_GetAddonInfosResponse></s:Body></s:Envelope>`, rxTotal.Load(), txTotal.Load())
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	tr := fritz.NewTR064Client(u.Hostname(), port, "u", "p", "", true, 2*time.Second)
	igd := fritz.NewIGDClient(u.Hostname(), port, 2*time.Second)
	client := fritz.NewClient(tr, igd)

	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "fast.db"))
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
	col := New(cfg, client, nil, st, NewHub(), nil)
	ctx := context.Background()

	// Poll 1: baseline totals recorded (delta 0).
	degraded, err := col.pollFast(ctx)
	if err != nil || degraded {
		t.Fatalf("poll 1: degraded=%v err=%v", degraded, err)
	}

	// Poll 2: byte counters fail -> degraded=true, totals preserved, deltas 0.
	failCounters.Store(true)
	degraded, err = col.pollFast(ctx)
	if err != nil || !degraded {
		t.Fatalf("poll 2: want degraded=true err=nil, got degraded=%v err=%v", degraded, err)
	}
	s2, err := st.GetLatestTraffic(ctx)
	if err != nil || s2 == nil {
		t.Fatalf("GetLatestTraffic after poll 2: s=%+v err=%v", s2, err)
	}
	if s2.BytesReceivedTotal != 1000 || s2.BytesSentTotal != 500 || s2.BytesReceivedDelta != 0 || s2.BytesSentDelta != 0 {
		t.Fatalf("poll 2 sample corrupted totals/deltas: %+v", s2)
	}

	// Poll 3: counters recover at +300/+120 -> deltas must equal true accumulated diff.
	failCounters.Store(false)
	rxTotal.Store(1300)
	txTotal.Store(620)
	degraded, err = col.pollFast(ctx)
	if err != nil || degraded {
		t.Fatalf("poll 3: degraded=%v err=%v", degraded, err)
	}
	s3, err := st.GetLatestTraffic(ctx)
	if err != nil || s3 == nil {
		t.Fatalf("GetLatestTraffic after poll 3: s=%+v err=%v", s3, err)
	}
	if s3.BytesReceivedTotal != 1300 || s3.BytesSentTotal != 620 || s3.BytesReceivedDelta != 300 || s3.BytesSentDelta != 120 {
		t.Fatalf("poll 3 sample unexpected totals/deltas: %+v", s3)
	}
}

func TestPollMediumEcoStatThreeConsecutiveErrors(t *testing.T) {
	var failEco atomic.Bool
	wuiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login_sid.lua" {
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte(`<SessionInfo><SID>0000000000000000</SID><Challenge>12345678</Challenge><BlockTime>0</BlockTime></SessionInfo>`))
				return
			}
			_, _ = w.Write([]byte(`<SessionInfo><SID>sid-test</SID><BlockTime>0</BlockTime></SessionInfo>`))
			return
		}
		if r.URL.Path == "/data.lua" {
			if failEco.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(`{"data":{"cpuutil":{"series":[[25,20]]},"ramusage":{"series":[[40],[20],[40]]}}}`))
		}
	}))
	defer wuiSrv.Close()

	// Minimal TR-064/IGD server returning valid WAN status and unsupported DSL so pollMedium reaches ecoStat.
	trSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sa := r.Header.Get("SOAPAction")
		if strings.Contains(sa, "WANPPPConnection:1#GetInfo") || strings.Contains(sa, "WANIPConnection:1#GetInfo") {
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetInfoResponse xmlns:u="urn:test"><NewConnectionStatus>Connected</NewConnectionStatus><NewExternalIPAddress>198.51.100.1</NewExternalIPAddress></u:GetInfoResponse></s:Body></s:Envelope>`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><detail><UPnPError><errorCode>401</errorCode><errorDescription>Invalid Action</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`))
	}))
	defer trSrv.Close()

	tu, _ := url.Parse(trSrv.URL)
	tport, _ := strconv.Atoi(tu.Port())
	tr := fritz.NewTR064Client(tu.Hostname(), tport, "u", "p", "", true, 2*time.Second)
	igd := fritz.NewIGDClient(tu.Hostname(), tport, 2*time.Second)
	client := fritz.NewClient(tr, igd)
	eco := fritz.NewEcoStatClient(fritz.NewWebUIClient(wuiSrv.URL, "", true, 2*time.Second), "u", "p")

	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "med.db"))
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
	col := New(cfg, client, eco, st, NewHub(), nil)
	ctx := context.Background()

	// Initial success keeps ecoAvail true.
	if _, err := col.pollMedium(ctx); err != nil {
		t.Fatalf("pollMedium initial err: %v", err)
	}
	if !col.EcoStatAvailable() {
		t.Fatalf("expected ecoAvail=true after initial success")
	}

	// First two transient errors mark degraded=true but keep ecoAvail=true.
	failEco.Store(true)
	for i := 1; i <= 2; i++ {
		degraded, err := col.pollMedium(ctx)
		if err != nil || !degraded {
			t.Fatalf("transient err %d: want degraded=true err=nil, got degraded=%v err=%v", i, degraded, err)
		}
		if !col.EcoStatAvailable() {
			t.Fatalf("transient err %d: ecoAvail flipped false too early", i)
		}
	}

	// Third consecutive transient error flips ecoAvail=false.
	degraded, err := col.pollMedium(ctx)
	if err != nil || !degraded {
		t.Fatalf("transient err 3: want degraded=true err=nil, got degraded=%v err=%v", degraded, err)
	}
	if col.EcoStatAvailable() {
		t.Fatalf("expected ecoAvail=false after 3 consecutive transient errors")
	}

	// Recovery resets error counter and restores ecoAvail=true.
	failEco.Store(false)
	if _, err := col.pollMedium(ctx); err != nil {
		t.Fatalf("recovery pollMedium err: %v", err)
	}
	if !col.EcoStatAvailable() {
		t.Fatalf("expected ecoAvail=true after recovery")
	}
}

func TestPollSlowPreservesWLANFieldsOnTransientError(t *testing.T) {
	var failWLAN atomic.Bool

	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sa := r.Header.Get("SOAPAction")
		switch {
		case strings.Contains(r.URL.Path, "/wlanlist"):
			_, _ = w.Write([]byte(`<List><Item><AssociatedDeviceMACAddress>02:00:00:00:00:77</AssociatedDeviceMACAddress><X_AVM-DE_SignalStrength>82</X_AVM-DE_SignalStrength><X_AVM-DE_Speed>866</X_AVM-DE_Speed></Item></List>`))
		case strings.Contains(r.URL.Path, "/hostlist"):
			iface := ""
			if !failWLAN.Load() {
				iface = "802.11"
			}
			fmt.Fprintf(w, `<List><Item><HostName>phone</HostName><MACAddress>02:00:00:00:00:77</MACAddress><IPAddress>192.0.2.77</IPAddress><Active>1</Active><InterfaceType>%s</InterfaceType><Speed>0</Speed></Item></List>`, iface)
		case strings.Contains(sa, "X_AVM-DE_GetHostListPath"):
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:X_AVM-DE_GetHostListPathResponse xmlns:u="urn:test"><NewX_AVM-DE_HostListPath>/hostlist</NewX_AVM-DE_HostListPath></u:X_AVM-DE_GetHostListPathResponse></s:Body></s:Envelope>`))
		case strings.Contains(sa, "WLANConfiguration:1#GetInfo"):
			if failWLAN.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:GetInfoResponse xmlns:u="urn:test"><NewEnable>1</NewEnable><NewSSID>TestNet</NewSSID><NewChannel>36</NewChannel><NewFrequencyBand>5GHz</NewFrequencyBand></u:GetInfoResponse></s:Body></s:Envelope>`))
		case strings.Contains(sa, "WLANConfiguration:") && strings.Contains(sa, "#GetInfo"):
			if failWLAN.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(sa, "X_AVM-DE_GetWLANDeviceListPath"):
			_, _ = w.Write([]byte(`<?xml version="1.0"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:X_AVM-DE_GetWLANDeviceListPathResponse xmlns:u="urn:test"><NewX_AVM-DE_WLANDeviceListPath>/wlanlist</NewX_AVM-DE_WLANDeviceListPath></u:X_AVM-DE_GetWLANDeviceListPathResponse></s:Body></s:Envelope>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	tr := fritz.NewTR064Client(u.Hostname(), port, "u", "p", "", true, 2*time.Second)
	igd := fritz.NewIGDClient(u.Hostname(), port, 2*time.Second)
	client := fritz.NewClient(tr, igd)

	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "slow.db"))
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
	col := New(cfg, client, nil, st, NewHub(), nil)
	ctx := context.Background()

	// Poll 1: WLAN succeeds and enriches host with Wi-Fi / 5GHz / signal 82%.
	if _, err := col.pollSlow(ctx); err != nil {
		t.Fatalf("pollSlow 1 err: %v", err)
	}

	// Poll 2: WLAN returns 500 and hostlist omits InterfaceType.
	failWLAN.Store(true)
	degraded, err := col.pollSlow(ctx)
	if err != nil || !degraded {
		t.Fatalf("pollSlow 2: want degraded=true err=nil, got degraded=%v err=%v", degraded, err)
	}

	raw, _, ok, err := st.LoadSnapshot(ctx, "hosts")
	if err != nil || !ok {
		t.Fatalf("LoadSnapshot hosts: ok=%v err=%v", ok, err)
	}
	var hosts []EnrichedHost
	if err := json.Unmarshal(raw, &hosts); err != nil {
		t.Fatalf("unmarshal hosts: %v", err)
	}
	if len(hosts) != 1 {
		t.Fatalf("expected 1 host, got %+v", hosts)
	}
	h := hosts[0]
	if h.Interface != "Wi-Fi" || h.Band != "5GHz" || h.SignalPercent == nil || *h.SignalPercent != 82 || h.SignalDBM == nil {
		t.Fatalf("expected preserved WLAN metadata on transient error, got %+v", h)
	}
	evs, err := st.GetRecentClientEvents(ctx, 10)
	if err != nil {
		t.Fatalf("GetRecentClientEvents: %v", err)
	}
	for _, ev := range evs {
		if ev.EventType == "iface_change" {
			t.Fatalf("unexpected iface_change event during WLAN outage: %+v", ev)
		}
	}
}

type stubFritzClient struct {
	om      fritz.OnlineMonitor
	cnt     fritz.ByteCounters
	wanInfo *fritz.WANInfo
	dslInfo fritz.DSLInfo
	dslErr  error
	hosts   []fritz.HostEntry
}

func (s *stubFritzClient) GetOnlineMonitor(context.Context) (fritz.OnlineMonitor, error) {
	return s.om, nil
}
func (s *stubFritzClient) GetByteCounters(context.Context) (fritz.ByteCounters, error) {
	return s.cnt, nil
}
func (s *stubFritzClient) GetWANInfo(context.Context) (*fritz.WANInfo, error) {
	if s.wanInfo == nil {
		return &fritz.WANInfo{Status: "Connected"}, nil
	}
	return s.wanInfo, nil
}
func (s *stubFritzClient) GetDSLMetrics(context.Context) (fritz.DSLInfo, error) {
	return s.dslInfo, s.dslErr
}
func (s *stubFritzClient) GetWLANRadios(context.Context) ([]fritz.WLANRadio, error) {
	return nil, nil
}
func (s *stubFritzClient) GetHostList(context.Context) ([]fritz.HostEntry, error) {
	return s.hosts, nil
}
func (s *stubFritzClient) GetMeshList(context.Context) (*fritz.MeshList, error) {
	return nil, nil
}
func (s *stubFritzClient) GetLANAndDHCP(context.Context) (map[string]string, map[string]string, map[string]string, error) {
	return nil, nil, nil, nil
}
func (s *stubFritzClient) GetDeviceSnapshot(context.Context) (*fritz.DeviceSnapshot, string, error) {
	return &fritz.DeviceSnapshot{}, "", nil
}
func (s *stubFritzClient) GetTelephonyWithLocalTime(context.Context, string) *fritz.TelephonySnapshot {
	return &fritz.TelephonySnapshot{}
}
func (s *stubFritzClient) GetHomeautoDevices(context.Context) ([]fritz.HomeautoDevice, bool, error) {
	return nil, false, nil
}

type stubCollectorStore struct {
	traffic   []store.TrafficSample
	snapshots map[string][]byte
	ipHistory map[string]string
}

func (s *stubCollectorStore) LoadSnapshot(_ context.Context, key string) ([]byte, int64, bool, error) {
	if s.snapshots == nil {
		return nil, 0, false, nil
	}
	b, ok := s.snapshots[key]
	return b, 0, ok, nil
}
func (s *stubCollectorStore) SaveSnapshot(_ context.Context, key string, payload []byte, _ int64) error {
	if s.snapshots == nil {
		s.snapshots = make(map[string][]byte)
	}
	cp := make([]byte, len(payload))
	copy(cp, payload)
	s.snapshots[key] = cp
	return nil
}
func (s *stubCollectorStore) GetLatestTraffic(context.Context) (*store.TrafficSample, error) {
	if len(s.traffic) == 0 {
		return nil, nil
	}
	cp := s.traffic[len(s.traffic)-1]
	return &cp, nil
}
func (s *stubCollectorStore) InsertTrafficSample(_ context.Context, t store.TrafficSample) error {
	s.traffic = append(s.traffic, t)
	return nil
}
func (s *stubCollectorStore) InsertDSLSample(context.Context, store.DSLSample) error { return nil }
func (s *stubCollectorStore) InsertBoxResourceSample(context.Context, store.BoxResourceSample) error {
	return nil
}
func (s *stubCollectorStore) InsertWANEvent(context.Context, store.WANEvent) error { return nil }
func (s *stubCollectorStore) InsertWLANSamples(context.Context, []store.WLANSample) error {
	return nil
}
func (s *stubCollectorStore) LoadClientStates(context.Context) (map[string]store.ClientState, error) {
	return map[string]store.ClientState{}, nil
}
func (s *stubCollectorStore) UpsertClientLastSeen(context.Context, []string, int64) error {
	return nil
}
func (s *stubCollectorStore) UpsertClientIPs(_ context.Context, macIPs map[string]string, _ int64) error {
	if s.ipHistory == nil {
		s.ipHistory = make(map[string]string)
	}
	for k, v := range macIPs {
		s.ipHistory[k] = v
	}
	return nil
}
func (s *stubCollectorStore) InsertClientPresenceSample(context.Context, store.ClientPresenceSample) error {
	return nil
}
func (s *stubCollectorStore) InsertClientEvent(context.Context, store.ClientEvent) error {
	return nil
}
func (s *stubCollectorStore) UpsertDeviceLogs(context.Context, []store.DeviceLogInput, int64) (int, error) {
	return 0, nil
}
func (s *stubCollectorStore) ComputeRollups(context.Context, int64) error { return nil }
func (s *stubCollectorStore) PruneRetention(context.Context, int64, store.RetentionConfig) error {
	return nil
}

func TestDIPTypedNilEcoStatAndStubPollFast(t *testing.T) {
	var typedNilEco *fritz.EcoStatClient
	stubClient := &stubFritzClient{
		om: fritz.OnlineMonitor{
			DownBPS:        2048,
			UpBPS:          512,
			MulticastBPS:   128,
			PrioDefaultBPS: 512,
		},
		cnt: fritz.ByteCounters{
			BytesReceived: 5000,
			BytesSent:     1500,
		},
		wanInfo: &fritz.WANInfo{
			Status: "Connected",
			IPv4:   "198.51.100.42",
		},
		dslErr: &fritz.SOAPFaultError{HTTPStatus: 404, UPnPErrorCode: 401},
	}
	stubStore := &stubCollectorStore{}
	cfg := &config.Config{
		PollFastInterval:     10 * time.Second,
		PollFastIdleInterval: 60 * time.Second,
		PollMediumInterval:   30 * time.Second,
		PollSlowInterval:     60 * time.Second,
		PollRareInterval:     300 * time.Second,
	}

	col := New(cfg, stubClient, typedNilEco, stubStore, NewHub(), nil)
	if col.EcoStatAvailable() {
		t.Fatalf("expected EcoStatAvailable() == false for typed-nil *fritz.EcoStatClient")
	}

	ctx := context.Background()
	if degraded, err := col.pollMedium(ctx); err != nil || degraded {
		t.Fatalf("pollMedium with typed-nil ecoStat: degraded=%v err=%v", degraded, err)
	}
	if _, ok := stubStore.snapshots["wan"]; !ok {
		t.Fatalf("expected wan snapshot saved by stub store")
	}

	if degraded, err := col.pollFast(ctx); err != nil || degraded {
		t.Fatalf("pollFast #1: degraded=%v err=%v", degraded, err)
	}
	stubClient.cnt.BytesReceived = 5750
	stubClient.cnt.BytesSent = 1800
	if degraded, err := col.pollFast(ctx); err != nil || degraded {
		t.Fatalf("pollFast #2: degraded=%v err=%v", degraded, err)
	}
	if len(stubStore.traffic) != 2 {
		t.Fatalf("expected 2 traffic samples, got %d", len(stubStore.traffic))
	}
	s2 := stubStore.traffic[1]
	if s2.DownBPS != 2048 || s2.UpBPS != 512 || s2.BytesReceivedDelta != 750 || s2.BytesSentDelta != 300 {
		t.Fatalf("unexpected second traffic sample from stub: %+v", s2)
	}
}

func TestPollSlowPersistsActiveClientIPsOnly(t *testing.T) {
	stubClient := &stubFritzClient{
		hosts: []fritz.HostEntry{
			{HostName: "active-lan", MACAddress: "02:00:00:00:00:1a", IPAddress: " 192.0.2.10 ", Active: true, InterfaceType: "Ethernet"},
			{HostName: "active-empty-ip", MACAddress: "02:00:00:00:00:2b", IPAddress: "   ", Active: true, InterfaceType: "802.11"},
			{HostName: "inactive-host", MACAddress: "02:00:00:00:00:3c", IPAddress: "192.0.2.30", Active: false, InterfaceType: "Ethernet"},
			{HostName: "empty-mac", MACAddress: "", IPAddress: "192.0.2.40", Active: true, InterfaceType: "Ethernet"},
		},
	}
	stubStore := &stubCollectorStore{}
	cfg := &config.Config{
		PollFastInterval:     10 * time.Second,
		PollFastIdleInterval: 60 * time.Second,
		PollMediumInterval:   30 * time.Second,
		PollSlowInterval:     60 * time.Second,
		PollRareInterval:     300 * time.Second,
	}
	col := New(cfg, stubClient, nil, stubStore, NewHub(), nil)
	if _, err := col.pollSlow(context.Background()); err != nil {
		t.Fatalf("pollSlow err: %v", err)
	}
	if len(stubStore.ipHistory) != 1 || stubStore.ipHistory["02:00:00:00:00:1A"] != "192.0.2.10" {
		t.Fatalf("expected only active MAC->IP persisted, got %+v", stubStore.ipHistory)
	}
}

func TestBuildMeshTopologyFritzOS855HostJoinAndMultiHop(t *testing.T) {
	payload := []byte(`{
		"schema_version": "4.10",
		"nodes": [
			{
				"uid": "master",
				"device_name": "",
				"device_friendly_name": "Router Master",
				"device_mac_address": "0",
				"ip_address": "192.0.2.1",
				"is_meshed": true,
				"mesh_role": "master",
				"node_interfaces": [
					{"uid": "m-lan", "type": "LAN", "name": "LAN:1", "mac_address": "02:00:00:00:00:01"},
					{"uid": "m-wlan", "type": "WLAN", "name": "AP:5G:0", "mac_address": "02:00:00:00:00:02"}
				]
			},
			{
				"uid": "rep-1",
				"device_name": "Mesh Repeater",
				"device_mac_address": "02-00-00-00-00-10",
				"is_meshed": true,
				"mesh_role": "slave",
				"node_interfaces": [
					{
						"uid": "r-uplink",
						"type": "WLAN",
						"name": "STA",
						"mac_address": "02:00:00:00:00:11",
						"node_links": [
							{
								"state": "CONNECTED",
								"node_1_uid": "rep-1",
								"node_2_uid": "master",
								"cur_data_rate_rx": 866000,
								"cur_data_rate_tx": 780000
							}
						]
					},
					{
						"uid": "r-ap",
						"type": "WLAN",
						"name": "AP:2G:0",
						"mac_address": "02:00:00:00:00:12",
						"node_links": [
							{
								"state": "CONNECTED",
								"node_1_uid": "client-1",
								"node_2_uid": "rep-1",
								"cur_data_rate_rx": 144000,
								"cur_data_rate_tx": 130000
							}
						]
					}
				]
			},
			{
				"uid": "client-1",
				"device_name": "",
				"device_friendly_name": "Smart TV",
				"device_mac_address": "02:00:00:00:00:20",
				"ip_address": "192.0.2.20",
				"is_meshed": false,
				"mesh_role": "unknown",
				"node_interfaces": [
					{"uid": "c-wlan", "type": "WLAN", "name": "STA", "mac_address": "02:00:00:00:00:21"}
				]
			}
		]
	}`)

	mesh, err := fritz.ParseMeshListJSON(payload)
	if err != nil {
		t.Fatalf("ParseMeshListJSON: %v", err)
	}

	// Host and WLAN tables match secondary interface MACs (02:00:00:00:00:11)
	// rather than primary device_mac_address (02:00:00:00:00:10).
	wlanMetaMap := map[string]wlanMeta{
		"02:00:00:00:00:11": {band: "5GHz", signalPercent: 79},
	}
	hosts := map[string]EnrichedHost{
		"02:00:00:00:00:11": {MAC: "02:00:00:00:00:11", IP: "192.0.2.11", Name: "Mesh Repeater Host"},
	}

	topo := buildMeshTopology(mesh, wlanMetaMap, hosts)
	if !topo.Available || len(topo.Nodes) != 3 || len(topo.Links) != 2 {
		t.Fatalf("unexpected topology: %+v", topo)
	}

	byID := make(map[string]TopologyNode, len(topo.Nodes))
	for _, n := range topo.Nodes {
		if n.MAC == "" {
			t.Fatalf("node %q has empty MAC: %+v", n.ID, n)
		}
		byID[n.ID] = n
	}

	// Master resolves MAC from node_interfaces, IP from node.IPAddress, and name from DeviceFriendlyName.
	master := byID["master"]
	if master.Depth != 0 || master.Role != "master" || master.MAC != "02:00:00:00:00:01" || master.IP != "192.0.2.1" || master.Name != "Router Master" {
		t.Fatalf("unexpected master: %+v", master)
	}
	if len(master.MACs) != 2 || master.MACs[0] != "02:00:00:00:00:01" || master.MACs[1] != "02:00:00:00:00:02" {
		t.Fatalf("unexpected master MACs: %+v", master.MACs)
	}

	// Repeater picks matched host interface MAC as primary and keeps all 3 MACs.
	rep := byID["rep-1"]
	if rep.Depth != 1 || rep.Role != "slave" || rep.MAC != "02:00:00:00:00:11" || rep.IP != "192.0.2.11" {
		t.Fatalf("unexpected repeater: %+v", rep)
	}
	if len(rep.MACs) != 3 {
		t.Fatalf("expected 3 repeater MACs, got %+v", rep.MACs)
	}

	// Client normalizes "unknown" role to "client", falls back to node IPAddress and DeviceFriendlyName.
	client := byID["client-1"]
	if client.Depth != 2 || client.Role != "client" || client.MAC != "02:00:00:00:00:20" || client.IP != "192.0.2.20" || client.Name != "Smart TV" {
		t.Fatalf("unexpected client: %+v", client)
	}
	if len(client.MACs) != 2 {
		t.Fatalf("expected 2 client MACs, got %+v", client.MACs)
	}

	// Master->repeater link enriches band/signal from secondary interface MAC.
	linkMap := make(map[string]TopologyLink, len(topo.Links))
	for _, l := range topo.Links {
		linkMap[l.Source+"->"+l.Target] = l
	}
	uplink := linkMap["master->rep-1"]
	if uplink.Band != "5GHz" || uplink.SignalPercent != 79 {
		t.Fatalf("expected master->rep-1 enriched via interface MAC, got %+v", uplink)
	}
	child := linkMap["rep-1->client-1"]
	if child.Band != "2.4GHz" || child.SignalPercent != 0 {
		t.Fatalf("unexpected rep-1->client-1 link: %+v", child)
	}
}

func TestAdaptiveFastTierHealthIntervalIdleAndActive(t *testing.T) {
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
		PollFastInterval:     20 * time.Millisecond,
		PollFastIdleInterval: time.Second,
		PollMediumInterval:   time.Hour,
		PollSlowInterval:     time.Hour,
		PollRareInterval:     time.Hour,
	}
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "adaptive.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	col := New(cfg, client, nil, st, hub, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	col.startAdaptiveFastTier(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for hits.Load() < 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := col.Health()[0].IntervalSeconds; got != 1 {
		t.Fatalf("idle Health()[0].IntervalSeconds = %d, want 1", got)
	}
	if got := col.fastInterval(); got != time.Second {
		t.Fatalf("idle fastInterval() = %s, want 1s", got)
	}

	_, unsub := hub.Subscribe()
	if got := col.fastInterval(); got != 20*time.Millisecond {
		unsub()
		t.Fatalf("active fastInterval() = %s, want 20ms", got)
	}
	accelDeadline := time.Now().Add(2 * time.Second)
	for hits.Load() < 3 && time.Now().Before(accelDeadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := hits.Load(); got < 3 {
		unsub()
		t.Fatalf("expected accelerated polls while subscribed, got %d hits", got)
	}

	unsub()
	if got := col.fastInterval(); got != time.Second {
		t.Fatalf("post-unsubscribe fastInterval() = %s, want 1s", got)
	}
	waitDeadline := time.Now().Add(200 * time.Millisecond)
	for col.Health()[0].IntervalSeconds != 1 && time.Now().Before(waitDeadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := col.Health()[0].IntervalSeconds; got != 1 {
		t.Fatalf("post-unsubscribe Health()[0].IntervalSeconds = %d, want 1", got)
	}

	cancel()
	col.Wait()
}
