package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// TrafficSample represents a single fast-tier row in traffic_samples.
type TrafficSample struct {
	TS                 int64
	DownBPS            int64
	UpBPS              int64
	MCBPS              int64
	PrioRealtimeBPS    int64
	PrioHighBPS        int64
	PrioDefaultBPS     int64
	PrioLowBPS         int64
	MaxDownBPS         int64
	MaxUpBPS           int64
	BytesReceivedTotal int64
	BytesSentTotal     int64
	BytesReceivedDelta int64
	BytesSentDelta     int64
}

// TrafficPoint is a chart-ready point returned by QueryTrafficSeries.
type TrafficPoint struct {
	TS      int64 `json:"ts"`
	DownBPS int64 `json:"down_bps"`
	UpBPS   int64 `json:"up_bps"`
	MCBPS   int64 `json:"mc_bps"`
	DSTotal int64 `json:"ds_total"`
	USTotal int64 `json:"us_total"`
}

// DailyVolume holds aggregated rx/tx bytes per UTC day.
type DailyVolume struct {
	Day     string `json:"day"`
	RXBytes int64  `json:"rx_bytes"`
	TXBytes int64  `json:"tx_bytes"`
}

// DSLSample represents a row in dsl_samples.
type DSLSample struct {
	TS           int64   `json:"ts"`
	DownCurrKBPS int64   `json:"down_sync_kbps"`
	UpCurrKBPS   int64   `json:"up_sync_kbps"`
	DownMaxKBPS  int64   `json:"down_max_kbps"`
	UpMaxKBPS    int64   `json:"up_max_kbps"`
	SNRDownDB    float64 `json:"snr_down_db"`
	SNRUpDB      float64 `json:"snr_up_db"`
	AttnDownDB   float64 `json:"attenuation_down_db"`
	AttnUpDB     float64 `json:"attenuation_up_db"`
	PowerDownDBM float64 `json:"-"`
	PowerUpDBM   float64 `json:"-"`
	FECErrors    int64   `json:"fec_down"`
	CRCErrors    int64   `json:"crc_down"`
	ESErrors     int64   `json:"es_down"`
	SESErrors    int64   `json:"ses_down"`
	HECErrors    int64   `json:"hec_down"`
	Retrains     int64   `json:"retrains"`
}

// BoxResourceSample represents a row in box_resource_samples.
type BoxResourceSample struct {
	TS           int64    `json:"ts"`
	CPUPct       *float64 `json:"cpu_percent"`
	CPUTempC     *float64 `json:"temp_c"`
	RAMStrictPct *float64 `json:"ram_percent"`
	RAMCachePct  *float64 `json:"ram_cache_percent,omitempty"`
	RAMFreePct   *float64 `json:"ram_free_percent,omitempty"`
}

// ClientPresenceSample represents a row in client_presence_samples.
type ClientPresenceSample struct {
	TS           int64 `json:"ts"`
	TotalHosts   int   `json:"-"`
	ActiveHosts  int   `json:"total"`
	LANClients   int   `json:"lan"`
	WLANClients  int   `json:"wifi"`
	GuestClients int   `json:"guest"`
	VPNClients   int   `json:"vpn"`
}

// WLANSample represents a row in wlan_samples.
type WLANSample struct {
	TS          int64
	RadioIndex  int
	Band        string
	Channel     int
	Clients     int
	PacketsSent int64
	PacketsRecv int64
	Enabled     bool
}

// WLANAssociationPoint aggregates active Wi-Fi station counts per band at a timestamp.
type WLANAssociationPoint struct {
	TS     int64 `json:"ts"`
	Band24 int   `json:"band_24"`
	Band5  int   `json:"band_5"`
	Band6  int   `json:"band_6"`
	Guest  int   `json:"guest"`
}

// WANEvent represents a row in wan_events.
type WANEvent struct {
	TS        int64  `json:"ts"`
	EventType string `json:"type"`
	OldValue  string `json:"old_value"`
	NewValue  string `json:"new_value"`
}

// ClientEvent represents a row in client_events.
type ClientEvent struct {
	TS        int64  `json:"ts"`
	MAC       string `json:"mac"`
	Hostname  string `json:"name"`
	IP        string `json:"-"`
	EventType string `json:"state"`
	Details   string `json:"details,omitempty"`
	Interface string `json:"interface"`
}

// DeviceLogInput is passed to UpsertDeviceLogs.
type DeviceLogInput struct {
	TS       int64
	RawTime  string
	Category string
	Message  string
}

// DeviceLogRow represents a persisted log entry.
type DeviceLogRow struct {
	ID       int64  `json:"id"`
	TS       int64  `json:"ts"`
	Category string `json:"category"`
	Message  string `json:"message"`
}

// Session represents an authenticated dashboard session (hashed token only).
type Session struct {
	TokenHash string
	Username  string
	Rights    string
	CreatedAt int64
	LastSeen  int64
	ExpiresAt int64
}

