package store

// Fault injection untuk jalur migrasi (internal/store/db.go).
//
// Prinsipnya sama seperti gateway: kegagalan dicoba lewat kondisi nyata
// -- DB ditutup, parent path berisi file biasa, sumber migrasi diganti
// dengan FS yang rusak -- bukan mock yang bisa memalsukan kondisi.
// Dua jalur TIDAK bisa dicapai dan sengaja tidak diklaim:
//
//   - sql.Open("sqlite", ...) hanya gagal kalau nama driver tidak
//     terdaftar, dan "sqlite" adalah konstanta di kode ini. Sudah
//     diuji dengan probe: path berisi %, {, newline, backslash, ':',
//     ';', atau nama 300 karakter semuanya tetap err=nil, karena
//     driver menunda seluruh pekerjaan ke koneksi pertama.
//   - tx.Exec("PRAGMA user_version = N") di apply(), N diformat dari
//     int jadi selalu syntaks PRAGMA yang sah.
//
// Keduanya perlu seam pada *sql.DB / sql.Tx, bukan pada migrasi.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// swapMigrations mengganti sumber migrasi selama satu test lalu
// memulihkannya. Tidak ada test di package ini yang memanggil
// t.Parallel, jadi menukar var paket aman di bawah -race.
func swapMigrations(t *testing.T, src migrationsSource) {
	t.Helper()
	prev := migrationsFS
	migrationsFS = src
	t.Cleanup(func() { migrationsFS = prev })
}

// fakeDirEntry adalah entri direktori buatan. MapFS sudah punya entri
// sungguhan, tapi kasus "file terdaftar di ReadDir lalu ReadFile gagal"
// tidak bisa dimodelkan MapFS -- itu sebabnya tipe ini ada.
type fakeDirEntry struct {
	name string
	dir  bool
}

func (e fakeDirEntry) Name() string { return e.name }
func (e fakeDirEntry) IsDir() bool  { return e.dir }
func (e fakeDirEntry) Type() fs.FileMode {
	if e.dir {
		return fs.ModeDir
	}
	return 0
}

func (e fakeDirEntry) Info() (fs.FileInfo, error) {
	return nil, errors.New("tidak ada info")
}

// scriptUnreadableFS: ReadDir berhasil dan memberi nama yang valid,
// ReadFile selalu gagal.
type scriptUnreadableFS struct{ entries []fs.DirEntry }

func (s scriptUnreadableFS) ReadDir(string) ([]fs.DirEntry, error) {
	return s.entries, nil
}

func (s scriptUnreadableFS) ReadFile(name string) ([]byte, error) {
	return nil, errors.New("sengaja tidak terbaca: " + name)
}

func TestOpenRejectsPathWithQueryOrFragment(t *testing.T) {
	for _, bad := range []string{"app?.db", "app#.db", "?lead.db", "fr#ag.db"} {
		path := filepath.Join(t.TempDir(), bad)
		db, err := Open(path, nil)
		if err == nil {
			db.Close()
			t.Fatalf("Open(%q) berhasil, ingin ditolak", bad)
		}
		if !strings.Contains(err.Error(), "must not contain") {
			t.Errorf("Open(%q) err = %v, ingin menyebut karakter terlarang", bad, err)
		}
		// Penolakan harus terjadi sebelum ada file yang dibuat. '?' dan
		// '#' adalah pemisah query dan fragment di DSN SQLite, jadi
		// membiarkan file tercipta berarti user menemukan DB setengah
		// jadi yang isinya bukan yang dia maksud. (Di Windows, nama file
		// dengan '?'/'#' bukan ErrNotExist melainkan invalid-name —
		// karena itu cek keberhasilan stat, bukan jenis error-nya.)
		if _, statErr := os.Stat(path); statErr == nil {
			t.Errorf("Open(%q) tetap membuat file", bad)
		}
	}
}

func TestOpenFailsWhenParentIsAFile(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "bukan-direktori")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(blocker, "app.db"), nil)
	if err == nil {
		db.Close()
		t.Fatal("Open berhasil padahal parent path-nya file biasa")
	}
	if !strings.Contains(err.Error(), "create db dir") {
		t.Errorf("err = %v, ingin gagal saat membuat direktori", err)
	}
}

