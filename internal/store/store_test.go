package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestWALModeEnabled(t *testing.T) {
	st := openTestStore(t)
	mode, err := st.JournalMode(context.Background())
	if err != nil {
		t.Fatalf("JournalMode: %v", err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
}

func TestRollupsResolutionFallbackAndDownsampling(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	// Insert 600 raw samples across 2 hours.
	base := int64(1700000000 - (1700000000 % 3600))
	for i := int64(0); i < 600; i++ {
		if err := st.InsertTrafficSample(ctx, TrafficSample{
			TS:                 base + i*10,
			DownBPS:            1000 + i,
			UpBPS:              500 + i,
			BytesReceivedDelta: 100,
			BytesSentDelta:     50,
		}); err != nil {
			t.Fatalf("InsertTrafficSample: %v", err)
		}
	}

	// Before rollups run, 7d range should fall back to raw and still cap at 480 points.
	ptsFallback, resFallback, err := st.QueryTrafficSeries(ctx, base, base+7*86400)
	if err != nil {
		t.Fatalf("QueryTrafficSeries fallback: %v", err)
	}
	if resFallback != "raw" {
		t.Fatalf("expected fallback resolution 'raw', got %q", resFallback)
	}
	if len(ptsFallback) != MaxSeriesPoints {
		t.Fatalf("expected downsampled length %d, got %d", MaxSeriesPoints, len(ptsFallback))
	}

	// Compute rollups after 2 completed hours.
	if err := st.ComputeRollups(ctx, base+7200); err != nil {
		t.Fatalf("ComputeRollups: %v", err)
	}

	// 7d span should now select 5m rollup.
	pts5m, res5m, err := st.QueryTrafficSeries(ctx, base, base+7*86400)
	if err != nil {
		t.Fatalf("QueryTrafficSeries 5m: %v", err)
	}
	if res5m != "5m" || len(pts5m) == 0 {
		t.Fatalf("expected 5m rollup points, got res=%q len=%d", res5m, len(pts5m))
	}

	// 30d span should select 1h rollup.
	pts1h, res1h, err := st.QueryTrafficSeries(ctx, base, base+30*86400)
	if err != nil {
		t.Fatalf("QueryTrafficSeries 1h: %v", err)
	}
	if res1h != "1h" || len(pts1h) == 0 {
		t.Fatalf("expected 1h rollup points, got res=%q len=%d", res1h, len(pts1h))
	}

	// Daily volume check.
	dv, err := st.QueryDailyVolume(ctx, base, base+7200)
	if err != nil || len(dv) == 0 {
		t.Fatalf("QueryDailyVolume: %v, len=%d", err, len(dv))
	}
	var sumRX int64
	for _, d := range dv {
		sumRX += d.RXBytes
	}
	if sumRX != 600*100 {
		t.Fatalf("total RX bytes = %d, want %d", sumRX, 600*100)
	}
}

func TestDeviceLogsDedupFilterSearchAndPagination(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	entries := []DeviceLogInput{
		{TS: 1000, RawTime: "24.12.26 10:00:00", Category: "internet", Message: "Connection 100% up"},
		{TS: 1001, RawTime: "24.12.26 10:00:01", Category: "wifi", Message: "WLAN client joined"},
		{TS: 1002, RawTime: "24.12.26 10:00:02", Category: "internet", Message: "DNS server updated"},
	}
	if _, err := st.UpsertDeviceLogs(ctx, entries, 2000); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	// Repeat poll (simulating restart/re-read): duplicates must not insert new rows.
	if _, err := st.UpsertDeviceLogs(ctx, entries, 3000); err != nil {
		t.Fatalf("second upsert: %v", err)
	}

	rows, total, err := st.QueryDeviceLogs(ctx, "all", "", 10, 0)
	if err != nil || total != 3 || len(rows) != 3 {
		t.Fatalf("expected 3 deduplicated logs, got total=%d len=%d err=%v", total, len(rows), err)
	}

	// Verify first_seen preserved and last_seen updated.
	var firstSeen, lastSeen int64
	if err := st.DB().QueryRowContext(ctx, `SELECT first_seen, last_seen FROM device_logs LIMIT 1`).Scan(&firstSeen, &lastSeen); err != nil {
		t.Fatalf("scan seen: %v", err)
	}
	if firstSeen != 2000 || lastSeen != 3000 {
		t.Fatalf("first_seen=%d last_seen=%d, want 2000/3000", firstSeen, lastSeen)
	}

	// Category filter + pagination.
	inetRows, inetTotal, err := st.QueryDeviceLogs(ctx, "internet", "", 1, 1)
	if err != nil || inetTotal != 2 || len(inetRows) != 1 {
		t.Fatalf("category pagination mismatch: total=%d len=%d err=%v", inetTotal, len(inetRows), err)
	}

	// Escaped LIKE search matching literal '%'.
	pctRows, pctTotal, err := st.QueryDeviceLogs(ctx, "all", "100%", 10, 0)
	if err != nil || pctTotal != 1 || len(pctRows) != 1 {
		t.Fatalf("escaped LIKE search mismatch: total=%d len=%d err=%v", pctTotal, len(pctRows), err)
	}
}

func TestRetentionPruningAndSessions(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	now := int64(1800000000)
	day := int64(86400)

	_ = st.InsertTrafficSample(ctx, TrafficSample{TS: now - 10*day, DownBPS: 1})
	_ = st.InsertTrafficSample(ctx, TrafficSample{TS: now - 1*day, DownBPS: 2})
	_, _ = st.UpsertDeviceLogs(ctx, []DeviceLogInput{
		{TS: now - 200*day, RawTime: "01.01.20 00:00:00", Category: "system", Message: "old"},
		{TS: now - 5*day, RawTime: "01.01.26 00:00:00", Category: "system", Message: "new"},
	}, now)

	_ = st.CreateSession(ctx, Session{TokenHash: "expired", Username: "u1", CreatedAt: now - 100, LastSeen: now - 50, ExpiresAt: now - 1})
	_ = st.CreateSession(ctx, Session{TokenHash: "active", Username: "u2", Rights: "BoxAdmin", CreatedAt: now - 10, LastSeen: now - 5, ExpiresAt: now + 3600})

	err := st.PruneRetention(ctx, now, RetentionConfig{
		RawDays:        14,
		TrafficRawDays: 7,
		Rollup5mDays:   90,
		Rollup1hDays:   365,
		LogDays:        180,
	})
	if err != nil {
		t.Fatalf("PruneRetention: %v", err)
	}

	var trafficCnt, logCnt int
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM traffic_samples`).Scan(&trafficCnt)
	_ = st.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM device_logs`).Scan(&logCnt)
	if trafficCnt != 1 || logCnt != 1 {
		t.Fatalf("retention prune mismatch: trafficCnt=%d logCnt=%d", trafficCnt, logCnt)
	}

	expired, err := st.GetSession(ctx, "expired")
	if err != nil || expired != nil {
		t.Fatalf("expected expired session pruned, got %+v, err=%v", expired, err)
	}
	active, err := st.GetSession(ctx, "active")
	if err != nil || active == nil || active.Username != "u2" {
		t.Fatalf("expected active session kept, got %+v, err=%v", active, err)
	}
	_ = st.TouchSession(ctx, "active", now, now+7200)
	_ = st.DeleteSession(ctx, "active")
	deleted, _ := st.GetSession(ctx, "active")
	if deleted != nil {
		t.Fatalf("expected deleted session to be nil")
	}
}

func TestClientStateEventsAndRecentTraffic(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "state.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Seed active MACs at t=1000, then update one at t=2000.
	if err := st.UpsertClientLastSeen(ctx, []string{"02:00:00:00:00:aa", "02:00:00:00:00:BB"}, 1000); err != nil {
		t.Fatalf("UpsertClientLastSeen 1: %v", err)
	}
	if err := st.UpsertClientLastSeen(ctx, []string{"02:00:00:00:00:AA"}, 2000); err != nil {
		t.Fatalf("UpsertClientLastSeen 2: %v", err)
	}
	// Seed an event-only MAC for backfill.
	if err := st.InsertClientEvent(ctx, ClientEvent{
		TS: 1500, MAC: "02:00:00:00:00:CC", Hostname: "legacy", EventType: "offline", Interface: "Wi-Fi",
	}); err != nil {
		t.Fatalf("InsertClientEvent: %v", err)
	}
	if err := st.InsertClientEvent(ctx, ClientEvent{
		TS: 1800, MAC: "02:00:00:00:00:aa", Hostname: "workstation", EventType: "online", Interface: "LAN",
	}); err != nil {
		t.Fatalf("InsertClientEvent: %v", err)
	}

	// Reset user_version to 0 so reopen exercises the one-time v1 backfill from client_events.
	if _, err := st.DB().ExecContext(ctx, `PRAGMA user_version = 0`); err != nil {
		t.Fatalf("reset user_version: %v", err)
	}
	// Reopen DB so migrate() performs one-time backfill of legacy event-only MACs.
	_ = st.Close()
	st, err = Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st.Close()

	states, err := st.LoadClientStates(ctx)
	if err != nil {
		t.Fatalf("LoadClientStates: %v", err)
	}
	if s := states["02:00:00:00:00:AA"]; s.FirstSeen != 1000 || s.LastSeen != 2000 {
		t.Fatalf("AA state = %+v, want first=1000 last=2000", s)
	}
	if s := states["02:00:00:00:00:BB"]; s.FirstSeen != 1000 || s.LastSeen != 1000 {
		t.Fatalf("BB state = %+v, want first=1000 last=1000", s)
	}
	if s := states["02:00:00:00:00:CC"]; s.LastSeen != 1500 {
		t.Fatalf("CC backfilled state = %+v, want last=1500", s)
	}

	evs, err := st.GetClientEventsByMAC(ctx, "02:00:00:00:00:aa", 10)
	if err != nil || len(evs) != 1 || evs[0].Hostname != "workstation" || evs[0].Interface != "LAN" || evs[0].Details != "" {
		t.Fatalf("GetClientEventsByMAC = %+v, err=%v", evs, err)
	}

	// ip_change keeps Details and leaves Interface empty.
	if err := st.InsertClientEvent(ctx, ClientEvent{
		TS: 1900, MAC: "02:00:00:00:00:dd", Hostname: "phone", EventType: "ip_change", Details: "192.0.2.1 -> 192.0.2.2",
	}); err != nil {
		t.Fatalf("InsertClientEvent ip_change: %v", err)
	}
	ipEvs, err := st.GetClientEventsByMAC(ctx, "02:00:00:00:00:DD", 10)
	if err != nil || len(ipEvs) != 1 || ipEvs[0].Interface != "" || ipEvs[0].Details != "192.0.2.1 -> 192.0.2.2" {
		t.Fatalf("ip_change event = %+v, err=%v", ipEvs, err)
	}

	// Recent traffic samples must return ascending order capped to limit.
	for i := 1; i <= 5; i++ {
		if err := st.InsertTrafficSample(ctx, TrafficSample{TS: int64(i * 10), DownBPS: int64(i * 1000)}); err != nil {
			t.Fatalf("InsertTrafficSample: %v", err)
		}
	}
	recent, err := st.GetRecentTrafficSamples(ctx, 3)
	if err != nil || len(recent) != 3 {
		t.Fatalf("GetRecentTrafficSamples = %d, err=%v", len(recent), err)
	}
	if recent[0].TS != 30 || recent[1].TS != 40 || recent[2].TS != 50 {
		t.Fatalf("expected ascending [30,40,50], got [%d,%d,%d]", recent[0].TS, recent[1].TS, recent[2].TS)
	}
}

func TestIncrementalRollupsPreservePrunedBoundaryAndTail(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	// Start cleanly at an hour boundary.
	base := int64(1800000000 - (1800000000 % 3600))
	// Hour 0: 1200 bytes RX.
	for i := int64(0); i < 12; i++ {
		if err := st.InsertTrafficSample(ctx, TrafficSample{
			TS: base + i*300, DownBPS: 1000, UpBPS: 500, BytesReceivedDelta: 100, BytesSentDelta: 50,
		}); err != nil {
			t.Fatalf("InsertTrafficSample h0: %v", err)
		}
	}
	if err := st.ComputeRollups(ctx, base+3600); err != nil {
		t.Fatalf("ComputeRollups h0: %v", err)
	}

	// Simulate partial raw retention prune inside hour 0 (delete first 10 samples).
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM traffic_samples WHERE ts < ?`, base+3000); err != nil {
		t.Fatalf("prune partial raw: %v", err)
	}
	// Add hour 1 tail (unrolled raw sample at base+3660 with 777 bytes RX).
	if err := st.InsertTrafficSample(ctx, TrafficSample{
		TS: base + 3660, DownBPS: 2000, UpBPS: 1000, BytesReceivedDelta: 777, BytesSentDelta: 111,
	}); err != nil {
		t.Fatalf("InsertTrafficSample h1: %v", err)
	}
	// Re-run rollups: hour 0 5m/1h buckets must NOT be overwritten by partial data.
	if err := st.ComputeRollups(ctx, base+3700); err != nil {
		t.Fatalf("ComputeRollups h1: %v", err)
	}

	var h0RX int64
	if err := st.DB().QueryRowContext(ctx, `SELECT bytes_received_delta FROM traffic_rollups_1h WHERE bucket_ts = ?`, base).Scan(&h0RX); err != nil {
		t.Fatalf("query h0 rollup: %v", err)
	}
	if h0RX != 1200 {
		t.Fatalf("boundary hour 0 RX corrupted after prune+rollup: got %d, want 1200", h0RX)
	}

	// QueryDailyVolume must sum 1h rollup (1200) + unrolled tail (777) = 1977.
	dv, err := st.QueryDailyVolume(ctx, base, base+7200)
	if err != nil {
		t.Fatalf("QueryDailyVolume: %v", err)
	}
	var sumRX int64
	for _, d := range dv {
		sumRX += d.RXBytes
	}
	if sumRX != 1977 {
		t.Fatalf("QueryDailyVolume total RX = %d, want 1977", sumRX)
	}

	// QueryTrafficSeries on 30d range selects 1h AND appends live tail point at base+3660.
	pts, res, err := st.QueryTrafficSeries(ctx, base, base+30*86400)
	if err != nil {
		t.Fatalf("QueryTrafficSeries: %v", err)
	}
	if res != "1h" {
		t.Fatalf("res = %q, want 1h", res)
	}
	if len(pts) < 2 || pts[len(pts)-1].TS != base+3660 {
		t.Fatalf("expected live tail point at %d, got %+v", base+3660, pts)
	}
}

func TestNonAlignedFromTSVolumeAndSeries(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	// Align base cleanly to an hour boundary.
	base := int64(1800000000 - (1800000000 % 3600))

	// Hour 0 (base .. base+3599): insert raw samples every 60s, 100 bytes RX each (6000 total).
	for i := int64(0); i < 60; i++ {
		if err := st.InsertTrafficSample(ctx, TrafficSample{
			TS: base + i*60, DownBPS: 1000 + i, UpBPS: 500, BytesReceivedDelta: 100, BytesSentDelta: 10,
		}); err != nil {
			t.Fatalf("InsertTrafficSample h0: %v", err)
		}
	}
	// Hour 1 (base+3600 .. base+7199): insert raw samples every 60s, 200 bytes RX each (12000 total).
	for i := int64(0); i < 60; i++ {
		if err := st.InsertTrafficSample(ctx, TrafficSample{
			TS: base + 3600 + i*60, DownBPS: 2000 + i, UpBPS: 600, BytesReceivedDelta: 200, BytesSentDelta: 20,
		}); err != nil {
			t.Fatalf("InsertTrafficSample h1: %v", err)
		}
	}
	// Roll up hours 0 and 1 into 5m and 1h.
	if err := st.ComputeRollups(ctx, base+7200); err != nil {
		t.Fatalf("ComputeRollups: %v", err)
	}
	// Hour 2 partial tail: 2 raw samples at base+7200 and base+7260 (300 bytes RX each).
	for i := int64(0); i < 2; i++ {
		if err := st.InsertTrafficSample(ctx, TrafficSample{
			TS: base + 7200 + i*60, DownBPS: 3000, UpBPS: 700, BytesReceivedDelta: 300, BytesSentDelta: 30,
		}); err != nil {
			t.Fatalf("InsertTrafficSample h2: %v", err)
		}
	}

	// Non-aligned fromTS mid-hour & mid-5m: base + 1900 (inside 5m bucket [base+1800, base+2100)).
	// Raw samples in [base+1900, base+2099]: base+1920, base+1980, base+2040 -> 3 * 100 = 300 RX.
	// Remaining 5m buckets in hour 0: base+2100, 2400, 2700, 3000, 3300 -> 5 * 500 = 2500 RX.
	// Full 1h bucket hour 1: 12000 RX.
	// Raw tail hour 2: 2 * 300 = 600 RX.
	// Total expected RX = 300 + 2500 + 12000 + 600 = 15400.
	fromTS := base + 1900
	toTS := base + 7300

	dv, err := st.QueryDailyVolume(ctx, fromTS, toTS)
	if err != nil {
		t.Fatalf("QueryDailyVolume non-aligned: %v", err)
	}
	var sumRX int64
	for _, d := range dv {
		sumRX += d.RXBytes
	}
	if sumRX != 15400 {
		t.Fatalf("non-aligned QueryDailyVolume RX = %d, want 15400", sumRX)
	}

	// QueryTrafficSeries on 30d window with non-aligned fromTS must include leading raw/5m points < base+3600 AND trailing points >= base+7200.
	pts1h, res1h, err := st.QueryTrafficSeries(ctx, fromTS, fromTS+30*86400)
	if err != nil {
		t.Fatalf("QueryTrafficSeries 1h non-aligned: %v", err)
	}
	if res1h != "1h" {
		t.Fatalf("res1h = %q, want 1h", res1h)
	}
	if len(pts1h) == 0 || pts1h[0].TS >= base+3600 {
		t.Fatalf("expected leading partial-hour points before %d, first=%+v", base+3600, pts1h)
	}
	if pts1h[0].TS != base+1920 {
		t.Fatalf("expected first leading raw point at %d, got %d", base+1920, pts1h[0].TS)
	}
	if pts1h[len(pts1h)-1].TS != base+7260 {
		t.Fatalf("expected trailing raw point at %d, got %d", base+7260, pts1h[len(pts1h)-1].TS)
	}

	// QueryTrafficSeries on 7d window with mid-5m fromTS must include leading raw point base+1920.
	pts5m, res5m, err := st.QueryTrafficSeries(ctx, fromTS, fromTS+7*86400)
	if err != nil {
		t.Fatalf("QueryTrafficSeries 5m non-aligned: %v", err)
	}
	if res5m != "5m" {
		t.Fatalf("res5m = %q, want 5m", res5m)
	}
	if len(pts5m) == 0 || pts5m[0].TS != base+1920 {
		t.Fatalf("expected leading raw point at %d in 5m series, got %+v", base+1920, pts5m[:min(3, len(pts5m))])
	}
	if pts5m[len(pts5m)-1].TS != base+7260 {
		t.Fatalf("expected trailing raw point at %d in 5m series, got %d", base+7260, pts5m[len(pts5m)-1].TS)
	}
}

func TestDSLResourcePresenceWLANAndEventQueries(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	// DSL samples
	if got, err := st.GetLatestDSL(ctx); err != nil || got != nil {
		t.Fatalf("empty GetLatestDSL = %+v, err=%v", got, err)
	}
	for i := int64(0); i < 3; i++ {
		if err := st.InsertDSLSample(ctx, DSLSample{
			TS: 1000 + i*60, DownCurrKBPS: 100000 + i*1000, UpCurrKBPS: 40000,
			DownMaxKBPS: 120000, UpMaxKBPS: 45000, SNRDownDB: 9.0 + float64(i), SNRUpDB: 8.0,
			FECErrors: i * 10, CRCErrors: i, Retrains: 0,
		}); err != nil {
			t.Fatalf("InsertDSLSample: %v", err)
		}
	}
	latestDSL, err := st.GetLatestDSL(ctx)
	if err != nil || latestDSL == nil || latestDSL.TS != 1120 || latestDSL.DownCurrKBPS != 102000 {
		t.Fatalf("GetLatestDSL = %+v, err=%v", latestDSL, err)
	}
	dslSeries, err := st.QueryDSLSeries(ctx, 1000, 1200)
	if err != nil || len(dslSeries) != 3 {
		t.Fatalf("QueryDSLSeries = %d, err=%v", len(dslSeries), err)
	}

	// Resource samples
	if got, err := st.GetLatestResource(ctx); err != nil || got != nil {
		t.Fatalf("empty GetLatestResource = %+v, err=%v", got, err)
	}
	cpu1, cpu2, temp1 := 25.0, 35.0, 55.0
	if err := st.InsertBoxResourceSample(ctx, BoxResourceSample{TS: 1000, CPUPct: &cpu1, CPUTempC: &temp1}); err != nil {
		t.Fatalf("InsertBoxResourceSample 1: %v", err)
	}
	if err := st.InsertBoxResourceSample(ctx, BoxResourceSample{TS: 1060, CPUPct: &cpu2}); err != nil {
		t.Fatalf("InsertBoxResourceSample 2: %v", err)
	}
	latestRes, err := st.GetLatestResource(ctx)
	if err != nil || latestRes == nil || latestRes.CPUPct == nil || *latestRes.CPUPct != 35.0 || latestRes.CPUTempC != nil {
		t.Fatalf("GetLatestResource = %+v, err=%v", latestRes, err)
	}
	resSeries, err := st.QueryResourceSeries(ctx, 1000, 1100)
	if err != nil || len(resSeries) != 2 {
		t.Fatalf("QueryResourceSeries = %d, err=%v", len(resSeries), err)
	}

	// Presence series
	for i := int64(0); i < 2; i++ {
		if err := st.InsertClientPresenceSample(ctx, ClientPresenceSample{
			TS: 1000 + i*60, TotalHosts: 10, ActiveHosts: 5 + int(i), LANClients: 2, WLANClients: 3 + int(i), GuestClients: 0, VPNClients: 0,
		}); err != nil {
			t.Fatalf("InsertClientPresenceSample: %v", err)
		}
	}
	pres, err := st.QueryPresenceSeries(ctx, 1000, 1100)
	if err != nil || len(pres) != 2 || pres[1].ActiveHosts != 6 {
		t.Fatalf("QueryPresenceSeries = %+v, err=%v", pres, err)
	}

	// WLAN associations series
	if err := st.InsertWLANSamples(ctx, []WLANSample{
		{TS: 1000, RadioIndex: 1, Band: "2.4GHz", Channel: 1, Clients: 2, Enabled: true},
		{TS: 1000, RadioIndex: 2, Band: "5GHz", Channel: 36, Clients: 4, Enabled: true},
		{TS: 1000, RadioIndex: 3, Band: "6GHz", Channel: 37, Clients: 1, Enabled: true},
		{TS: 1000, RadioIndex: 4, Band: "Guest", Channel: 6, Clients: 3, Enabled: true},
	}); err != nil {
		t.Fatalf("InsertWLANSamples: %v", err)
	}
	assoc, err := st.QueryWLANAssociationsSeries(ctx, 1000, 1100)
	if err != nil || len(assoc) != 1 || assoc[0].Band24 != 2 || assoc[0].Band5 != 4 || assoc[0].Band6 != 1 || assoc[0].Guest != 3 {
		t.Fatalf("QueryWLANAssociationsSeries = %+v, err=%v", assoc, err)
	}

	// WAN events & GetWANEventsSince
	for _, ev := range []WANEvent{
		{TS: 100, EventType: "ipv4_change", OldValue: "192.0.2.1", NewValue: "192.0.2.2"},
		{TS: 500, EventType: "ipv4_change", OldValue: "192.0.2.2", NewValue: "192.0.2.3"},
		{TS: 900, EventType: "status_change", OldValue: "Disconnected", NewValue: "Connected"},
	} {
		if err := st.InsertWANEvent(ctx, ev); err != nil {
			t.Fatalf("InsertWANEvent: %v", err)
		}
	}
	allWAN, err := st.GetRecentWANEvents(ctx, 10)
	if err != nil || len(allWAN) != 3 || allWAN[0].TS != 900 {
		t.Fatalf("GetRecentWANEvents = %+v, err=%v", allWAN, err)
	}
	sinceWAN, err := st.GetWANEventsSince(ctx, 500, 10)
	if err != nil || len(sinceWAN) != 2 || sinceWAN[0].TS != 900 || sinceWAN[1].TS != 500 {
		t.Fatalf("GetWANEventsSince = %+v, err=%v", sinceWAN, err)
	}

	// Client events
	if err := st.InsertClientEvent(ctx, ClientEvent{
		TS: 1000, MAC: "02:00:00:00:00:01", Hostname: "laptop", EventType: "online", Interface: "Wi-Fi",
	}); err != nil {
		t.Fatalf("InsertClientEvent: %v", err)
	}
	cEvs, err := st.GetRecentClientEvents(ctx, 10)
	if err != nil || len(cEvs) != 1 || cEvs[0].Interface != "Wi-Fi" {
		t.Fatalf("GetRecentClientEvents = %+v, err=%v", cEvs, err)
	}
}

func TestClientIPHistoryUpsertBackfillCutoffAndRetention(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "ip_history.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	now := int64(1800000000)
	day := int64(86400)

	// Upsert preserves earliest first_seen and advances last_seen; skips empty MAC/IP.
	if err := st.UpsertClientIPs(ctx, map[string]string{
		"02:00:00:00:00:aa": "192.0.2.10",
		"02:00:00:00:00:bb": "",
		"":                  "192.0.2.11",
	}, now-10*day); err != nil {
		t.Fatalf("UpsertClientIPs 1: %v", err)
	}
	if err := st.UpsertClientIPs(ctx, map[string]string{
		" 02:00:00:00:00:AA ": " 192.0.2.10 ",
	}, now-2*day); err != nil {
		t.Fatalf("UpsertClientIPs 2: %v", err)
	}
	// Earlier timestamp must not overwrite larger last_seen or non-zero first_seen.
	if err := st.UpsertClientIPs(ctx, map[string]string{
		"02:00:00:00:00:AA": "192.0.2.10",
	}, now-5*day); err != nil {
		t.Fatalf("UpsertClientIPs 3: %v", err)
	}
	// Older IP outside 30d window.
	if err := st.UpsertClientIPs(ctx, map[string]string{
		"02:00:00:00:00:AA": "192.0.2.20",
	}, now-35*day); err != nil {
		t.Fatalf("UpsertClientIPs old: %v", err)
	}

	// Seed a legacy client_event with IP to verify idempotent backfill on reopen.
	if err := st.InsertClientEvent(ctx, ClientEvent{
		TS: now - 20*day, MAC: "02:00:00:00:00:cc", IP: "192.0.2.30", Hostname: "legacy-ip", EventType: "online", Interface: "LAN",
	}); err != nil {
		t.Fatalf("InsertClientEvent 1: %v", err)
	}
	if err := st.InsertClientEvent(ctx, ClientEvent{
		TS: now - 15*day, MAC: "02:00:00:00:00:CC", IP: "192.0.2.30", Hostname: "legacy-ip", EventType: "offline", Interface: "LAN",
	}); err != nil {
		t.Fatalf("InsertClientEvent 2: %v", err)
	}
	// Set user_version = 1 so reopen exercises the one-time v2 backfill from client_events.
	if _, err := st.DB().ExecContext(ctx, `PRAGMA user_version = 1`); err != nil {
		t.Fatalf("set user_version = 1: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st, err = Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer st.Close()

	// 30d cutoff excludes the 35d-old IP and returns normalized entry.
	hist, err := st.GetClientIPHistory(ctx, "02:00:00:00:00:aa", now-30*day, 50)
	if err != nil {
		t.Fatalf("GetClientIPHistory: %v", err)
	}
	if len(hist) != 1 || hist[0].IP != "192.0.2.10" || hist[0].FirstSeen != now-10*day || hist[0].LastSeen != now-2*day {
		t.Fatalf("unexpected ip history: %+v", hist)
	}

	// Verify backfilled MAC from client_events.
	backfilled, err := st.GetClientIPHistory(ctx, "02:00:00:00:00:cc", now-30*day, 0)
	if err != nil {
		t.Fatalf("GetClientIPHistory backfilled: %v", err)
	}
	if len(backfilled) != 1 || backfilled[0].IP != "192.0.2.30" || backfilled[0].FirstSeen != now-20*day || backfilled[0].LastSeen != now-15*day {
		t.Fatalf("unexpected backfilled ip history: %+v", backfilled)
	}

	// Retention with RawDays=14 must still retain >= 30 days of client_ip_history.
	if err := st.PruneRetention(ctx, now, RetentionConfig{
		RawDays:        14,
		TrafficRawDays: 7,
		Rollup5mDays:   90,
		Rollup1hDays:   365,
		LogDays:        180,
	}); err != nil {
		t.Fatalf("PruneRetention: %v", err)
	}
	afterPrune, err := st.GetClientIPHistory(ctx, "02:00:00:00:00:AA", 0, 50)
	if err != nil {
		t.Fatalf("GetClientIPHistory after prune: %v", err)
	}
	if len(afterPrune) != 1 || afterPrune[0].IP != "192.0.2.10" {
		t.Fatalf("expected only >=30d IP kept after prune (RawDays=14 clamped to 30d), got %+v", afterPrune)
	}
	// Backfilled 15d-old entry must also survive RawDays=14 pruning.
	afterPruneCC, err := st.GetClientIPHistory(ctx, "02:00:00:00:00:CC", 0, 50)
	if err != nil || len(afterPruneCC) != 1 {
		t.Fatalf("expected 15d-old IP kept when RawDays=14, got %+v err=%v", afterPruneCC, err)
	}
}

func TestQueryDeviceLogsSorted(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	entries := []DeviceLogInput{
		{TS: 1000, RawTime: "24.12.26 10:00:00", Category: "wifi", Message: "Zeta event"},
		{TS: 2000, RawTime: "24.12.26 10:00:01", Category: "internet", Message: "Alpha event"},
		{TS: 3000, RawTime: "24.12.26 10:00:02", Category: "system", Message: "Beta event"},
		{TS: 4000, RawTime: "24.12.26 10:00:03", Category: "internet", Message: "Gamma event"},
	}
	if _, err := st.UpsertDeviceLogs(ctx, entries, 5000); err != nil {
		t.Fatalf("UpsertDeviceLogs: %v", err)
	}

	// Category search matches category column as well as message column.
	catRows, catTotal, err := st.QueryDeviceLogsSorted(ctx, "all", "wifi", "ts", "asc", 10, 0)
	if err != nil || catTotal != 1 || len(catRows) != 1 || catRows[0].Category != "wifi" {
		t.Fatalf("category search mismatch: total=%d rows=%+v err=%v", catTotal, catRows, err)
	}

	// Sort by category ASC with deterministic id ASC tie-break.
	byCat, total, err := st.QueryDeviceLogsSorted(ctx, "all", "", "category", "asc", 10, 0)
	if err != nil || total != 4 || len(byCat) != 4 {
		t.Fatalf("sort category asc failed: total=%d len=%d err=%v", total, len(byCat), err)
	}
	if byCat[0].Category != "internet" || byCat[1].Category != "internet" || byCat[2].Category != "system" || byCat[3].Category != "wifi" {
		t.Fatalf("unexpected category asc order: %+v", byCat)
	}
	if byCat[0].ID >= byCat[1].ID {
		t.Fatalf("expected ascending id tie-break, got %+v", byCat[:2])
	}

	// Sort by message DESC.
	byMsg, _, err := st.QueryDeviceLogsSorted(ctx, "all", "", "message", "desc", 10, 0)
	if err != nil || len(byMsg) != 4 || byMsg[0].Message != "Zeta event" || byMsg[3].Message != "Alpha event" {
		t.Fatalf("unexpected message desc order: %+v err=%v", byMsg, err)
	}

	// Unknown sortBy falls back to ts DESC.
	byDefault, _, err := st.QueryDeviceLogsSorted(ctx, "all", "", "invalid", "bogus", 10, 0)
	if err != nil || len(byDefault) != 4 || byDefault[0].TS != 4000 || byDefault[3].TS != 1000 {
		t.Fatalf("unexpected default sort fallback: %+v err=%v", byDefault, err)
	}

	// raw_time search matches timestamp string.
	rtRows, rtTotal, err := st.QueryDeviceLogsSorted(ctx, "all", "10:00:02", "ts", "asc", 10, 0)
	if err != nil || rtTotal != 1 || len(rtRows) != 1 || rtRows[0].TS != 3000 {
		t.Fatalf("raw_time search mismatch: total=%d rows=%+v err=%v", rtTotal, rtRows, err)
	}

	// Case-insensitive sorting for category and message (COLLATE NOCASE).
	caseEntries := []DeviceLogInput{
		{TS: 5000, RawTime: "24.12.26 10:00:04", Category: "Bravo", Message: "banana"},
		{TS: 6000, RawTime: "24.12.26 10:00:05", Category: "alpha", Message: "Cherry"},
		{TS: 7000, RawTime: "24.12.26 10:00:06", Category: "charlie", Message: "apple"},
	}
	if _, err := st.UpsertDeviceLogs(ctx, caseEntries, 8000); err != nil {
		t.Fatalf("UpsertDeviceLogs caseEntries: %v", err)
	}
	catCI, _, err := st.QueryDeviceLogsSorted(ctx, "all", "24.12.26 10:00:0", "category", "asc", 20, 0)
	if err != nil {
		t.Fatalf("case-insensitive category sort: %v", err)
	}
	var gotCats []string
	for _, r := range catCI {
		if r.TS >= 5000 {
			gotCats = append(gotCats, r.Category)
		}
	}
	if strings.Join(gotCats, ",") != "alpha,Bravo,charlie" {
		t.Fatalf("expected case-insensitive category order [alpha,Bravo,charlie], got %v", gotCats)
	}
	msgCI, _, err := st.QueryDeviceLogsSorted(ctx, "all", "24.12.26 10:00:0", "message", "asc", 20, 0)
	if err != nil {
		t.Fatalf("case-insensitive message sort: %v", err)
	}
	var gotMsgs []string
	for _, r := range msgCI {
		if r.TS >= 5000 {
			gotMsgs = append(gotMsgs, r.Message)
		}
	}
	if strings.Join(gotMsgs, ",") != "apple,banana,Cherry" {
		t.Fatalf("expected case-insensitive message order [apple,banana,Cherry], got %v", gotMsgs)
	}
}

func TestDownsampledFloatAveragesRoundedOneDecimal(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	const group = 3
	total := MaxSeriesPoints * group
	base := int64(1800000000)

	// Each bucket of 3 sums to 127 -> avg 42.333333333333336 -> rounded 42.3.
	for i := 0; i < total; i++ {
		val := 42.0
		if i%group == 2 {
			val = 43.0
		}
		v1, v2, v3, v4, v5 := val, val, val, val, val
		if err := st.InsertBoxResourceSample(ctx, BoxResourceSample{
			TS:           base + int64(i*10),
			CPUPct:       &v1,
			CPUTempC:     &v2,
			RAMStrictPct: &v3,
			RAMCachePct:  &v4,
			RAMFreePct:   &v5,
		}); err != nil {
			t.Fatalf("InsertBoxResourceSample %d: %v", i, err)
		}
		if err := st.InsertDSLSample(ctx, DSLSample{
			TS:         base + int64(i*10),
			SNRDownDB:  val,
			SNRUpDB:    val,
			AttnDownDB: val,
			AttnUpDB:   val,
		}); err != nil {
			t.Fatalf("InsertDSLSample %d: %v", i, err)
		}
	}

	resSeries, err := st.QueryResourceSeries(ctx, base, base+int64(total*10))
	if err != nil {
		t.Fatalf("QueryResourceSeries: %v", err)
	}
	if len(resSeries) != MaxSeriesPoints {
		t.Fatalf("resSeries len = %d, want %d", len(resSeries), MaxSeriesPoints)
	}
	for i, r := range resSeries {
		if r.CPUPct == nil || *r.CPUPct != 42.3 ||
			r.CPUTempC == nil || *r.CPUTempC != 42.3 ||
			r.RAMStrictPct == nil || *r.RAMStrictPct != 42.3 ||
			r.RAMCachePct == nil || *r.RAMCachePct != 42.3 ||
			r.RAMFreePct == nil || *r.RAMFreePct != 42.3 {
			t.Fatalf("resSeries[%d] not rounded to 42.3: %+v", i, r)
		}
	}

	dslSeries, err := st.QueryDSLSeries(ctx, base, base+int64(total*10))
	if err != nil {
		t.Fatalf("QueryDSLSeries: %v", err)
	}
	if len(dslSeries) != MaxSeriesPoints {
		t.Fatalf("dslSeries len = %d, want %d", len(dslSeries), MaxSeriesPoints)
	}
	for i, d := range dslSeries {
		if d.SNRDownDB != 42.3 || d.SNRUpDB != 42.3 || d.AttnDownDB != 42.3 || d.AttnUpDB != 42.3 {
			t.Fatalf("dslSeries[%d] not rounded to 42.3: %+v", i, d)
		}
	}
}

func TestPrunedIPHistoryNotResurrectedOnRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "no_resurrect.db")
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	var uv int
	if err := st.DB().QueryRowContext(ctx, `PRAGMA user_version`).Scan(&uv); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if uv != 2 {
		t.Fatalf("user_version = %d, want 2", uv)
	}

	now := int64(1800000000)
	day := int64(86400)
	// Insert a 60-day-old event (within 180d log retention, outside 30d IP history retention).
	if err := st.InsertClientEvent(ctx, ClientEvent{
		TS: now - 60*day, MAC: "02:00:00:00:00:42", IP: "192.0.2.42", Hostname: "old-host", EventType: "online", Interface: "LAN",
	}); err != nil {
		t.Fatalf("InsertClientEvent: %v", err)
	}
	if err := st.UpsertClientIPs(ctx, map[string]string{"02:00:00:00:00:42": "192.0.2.42"}, now-60*day); err != nil {
		t.Fatalf("UpsertClientIPs: %v", err)
	}

	if err := st.PruneRetention(ctx, now, RetentionConfig{
		RawDays:        14,
		TrafficRawDays: 7,
		Rollup5mDays:   90,
		Rollup1hDays:   365,
		LogDays:        180,
	}); err != nil {
		t.Fatalf("PruneRetention: %v", err)
	}

	// Confirm event still exists while IP history was pruned.
	evs, err := st.GetClientEventsByMAC(ctx, "02:00:00:00:00:42", 10)
	if err != nil || len(evs) != 1 {
		t.Fatalf("expected retained client_event, got %+v err=%v", evs, err)
	}
	hist, err := st.GetClientIPHistory(ctx, "02:00:00:00:00:42", 0, 10)
	if err != nil || len(hist) != 0 {
		t.Fatalf("expected pruned client_ip_history, got %+v err=%v", hist, err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st, err = Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	defer st.Close()

	if err := st.DB().QueryRowContext(ctx, `PRAGMA user_version`).Scan(&uv); err != nil {
		t.Fatalf("read user_version after reopen: %v", err)
	}
	if uv != 2 {
		t.Fatalf("user_version after reopen = %d, want 2", uv)
	}
	histAfter, err := st.GetClientIPHistory(ctx, "02:00:00:00:00:42", 0, 10)
	if err != nil || len(histAfter) != 0 {
		t.Fatalf("pruned client_ip_history resurrected after reopen: %+v err=%v", histAfter, err)
	}
}
