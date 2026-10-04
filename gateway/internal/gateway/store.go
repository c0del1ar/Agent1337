package gateway

// Store — SQLite (modernc pure-Go, WAL) untuk keys + usage_log
// (GATEWAY-PLAN §3). Key disimpan HANYA sebagai argon2id hash; yang
// tampil di UI/admin adalah prefix 6 karakter.

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	_ "modernc.org/sqlite"
)

// ErrKeyNotFound dipakai auth (→ 401).
var ErrKeyNotFound = errors.New("key tidak dikenal")

// ErrKeyRevoked dipakai auth (→ 403).
var ErrKeyRevoked = errors.New("key dicabut")

// KeyRow satu baris keys (tanpa hash).
type KeyRow struct {
	ID       string
	Label    string
	Prefix   string
	Credits  float64
	Revoked  bool
	RPMLimit *int
	Created  int64
}

// UsageRow satu baris agregat usage_log per key.
type UsageRow struct {
	Requests  int64
	TokensIn  int64
	TokensOut int64
	Credits   float64
}

type Store struct {
	db *sql.DB
}

// Open membuka/membuat DB dan memasang schema.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("gateway: open store: %w", err)
	}
	// Single-writer SQLite: batasi pool, WAL untuk reader konkuren.
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{"PRAGMA journal_mode=WAL", "PRAGMA busy_timeout=5000"} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("gateway: pragma: %w", err)
		}
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS keys (
    id         TEXT PRIMARY KEY,
    label      TEXT NOT NULL,
    key_hash   TEXT NOT NULL UNIQUE,
    key_prefix TEXT NOT NULL,
    credits    REAL NOT NULL DEFAULT 0,
    revoked    INTEGER NOT NULL DEFAULT 0,
    rpm_limit  INTEGER,
    created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS usage_log (
    id          INTEGER PRIMARY KEY,
    key_id      TEXT NOT NULL REFERENCES keys(id),
    model       TEXT NOT NULL,
    requests    INTEGER NOT NULL DEFAULT 1,
    tokens_in   INTEGER NOT NULL,
    tokens_out  INTEGER NOT NULL,
    credits     REAL NOT NULL,
    estimated   INTEGER NOT NULL DEFAULT 0,
    status_code INTEGER NOT NULL,
    ts          INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_usage_key_ts ON usage_log(key_id, ts);
`
	_, err := s.db.Exec(schema)
	if err != nil {
		return fmt.Errorf("gateway: migrate: %w", err)
	}
	return nil
}

// IssueKey membuat key baru; raw dikembalikan SEKALI, hanya hash yang
// disimpan (argon2id, params konservatif). Format: agk_<43 char b64url>.
func (s *Store) IssueKey(ctx context.Context, label string, credits float64, rpm *int) (KeyRow, string, error) {
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return KeyRow{}, "", fmt.Errorf("gateway: key entropy: %w", err)
	}
	raw := "agk_" + base64.RawURLEncoding.EncodeToString(rawBytes)
	hash := HashKey(raw)
	now := time.Now().Unix()
	id := fmt.Sprintf("k_%d_%s", now, randHex(4))

	_, err := s.db.ExecContext(ctx,
		`INSERT INTO keys (id, label, key_hash, key_prefix, credits, rpm_limit, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, label, hash, raw[:9], credits, rpm, now)
	if err != nil {
		return KeyRow{}, "", fmt.Errorf("gateway: insert key: %w", err)
	}
	row := KeyRow{ID: id, Label: label, Prefix: raw[:9], Credits: credits, Revoked: false, RPMLimit: rpm, Created: now}
	return row, raw, nil
}

// LookupByRaw mengubah raw key → KeyRow. Hash dicocokkan dengan
// subtle.ConstantTimeCompare di atas hasil argon2id.
func (s *Store) LookupByRaw(ctx context.Context, raw string) (KeyRow, error) {
	want := HashKey(raw)
	var row KeyRow
	var hash string
	var revoked int
	err := s.db.QueryRowContext(ctx,
		`SELECT id, label, key_prefix, credits, revoked, rpm_limit, created_at, key_hash
		 FROM keys WHERE key_hash = ?`, want).
		Scan(&row.ID, &row.Label, &row.Prefix, &row.Credits, &revoked, &row.RPMLimit, &row.Created, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return KeyRow{}, ErrKeyNotFound
	}
	if err != nil {
		return KeyRow{}, fmt.Errorf("gateway: lookup key: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(hash), []byte(want)) != 1 {
		return KeyRow{}, ErrKeyNotFound
	}
	if revoked != 0 {
		return KeyRow{}, ErrKeyRevoked
	}
	row.Revoked = revoked != 0
	return row, nil
}

// HashKey argon2id dengan salt statis dari key itu sendiri (key sudah
// high-entropy acak — tidak perlu salt tersimpan terpisah; hash tetap
// tidak dapat dibalik dan tidak bisa di-rainbow karena entropy).
func HashKey(raw string) string {
	sum := argon2.IDKey([]byte(raw), []byte("agent1337-gateway-v1"), 1, 64*1024, 2, 32)
	return base64.RawStdEncoding.EncodeToString(sum)
}

// AddCredits menambah saldo (topup). Boleh negatif? Tidak — admin saja
// yang memanggil, dan topup selalu positif (divalidasi handler).
func (s *Store) AddCredits(ctx context.Context, id string, amount float64) error {
	res, err := s.db.ExecContext(ctx, `UPDATE keys SET credits = credits + ? WHERE id = ?`, amount, id)
	if err != nil {
		return fmt.Errorf("gateway: topup: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrKeyNotFound
	}
	return nil
}

// Revoke menandai key dicabut.
func (s *Store) Revoke(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE keys SET revoked = 1 WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("gateway: revoke: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrKeyNotFound
	}
	return nil
}

// GetKey by id (admin list/detail).
func (s *Store) GetKey(ctx context.Context, id string) (KeyRow, error) {
	var row KeyRow
	var revoked int
	err := s.db.QueryRowContext(ctx,
		`SELECT id, label, key_prefix, credits, revoked, rpm_limit, created_at FROM keys WHERE id = ?`, id).
		Scan(&row.ID, &row.Label, &row.Prefix, &row.Credits, &revoked, &row.RPMLimit, &row.Created)
	if errors.Is(err, sql.ErrNoRows) {
		return KeyRow{}, ErrKeyNotFound
	}
	if err != nil {
		return KeyRow{}, fmt.Errorf("gateway: get key: %w", err)
	}
	row.Revoked = revoked != 0
	return row, nil
}

// ListKeys semua key (admin).
func (s *Store) ListKeys(ctx context.Context) ([]KeyRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, label, key_prefix, credits, revoked, rpm_limit, created_at FROM keys ORDER BY created_at`)
	if err != nil {
		return nil, fmt.Errorf("gateway: list keys: %w", err)
	}
	defer rows.Close()
	var out []KeyRow
	for rows.Next() {
		var r KeyRow
		var revoked int
		if err := rows.Scan(&r.ID, &r.Label, &r.Prefix, &r.Credits, &revoked, &r.RPMLimit, &r.Created); err != nil {
			return nil, err
		}
		r.Revoked = revoked != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// RecordUsage menulis satu baris metering + mengurangi saldo
// (floor-clamp di 0 — D3). Satu Exec untuk atomicity per call.
func (s *Store) RecordUsage(ctx context.Context, keyID, model string, tokensIn, tokensOut int64, credits float64, estimated bool, upstreamStatus int) error {
	estFlag := 0
	if estimated {
		estFlag = 1
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("gateway: usage tx: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO usage_log (key_id, model, requests, tokens_in, tokens_out, credits, estimated, status_code, ts)
		 VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?)`,
		keyID, model, tokensIn, tokensOut, credits, estFlag, upstreamStatus, time.Now().Unix()); err != nil {
		return fmt.Errorf("gateway: insert usage: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE keys SET credits = MAX(0, credits - ?) WHERE id = ?`, credits, keyID); err != nil {
		return fmt.Errorf("gateway: decrement credits: %w", err)
	}
	return tx.Commit()
}

// UsageFor mengagregasi usage_log untuk satu key (all-time, /api/me).
func (s *Store) UsageFor(ctx context.Context, keyID string) (UsageRow, error) {
	var u UsageRow
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(SUM(requests),0), COALESCE(SUM(tokens_in),0), COALESCE(SUM(tokens_out),0), COALESCE(SUM(credits),0)
		 FROM usage_log WHERE key_id = ?`, keyID).
		Scan(&u.Requests, &u.TokensIn, &u.TokensOut, &u.Credits)
	if err != nil {
		return UsageRow{}, fmt.Errorf("gateway: usage agg: %w", err)
	}
	return u, nil
}

// UsageDetail satu baris usage_log utuh (admin tail).
type UsageDetail struct {
	KeyID     string
	Model     string
	TokensIn  int64
	TokensOut int64
	Credits   float64
	Estimated bool
	Status    int
	TS        int64
}

// RecentUsage mengembalikan N baris usage terbaru (admin).
func (s *Store) RecentUsage(ctx context.Context, limit int) ([]UsageDetail, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT key_id, model, tokens_in, tokens_out, credits, estimated, status_code, ts
		 FROM usage_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("gateway: recent usage: %w", err)
	}
	defer rows.Close()
	var out []UsageDetail
	for rows.Next() {
		var u UsageDetail
		var est int
		if err := rows.Scan(&u.KeyID, &u.Model, &u.TokensIn, &u.TokensOut, &u.Credits, &est, &u.Status, &u.TS); err != nil {
			return nil, err
		}
		u.Estimated = est != 0
		out = append(out, u)
	}
	return out, rows.Err()
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return strings.ToLower(fmt.Sprintf("%x", b))
}