func TestClosedDBReportsUserVersionAndMigrateFailure(t *testing.T) {
	db := openAtPath(t, filepath.Join(t.TempDir(), "app.db"))
	if err := db.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if _, err := db.userVersion(); err == nil {
		t.Error("userVersion pada DB tertutup seharusnya error")
	} else if !strings.Contains(err.Error(), "read user_version") {
		t.Errorf("err = %v, ingin dibungkus konteks user_version", err)
	}

	// migrate() harus gagal di langkah pertama (baca user_version),
	// bukan lewat jalan lain -- kalau tidak, jelaskan kenapa.
	err := db.migrate()
	if err == nil {
		t.Fatal("migrate pada DB tertutup seharusnya error")
	}
	if !strings.Contains(err.Error(), "read user_version") {
		t.Errorf("migrate err = %v, ingin melaporkan kegagalan userVersion lebih dulu", err)
	}
}

func TestApplyFailsAtExecAndRollsBackVersion(t *testing.T) {
	db := openAtPath(t, filepath.Join(t.TempDir(), "app.db"))
	defer db.Close()

	before, err := db.userVersion()
	if err != nil {
		t.Fatalf("userVersion: %v", err)
	}

	// Skrip rusak pada DB hidup: Exec gagal.
	bad := migration{version: 99, name: "salah", script: "CREATE TABEL x ("}
	if err := db.apply(bad); err == nil {
		t.Fatal("apply dengan skrip rusak seharusnya error")
	} else if !strings.Contains(err.Error(), "syntax") {
		t.Errorf("apply err = %v, ingin error sintaks SQL", err)
	}

	// Rollback per-migrasi itu wajib, dan bukan cuma soal user_version.
	// Kalau user_version ikut terpasang walau skrip gagal, migrate() di
	// sesi berikutnya akan menganggap migrasi sudah beres dan tabelnya
	// tidak pernah dibuat. Dan karena Open mengunci connection pool ke
	// MaxOpenConns(1), transaksi yang menggantung setelah Exec gagal
	// akan=deadlock SETIAP query berikutnya di handle itu -- dibuktikan
	// dengan mutasi yang menghapus `defer tx.Rollback()`: go test
	// hang, bukan sekadar assertion gagal. Query sqlite_master di
	// bawah sekaligus jadi bukti quicker: ia hanya berhasil kalau
	// transaksi benar-benar sudah dilepas.
	after, err := db.userVersion()
	if err != nil {
		t.Fatalf("userVersion setelah apply gagal: %v", err)
	}
	if after != before {
		t.Errorf("user_version = %d setelah apply gagal, ingin tetap %d (rollback)", after, before)
	}
	var n int
	if err := db.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='x'`).Scan(&n); err != nil {
		t.Fatalf("cek tabel x: %v", err)
	}
	if n != 0 {
		t.Error("tabel dari skrip yang gagal_apply tetap dibuat")
	}

	// DB ditutup: Begin gagal lebih dulu, jadi jalur Exec tak tercapai.
	if err := db.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := db.apply(bad); err == nil {
		t.Error("apply pada DB tertutup seharusnya error")
	}
}

func TestMigrateStopsAtBrokenMigrationScript(t *testing.T) {
	db := openAtPath(t, filepath.Join(t.TempDir(), "app.db"))
	defer db.Close()

	// Kembalikan DB ke kondisi belum termigrasi supaya migrate()
	// benar-benar menjalankan skrip yang disuntikkan.
	if _, err := db.Exec(`PRAGMA user_version = 0`); err != nil {
		t.Fatalf("reset user_version: %v", err)
	}
	swapMigrations(t, fstest.MapFS{
		"migrations/0001_rusak.sql": &fstest.MapFile{Data: []byte("CREATE TABEL x (")},
	})

	err := db.migrate()
	if err == nil {
		t.Fatal("migrate berhasil padahal skrip migrasi rusak")
	}
	if !strings.Contains(err.Error(), "0001_rusak") {
		t.Errorf("err = %v, ingin menyebut migrasi yang gagal", err)
	}
	// Backup pra-migrasi tetap dibuat -- itu syarat Open: jangan pernah
	// menerapkan skrip di atas DB yang tanpa backup.
	bak := db.path + ".bak"
	if info, statErr := os.Stat(bak); statErr != nil || info.Size() == 0 {
		t.Errorf("backup pra-migrasi hilang setelah migrasi gagal: %v", statErr)
	}
	if v, verr := db.userVersion(); verr != nil || v != 0 {
		t.Errorf("user_version = %d (err %v) setelah migrasi gagal, ingin 0", v, verr)
	}
}

func TestPendingMigrationsRejectsUnreadableSource(t *testing.T) {
	db := openAtPath(t, filepath.Join(t.TempDir(), "app.db"))
	defer db.Close()

	// Sumber migrasi tanpa direktori "migrations" sama sekali.
	swapMigrations(t, fstest.MapFS{})

	if _, err := pendingMigrations(0); err == nil {
		t.Error("pendingMigrations dengan sumber tanpa direktori seharusnya error")
	} else if !strings.Contains(err.Error(), "read migrations") {
		t.Errorf("err = %v, ingin melaporkan sumber migrasi tidak terbaca", err)
	}

	// Jalur yang sama lewat migrate(): Open tidak boleh meninggalkan DB
	// yang DB-nya terbuka tapi belum termigrasi.
	if _, err := db.Exec(`PRAGMA user_version = 0`); err != nil {
		t.Fatalf("reset user_version: %v", err)
	}
	err := db.migrate()
	if err == nil {
		t.Fatal("migrate berhasil padahal sumber migrasi tidak terbaca")
	}
	if !strings.Contains(err.Error(), "read migrations") {
		t.Errorf("migrate err = %v, ingin melaporkan sumber migrasi tidak terbaca", err)
	}
}

func TestPendingMigrationsSkipsNonSQLEntriesAndDirectories(t *testing.T) {
	db := openAtPath(t, filepath.Join(t.TempDir(), "app.db"))
	defer db.Close()

	swapMigrations(t, fstest.MapFS{
		"migrations/0001_ok.sql":  &fstest.MapFile{Data: []byte("SELECT 1;")},
		"migrations/README.md":    &fstest.MapFile{Data: []byte("catatan")},
		"migrations/nested/x.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
	})

	got, err := pendingMigrations(0)
	if err != nil {
		t.Fatalf("pendingMigrations: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("pendingMigrations = %d entri, ingin 1 (README dan subdirektori dilewati)", len(got))
	}
	if got[0].version != 1 || got[0].name != "ok" || got[0].script != "SELECT 1;" {
		t.Errorf("migrasi = %+v, ingin 0001_ok", got[0])
	}
}

func TestPendingMigrationsRejectsMalformedFilename(t *testing.T) {
	db := openAtPath(t, filepath.Join(t.TempDir(), "app.db"))
	defer db.Close()

	swapMigrations(t, fstest.MapFS{
		"migrations/broken.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
	})

	if _, err := pendingMigrations(0); err == nil {
		t.Error("pendingMigrations menerima nama file tanpa prefiks NNNN_")
	} else if !strings.Contains(err.Error(), "must start with NNNN_") {
		t.Errorf("err = %v, ingin menyebut format nama file", err)
	}
}

func TestPendingMigrationsReportsUnreadableScript(t *testing.T) {
	db := openAtPath(t, filepath.Join(t.TempDir(), "app.db"))
	defer db.Close()

	swapMigrations(t, scriptUnreadableFS{
		entries: []fs.DirEntry{fakeDirEntry{name: "0001_ok.sql"}},
	})

	if _, err := pendingMigrations(0); err == nil {
		t.Fatal("pendingMigrations seharusnya error saat skrip tidak terbaca")
	} else if !strings.Contains(err.Error(), "0001_ok.sql") {
		t.Errorf("err = %v, ingin menyebut file yang gagal dibaca", err)
	}
}

func TestBackupReportsVacuumIntoFailure(t *testing.T) {
	dir := t.TempDir()
	db := openAtPath(t, filepath.Join(dir, "app.db"))
	defer db.Close()

	// os.Remove pada target yang belum ada diabaikan (memang disengaja),
	// tapi VACUUM INTO tidak bisa menulis ke direktori yang tidak ada.
	target := filepath.Join(dir, "tidak-ada", "backup.db")
	if err := db.backup(target); err == nil {
		t.Fatal("backup berhasil menulis ke direktori yang tidak ada")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("backup menghasilkan file di %q: %v", target, err)
	}

	// Jalur sehat tetap jalan setelah kegagalan: kegagalan backup tidak
	// boleh merusak handle DB sehingga Open berikutnya ikut gagal.
	good := filepath.Join(dir, "backup.db")
	if err := db.backup(good); err != nil {
		t.Fatalf("backup setelah kegagalan sebelumnya: %v", err)
	}
	if info, err := os.Stat(good); err != nil || info.Size() == 0 {
		t.Errorf("backup sehat tidak menghasilkan file: %v", err)
	}
}
