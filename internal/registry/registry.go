// Package registry mendefinisikan kontrak tool (satu sumber kebenaran)
// dan menyimpan daftar tool fixed compiled-in. Tipe di sini dipakai
// tools, taskmgr, dan gateway tanpa saling meng-import
// (PLAN/03-TOOLS.md §1-2, PLAN/01-ARCHITECTURE.md §3 aturan dependensi).
package registry

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

// Kind membedakan scanner (async → task) vs utility (sync cepat).
type Kind string

const (
	KindScanner Kind = "scanner"
	KindUtility Kind = "utility"
)

// ParamType tipe parameter yang dikenali gateway + UI.
type ParamType string

const (
	ParamString   ParamType = "string"
	ParamInt      ParamType = "int"
	ParamBool     ParamType = "bool"
	ParamEnum     ParamType = "enum"
	ParamHostlist ParamType = "hostlist"
	// ParamURL adalah URL http(s) tunggal/daftar yang host-nya WAJIB
	// diperiksa scope di gateway (cegah SSRF/scope bypass). Lihat
	// PLAN/07 §2.
	ParamURL ParamType = "url"
	// ParamFile adalah path file SAMPEL (M-A, PLAN/10 §3): model hanya
	// bisa mengisi "att:<id>" — file yang dilampirkan USER lewat chat.
	// Gateway meng-expands-nya ke path absolut dan menolak bentuk lain,
	// jadi model tidak punya jalur membaca file sembarang milik user
	// (mis. ~/.ssh/id_rsa) lewat param tool.
	ParamFile ParamType = "file"
	// ParamJSON adalah nilai JSON terstruktur (array/objek) yang
	// diteruskan apa adanya; TOOL pemilik yang memvalidasi bentuknya.
	// Dipakai parameter berulang seperti daftar `todos`. Schema field
	// opsional mendeskripsikan bentuknya ke model.
	ParamJSON ParamType = "json"
)

// Risk adalah level risiko manifest sebuah tool (PLAN/10 §3, keputusan
// O-2): dasar kebijakan gate seragam. "high" wajib melewati persetujuan
// user di gateway — ATURAN MANIFEST, bukan keputusan model.
type Risk string

const (
	RiskInfo   Risk = "info"   // read-only, tanpa efek di luar aplikasi
	RiskLow    Risk = "low"    // efek terbatas/lokal
	RiskMedium Risk = "medium" // aktif terhadap target (scan/probe)
	RiskHigh   Risk = "high"   // wajib persetujuan user (O-2)
)

// InputKind menunjukkan jenis input utama tool (PLAN/10 §3): network
// (target host/URL), file (sampel yang dilampirkan user), atau none.
type InputKind string

const (
	InputNetwork InputKind = "network"
	InputFile    InputKind = "file"
	InputNone    InputKind = "none"
)

// Param adalah definisi satu parameter tool — dipakai LLM (manifest),
// gateway (validasi), dan UI (form).
type Param struct {
	Name        string    `json:"name"`
	Type        ParamType `json:"type"`
	Required    bool      `json:"required"`
	Default     any       `json:"default,omitempty"`
	Description string    `json:"description"`
	Enum        []string  `json:"enum,omitempty"`
	Min         *int64    `json:"min,omitempty"`
	Max         *int64    `json:"max,omitempty"`
	// Schema fragmen JSON Schema untuk ParamJSON (mis. {"type":"array",
	// "items":{...}}). Field lain mengabaikannya.
	Schema map[string]any `json:"schema,omitempty"`
}

// Emitter adalah interface yang diterima tool untuk melaporkan progres,
// log, counter, dan baris hasil. Tool tidak tahu Wails/DB/LLM.
type Emitter interface {
	Log(level, msg string)
	Counter(key string, delta int64)
	Progress(done, total int64)
	Row(Row)
}

// Row adalah satu baris hasil scan (ditulis ke task_results + UI).
type Row struct {
	Target string `json:"target"`
	Port   int64  `json:"port,omitempty"`
	State  string `json:"state"`
	Detail string `json:"detail,omitempty"`
	Extra  string `json:"extra,omitempty"` // JSON tool-specific
	DurMS  int64  `json:"durMs,omitempty"`
}

// ArtifactRef merujuk file yang ditulis tool ke Workdir.
type ArtifactRef struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"` // text|jsonl|log|summary
	Entries   int64  `json:"entries,omitempty"`
	SizeBytes int64  `json:"sizeBytes,omitempty"`
}

