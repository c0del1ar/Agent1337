// Package store menyimpan data terstruktur Agent1337 di SQLite
// (modernc.org/sqlite, pure Go tanpa CGO) dan menjalankan migrasi
// skema berversi. Lihat PLAN/06-DATA-MODEL.md.
package store

import (
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // driver pure-Go, tanpa CGO
)

//go:embed migrations/*.sql
var embeddedMigrations embed.FS

// migrationsSource adalah seam fault-injection untuk sumber migrasi.
// Produksi selalu memakai embeddedMigrations; test menukarnya dengan
// sumber yang sengaja rusak (direktori hilang, nama file tak terparse,
// skrip tak terbaca). embed.FS bertipe konkret dan selalu sehat di
// program yang sudah terkompilasi, jadi tanpa interface ini ketiga
// jalur error di pendingMigrations tidak bisa diuji sama sekali.
type migrationsSource interface {
	ReadDir(name string) ([]fs.DirEntry, error)
	ReadFile(name string) ([]byte, error)
}

var migrationsFS migrationsSource = embeddedMigrations

// DB membuka koneksi database aplikasi (app.db).
type DB struct {
	*sql.DB
	path   string
	logger *slog.Logger

	secretsMu      sync.Mutex
	secretKeyCache []byte
}

type migration struct {
	version int
	name    string
	script  string
}

// Open membuka (atau membuat) database pada path, menerapkan pragma
// runtime (WAL, foreign keys, busy timeout), lalu menjalankan migrasi
// yang belum teraplikasi. Sebelum migrasi baru pertama diterapkan,
// database di-backup ke <path>.bak via VACUUM INTO (PLAN 06 §7).
func Open(path string, logger *slog.Logger) (*DB, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("store: db path must not contain '?' or '#': %s", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("store: create db dir: %w", err)
	}
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=busy_timeout(5000)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=synchronous(1)"
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open: %w", err)
	}
	// SQLite satu file: satu koneksi logis cukup dan menghindari
	// kontensi database/sql pool terhadap busy timeout.
	sqlDB.SetMaxOpenConns(1)
	d := &DB{DB: sqlDB, path: path, logger: logger}
	if err := d.migrate(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	if err := d.sealLegacySecrets(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return d, nil
}

func (d *DB) migrate() error {
	current, err := d.userVersion()
	if err != nil {
		return err
	}
	pending, err := pendingMigrations(current)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		return nil
	}
	if err := d.backup(filepath.Join(filepath.Dir(d.path), filepath.Base(d.path)+".bak")); err != nil {
		return fmt.Errorf("store: pre-migration backup: %w", err)
	}
	for _, m := range pending {
		if err := d.apply(m); err != nil {
			return fmt.Errorf("store: apply %04d_%s: %w", m.version, m.name, err)
		}
		d.logger.Info("store: migration applied",
			"version", m.version, "name", m.name)
	}
	return nil
}

func (d *DB) apply(m migration) error {
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(m.script); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", m.version)); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) userVersion() (int, error) {
	var v int
	if err := d.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return 0, fmt.Errorf("store: read user_version: %w", err)
	}
	return v, nil
}

func (d *DB) backup(target string) error {
	if err := os.Remove(target); err != nil && !os.IsNotExist(err) {
		return err
	}
	if _, err := d.Exec(`VACUUM INTO ?`, target); err != nil {
		return err
	}
	return nil
}

// pendingMigrations mengembalikan migrasi terurut naik yang version-nya
// lebih besar dari current.
func pendingMigrations(current int) ([]migration, error) {
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		return nil, fmt.Errorf("store: read migrations: %w", err)
	}
	var out []migration
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		ver, err := parseVersion(e.Name())
		if err != nil {
			return nil, err
		}
		script, err := migrationsFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, fmt.Errorf("store: read %s: %w", e.Name(), err)
		}
		if ver > current {
			name := strings.TrimSuffix(e.Name(), ".sql")
			out = append(out, migration{
				version: ver,
				name:    strings.TrimPrefix(name, fmt.Sprintf("%04d_", ver)),
				script:  string(script),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	return out, nil
}

func parseVersion(filename string) (int, error) {
	underscore := strings.IndexByte(filename, '_')
	if underscore <= 0 {
		return 0, fmt.Errorf("store: migration filename %q must start with NNNN_", filename)
	}
	v, err := strconv.Atoi(filename[:underscore])
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("store: migration filename %q: invalid version", filename)
	}
	return v, nil
}

// Close menutup database.
func (d *DB) Close() error { return d.DB.Close() }

func nowUnix() int64 { return time.Now().Unix() }
