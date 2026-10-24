package registry

// Tipe interaksi harness: todo state dan pertanyaan ke user.
//
// Didefinisikan di registry (bukan tools atau agent) karena dipakai
// lintas paket tanpa saling meng-import:
//
//	tools   — manifest + validasi + Run
//	gateway — menyuntikkan implementasi lewat Input.Extra
//	agent   — menyimpan todo & memblokir giliran sampai user menjawab

import "context"

// Status todo yang dikenal. Model boleh memakai beberapa item
// in_progress sekaligus — tidak ada invarian "satu pekerjaan aktif".
const (
	TodoPending    = "pending"
	TodoInProgress = "in_progress"
	TodoCompleted  = "completed"
)

// Prioritas todo.
const (
	TodoHigh   = "high"
	TodoMedium = "medium"
	TodoLow    = "low"
)

// TodoItem satu baris daftar kerja percakapan.
type TodoItem struct {
	Content  string `json:"content"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
}

// AskOption satu pilihan pada pertanyaan ask_user.
type AskOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// Preview teks monospace opsional (mis. potongan kode/konfigurasi)
	// yang membantu user memilih.
	Preview string `json:"preview,omitempty"`
}

// AskRequest pertanyaan terstruktur dari model ke user. ID diisi
// implementasi (bukan model) supaya jawaban bisa dirutekan.
type AskRequest struct {
	ID          string
	ConvID      string
	Question    string
	Header      string
	Options     []AskOption
	MultiSelect bool
}

// AskResult jawaban user.
type AskResult struct {
	// Answers label opsi yang dipilih dan/atau teks bebas user.
	Answers []string `json:"answers,omitempty"`
	// Declined user menutup pertanyaan tanpa menjawab.
	Declined bool `json:"declined,omitempty"`
	// TimedOut tidak ada jawaban sampai batas waktu.
	TimedOut bool `json:"timedOut,omitempty"`
}

// AskFunc di-inject gateway ke Input.Extra["ask_user"]. Implementasi
// memblokir sampai user menjawab, menolak, atau ctx/timeout habis.
type AskFunc func(ctx context.Context, req AskRequest) (AskResult, error)

// TodoListFunc / TodoSaveFunc di-inject gateway ke Input.Extra. Tools
// tidak menyentuh store; implementasi (agent) yang mempersistensikan.
// Tipe bernama — bukan literal func — supaya assertion di tool
// unambiguous dan dua closure bertanda tangan sama tidak tertukar.
type TodoListFunc func() ([]TodoItem, error)

type TodoSaveFunc func(items []TodoItem) error

// FindingDraft isi temuan yang ditulis model (finding_create/update).
// ID kosong = insert. Mirror struct store.Finding — registry tidak
// boleh impor store, sama seperti TodoItem di atas.
type FindingDraft struct {
	ID            string   `json:"id,omitempty"`
	Title         string   `json:"title"`
	Severity      string   `json:"severity"`
	CVSSVector    string   `json:"cvssVector,omitempty"`
	VRTID         string   `json:"vrtId,omitempty"`
	CWE           string   `json:"cwe,omitempty"`
	Asset         string   `json:"asset"`
	Platform      string   `json:"platform,omitempty"`
	BodyMD        string   `json:"bodyMd"`
	RemediationMD string   `json:"remediationMd,omitempty"`
	Evidence      []string `json:"evidence,omitempty"`
	SourceTool    string   `json:"sourceTool,omitempty"`
}

// FindingSummary ringkasan temuan untuk echo model dan finding_list.
type FindingSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Severity  string `json:"severity"`
	VRTID     string `json:"vrtId,omitempty"`
	Asset     string `json:"asset"`
	UpdatedAt int64  `json:"updatedAt"`
}

// FindingSaveFunc di-inject gateway ke Input.Extra["finding_save"]:
// insert bila ID kosong, update bila terisi. Terikat proyek
// percakapan.
type FindingSaveFunc func(d FindingDraft) (FindingSummary, error)

// FindingListFunc di-inject gateway ke Input.Extra["finding_list"]:
// temuan proyek percakapan, terbaru dulu.
type FindingListFunc func(limit int) ([]FindingSummary, error)

// AuthHeader header sesi yang di-inject gateway ke Input.Extra
// ["auth_header"] untuk replay terautentikasi (issue #28). Nilainya
// TIDAK PERNAH param model — gateway me-resolve alias auth_profile ke
// profil di settings proyek. Tool wajib: (1) memasangnya di request,
// (2) men-topengi kemunculannya di baris/artifact tersimpan.
type AuthHeader struct {
	Name  string `json:"name"`
	Value string `json:"-"`
}
