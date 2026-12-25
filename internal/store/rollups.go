package store

import (
	"context"
	"fmt"
)

// RetentionConfig holds retention horizons in days.
type RetentionConfig struct {
	RawDays        int
	TrafficRawDays int
	Rollup5mDays   int
	Rollup1hDays   int
	LogDays        int
}

// ComputeRollups aggregates completed 5-minute buckets from traffic_samples into
// traffic_rollups_5m, and completed 1-hour buckets from traffic_rollups_5m into traffic_rollups_1h.
func (s *Store) ComputeRollups(ctx context.Context, now int64) error {
	completed5m := (now / 300) * 300
	completed1h := (now / 3600) * 3600

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO traffic_rollups_5m (
			bucket_ts, sample_count,
			down_bps_avg, down_bps_max,
			up_bps_avg, up_bps_max,
			mc_bps_avg,
			prio_realtime_bps_avg, prio_high_bps_avg, prio_default_bps_avg, prio_low_bps_avg,
			bytes_received_delta, bytes_sent_delta
		)
		SELECT
			(ts / 300) * 300 AS bucket_ts,
			COUNT(*) AS sample_count,
			CAST(ROUND(AVG(down_bps)) AS INTEGER),
			MAX(down_bps),
			CAST(ROUND(AVG(up_bps)) AS INTEGER),
			MAX(up_bps),
			CAST(ROUND(AVG(mc_bps)) AS INTEGER),
			CAST(ROUND(AVG(prio_realtime_bps)) AS INTEGER),
			CAST(ROUND(AVG(prio_high_bps)) AS INTEGER),
			CAST(ROUND(AVG(prio_default_bps)) AS INTEGER),
			CAST(ROUND(AVG(prio_low_bps)) AS INTEGER),
			SUM(bytes_received_delta),
			SUM(bytes_sent_delta)
		FROM traffic_samples
		WHERE ts >= COALESCE((SELECT MAX(bucket_ts) + 300 FROM traffic_rollups_5m), 0)
		  AND ts < ?
		GROUP BY bucket_ts
	`, completed5m)
	if err != nil {
		return fmt.Errorf("store: compute 5m rollups: %w", err)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT OR IGNORE INTO traffic_rollups_1h (
			bucket_ts, sample_count,
			down_bps_avg, down_bps_max,
			up_bps_avg, up_bps_max,
			mc_bps_avg,
			prio_realtime_bps_avg, prio_high_bps_avg, prio_default_bps_avg, prio_low_bps_avg,
			bytes_received_delta, bytes_sent_delta
		)
		SELECT
			(bucket_ts / 3600) * 3600 AS hour_ts,
			SUM(sample_count),
			CAST(ROUND(SUM(down_bps_avg * sample_count) * 1.0 / SUM(sample_count)) AS INTEGER),
			MAX(down_bps_max),
			CAST(ROUND(SUM(up_bps_avg * sample_count) * 1.0 / SUM(sample_count)) AS INTEGER),
			MAX(up_bps_max),
			CAST(ROUND(SUM(mc_bps_avg * sample_count) * 1.0 / SUM(sample_count)) AS INTEGER),
			CAST(ROUND(SUM(prio_realtime_bps_avg * sample_count) * 1.0 / SUM(sample_count)) AS INTEGER),
			CAST(ROUND(SUM(prio_high_bps_avg * sample_count) * 1.0 / SUM(sample_count)) AS INTEGER),
			CAST(ROUND(SUM(prio_default_bps_avg * sample_count) * 1.0 / SUM(sample_count)) AS INTEGER),
			CAST(ROUND(SUM(prio_low_bps_avg * sample_count) * 1.0 / SUM(sample_count)) AS INTEGER),
			SUM(bytes_received_delta),
			SUM(bytes_sent_delta)
		FROM traffic_rollups_5m
		WHERE bucket_ts >= COALESCE((SELECT MAX(bucket_ts) + 3600 FROM traffic_rollups_1h), 0)
		  AND bucket_ts < ?
		GROUP BY hour_ts
	`, completed1h)
	if err != nil {
		return fmt.Errorf("store: compute 1h rollups: %w", err)
	}

	return tx.Commit()
}

// PruneRetention deletes rows older than the configured retention windows and expired sessions.
func (s *Store) PruneRetention(ctx context.Context, now int64, cfg RetentionConfig) error {
	const day = int64(86400)
	ipDays := cfg.RawDays
	if ipDays < 30 {
		ipDays = 30
	}
	deletes := []struct {
		query string
		arg   int64
	}{
		{`DELETE FROM traffic_samples WHERE ts < ?`, now - int64(cfg.TrafficRawDays)*day},
		{`DELETE FROM traffic_rollups_5m WHERE bucket_ts < ?`, now - int64(cfg.Rollup5mDays)*day},
		{`DELETE FROM traffic_rollups_1h WHERE bucket_ts < ?`, now - int64(cfg.Rollup1hDays)*day},
		{`DELETE FROM dsl_samples WHERE ts < ?`, now - int64(cfg.RawDays)*day},
		{`DELETE FROM box_resource_samples WHERE ts < ?`, now - int64(cfg.RawDays)*day},
		{`DELETE FROM client_presence_samples WHERE ts < ?`, now - int64(cfg.RawDays)*day},
		{`DELETE FROM wlan_samples WHERE ts < ?`, now - int64(cfg.RawDays)*day},
		{`DELETE FROM client_ip_history WHERE last_seen < ?`, now - int64(ipDays)*day},
		{`DELETE FROM wan_events WHERE ts < ?`, now - int64(cfg.LogDays)*day},
		{`DELETE FROM client_events WHERE ts < ?`, now - int64(cfg.LogDays)*day},
		{`DELETE FROM device_logs WHERE ts < ?`, now - int64(cfg.LogDays)*day},
		{`DELETE FROM sessions WHERE expires_at < ?`, now},
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, d := range deletes {
		if _, err := tx.ExecContext(ctx, d.query, d.arg); err != nil {
			return fmt.Errorf("store: prune %q: %w", d.query, err)
		}
	}
	return tx.Commit()
}