func (s *Store) InsertTrafficSample(ctx context.Context, t TrafficSample) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO traffic_samples (
			ts, down_bps, up_bps, mc_bps,
			prio_realtime_bps, prio_high_bps, prio_default_bps, prio_low_bps,
			max_down_bps, max_up_bps,
			bytes_received_total, bytes_sent_total,
			bytes_received_delta, bytes_sent_delta
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, t.TS, t.DownBPS, t.UpBPS, t.MCBPS,
		t.PrioRealtimeBPS, t.PrioHighBPS, t.PrioDefaultBPS, t.PrioLowBPS,
		t.MaxDownBPS, t.MaxUpBPS,
		t.BytesReceivedTotal, t.BytesSentTotal,
		t.BytesReceivedDelta, t.BytesSentDelta)
	return err
}

func (s *Store) InsertDSLSample(ctx context.Context, d DSLSample) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO dsl_samples (
			ts, down_curr_kbps, up_curr_kbps, down_max_kbps, up_max_kbps,
			snr_down_db, snr_up_db, attn_down_db, attn_up_db,
			power_down_dbm, power_up_dbm,
			fec_errors, crc_errors, es_errors, ses_errors, hec_errors, retrains
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, d.TS, d.DownCurrKBPS, d.UpCurrKBPS, d.DownMaxKBPS, d.UpMaxKBPS,
		d.SNRDownDB, d.SNRUpDB, d.AttnDownDB, d.AttnUpDB,
		d.PowerDownDBM, d.PowerUpDBM,
		d.FECErrors, d.CRCErrors, d.ESErrors, d.SESErrors, d.HECErrors, d.Retrains)
	return err
}

func (s *Store) InsertBoxResourceSample(ctx context.Context, r BoxResourceSample) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO box_resource_samples (
			ts, cpu_pct, cpu_temp_c, ram_strict_pct, ram_cache_pct, ram_free_pct
		) VALUES (?, ?, ?, ?, ?, ?)
	`, r.TS, r.CPUPct, r.CPUTempC, r.RAMStrictPct, r.RAMCachePct, r.RAMFreePct)
	return err
}

func (s *Store) InsertClientPresenceSample(ctx context.Context, c ClientPresenceSample) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO client_presence_samples (
			ts, total_hosts, active_hosts, wlan_clients, lan_clients, guest_clients, vpn_clients
		) VALUES (?, ?, ?, ?, ?, ?, ?)
	`, c.TS, c.TotalHosts, c.ActiveHosts, c.WLANClients, c.LANClients, c.GuestClients, c.VPNClients)
	return err
}

func (s *Store) InsertWLANSamples(ctx context.Context, samples []WLANSample) error {
	if len(samples) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT OR REPLACE INTO wlan_samples (
			ts, radio_index, band, channel, clients, packets_sent, packets_recv, enabled
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, w := range samples {
		en := 0
		if w.Enabled {
			en = 1
		}
		if _, err := stmt.ExecContext(ctx, w.TS, w.RadioIndex, w.Band, w.Channel, w.Clients, w.PacketsSent, w.PacketsRecv, en); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) InsertWANEvent(ctx context.Context, ev WANEvent) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO wan_events (ts, event_type, old_value, new_value) VALUES (?, ?, ?, ?)
	`, ev.TS, ev.EventType, ev.OldValue, ev.NewValue)
	return err
}

func (s *Store) InsertClientEvent(ctx context.Context, ev ClientEvent) error {
	details := ev.Details
	if details == "" && ev.Interface != "" {
		details = ev.Interface
	}
	mac := strings.ToUpper(strings.TrimSpace(ev.MAC))
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO client_events (ts, mac, hostname, ip, event_type, details) VALUES (?, ?, ?, ?, ?, ?)
	`, ev.TS, mac, ev.Hostname, ev.IP, ev.EventType, details)
	return err
}

// UpsertDeviceLogs deduplicates log entries using SHA-256(raw_time|category|message),
// preserving first_seen and updating last_seen on repeated observations.
func (s *Store) UpsertDeviceLogs(ctx context.Context, entries []DeviceLogInput, seenAt int64) (int, error) {
	if len(entries) == 0 {
		return 0, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO device_logs (hash, ts, raw_time, category, message, first_seen, last_seen)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(hash) DO UPDATE SET last_seen = excluded.last_seen
	`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for _, e := range entries {
		norm := strings.TrimSpace(e.RawTime) + "|" + strings.TrimSpace(e.Category) + "|" + strings.TrimSpace(e.Message)
		sum := sha256.Sum256([]byte(norm))
		hash := hex.EncodeToString(sum[:])
		if _, err := stmt.ExecContext(ctx, hash, e.TS, e.RawTime, e.Category, e.Message, seenAt, seenAt); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(entries), nil
}

func (s *Store) SaveSnapshot(ctx context.Context, key string, payload []byte, updatedAt int64) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO snapshots (key, updated_at, payload) VALUES (?, ?, ?)
	`, key, updatedAt, string(payload))
	return err
}

