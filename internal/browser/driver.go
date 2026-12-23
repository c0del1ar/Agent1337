package browser

// Seam driver: SATU kontrak, DUA implementasi —
//
//	driver_cdp.go  — keluarga chromium via go-rod (CDP)
//	driver_bidi.go — keluarga firefox via WebDriver BiDi (WebSocket)
//
// Lapisan di atas (manager/ops/snapshot/platforms) hanya melihat
// interface ini: snapshot JS yang sama berjalan di kedua keluarga,
// perbedaan protokol (trusted input, dialog, cookie) ditangani driver.
// Pola jujur §9 berlaku sama: ref mati, tab mati, browser mati — semua
// error, bukan keadaan karangan.

import (
	"context"
	"encoding/json"
	"time"
)

// driver satu proses browser milik app.
type driver interface {
	// NewTab tab baru kosong (about:blank) di context default.
	NewTab(ctx context.Context) (tabHandle, error)
	// ClearCookies hapus cookie satu domain (logout platform). Domain
	// lain tidak tersentuh.
	ClearCookies(ctx context.Context, domain string) error
	// Close matikan proses browser + seluruh koneksi.
	Close(reason string)
	// Family keluarga protokol (chromium|firefox).
	Family() Family
	// Binary path binary yang dijalankan.
	Binary() string
}

// tabHandle satu tab/target — pasangan sesi percakapan.
type tabHandle interface {
	// Navigate pindah halaman; kembalikan URL final (redirect terjadi).
	Navigate(ctx context.Context, url string, timeout time.Duration) (string, error)
	// EvalJS jalankan ARROW FUNCTION (argumen pertama berupa `() => …`,
	// sisanya argumen fungsi) di konteks halaman, kembalikan hasil
	// sebagai JSON (nilai object/array dibungkus JSON-encoded).
	EvalJS(ctx context.Context, js string, args ...any) (json.RawMessage, error)
	// Click klik elemen via selector `[data-a1337-ref='<ref>']` dengan
	// event input NYATA (trusted) — setara el.Click CDP.
	Click(ctx context.Context, ref string) error
	// Type isi teks ke elemen (event input/fireChange) + opsional Enter.
	Type(ctx context.Context, ref, text string, pressEnter bool) error
	// Screenshot PNG viewport halaman.
	Screenshot(ctx context.Context) ([]byte, error)
	// ApplyCookies pasang cookies untuk SATU target URL sebelum navigasi
	// (replay auth profile, ADR 0004/§9): CDP via Network.setCookie,
	// BiDi via storage.setCookies. Nilai cookie tidak pernah di-log.
	ApplyCookies(ctx context.Context, targetURL string, cookies [][2]string) error
	// URLTitle URL + judul tab saat ini.
	URLTitle(ctx context.Context) (string, string, error)
	// WatchPrompts langganan dialog JS (alert/confirm/prompt): teksnya
	// diteruskan ke onPrompt, dialog ditutup otomatis (dismiss) oleh
	// driver. Satu langganan per tab, hidup sampai tab ditutup.
	WatchPrompts(onPrompt func(msg string))
	// Close tutup tab.
	Close(ctx context.Context) error
}

// refSelector selector CSS dari ref (ref tervalidasi refRe sebelum
// sampai sini; double-guard untuk panggilan langsung).
func refSelector(ref string) string {
	return "[" + refAttr + "='" + ref + "']"
}

// decodeJSON hasil EvalJS (JSON raw) → struct/value. Satu pintu supaya
// kedua driver konsisten mengembalikan JSON biasa (bukan gson/BiDi).
func decodeJSON(raw json.RawMessage, v any) error {
	return json.Unmarshal(raw, v)
}
