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
	st, err := Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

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
	if err != nil || len(evs) != 1 || evs[0].Hostname != "workstation" {
		t.Fatalf("GetClientEventsByMAC = %+v, err=%v", evs, err)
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
