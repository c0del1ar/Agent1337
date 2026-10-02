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
}

// AttachmentFile adalah salinan file target user (metadata + isi).
type AttachmentFile struct {
	ID       string
	Filename string
	Path     string
	Entries  int64 // jumlah baris
}

// ConversationResults adalah ringkasan task+artifact percakapan aktif,
// di-inject gateway untuk tool list_results (tools bebas dari store).
type ConversationResults struct {
	TaskID    string           `json:"taskId"`
	Tool      string           `json:"tool"`
	Status    string           `json:"status"`
	Counters  map[string]int64 `json:"counters"`
	Artifacts []ArtifactRef    `json:"artifacts"`
}

// RunFunc menjalankan tool. Harus menghormati ctx cancellation ≤200ms.
type RunFunc func(ctx context.Context, in Input, ev Emitter) (Output, error)

// Tool adalah definisi lengkap satu tool.
type Tool struct {
	Name        string
	Version     string
	Category    string // discovery | service | web | utility
	Kind        Kind
	Description string
	Params      []Param
	MaxTargets  int // cap ekspansi hostlist (0 = tidak ada targets)
	// MITRE ATT&CK: teknik yang diemulasikan tool ini — vocab standar
	// purple teaming, tampil di laporan coverage matrix.
	MitreID   string
	MitreName string
	Run       RunFunc
}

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
