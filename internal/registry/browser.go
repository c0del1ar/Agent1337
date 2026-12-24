package registry

// Kontrak browser session (ADR 0004): agen mengoperasikan Chromium
// milik aplikasi dengan profil PERSISTEN milik user — login platform
// bug bounty (Bugcrowd, HackerOne, dst.) dilakukan sekali lewat jendela
// login, lalu tool browser_* membaca halaman dan mengisi/mengirim form
// laporan DENGAN sesi user itu.
//
// Didefinisikan di registry (bukan internal/browser) karena dipakai
// lintas paket tanpa saling meng-import, pola sama dengan TodoFunc/
// AskFunc/FindingSaveFunc:
//
//	tools   — manifest browser_* + Run (hanya tahu interface ini)
//	gateway — menyuntikkan implementasi ke Input.Extra["browser"]
//	          (utilityExtra DAN taskExtras: click/type ber-gate parkir
//	          dulu, lalu jalan di worker taskmgr dengan Extra yang sama)
//	browser — implementasi (go-rod, profil persisten, sesi per percakapan)
//
// Invarian penting (DESIGN/TOOLS.md §9):
//   - SATU tab per percakapan; ref snapshot MATI setelah navigasi —
//     error jujur, model re-snapshot. Tidak pernah mengarang ulang ref.
//   - Nilai cookie/isi halaman TIDAK PERNAH masuk audit/log/konteks
//     melebihi batas snapshot yang di-bound.
//   - Setelah restart app sesi hilang (memori-only); login TIDAK hilang
//     (profil persisten) — browser_open cukup, tanpa login ulang.

import "context"

// BrowserPageInfo info halaman setelah open/navigate/aksi.
type BrowserPageInfo struct {
	URL   string `json:"url"`
	Title string `json:"title"`
	// Redirected true bila URL final beda dari yang diminta (mis. login
	// redirect). Model harus re-snapshot sebelum menyimpulkan sesi berakhir.
	Redirected bool `json:"redirected,omitempty"`
	// Reused true bila sesi percakapan sudah ada dan dipakai ulang
	// (browser_open idempoten — tidak menumpuk tab).
	Reused bool `json:"reused,omitempty"`
}

// BrowserNode satu entri snapshot: elemen interaktif/struktural dengan
// ref stabil DALAM snapshot itu. Ref mati setelah DOM berubah.
type BrowserNode struct {
	Ref   string `json:"ref"`
	Role  string `json:"role"`
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"` // terpotong 200 char
	// Href link (role link saja); tidak pernah dipakai navigasi langsung
	// tanpa konfirmasi snapshot.
	Href string `json:"href,omitempty"`
}

// BrowserSnapshot hasil snapshot DOM ter-bound: pohon ringkas berbasis
// role/name dengan ref, siap dipakai model memilih locator.
type BrowserSnapshot struct {
	URL       string        `json:"url"`
	Title     string        `json:"title"`
	Nodes     []BrowserNode `json:"nodes"`
	Truncated bool          `json:"truncated,omitempty"`
	// RefsShown/RefsTotal untuk transparansi bound di ringkasan model.
	RefsShown int `json:"refsShown"`
	RefsTotal int `json:"refsTotal"`
	// Rendered teks jadi siap-tampung untuk konteks model (baris
	// `- [eN] role "name"` + blok teks halaman) — sudah di-bound.
	Rendered string `json:"rendered"`
}

// BrowserActionResult hasil click/type: keadaan halaman sesudah aksi
// (observasi murah — URL/judul cukup; detail lewat snapshot ulang).
type BrowserActionResult struct {
	BrowserPageInfo
	// PressedEnter/TypedText echo ter-bound untuk konfirmasi model.
	TypedText string `json:"typedText,omitempty"`
	// Alert dialog JS yang memblokir aksi (mis. validasi form) — teksnya
	// diteruskan ter-bound, dialog ditutup otomatis.
	Alert string `json:"alert,omitempty"`
}

// BrowserOpenOpts opsi browser_open.
type BrowserOpenOpts struct {
	// URL navigasi awal (opsional; kosong = about:blank).
	URL string
	// HeadlessOverride nil = ikuti setting browser.headless; terisi =
	// paksa mode ini (relaunch bila mode beda — sesi lain mati jujur).
	HeadlessOverride *bool
	// Auth profile sesi (opsional): di-resolve gateway dari param
	// auth_profile — nilai (Cookie: …) TIDAK PERNAH param model. Kind
	// cookie di-parse jadi pasangan name=value dan dipasang per-host
	// saat navigasi; kind bearer/header TIDAK didukung browser (pakai
	// login window) — manager menolak dengan pesan jelas.
	Auth *AuthHeader
	// Private = sesi Private/Ephemeral: browser dijalankan dengan profil
	// sementara (dir temp, kosong dari cookie/login user) yang dihapus
	// saat sesi private terakhir ditutup — tidak menyentuh profil persisten.
	Private bool
}

// BrowserManager implementasi di-inject gateway ke Input.Extra["browser"].
// Interface sengaja SEMPIT: hanya operasi yang tool browser_* butuhkan.
// Binding UI (login/logout/status) memakai *browser.Manager langsung.
type BrowserManager interface {
	Open(ctx context.Context, convID string, opts BrowserOpenOpts) (BrowserPageInfo, error)
	Navigate(ctx context.Context, convID, url string, timeoutMS int) (BrowserPageInfo, error)
	Snapshot(ctx context.Context, convID string, maxChars int) (BrowserSnapshot, error)
	Click(ctx context.Context, convID, ref string) (BrowserActionResult, error)
	Type(ctx context.Context, convID, ref, text string, pressEnter bool) (BrowserActionResult, error)
	// Screenshot menyimpan PNG ke dir (dibuat bila perlu) dan mengembalikan
	// path absolut. Bukti untuk USER — model tetap membaca snapshot.
	Screenshot(ctx context.Context, convID, dir string) (string, error)
	Close(ctx context.Context, convID string) error
}
