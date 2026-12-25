package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
)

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
