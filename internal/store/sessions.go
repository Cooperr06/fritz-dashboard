package store

import (
	"context"
	"database/sql"
	"errors"
)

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
