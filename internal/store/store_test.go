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