func (s *Store) LoadSnapshot(ctx context.Context, key string) ([]byte, int64, bool, error) {
	var payload string
	var updatedAt int64
	err := s.db.QueryRowContext(ctx, `SELECT payload, updated_at FROM snapshots WHERE key = ?`, key).Scan(&payload, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, false, nil
	}
	if err != nil {
		return nil, 0, false, err
	}
	return []byte(payload), updatedAt, true, nil
}

func (s *Store) CreateSession(ctx context.Context, sess Session) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO sessions (token_hash, username, rights, created_at, last_seen, expires_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, sess.TokenHash, sess.Username, sess.Rights, sess.CreatedAt, sess.LastSeen, sess.ExpiresAt)
	return err
}

func (s *Store) GetSession(ctx context.Context, tokenHash string) (*Session, error) {
	var sess Session
	err := s.db.QueryRowContext(ctx, `
		SELECT token_hash, username, rights, created_at, last_seen, expires_at
		FROM sessions WHERE token_hash = ?
	`, tokenHash).Scan(&sess.TokenHash, &sess.Username, &sess.Rights, &sess.CreatedAt, &sess.LastSeen, &sess.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *Store) TouchSession(ctx context.Context, tokenHash string, lastSeen, expiresAt int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE sessions SET last_seen = ?, expires_at = ? WHERE token_hash = ?
	`, lastSeen, expiresAt, tokenHash)
	return err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) PruneExpiredSessions(ctx context.Context, now int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now)
	return err
}

func (s *Store) GetLatestTraffic(ctx context.Context) (*TrafficSample, error) {
	var t TrafficSample
	err := s.db.QueryRowContext(ctx, `
		SELECT ts, down_bps, up_bps, mc_bps,
		       prio_realtime_bps, prio_high_bps, prio_default_bps, prio_low_bps,
		       max_down_bps, max_up_bps,
		       bytes_received_total, bytes_sent_total,
		       bytes_received_delta, bytes_sent_delta
		FROM traffic_samples ORDER BY ts DESC LIMIT 1
	`).Scan(&t.TS, &t.DownBPS, &t.UpBPS, &t.MCBPS,
		&t.PrioRealtimeBPS, &t.PrioHighBPS, &t.PrioDefaultBPS, &t.PrioLowBPS,
		&t.MaxDownBPS, &t.MaxUpBPS,
		&t.BytesReceivedTotal, &t.BytesSentTotal,
		&t.BytesReceivedDelta, &t.BytesSentDelta)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) GetVolume24h(ctx context.Context, now int64) (int64, int64, error) {
	var rx, tx sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT SUM(bytes_received_delta), SUM(bytes_sent_delta)
		FROM traffic_samples WHERE ts >= ?
	`, now-86400).Scan(&rx, &tx)
	if err != nil {
		return 0, 0, err
	}
	return rx.Int64, tx.Int64, nil
}

