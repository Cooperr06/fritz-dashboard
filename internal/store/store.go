package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Store manages the single-writer pure-Go SQLite database in WAL mode.
type Store struct {
	db *sql.DB
}

// Open initializes the SQLite database at path, applies WAL/foreign-key PRAGMAs,
// and runs idempotent schema migrations creating all 14 tables and indexes.
func Open(ctx context.Context, path string) (*Store, error) {
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		dir := filepath.Dir(path)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("store: mkdir %s: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store: open %s: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 5000;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA foreign_keys = ON;",
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("store: apply %q: %w", p, err)
		}
	}

	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close cleanly closes the database handle.
func (s *Store) Close() error {
	return s.db.Close()
}

// DB exposes the underlying *sql.DB for diagnostics/tests.
func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) migrate(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS traffic_samples (
			ts                    INTEGER PRIMARY KEY,
			down_bps              INTEGER NOT NULL DEFAULT 0,
			up_bps                INTEGER NOT NULL DEFAULT 0,
			mc_bps                INTEGER NOT NULL DEFAULT 0,
			prio_realtime_bps     INTEGER NOT NULL DEFAULT 0,
			prio_high_bps         INTEGER NOT NULL DEFAULT 0,
			prio_default_bps      INTEGER NOT NULL DEFAULT 0,
			prio_low_bps          INTEGER NOT NULL DEFAULT 0,
			max_down_bps          INTEGER NOT NULL DEFAULT 0,
			max_up_bps            INTEGER NOT NULL DEFAULT 0,
			bytes_received_total  INTEGER NOT NULL DEFAULT 0,
			bytes_sent_total      INTEGER NOT NULL DEFAULT 0,
			bytes_received_delta  INTEGER NOT NULL DEFAULT 0,
			bytes_sent_delta      INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS traffic_rollups_5m (
			bucket_ts             INTEGER PRIMARY KEY,
			sample_count          INTEGER NOT NULL,
			down_bps_avg          INTEGER NOT NULL,
			down_bps_max          INTEGER NOT NULL,
			up_bps_avg            INTEGER NOT NULL,
			up_bps_max            INTEGER NOT NULL,
			mc_bps_avg            INTEGER NOT NULL,
			prio_realtime_bps_avg INTEGER NOT NULL,
			prio_high_bps_avg     INTEGER NOT NULL,
			prio_default_bps_avg  INTEGER NOT NULL,
			prio_low_bps_avg      INTEGER NOT NULL,
			bytes_received_delta  INTEGER NOT NULL,
			bytes_sent_delta      INTEGER NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS traffic_rollups_1h (
			bucket_ts             INTEGER PRIMARY KEY,
			sample_count          INTEGER NOT NULL,
			down_bps_avg          INTEGER NOT NULL,
			down_bps_max          INTEGER NOT NULL,
			up_bps_avg            INTEGER NOT NULL,
			up_bps_max            INTEGER NOT NULL,
			mc_bps_avg            INTEGER NOT NULL,
			prio_realtime_bps_avg INTEGER NOT NULL,
			prio_high_bps_avg     INTEGER NOT NULL,
			prio_default_bps_avg  INTEGER NOT NULL,
			prio_low_bps_avg      INTEGER NOT NULL,
			bytes_received_delta  INTEGER NOT NULL,
			bytes_sent_delta      INTEGER NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS dsl_samples (
			ts                INTEGER PRIMARY KEY,
			down_curr_kbps    INTEGER NOT NULL DEFAULT 0,
			up_curr_kbps      INTEGER NOT NULL DEFAULT 0,
			down_max_kbps     INTEGER NOT NULL DEFAULT 0,
			up_max_kbps       INTEGER NOT NULL DEFAULT 0,
			snr_down_db       REAL    NOT NULL DEFAULT 0,
			snr_up_db         REAL    NOT NULL DEFAULT 0,
			attn_down_db      REAL    NOT NULL DEFAULT 0,
			attn_up_db        REAL    NOT NULL DEFAULT 0,
			power_down_dbm    REAL    NOT NULL DEFAULT 0,
			power_up_dbm      REAL    NOT NULL DEFAULT 0,
			fec_errors        INTEGER NOT NULL DEFAULT 0,
			crc_errors        INTEGER NOT NULL DEFAULT 0,
			es_errors         INTEGER NOT NULL DEFAULT 0,
			ses_errors        INTEGER NOT NULL DEFAULT 0,
			hec_errors        INTEGER NOT NULL DEFAULT 0,
			retrains          INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS box_resource_samples (
			ts              INTEGER PRIMARY KEY,
			cpu_pct         REAL,
			cpu_temp_c      REAL,
			ram_strict_pct  REAL,
			ram_cache_pct   REAL,
			ram_free_pct    REAL
		);`,
		`CREATE TABLE IF NOT EXISTS client_presence_samples (
			ts            INTEGER PRIMARY KEY,
			total_hosts   INTEGER NOT NULL,
			active_hosts  INTEGER NOT NULL,
			wlan_clients  INTEGER NOT NULL,
			lan_clients   INTEGER NOT NULL,
			guest_clients INTEGER NOT NULL,
			vpn_clients   INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS wlan_samples (
			ts              INTEGER NOT NULL,
			radio_index     INTEGER NOT NULL,
			band            TEXT    NOT NULL,
			channel         INTEGER NOT NULL,
			clients         INTEGER NOT NULL,
			packets_sent    INTEGER NOT NULL DEFAULT 0,
			packets_recv    INTEGER NOT NULL DEFAULT 0,
			enabled         INTEGER NOT NULL DEFAULT 1,
			PRIMARY KEY (ts, radio_index)
		);`,
		`DROP INDEX IF EXISTS idx_wlan_samples_radio_ts;`,
		`CREATE TABLE IF NOT EXISTS wan_events (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			ts          INTEGER NOT NULL,
			event_type  TEXT    NOT NULL,
			old_value   TEXT    NOT NULL DEFAULT '',
			new_value   TEXT    NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_wan_events_ts ON wan_events (ts DESC);`,
		`CREATE TABLE IF NOT EXISTS client_events (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			ts          INTEGER NOT NULL,
			mac         TEXT    NOT NULL,
			hostname    TEXT    NOT NULL DEFAULT '',
			ip          TEXT    NOT NULL DEFAULT '',
			event_type  TEXT    NOT NULL,
			details     TEXT    NOT NULL DEFAULT ''
		);`,
		`CREATE INDEX IF NOT EXISTS idx_client_events_ts ON client_events (ts DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_client_events_mac_ts ON client_events (mac, ts DESC);`,
		`CREATE TABLE IF NOT EXISTS device_logs (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			hash        TEXT    NOT NULL UNIQUE,
			ts          INTEGER NOT NULL,
			raw_time    TEXT    NOT NULL,
			category    TEXT    NOT NULL,
			message     TEXT    NOT NULL,
			first_seen  INTEGER NOT NULL,
			last_seen   INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_device_logs_ts ON device_logs (ts DESC);`,
		`CREATE INDEX IF NOT EXISTS idx_device_logs_category_ts ON device_logs (category, ts DESC);`,
		`CREATE TABLE IF NOT EXISTS snapshots (
			key         TEXT    PRIMARY KEY,
			updated_at  INTEGER NOT NULL,
			payload     TEXT    NOT NULL
		);`,
		`CREATE TABLE IF NOT EXISTS sessions (
			token_hash  TEXT    PRIMARY KEY,
			username    TEXT    NOT NULL,
			rights      TEXT    NOT NULL DEFAULT '',
			created_at  INTEGER NOT NULL,
			last_seen   INTEGER NOT NULL,
			expires_at  INTEGER NOT NULL
		);`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions (expires_at);`,
		`CREATE TABLE IF NOT EXISTS client_state (
			mac        TEXT PRIMARY KEY,
			first_seen INTEGER NOT NULL DEFAULT 0,
			last_seen  INTEGER NOT NULL DEFAULT 0
		);`,
		`CREATE TABLE IF NOT EXISTS client_ip_history (
			mac        TEXT    NOT NULL,
			ip         TEXT    NOT NULL,
			first_seen INTEGER NOT NULL,
			last_seen  INTEGER NOT NULL,
			PRIMARY KEY (mac, ip)
		);`,
		`CREATE INDEX IF NOT EXISTS idx_client_ip_history_mac_last_seen
			ON client_ip_history (mac, last_seen DESC);`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("store: migrate: %w", err)
		}
	}
	// Ensure legacy databases gain vpn_clients column if missing.
	hasVPN, err := s.columnExists(ctx, "client_presence_samples", "vpn_clients")
	if err != nil {
		return err
	}
	if !hasVPN {
		if _, err := s.db.ExecContext(ctx, `ALTER TABLE client_presence_samples ADD COLUMN vpn_clients INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("store: alter client_presence_samples: %w", err)
		}
	}
	var userVersion int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&userVersion); err != nil {
		return fmt.Errorf("store: read user_version: %w", err)
	}
	if userVersion < 1 {
		// One-time idempotent backfill of client_state from client_events so
		// LoadClientStates does not scan client_events on every slow-tier poll.
		if _, err := s.db.ExecContext(ctx, `
			INSERT OR IGNORE INTO client_state (mac, first_seen, last_seen)
			SELECT UPPER(TRIM(mac)), MIN(ts), MAX(ts)
			FROM client_events
			WHERE event_type IN ('online', 'offline') AND TRIM(mac) != ''
			GROUP BY UPPER(TRIM(mac))
		`); err != nil {
			return fmt.Errorf("store: backfill client_state: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, `PRAGMA user_version = 1`); err != nil {
			return fmt.Errorf("store: set user_version 1: %w", err)
		}
	}
	if userVersion < 2 {
		// One-time idempotent backfill of client_ip_history from client_events.
		if _, err := s.db.ExecContext(ctx, `
			INSERT OR IGNORE INTO client_ip_history (mac, ip, first_seen, last_seen)
			SELECT UPPER(TRIM(mac)), TRIM(ip), MIN(ts), MAX(ts)
			FROM client_events
			WHERE TRIM(mac) != '' AND TRIM(ip) != ''
			GROUP BY UPPER(TRIM(mac)), TRIM(ip)
		`); err != nil {
			return fmt.Errorf("store: backfill client_ip_history: %w", err)
		}
		if _, err := s.db.ExecContext(ctx, `PRAGMA user_version = 2`); err != nil {
			return fmt.Errorf("store: set user_version 2: %w", err)
		}
	}
	return nil
}

func (s *Store) columnExists(ctx context.Context, table, column string) (bool, error) {
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// Sanity test helper for journal_mode lookup.
func (s *Store) JournalMode(ctx context.Context) (string, error) {
	var mode string
	err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&mode)
	return mode, err
}
