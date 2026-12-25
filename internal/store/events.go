package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
)

func (s *Store) InsertWANEvent(ctx context.Context, ev WANEvent) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO wan_events (ts, event_type, old_value, new_value) VALUES (?, ?, ?, ?)
	`, ev.TS, ev.EventType, ev.OldValue, ev.NewValue)
	return err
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

func normalizeClientEvent(ev *ClientEvent) {
	if ev.EventType == "online" || ev.EventType == "offline" {
		ev.Interface = ev.Details
		ev.Details = ""
	} else {
		ev.Interface = ""
	}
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

// QueryDeviceLogs returns paginated, category-filtered, substring-searched device logs
// ordered newest-first.
func (s *Store) QueryDeviceLogs(ctx context.Context, category, query string, limit, offset int) ([]DeviceLogRow, int, error) {
	return s.QueryDeviceLogsSorted(ctx, category, query, "ts", "desc", limit, offset)
}

// QueryDeviceLogsSorted returns paginated, category-filtered, substring-searched
// device logs with allowlisted sorting.
func (s *Store) QueryDeviceLogsSorted(ctx context.Context, category, query, sortBy, sortDir string, limit, offset int) ([]DeviceLogRow, int, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}

	var orderCol string
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "category":
		orderCol = "category COLLATE NOCASE"
	case "message":
		orderCol = "message COLLATE NOCASE"
	default:
		orderCol = "ts"
	}

	dir := "DESC"
	if strings.EqualFold(strings.TrimSpace(sortDir), "asc") {
		dir = "ASC"
	}

	var conds []string
	var args []any
	if category != "" && category != "all" {
		conds = append(conds, "category = ?")
		args = append(args, category)
	}
	if q := strings.TrimSpace(query); q != "" {
		pattern := "%" + escapeLike(q) + "%"
		conds = append(conds, "(message LIKE ? ESCAPE '\\' OR category LIKE ? ESCAPE '\\' OR raw_time LIKE ? ESCAPE '\\')")
		args = append(args, pattern, pattern, pattern)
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
	dataQ := fmt.Sprintf("SELECT id, ts, category, message FROM device_logs %s ORDER BY %s %s, id %s LIMIT ? OFFSET ?", where, orderCol, dir, dir)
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