// QueryTrafficSeries selects raw / 5m / 1h resolution automatically with fallback
// and downsamples results to at most MaxSeriesPoints (480).
func (s *Store) QueryTrafficSeries(ctx context.Context, fromTS, toTS int64) ([]TrafficPoint, string, error) {
	span := toTS - fromTS
	var candidates []string
	switch {
	case span <= 86400:
		candidates = []string{"raw"}
	case span <= 14*86400:
		candidates = []string{"5m", "raw"}
	default:
		candidates = []string{"1h", "5m", "raw"}
	}

	for _, res := range candidates {
		pts, err := s.queryTrafficTable(ctx, res, fromTS, toTS)
		if err != nil {
			return nil, res, err
		}
		if len(pts) > 0 || res == "raw" {
			if len(pts) > 0 {
				firstTS := pts[0].TS
				lastTS := pts[len(pts)-1].TS
				var lead []TrafficPoint

				if res == "1h" {
					if firstTS > fromTS {
						lead5m, err := s.queryTrafficTable(ctx, "5m", fromTS, firstTS-1)
						if err != nil {
							return nil, res, err
						}
						if len(lead5m) > 0 {
							if lead5m[0].TS > fromTS {
								leadRaw, err := s.queryTrafficTable(ctx, "raw", fromTS, lead5m[0].TS-1)
								if err != nil {
									return nil, res, err
								}
								lead = append(lead, leadRaw...)
							}
							lead = append(lead, lead5m...)
							leadTailStart := lead5m[len(lead5m)-1].TS + 300
							if leadTailStart < firstTS {
								leadRawTail, err := s.queryTrafficTable(ctx, "raw", leadTailStart, firstTS-1)
								if err != nil {
									return nil, res, err
								}
								lead = append(lead, leadRawTail...)
							}
						} else {
							leadRaw, err := s.queryTrafficTable(ctx, "raw", fromTS, firstTS-1)
							if err != nil {
								return nil, res, err
							}
							lead = append(lead, leadRaw...)
						}
					}

					var tail []TrafficPoint
					tailStart := lastTS + 3600
					if tailStart < fromTS {
						tailStart = fromTS
					}
					if tailStart <= toTS {
						tail5m, err := s.queryTrafficTable(ctx, "5m", tailStart, toTS)
						if err != nil {
							return nil, res, err
						}
						if len(tail5m) > 0 {
							if tail5m[0].TS > tailStart {
								gapRaw, err := s.queryTrafficTable(ctx, "raw", tailStart, tail5m[0].TS-1)
								if err != nil {
									return nil, res, err
								}
								tail = append(tail, gapRaw...)
							}
							tail = append(tail, tail5m...)
							tailStart = tail5m[len(tail5m)-1].TS + 300
						}
					}
					if tailStart <= toTS {
						tailRaw, err := s.queryTrafficTable(ctx, "raw", tailStart, toTS)
						if err != nil {
							return nil, res, err
						}
						tail = append(tail, tailRaw...)
					}

					if len(lead) > 0 {
						pts = append(lead, pts...)
					}
					if len(tail) > 0 {
						pts = append(pts, tail...)
					}
				} else if res == "5m" {
					if firstTS > fromTS {
						leadRaw, err := s.queryTrafficTable(ctx, "raw", fromTS, firstTS-1)
						if err != nil {
							return nil, res, err
						}
						if len(leadRaw) > 0 {
							pts = append(leadRaw, pts...)
						}
					}
					tailStart := lastTS + 300
					if tailStart < fromTS {
						tailStart = fromTS
					}
					if tailStart <= toTS {
						tailRaw, err := s.queryTrafficTable(ctx, "raw", tailStart, toTS)
						if err != nil {
							return nil, res, err
						}
						if len(tailRaw) > 0 {
							pts = append(pts, tailRaw...)
						}
					}
				}
			}
			ds := Downsample(pts, MaxSeriesPoints, combineTrafficPoints)
			if ds == nil {
				ds = []TrafficPoint{}
			}
			return ds, res, nil
		}
	}
	return []TrafficPoint{}, "raw", nil
}

func (s *Store) queryTrafficTable(ctx context.Context, res string, fromTS, toTS int64) ([]TrafficPoint, error) {
	var q string
	switch res {
	case "1h":
		q = `SELECT bucket_ts, down_bps_avg, up_bps_avg, mc_bps_avg FROM traffic_rollups_1h WHERE bucket_ts >= ? AND bucket_ts <= ? ORDER BY bucket_ts ASC`
	case "5m":
		q = `SELECT bucket_ts, down_bps_avg, up_bps_avg, mc_bps_avg FROM traffic_rollups_5m WHERE bucket_ts >= ? AND bucket_ts <= ? ORDER BY bucket_ts ASC`
	default:
		q = `SELECT ts, down_bps, up_bps, mc_bps FROM traffic_samples WHERE ts >= ? AND ts <= ? ORDER BY ts ASC`
	}
	rows, err := s.db.QueryContext(ctx, q, fromTS, toTS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TrafficPoint, 0)
	for rows.Next() {
		var p TrafficPoint
		if err := rows.Scan(&p.TS, &p.DownBPS, &p.UpBPS, &p.MCBPS); err != nil {
			return nil, err
		}
		p.DSTotal = p.DownBPS
		p.USTotal = p.UpBPS
		out = append(out, p)
	}
	return out, rows.Err()
}

func combineTrafficPoints(b []TrafficPoint) TrafficPoint {
	var sumDown, sumUp, sumMC int64
	for _, p := range b {
		sumDown += p.DownBPS
		sumUp += p.UpBPS
		sumMC += p.MCBPS
	}
	n := int64(len(b))
	mid := b[len(b)/2].TS
	down := sumDown / n
	up := sumUp / n
	return TrafficPoint{
		TS:      mid,
		DownBPS: down,
		UpBPS:   up,
		MCBPS:   sumMC / n,
		DSTotal: down,
		USTotal: up,
	}
}