// SummarySpec adalah kontrak ringkasan task → model & UI (PLAN 02 §6).
// Raw output tidak pernah masuk konteks LLM; hanya ini.
type SummarySpec struct {
	Tool     string           `json:"tool"`
	Status   string           `json:"status"`
	Counters map[string]int64 `json:"counters"`
	Samples  []string         `json:"samples,omitempty"`
	Notes    []string         `json:"notes,omitempty"`
	// Fields data tambahan tool-specific yang ikut ke konteks model
	// (mis. shell_run stdout_tail). Bound-nya tanggung jawab tool
	// penghasil — jangan taruh data tak berbatas di sini.
	Fields map[string]any `json:"fields,omitempty"`
}

// Output adalah kembalian Run tool scanner.
type Output struct {
	Summary   SummarySpec
	Artifacts []ArtifactRef
}

// Input adalah input eksekusi tool.
type Input struct {
	TaskID      string
	Params      map[string]any   // sudah tervalidasi schema; hostlist → []string
	Workdir     string           // folder artifact task (…/Results/<date>/<id>.tmp)
	Attachments []AttachmentFile // utility read_input: file target user
	Extra       map[string]any   // konteks gateway: results, workspace, scope
	// ConvID percakapan pemilik task; diisi taskmgr saat task lahir dari
	// gate (approval) supaya runner eksternal (MCP) bisa merutekan
	// elicitation/event ke percakapan yang benar. Kosong untuk jalur lain.
	ConvID string
}

// AttachmentFile adalah salinan file target user (metadata + isi).
type AttachmentFile struct {
	ID       string
	Filename string
	Path     string
	Entries  int64 // jumlah baris
}

// ConversationResults adalah ringkasan task+artifact percakapan aktif,
// di-inject gateway untuk tool list_results & compliance_report (tools
// bebas dari store). Detection + Category (M-D) menghubungkan status
// deteksi purple dan kategori domain tanpa tool mengakses store.
type ConversationResults struct {
	TaskID    string           `json:"taskId"`
	Tool      string           `json:"tool"`
	Status    string           `json:"status"`
	Category  string           `json:"category,omitempty"`
	Detection string           `json:"detection,omitempty"`
	Counters  map[string]int64 `json:"counters"`
	Artifacts []ArtifactRef    `json:"artifacts"`
}

// RunFunc menjalankan tool. Harus menghormati ctx cancellation ≤200ms.
type RunFunc func(ctx context.Context, in Input, ev Emitter) (Output, error)

// Tool adalah definisi lengkap satu tool.
type Tool struct {
	Name        string
	Version     string
	Category    string // discovery | service | web | shell | binary | hardening | analysis | utility
	Kind        Kind
	Description string
	Params      []Param
	MaxTargets  int // cap ekspansi hostlist (0 = tidak ada targets)
	// ChainStates: state baris hasil yang boleh dirujuk via "task:<id>"
	// (GATEWAY chaining, PLAN/00 §3). Kosong = legacy live/open.
	ChainStates []string
	// Klasifikasi lintas-domain (M-A, PLAN/10 §3):
	//   RiskLevel          — dasar kebijakan gate seragam; "high" berarti
	//                        gateway memarkir task untuk persetujuan user
	//                        BAHKAN tanpa Gate func (O-2: web_vuln_probe,
	//                        password_audit, anti_debug_scaffold, dst).
	//   RequiresPrivilege  — tool butuh OS privilege untuk fungsi penuh
	//                        (mis. raw socket); tampil di manifest & UI.
	//   InputKind          — network | file | none; memandu UI form dan
	//                        dokumentasi alur kerja per domain.
	RiskLevel         Risk
	RequiresPrivilege bool
	InputKind         InputKind
	// Offensive menandai tool kelas offensive (ADR 0001): WAJIB punya
	// program scope proyek yang dimuat — gateway menolak panggilannya
	// saat scope kosong, di semua mode termasuk full — dan SELALU
	// diparkir untuk persetujuan user. Default manifest-nya RiskLevel
	// high. Populasi tool lama tidak menyatakan kelas ini dan tidak
	// berubah; hanya tool baru yang ikut waves toolset-extension.
	Offensive bool
	// Binaries (ticket #64, binary wrapper pattern): program eksternal
	// yang WAJIB terpasang untuk tool wrapper (hashcat, nuclei, dst.).
	// Kosong untuk tool native. Run wajib menegakkan lewat
	// tools.RequireBinaries — manifest hanya mendeklarasikan, error-nya
	// menyebut nama binary yang kurang (operator yang instal).
	Binaries []string
	// ScopeOmit (ticket #69): scope guard mengevaluasi target PER-TARGET
	// — yang di luar scope DIBUANG sebelum eksekusi (daftarnya sampai ke
	// tool via Extra "scope_omitted" untuk Notes ringkasan), yang di
	// dalam tetap jalan. Default (false): satu target di luar scope
	// menolak SELURUH panggilan. Untuk scanner luas yang targetnya hasil
	// chaining — satu host basi tidak boleh membunuh scan sehala.
	ScopeOmit bool
	// MITRE ATT&CK: teknik yang diemulasikan tool ini — vocab standar
	// purple teaming, tampil di laporan coverage matrix.
	MitreID   string
	MitreName string
	// Gate mengklasifikasi pemanggilan sebelum eksekusi. Nil untuk tool
	// yang tidak bisa memengaruhi sistem di luar aplikasi. Level "high"
	// membuat gateway memarkir task sampai user menyetujuinya
	// (PLAN/11 §2.2) alih-alih langsung dijalankan.
	//
	// Letakkan logika di tool, bukan di gateway: registry tidak boleh
	// tahu apa itu "perintah berbahaya".
	Gate func(params map[string]any) GateVerdict
	// NativeFirst menandai pemanggilan yang punya padanan tool native
	// yang lebih baik (PLAN/11 §2b). Gateway memakai verdict ini untuk
	// menolak pemanggilan dan mengarahkan model ke tool native, KECUALI
	// bila user mengaktifkan override di Settings — yang tercatat di audit.
	//
	// Sekali lagi: logikanya milik tool, bukan gateway, supaya daftar
	// pasangan perintah-shell/tool-native tidak bocor ke lapisan routing.
	NativeFirst func(params map[string]any) NativeFirstVerdict
	Run         RunFunc
}

