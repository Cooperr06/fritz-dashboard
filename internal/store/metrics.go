package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
)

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
			SNRDownDB:    roundOneDecimal(snrD / n),
			SNRUpDB:      roundOneDecimal(snrU / n),
			AttnDownDB:   roundOneDecimal(attnD / n),
			AttnUpDB:     roundOneDecimal(attnU / n),
			FECErrors:    end.FECErrors,
			CRCErrors:    end.CRCErrors,
			ESErrors:     end.ESErrors,
			SESErrors:    end.SESErrors,
			HECErrors:    end.HECErrors,
			Retrains:     end.Retrains,
		}
	}), nil
}

func (s *Store) InsertBoxResourceSample(ctx context.Context, r BoxResourceSample) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO box_resource_samples (
			ts, cpu_pct, cpu_temp_c, ram_strict_pct, ram_cache_pct, ram_free_pct
		) VALUES (?, ?, ?, ?, ?, ?)
	`, r.TS, r.CPUPct, r.CPUTempC, r.RAMStrictPct, r.RAMCachePct, r.RAMFreePct)
	return err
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
	avg := roundOneDecimal(sum / float64(cnt))
	return &avg
}

func roundOneDecimal(v float64) float64 {
	return math.Round(v*10) / 10
}

func nullFloatPtr(nf sql.NullFloat64) *float64 {
	if !nf.Valid {
		return nil
	}
	v := nf.Float64
	return &v
}

func (s *Store) InsertClientPresenceSample(ctx context.Context, c ClientPresenceSample) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT OR REPLACE INTO client_presence_samples (
			ts, total_hosts, active_hosts, wlan_clients, lan_clients, guest_clients, vpn_clients
		) VALUES (?, ?, ?, ?, ?, ?, ?)
	`, c.TS, c.TotalHosts, c.ActiveHosts, c.WLANClients, c.LANClients, c.GuestClients, c.VPNClients)
	return err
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

// UpsertClientIPs records ts for every active (mac, ip) observation,
// preserving the earliest non-zero first_seen and advancing last_seen.
func (s *Store) UpsertClientIPs(ctx context.Context, macIPs map[string]string, ts int64) error {
	if len(macIPs) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO client_ip_history (mac, ip, first_seen, last_seen)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(mac, ip) DO UPDATE SET
			first_seen = CASE WHEN client_ip_history.first_seen > 0 THEN client_ip_history.first_seen ELSE excluded.first_seen END,
			last_seen  = CASE WHEN excluded.last_seen > client_ip_history.last_seen THEN excluded.last_seen ELSE client_ip_history.last_seen END
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	seen := make(map[string]struct{}, len(macIPs))
	for mac, ip := range macIPs {
		normMAC := strings.ToUpper(strings.TrimSpace(mac))
		normIP := strings.TrimSpace(ip)
		if normMAC == "" || normIP == "" {
			continue
		}
		key := normMAC + "\x00" + normIP
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if _, err := stmt.ExecContext(ctx, normMAC, normIP, ts, ts); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetClientIPHistory returns recently observed IP addresses for a single MAC.
func (s *Store) GetClientIPHistory(ctx context.Context, mac string, sinceTS int64, limit int) ([]ClientIPHistoryEntry, error) {
	if limit <= 0 {
		limit = 50
	}
	normMAC := strings.ToUpper(strings.TrimSpace(mac))
	rows, err := s.db.QueryContext(ctx, `
		SELECT ip, first_seen, last_seen
		FROM client_ip_history
		WHERE mac = ? AND last_seen >= ?
		ORDER BY last_seen DESC
		LIMIT ?
	`, normMAC, sinceTS, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ClientIPHistoryEntry, 0)
	for rows.Next() {
		var entry ClientIPHistoryEntry
		if err := rows.Scan(&entry.IP, &entry.FirstSeen, &entry.LastSeen); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}