func (s *Store) QueryDailyVolume(ctx context.Context, fromTS, toTS int64) ([]DailyVolume, error) {
	byDay := make(map[string]*DailyVolume)
	dayOrder := make([]string, 0)
	addDay := func(day string, rx, tx int64) {
		dv, ok := byDay[day]
		if !ok {
			dv = &DailyVolume{Day: day}
			byDay[day] = dv
			dayOrder = append(dayOrder, day)
		}
		dv.RXBytes += rx
		dv.TXBytes += tx
	}

	// Recursively accumulate completed 1h buckets, then fill both leading and
	// trailing gaps with 5m buckets and unrolled raw traffic_samples so partial
	// buckets at either boundary are included without double-counting.
	type rollupLevel struct {
		table      string
		tsCol      string
		bucketSecs int64
	}
	levels := []rollupLevel{
		{table: "traffic_rollups_1h", tsCol: "bucket_ts", bucketSecs: 3600},
		{table: "traffic_rollups_5m", tsCol: "bucket_ts", bucketSecs: 300},
		{table: "traffic_samples", tsCol: "ts", bucketSecs: 1},
	}

	var accumulate func(start, end int64, level int) error
	accumulate = func(start, end int64, level int) error {
		if start > end || level >= len(levels) {
			return nil
		}
		lv := levels[level]
		if level == len(levels)-1 {
			rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
				SELECT strftime('%%Y-%%m-%%d', %s, 'unixepoch') AS day,
				       SUM(bytes_received_delta),
				       SUM(bytes_sent_delta)
				FROM %s
				WHERE %s >= ? AND %s <= ?
				GROUP BY day
				ORDER BY day ASC
			`, lv.tsCol, lv.table, lv.tsCol, lv.tsCol), start, end)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var day string
				var rx, tx sql.NullInt64
				if err := rows.Scan(&day, &rx, &tx); err != nil {
					return err
				}
				addDay(day, rx.Int64, tx.Int64)
			}
			return rows.Err()
		}

		rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
			SELECT strftime('%%Y-%%m-%%d', %s, 'unixepoch') AS day,
			       SUM(bytes_received_delta),
			       SUM(bytes_sent_delta),
			       MIN(%s),
			       MAX(%s)
			FROM %s
			WHERE %s >= ? AND %s <= ?
			GROUP BY day
			ORDER BY day ASC
		`, lv.tsCol, lv.tsCol, lv.tsCol, lv.table, lv.tsCol, lv.tsCol), start, end)
		if err != nil {
			return err
		}
		var minTS, maxTS int64
		found := false
		for rows.Next() {
			var day string
			var rx, tx, rowMin, rowMax sql.NullInt64
			if err := rows.Scan(&day, &rx, &tx, &rowMin, &rowMax); err != nil {
				_ = rows.Close()
				return err
			}
			addDay(day, rx.Int64, tx.Int64)
			if rowMin.Valid && (!found || rowMin.Int64 < minTS) {
				minTS = rowMin.Int64
			}
			if rowMax.Valid && (!found || rowMax.Int64 > maxTS) {
				maxTS = rowMax.Int64
			}
			if rowMin.Valid || rowMax.Valid {
				found = true
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		if !found {
			return accumulate(start, end, level+1)
		}
		if minTS > start {
			if err := accumulate(start, minTS-1, level+1); err != nil {
				return err
			}
		}
		tailStart := maxTS + lv.bucketSecs
		if tailStart <= end {
			if err := accumulate(tailStart, end, level+1); err != nil {
				return err
			}
		}
		return nil
	}

	if err := accumulate(fromTS, toTS, 0); err != nil {
		return nil, err
	}

	// Sort days lexicographically (YYYY-MM-DD).
	slices.Sort(dayOrder)
	out := make([]DailyVolume, 0, len(dayOrder))
	for _, day := range dayOrder {
		out = append(out, *byDay[day])
	}
	return out, nil
}

func (s *Store) GetLatestDSL(ctx context.Context) (*DSLSample, error) {
	var d DSLSample
	err := s.db.QueryRowContext(ctx, `
		SELECT ts, down_curr_kbps, up_curr_kbps, down_max_kbps, up_max_kbps,
		       snr_down_db, snr_up_db, attn_down_db, attn_up_db,
		       power_down_dbm, power_up_dbm,
		       fec_errors, crc_errors, es_errors, ses_errors, hec_errors, retrains
		FROM dsl_samples ORDER BY ts DESC LIMIT 1
	`).Scan(&d.TS, &d.DownCurrKBPS, &d.UpCurrKBPS, &d.DownMaxKBPS, &d.UpMaxKBPS,
		&d.SNRDownDB, &d.SNRUpDB, &d.AttnDownDB, &d.AttnUpDB,
		&d.PowerDownDBM, &d.PowerUpDBM,
		&d.FECErrors, &d.CRCErrors, &d.ESErrors, &d.SESErrors, &d.HECErrors, &d.Retrains)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Store) QueryDSLSeries(ctx context.Context, fromTS, toTS int64) ([]DSLSample, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ts, down_curr_kbps, up_curr_kbps, down_max_kbps, up_max_kbps,
		       snr_down_db, snr_up_db, attn_down_db, attn_up_db,
		       power_down_dbm, power_up_dbm,
		       fec_errors, crc_errors, es_errors, ses_errors, hec_errors, retrains
		FROM dsl_samples WHERE ts >= ? AND ts <= ? ORDER BY ts ASC
	`, fromTS, toTS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]DSLSample, 0)
	for rows.Next() {
		var d DSLSample
		if err := rows.Scan(&d.TS, &d.DownCurrKBPS, &d.UpCurrKBPS, &d.DownMaxKBPS, &d.UpMaxKBPS,
			&d.SNRDownDB, &d.SNRUpDB, &d.AttnDownDB, &d.AttnUpDB,
			&d.PowerDownDBM, &d.PowerUpDBM,
			&d.FECErrors, &d.CRCErrors, &d.ESErrors, &d.SESErrors, &d.HECErrors, &d.Retrains); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return Downsample(out, MaxSeriesPoints, func(b []DSLSample) DSLSample {
		last := b[len(b)/2]
		var snrD, snrU, attnD, attnU float64
		var downC, upC, downM, upM int64
		for _, x := range b {
			downC += x.DownCurrKBPS
			upC += x.UpCurrKBPS
			downM += x.DownMaxKBPS
			upM += x.UpMaxKBPS
			snrD += x.SNRDownDB
			snrU += x.SNRUpDB
			attnD += x.AttnDownDB
			attnU += x.AttnUpDB
		}
		n := float64(len(b))
		ni := int64(len(b))
		end := b[len(b)-1]
		return DSLSample{
			TS:           last.TS,
			DownCurrKBPS: downC / ni,
			UpCurrKBPS:   upC / ni,
			DownMaxKBPS:  downM / ni,
			UpMaxKBPS:    upM / ni,
			SNRDownDB:    snrD / n,
			SNRUpDB:      snrU / n,
			AttnDownDB:   attnD / n,
			AttnUpDB:     attnU / n,
			FECErrors:    end.FECErrors,
			CRCErrors:    end.CRCErrors,
			ESErrors:     end.ESErrors,
			SESErrors:    end.SESErrors,
			HECErrors:    end.HECErrors,
			Retrains:     end.Retrains,
		}
	}), nil
}

func (s *Store) GetLatestResource(ctx context.Context) (*BoxResourceSample, error) {
	var r BoxResourceSample
	var cpu, temp, ramS, ramC, ramF sql.NullFloat64
	err := s.db.QueryRowContext(ctx, `
		SELECT ts, cpu_pct, cpu_temp_c, ram_strict_pct, ram_cache_pct, ram_free_pct
		FROM box_resource_samples ORDER BY ts DESC LIMIT 1
	`).Scan(&r.TS, &cpu, &temp, &ramS, &ramC, &ramF)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.CPUPct = nullFloatPtr(cpu)
	r.CPUTempC = nullFloatPtr(temp)
	r.RAMStrictPct = nullFloatPtr(ramS)
	r.RAMCachePct = nullFloatPtr(ramC)
	r.RAMFreePct = nullFloatPtr(ramF)
	return &r, nil
}

func (s *Store) QueryResourceSeries(ctx context.Context, fromTS, toTS int64) ([]BoxResourceSample, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ts, cpu_pct, cpu_temp_c, ram_strict_pct, ram_cache_pct, ram_free_pct
		FROM box_resource_samples WHERE ts >= ? AND ts <= ? ORDER BY ts ASC
	`, fromTS, toTS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BoxResourceSample, 0)
	for rows.Next() {
		var r BoxResourceSample
		var cpu, temp, ramS, ramC, ramF sql.NullFloat64
		if err := rows.Scan(&r.TS, &cpu, &temp, &ramS, &ramC, &ramF); err != nil {
			return nil, err
		}
		r.CPUPct = nullFloatPtr(cpu)
		r.CPUTempC = nullFloatPtr(temp)
		r.RAMStrictPct = nullFloatPtr(ramS)
		r.RAMCachePct = nullFloatPtr(ramC)
		r.RAMFreePct = nullFloatPtr(ramF)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return Downsample(out, MaxSeriesPoints, func(b []BoxResourceSample) BoxResourceSample {
		return BoxResourceSample{
			TS:           b[len(b)/2].TS,
			CPUPct:       avgOptFloat(b, func(r BoxResourceSample) *float64 { return r.CPUPct }),
			CPUTempC:     avgOptFloat(b, func(r BoxResourceSample) *float64 { return r.CPUTempC }),
			RAMStrictPct: avgOptFloat(b, func(r BoxResourceSample) *float64 { return r.RAMStrictPct }),
			RAMCachePct:  avgOptFloat(b, func(r BoxResourceSample) *float64 { return r.RAMCachePct }),
			RAMFreePct:   avgOptFloat(b, func(r BoxResourceSample) *float64 { return r.RAMFreePct }),
		}
	}), nil
}

func avgOptFloat(b []BoxResourceSample, get func(BoxResourceSample) *float64) *float64 {
	var sum float64
	var cnt int
	for _, x := range b {
		if v := get(x); v != nil {
			sum += *v
			cnt++
		}
	}
	if cnt == 0 {
		return nil
	}
	avg := sum / float64(cnt)
	return &avg
}

func nullFloatPtr(nf sql.NullFloat64) *float64 {
	if !nf.Valid {
		return nil
	}
	v := nf.Float64
	return &v
}

func (s *Store) QueryPresenceSeries(ctx context.Context, fromTS, toTS int64) ([]ClientPresenceSample, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ts, total_hosts, active_hosts, wlan_clients, lan_clients, guest_clients, vpn_clients
		FROM client_presence_samples WHERE ts >= ? AND ts <= ? ORDER BY ts ASC
	`, fromTS, toTS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ClientPresenceSample, 0)
	for rows.Next() {
		var c ClientPresenceSample
		if err := rows.Scan(&c.TS, &c.TotalHosts, &c.ActiveHosts, &c.WLANClients, &c.LANClients, &c.GuestClients, &c.VPNClients); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return Downsample(out, MaxSeriesPoints, func(b []ClientPresenceSample) ClientPresenceSample {
		var total, active, wlan, lan, guest, vpn int
		for _, x := range b {
			total += x.TotalHosts
			active += x.ActiveHosts
			wlan += x.WLANClients
			lan += x.LANClients
			guest += x.GuestClients
			vpn += x.VPNClients
		}
		n := len(b)
		return ClientPresenceSample{
			TS:           b[n/2].TS,
			TotalHosts:   total / n,
			ActiveHosts:  active / n,
			WLANClients:  wlan / n,
			LANClients:   lan / n,
			GuestClients: guest / n,
			VPNClients:   vpn / n,
		}
	}), nil
}

func (s *Store) QueryWLANAssociationsSeries(ctx context.Context, fromTS, toTS int64) ([]WLANAssociationPoint, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ts, band, clients FROM wlan_samples
		WHERE ts >= ? AND ts <= ? ORDER BY ts ASC
	`, fromTS, toTS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WLANAssociationPoint
	idxByTS := make(map[int64]int)
	for rows.Next() {
		var ts int64
		var band string
		var clients int
		if err := rows.Scan(&ts, &band, &clients); err != nil {
			return nil, err
		}
		idx, ok := idxByTS[ts]
		if !ok {
			idx = len(out)
			idxByTS[ts] = idx
			out = append(out, WLANAssociationPoint{TS: ts})
		}
		low := strings.ToLower(band)
		switch {
		case strings.Contains(low, "guest"):
			out[idx].Guest += clients
		case strings.Contains(low, "6"):
			out[idx].Band6 += clients
		case strings.Contains(low, "5"):
			out[idx].Band5 += clients
		default:
			out[idx].Band24 += clients
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if out == nil {
		out = []WLANAssociationPoint{}
	}
	return Downsample(out, MaxSeriesPoints, func(b []WLANAssociationPoint) WLANAssociationPoint {
		var b24, b5, b6, g int
		for _, x := range b {
			b24 += x.Band24
			b5 += x.Band5
			b6 += x.Band6
			g += x.Guest
		}
		n := len(b)
		return WLANAssociationPoint{TS: b[n/2].TS, Band24: b24 / n, Band5: b5 / n, Band6: b6 / n, Guest: g / n}
	}), nil
}

func (s *Store) GetRecentWANEvents(ctx context.Context, limit int) ([]WANEvent, error) {
	return s.GetWANEventsSince(ctx, 0, limit)
}

func (s *Store) GetWANEventsSince(ctx context.Context, fromTS int64, limit int) ([]WANEvent, error) {
	if limit <= 0 {
		limit = 20
	}
	var (
		rows *sql.Rows
		err  error
	)
	if fromTS > 0 {
		rows, err = s.db.QueryContext(ctx, `
			SELECT ts, event_type, old_value, new_value FROM wan_events WHERE ts >= ? ORDER BY ts DESC, id DESC LIMIT ?
		`, fromTS, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT ts, event_type, old_value, new_value FROM wan_events ORDER BY ts DESC, id DESC LIMIT ?
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WANEvent, 0)
	for rows.Next() {
		var ev WANEvent
		if err := rows.Scan(&ev.TS, &ev.EventType, &ev.OldValue, &ev.NewValue); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) GetRecentClientEvents(ctx context.Context, limit int) ([]ClientEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT ts, mac, hostname, ip, event_type, details FROM client_events ORDER BY ts DESC, id DESC LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ClientEvent, 0)
	for rows.Next() {
		var ev ClientEvent
		if err := rows.Scan(&ev.TS, &ev.MAC, &ev.Hostname, &ev.IP, &ev.EventType, &ev.Details); err != nil {
			return nil, err
		}
		normalizeClientEvent(&ev)
		out = append(out, ev)
	}
	return out, rows.Err()
}

func normalizeClientEvent(ev *ClientEvent) {
	if ev.EventType == "online" || ev.EventType == "offline" {
		ev.Interface = ev.Details
		ev.Details = ""
	} else {
		ev.Interface = ""
	}
}

// QueryDeviceLogs returns paginated, category-filtered, substring-searched device logs.
func (s *Store) QueryDeviceLogs(ctx context.Context, category, query string, limit, offset int) ([]DeviceLogRow, int, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}

	var conds []string
	var args []any
	if category != "" && category != "all" {
		conds = append(conds, "category = ?")
		args = append(args, category)
	}
	if q := strings.TrimSpace(query); q != "" {
		esc := escapeLike(q)
		conds = append(conds, "message LIKE ? ESCAPE '\\'")
		args = append(args, "%"+esc+"%")
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	countQ := fmt.Sprintf("SELECT COUNT(*) FROM device_logs %s", where)
	if err := s.db.QueryRowContext(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	dataArgs := append(append([]any{}, args...), limit, offset)
	dataQ := fmt.Sprintf("SELECT id, ts, category, message FROM device_logs %s ORDER BY ts DESC, id DESC LIMIT ? OFFSET ?", where)
	rows, err := s.db.QueryContext(ctx, dataQ, dataArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]DeviceLogRow, 0)
	for rows.Next() {
		var r DeviceLogRow
		if err := rows.Scan(&r.ID, &r.TS, &r.Category, &r.Message); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// ClientState tracks persistent per-MAC first_seen / last_seen timestamps
// updated only when a host is genuinely reported active by the FRITZ!Box.
type ClientState struct {
	MAC       string
	FirstSeen int64
	LastSeen  int64
}

// UpsertClientLastSeen records ts as last_seen for every active MAC (preserving
// the earliest non-zero first_seen).
func (s *Store) UpsertClientLastSeen(ctx context.Context, activeMACs []string, ts int64) error {
	if len(activeMACs) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO client_state (mac, first_seen, last_seen)
		VALUES (?, ?, ?)
		ON CONFLICT(mac) DO UPDATE SET
			first_seen = CASE WHEN client_state.first_seen > 0 THEN client_state.first_seen ELSE excluded.first_seen END,
			last_seen  = CASE WHEN excluded.last_seen > client_state.last_seen THEN excluded.last_seen ELSE client_state.last_seen END
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	seen := make(map[string]struct{}, len(activeMACs))
	for _, mac := range activeMACs {
		norm := strings.ToUpper(strings.TrimSpace(mac))
		if norm == "" {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		if _, err := stmt.ExecContext(ctx, norm, ts, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// LoadClientStates returns all known client_state rows.
// Legacy event-only MACs are backfilled once during schema migration.
func (s *Store) LoadClientStates(ctx context.Context) (map[string]ClientState, error) {
	out := make(map[string]ClientState)
	rows, err := s.db.QueryContext(ctx, `SELECT mac, first_seen, last_seen FROM client_state`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cs ClientState
		if err := rows.Scan(&cs.MAC, &cs.FirstSeen, &cs.LastSeen); err != nil {
			return nil, err
		}
		out[strings.ToUpper(cs.MAC)] = cs
	}
	return out, rows.Err()
}

// GetClientEventsByMAC returns the newest transition events for a single MAC.
func (s *Store) GetClientEventsByMAC(ctx context.Context, mac string, limit int) ([]ClientEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	normMAC := strings.ToUpper(strings.TrimSpace(mac))
	rows, err := s.db.QueryContext(ctx, `
		SELECT ts, mac, hostname, ip, event_type, details
		FROM client_events
		WHERE mac = ?
		ORDER BY ts DESC, id DESC
		LIMIT ?
	`, normMAC, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ClientEvent, 0)
	for rows.Next() {
		var ev ClientEvent
		if err := rows.Scan(&ev.TS, &ev.MAC, &ev.Hostname, &ev.IP, &ev.EventType, &ev.Details); err != nil {
			return nil, err
		}
		normalizeClientEvent(&ev)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// GetRecentTrafficSamples returns the latest limit rows from traffic_samples
// ordered oldest-to-newest for immediate chart hydration on page load/reload.
func (s *Store) GetRecentTrafficSamples(ctx context.Context, limit int) ([]TrafficSample, error) {
	if limit <= 0 {
		limit = 60
	}
	if limit > 480 {
		limit = 480
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT ts, down_bps, up_bps, mc_bps,
		       prio_realtime_bps, prio_high_bps, prio_default_bps, prio_low_bps,
		       max_down_bps, max_up_bps,
		       bytes_received_total, bytes_sent_total,
		       bytes_received_delta, bytes_sent_delta
		FROM traffic_samples
		ORDER BY ts DESC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var rev []TrafficSample
	for rows.Next() {
		var t TrafficSample
		if err := rows.Scan(
			&t.TS, &t.DownBPS, &t.UpBPS, &t.MCBPS,
			&t.PrioRealtimeBPS, &t.PrioHighBPS, &t.PrioDefaultBPS, &t.PrioLowBPS,
			&t.MaxDownBPS, &t.MaxUpBPS,
			&t.BytesReceivedTotal, &t.BytesSentTotal,
			&t.BytesReceivedDelta, &t.BytesSentDelta,
		); err != nil {
			return nil, err
		}
		rev = append(rev, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Reverse into ascending timestamp order.
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev, nil
}