// NativeFirstVerdict adalah hasil redirection native-first.
type NativeFirstVerdict struct {
	// Match true kalau perintah ini memang punya padanan native.
	Match bool `json:"match"`
	// Tool nama tool native yang harus dipakai.
	Tool string `json:"tool,omitempty"`
	// Why alasan singkat yang bisa ditampilkan ke user.
	Why string `json:"why,omitempty"`
	// Binary binary shell yang memicu pencocokan.
	Binary string `json:"binary,omitempty"`
}

// GateVerdict adalah hasil klasifikasi pra-eksekusi.
type GateVerdict struct {
	// Level: "low", "medium", atau "high". "high" butuh persetujuan.
	Level string `json:"level"`
	// Reason alasan yang bisa ditampilkan ke user.
	Reason string `json:"reason,omitempty"`
	// Subject ringkasan yang harus disetujui user (mis. command shell).
	Subject string `json:"subject,omitempty"`
}

// NeedsApproval melaporkan apakah verdict mewajibkan persetujuan user.
func (g GateVerdict) NeedsApproval() bool { return g.Level == "high" }

// ParamByName mengembalikan definisi param by name.
func (t *Tool) ParamByName(name string) (Param, bool) {
	for _, p := range t.Params {
		if p.Name == name {
			return p, true
		}
	}
	return Param{}, false
}

var (
	regMu   sync.RWMutex
	regTool = map[string]*Tool{}
)

// Register mendaftarkan tool ke registry fixed. Duplicate name = bug
// developer → panic saat startup, bukan runtime error.
func Register(t *Tool) {
	if t == nil || t.Name == "" || t.Run == nil {
		panic("registry: tool tidak valid")
	}
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := regTool[t.Name]; dup {
		panic("registry: duplicate tool " + t.Name)
	}
	regTool[t.Name] = t
}

// Get mengembalikan tool by name.
func Get(name string) (*Tool, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	t, ok := regTool[name]
	return t, ok
}

// All mengembalikan seluruh tool terurut nama.
func All() []*Tool {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]*Tool, 0, len(regTool))
	for _, t := range regTool {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ValidateName memastikan nama tool snake_case stabil (konvensi plan).
func ValidateName(name string) error {
	for _, r := range name {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
			return fmt.Errorf("registry: nama tool %q harus snake_case", name)
		}
	}
	return nil
}

// Register2 mendaftarkan tool dan mengembalikannya (helper test/registrasi
// berurutan); panic bila nama sudah terpakai.
func Register2(t *Tool) *Tool {
	Register(t)
	return t
}
