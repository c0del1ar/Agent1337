// Package gateway adalah lapisan wajib antara agent dan tool: validasi
// schema, batas numerik, ekspansi target, dan audit — satu choke point
// (PLAN/01 §4.4). "LLM proposes, Go disposes."
//
// Catatan kebijakan (PLAN/07 S9): penegakan scope CIDR dihapus — target
// ditentukan user, internal maupun eksternal.
package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/audit"
	"agent1337/internal/nativefirst"
	"agent1337/internal/perf"
	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/skills"
	"agent1337/internal/store"
	"agent1337/internal/taskmgr"
	"agent1337/internal/tools"
)

// Result adalah jawaban gateway ke pemanggil (agent loop / dev mode).
type Result struct {
	TaskID string `json:"taskId,omitempty"`
	// Status: ok | pending_confirmation | rejected | error.
	// pending_confirmation = call ber-gate diparkir menunggu keputusan
	// user (PLAN/11 §2.2) — BUKAN rejection: task yang sama berjalan
	// otomatis setelah disetujui, dan hasilnya disuntikkan ke giliran
	// lanjutan lewat agent.ResumeAfterGate.
	Status    string                 `json:"status"`
	Error     string                 `json:"error,omitempty"`
	Summary   *registry.SummarySpec  `json:"summary,omitempty"` // utility: langsung
	Artifacts []registry.ArtifactRef `json:"artifacts,omitempty"`
}

// ContextProvider menyediakan data workspace/utility (bridge yang
// memasangnya setelah semua layanan siap).
type ContextProvider struct {
	WorkspacePath string
	DBSizeBytes   func() int64
	// ProjectRoot mengembalikan folder root proyek untuk satu percakapan
	// (multi-workspace). ok=false berarti percakapan umum — hanya
	// WorkspacePath yang dipakai.
	ProjectRoot func(convID string) (string, bool)
}

// RootsFor mengembalikan folder yang dipakai untuk mencari instruksi
// proyek (AGENTS.md/CLAUDE.md) dan skill, berurutan prioritas: folder
// proyek dulu, workspace utama belakangan (root pertama menang untuk nama
// skill yang sama). Selalu berisi WorkspacePath bila terisi.
func (g *Gateway) RootsFor(convID string) []string {
	var out []string
	if g.context.ProjectRoot != nil && convID != "" {
		if root, ok := g.context.ProjectRoot(convID); ok && root != "" {
			out = append(out, root)
		}
	}
	if ws := g.context.WorkspacePath; ws != "" {
		out = append(out, ws)
	}
	return out
}

// AgentOp adalah satu operasi runtime multi-agent (PLAN/11 §3.5):
// spawn / send / collect. Ini BUKAN tool biasa — tidak punya task,
// artifact, atau hasil sendiri, dan hanya hidup selama giliran berjalan.
//
// Gateway menerima interface ini alih-alih mengimpor package agent, karena
// agent memanggil gateway (runtime → gateway). Arah dependensi lain akan
// jadi lingkaran.
type AgentOp interface {
	// Op menjalankan operasi. Parameter sudah tervalidasi gateway.
	Op(ctx context.Context, op string, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error)
	// Tools mengembalikan manifest operasi yang boleh dipanggil model.
	Tools() []*registry.Tool
}

// Interaction adalah kapabilitas harness interaktif yang dimiliki
// runtime agent: daftar kerja per percakapan dan pertanyaan ke user.
//
// Sama seperti AgentOp, gateway hanya melihat interface ini — package
// agent yang mengimplementasikannya (agent → gateway, bukan sebaliknya).
// Tool tidak pernah memanggil store atau UI langsung: gateway menyuntikkan
// closure yang sudah terikat percakapan lewat Input.Extra.
type Interaction interface {
	// TodoList membaca daftar kerja percakapan (kosong bila belum ada).
	TodoList(convID string) ([]registry.TodoItem, error)
	// TodoSave mengganti seluruh daftar kerja percakapan.
	TodoSave(convID string, items []registry.TodoItem) error
	// AskUser menampilkan pertanyaan dan MEMBLOKIR sampai user menjawab,
	// menolak, atau ctx/timeout habis.
	AskUser(ctx context.Context, req registry.AskRequest) (registry.AskResult, error)
}

// MCPProvider adalah sumber tool Model Context Protocol (PLAN/12).
//
// Pola identik dengan AgentOp: gateway mengimpor interface, bukan package
// internal/mcp. Manager MCP yang memasang yang mengimplementasikan.
type MCPProvider interface {
	// Invoke menjalankan satu tool MCP. Parameter sudah tervalidasi
	// gateway. convID diteruskan supaya interaksi mid-call dari server
	// (elicitation) bisa dirouting ke percakapan yang tepat.
	Invoke(ctx context.Context, toolName string, args map[string]any, convID string) (*registry.SummarySpec, []registry.ArtifactRef, error)
	// Tools mengembalikan manifest tool MCP yang aktif saat ini.
	Tools() []*registry.Tool
}

// MCPModelError adalah error tool MCP yang tahu cara menjelaskan dirinya
// ke model (PLAN/12 slice 4). err.Error() adalah teks teknis untuk
// log/audit; ModelMessage() adalah teks bersih + actionable untuk konteks
// model — stderr subprocess dan stack JSON-RPC tidak membantu model
// memutuskan langkah berikutnya, kategori kegagalan + saran aksi membantu.
type MCPModelError interface {
	error
	ModelMessage() string
}

// Gateway memvalidasi lalu mengeksekusi tool call.
type Gateway struct {
	db      *store.DB
	audit   *audit.Recorder
	tasks   *taskmgr.Manager
	log     *slog.Logger
	context ContextProvider
	agents  AgentOp
	mcp     MCPProvider
	// browser menyediakan sesi Chromium profil persisten untuk tool
	// kategori browser (ADR 0002). Nil berarti tool browser_* menolak
	// dengan pesan jelas — build tanpa wiring (dev/test) tidak boleh
	// membuat model mengira sesi terbuka.
	browser registry.BrowserManager
	// proxy menyediakan traffic capture (P0 core-gaps) untuk tool
	// proxy_*. Nil berarti tool proxy_* menolak dengan pesan jelas.
	proxy ProxyProvider
	// interact menyediakan todo + ask_user. Nil berarti kedua tool itu
	// menolak dengan pesan "tidak tersedia" — build tanpa runtime agent
	// (dev/test) tidak boleh membuat model mengira pertanyaannya terkirim.
	interact Interaction

	// Traffic flow untuk sesi Private/Ephemeral hidup di memori saja
	// (tidak pernah ditulis ke SQLite): proxy_flows/traffic_get/proxy_replay
	// tetap berfungsi selama sesi, lalu hilang saat sesi ditutup.
	ephMu    sync.Mutex
	ephFlows map[string][]store.TrafficFlow
}

func New(db *store.DB, aud *audit.Recorder, tasks *taskmgr.Manager, logger *slog.Logger) *Gateway {
	if logger == nil {
		logger = slog.Default()
	}
	return &Gateway{db: db, audit: aud, tasks: tasks, log: logger}
}

// SetContext memasang context provider.
func (g *Gateway) SetContext(c ContextProvider) { g.context = c }

// SetAgentOps memasang provider operasi multi-agent. Runtime sebagai pemilik
// memanggilnya setelah keduanya dibuat.
func (g *Gateway) SetAgentOps(ops AgentOp) { g.agents = ops }

// SetMCPProvider memasang provider tool MCP. Dipanggil setelah Manager MCP
// dibuat; gateway tidak pernah mengimpor package internal/mcp.
func (g *Gateway) SetMCPProvider(m MCPProvider) { g.mcp = m }

// SetBrowserProvider memasang manager sesi browser (ADR 0002). Sama
// seperti MCP: gateway hanya tahu interface registry.BrowserManager.
func (g *Gateway) SetBrowserProvider(b registry.BrowserManager) { g.browser = b }

// SetInteraction memasang kapabilitas todo/ask_user. Dipanggil dari main
// setelah runtime agent dibuat.
func (g *Gateway) SetInteraction(i Interaction) { g.interact = i }

// IsAgentOp adalah bentuk exported dari isAgentOp: package agent tidak bisa
// diimpor gateway (lingkaran), tapi test-nya butuh memastikan semua nama
// operasi multi-agent dikenali di sini — kalau tidak, Execute akan menolak
// operasi baru sebagai "unknown tool" meski runtime-nya hidup.
func IsAgentOp(name string) bool { return isAgentOp(name) }

// isAgentOp melapor apakah nama tool ini milik operasi multi-agent.
//
// Daftar hardcoded harus mencakup SEMUA nama di agent.AgentOpTools() —
// TestAgentOpNamesAreRecognised menegakkan itu, jadi menambah operasi baru
// tanpa memperbarui daftar ini langsung gagal test.
func isAgentOp(name string) bool {
	switch name {
	case "agent_spawn", "agent_send", "agent_ask", "broadcast", "agent_collect":
		return true
	}
	return false
}

// Execute menjalankan alur validasi lengkap lalu: scanner → submit task;
// utility → eksekusi inline (sinkron, cepat).
func (g *Gateway) Execute(ctx context.Context, toolName string, args map[string]any, convID string, attachments []store.Attachment) Result {
	tool, ok := registry.Get(toolName)
	if !ok && isAgentOp(toolName) {
		// Operasi multi-agent SENGAJA tidak didaftarkan di fixed registry
		// (lihat internal/agent/agentops.go), jadi tool-nya diambil dari
		// provider yang memasangnya. Kalau runtime belum hidup, jawabannya
		// harus menyebut itu — bukan "unknown tool", yang akan membuat
		// model menyimpulkan tool-nya tidak pernah ada.
		if g.agents == nil {
			g.reject(toolName, args, "multi-agent runtime tidak aktif")
			return Result{Status: "rejected", Error: "multi-agent runtime tidak aktif"}
		}
		tool, ok = findTool(g.agents.Tools(), toolName)
	}
	// Tool MCP tidak terdaftar di fixed registry: daftarnya datang dari
	// server yang dikonfigurasi user dan berubah mengikuti server mana
	// yang aktif. Sumbernya provider MCP, sama seperti operasi
	// multi-agent di atas.
	if !ok && isMCPTool(toolName) {
		if g.mcp == nil {
			g.reject(toolName, args, "MCP tidak aktif")
			return Result{Status: "rejected", Error: "MCP tidak aktif — tidak ada server MCP yang dikonfigurasi"}
		}
		tool, ok = findTool(g.mcp.Tools(), toolName)
	}
	if !ok {
		g.reject(toolName, args, "unknown tool")
		return Result{Status: "rejected", Error: fmt.Sprintf("tool %q tidak tersedia", toolName)}
	}

	// Deny list (PLAN/13 §5 #6): kebijakan user yang melarang tool
	// tertentu. Ditempatkan SETELAH tool dikenali (jadi operasi multi-agent
	// dan tool MCP ikut tertangup) dan SEBELUM mode — larangan user tidak
	// boleh bisa dilewati mode apa pun, termasuk full access.
	if reason := DenyReason(ctx, g.db, toolName); reason != "" {
		g.record(audit.EventPolicyDeny, toolName, "", audit.Detail{
			"args": auditArgs(toolName, args)["args"], "reason": reason,
		}, audit.OutcomeRejected)
		g.log.Warn("gateway: tool call denied by deny list", "tool", toolName)
		return Result{Status: "rejected", Error: reason}
	}

	// Kontrol komputer lokal (opsional): opt-in lewat setting
	// computer.enabled. Ditolak sebelum gate/mode — user harus menyalakan
	// setting dulu (bukan sekadar prod approval sekali jalan).
	if strings.HasPrefix(toolName, "computer_") && !g.computerControlEnabled(ctx) {
		reason := "computer control is disabled — enable \"Allow computer control\" in Settings → Shell & Security first"
		g.record(audit.EventPolicyDeny, toolName, "", audit.Detail{
			"args": auditArgs(toolName, args)["args"], "reason": "computer control disabled",
		}, audit.OutcomeRejected)
		g.log.Warn("gateway: computer tool blocked, setting disabled", "tool", toolName)
		return Result{Status: "rejected", Error: reason}
	}

	// Kelas offensive (ADR 0001): SETELAH deny list — larangan kebijakan
	// user tetap menang — dan SEBELUM mode, jadi berlaku di semua mode
	// termasuk full access. Penolakan hard dengan event audit sendiri,
	// bukan approval: memuat program scope adalah keputusan proyek,
	// bukan persetujuan sekali-jalan atas satu panggilan.
	if !g.checkOffensiveScope(ctx, convID, tool) {
		g.record(audit.EventClassBlock, toolName, "", audit.Detail{
			"args":   auditArgs(toolName, args)["args"],
			"reason": "program scope belum dimuat",
		}, audit.OutcomeRejected)
		g.log.Warn("gateway: tool call blocked, offensive class tanpa program scope", "tool", toolName)
		return Result{Status: "rejected", Error: offensiveBlockError(toolName)}
	}

	// Mode kebijakan otonomi (PLAN/13): dibaca per-pemanggilan supaya
	// pergantian mode di tengah giliran langsung berlaku. Plan menolak
	// tool eksekusi sebelum validasi — sinyal utama untuk model.
	mode := ModeFor(ctx, g.db, convID)
	if mode == ModePlan && tool.RiskLevel != registry.RiskInfo {
		g.reject(toolName, args, "plan mode aktif — tool eksekusi dinonaktifkan")
		return Result{Status: "rejected", Error: "plan mode aktif: tool eksekusi dinonaktifkan — " +
			"susun rencana di chat dan tunggu user mengganti mode"}
	}

	clean, err := ValidateParams(tool, args)
	if err != nil {
		g.reject(toolName, args, err.Error())
		return Result{Status: "rejected", Error: err.Error()}
	}

	// Smart Agent (settings perf.smart_agent): batas atas konkurensi
	// diterapkan SETELAH validasi supaya model tetap terikat manifest, dan
	// SEBELUM audit/finalize supaya angka yang tercatat adalah angka yang
	// benar-benar dipakai. Diterapkan di sini — bukan di tiap tool —
	// karena gateway adalah satu-satunya jalur eksekusi: tool baru yang
	// menambah param "concurrency" otomatis ikut, tanpa perlu diingat.
	if perf.Enabled(ctx, g.db) {
		clampConcurrency(tool, clean)
	}

	// Ekspansi target final (att:<id> file, task:<id> chaining, bentuk).
	if err := g.finalizeTargets(ctx, convID, tool, clean, attachments); err != nil {
		g.reject(toolName, args, err.Error())
		return Result{Status: "rejected", Error: err.Error()}
	}

	// Scope guard proyek (issue #21): SETELAH finalizeTargets (target
	// chaining ikut dievaluasi) dan SEBELUM audit invoke — seperti deny
	// list, berlaku di semua mode. Penolakan hard, bukan approval —
	// KECUALI tool ScopeOmit (ticket #69): target di luar scope dibuang
	// per-target, sisanya jalan, daftar buangannya sampai ke tool.
	sv := g.applyScopeGuard(ctx, convID, tool, clean)
	if !sv.ok {
		g.record(audit.EventScopeBlock, toolName, "", audit.Detail{
			"target": sv.target, "excluded": sv.excluded, "all_omitted": sv.allOmitted,
		}, audit.OutcomeRejected)
		g.log.Warn("gateway: tool call blocked by scope guard",
			"tool", toolName, "target", sv.target)
		return Result{Status: "rejected", Error: sv.blockError(toolName)}
	}

	// Replay terautentikasi (issue #28): alias auth_profile di-resolve ke
	// header sesi dari settings proyek — nilai TIDAK PERNAH masuk params
	// (model hanya melihat alias), audit, atau konteks model. Panggilan
	// yang membawa sesi DIPAKSA ber-gate high: jalan sebagai user lain
	// adalah keputusan berisiko, bukan default.
	authHdr, hasAuth, err := g.resolveAuthProfile(ctx, convID, tool, clean)
	if err != nil {
		g.reject(toolName, args, err.Error())
		return Result{Status: "rejected", Error: err.Error()}
	}

	// Operasi multi-agent (PLAN/11 §3.5): bukan task, bukan tool biasa.
	// Dispatch di gateway supaya operasi ini tetap melewati validasi param
	// yang sama seperti tool lain; jalur terpisah akan jadi celah.
	if isAgentOp(toolName) {
		return g.executeAgentOp(ctx, toolName, clean, convID)
	}

	// Native-first (PLAN/11 §2b). Ditempatkan SEBELUM confirmation gate:
	// perintah yang memang sudah salah jalur tidak boleh diparkir
	// memintakan persetujuan user — user akan ditanya untuk
	// persetujuan perintah yang tidak seharusnya dijalankan sama sekali.
	if res, handled := g.applyNativeFirst(ctx, tool, clean); handled {
		return res
	}

	// Binary wrapper (ticket #64): deklarasi Tool.Binaries DITEGAKKAN
	// di gateway — meski Run lupa memanggil RequireBinaries, panggilan
	// tetap gagal dengan pesan yang menyebut binary yang kurang.
	// Ditempatkan SETELAH native-first (pengarahan ke tool native lebih
	// dulu bila ada) dan SEBELUM audit invoke.
	if len(tool.Binaries) > 0 {
		if err := tools.RequireBinaries(tool.Name, tool.Binaries...); err != nil {
			g.reject(toolName, args, err.Error())
			return Result{Status: "rejected", Error: err.Error()}
		}
	}

	// Audit invokasi sebelum eksekusi (append-only, S5). Mode ikut
	// terekam — laporan bisa menunjukkan panggilan mana yang berjalan
	// tanpa gate (full access).
	invokeDetail := auditArgs(toolName, clean)
	if mode != ModeStandard {
		invokeDetail["mode"] = string(mode)
	}
	if len(sv.omitted) > 0 {
		// ScopeOmit: jumlah target yang dibuang guard tercatat di audit —
		// laporan bisa menunjukkan blast radius scan yang benar.
		invokeDetail["scope_omitted"] = len(sv.omitted)
	}
	g.record(audit.EventToolInvoke, toolName, "", invokeDetail, audit.OutcomeOk)

	// Confirmation gate (PLAN/11 §2.2 + M-A PLAN/10 §3 O-2). Harus DI
	// SESUDAH validasi param supaya alasan risiko dibangun dari parameter
	// yang sudah dibersihkan, dan DI SESUDAH finalizeTargets. Level `high`
	// tidak pernah boleh langsung dieksekusi: task diparkir sebagai
	// pending_confirmation dan hanya berjalan setelah user menyetujui
	// lewat UI.
	//
	// Sumber verdict dua-duanya sah: Gate func milik tool (klasifikasi
	// per-pemanggilan, mis. shellrisk) ATAU manifest RiskLevel=high
	// (kebijakan statis per tool, O-2) — keduanya bermuara di mekanisme
	// persetujuan yang sama, dan model tidak bisa memilih melewatkannya.
	//
	// Modifikasi mode (PLAN/13): full melewati gate semua (audit tetap,
	// lihat detail invoke di atas); cautious memaksa gate untuk SEMUA
	// tool eksekusi (scanner + risk medium ke atas) meski verdict-nya low.
	verdict, gated := g.gateVerdict(tool, clean)
	if hasAuth {
		alias, _ := clean["auth_profile"].(string)
		gated = true
		verdict = registry.GateVerdict{
			Level:   string(registry.RiskHigh),
			Reason:  "replay sesi terautentikasi (auth profile " + alias + ")",
			Subject: gateSubject(tool, clean),
		}
	}
	// Full access melewati SEMUA gate persetujuan — termasuk kelas
	// offensive. Konteks mode full sudah eksplisit memberi otorisasi
	// otomatis; scope guard (mode Bug Hunting) tetap penolakan hard
	// yang tidak bisa dilewati mode otonomi.
	if mode == ModeFull {
		gated = false
	}
	if mode == ModeCautious && !gated && (tool.Kind == registry.KindScanner || tool.RiskLevel == registry.RiskMedium || tool.RiskLevel == registry.RiskHigh) {
		gated = true
		verdict = registry.GateVerdict{
			Level:   string(registry.RiskMedium),
			Reason:  "mode cautious — semua tool eksekusi butuh persetujuan",
			Subject: gateSubject(tool, clean),
		}
	}
	if gated && (mode == ModeCautious || verdict.NeedsApproval()) {
		// Preview diff untuk tool file-harness (edit_file/write_file):
		// user melihat APA yang berubah sebelum menyetujui. Best-effort —
		// tanpa diff, kartu tetap menampilkan params seperti biasa.
		if d := tools.ApprovalDiff(tool.Name, clean); d != "" {
			clean["diff"] = d
		}
		// Extra jalur parkir harus sama lengkapnya dengan jalur langsung:
		// task kelas offensive (template_scan dsb.) disetujui user lalu
		// jalan lewat sini — tanpa omissions/findings, temuan dan daftar
		// target terbuang hilang diam-diam.
		t, err := g.tasks.SubmitPendingExtraWithRun(tool, clean, convID,
			RunIDFromContext(ctx), verdict,
			g.taskExtras(ctx, convID, authHdr, hasAuth, sv.omitted))
		if err != nil {
			g.log.Error("gateway: submit pending task", "err", err)
			return Result{Status: "error", Error: "gagal membuat task tertunda: " + err.Error()}
		}
		g.record(approvalRequiredEvent(tool), toolName, t.ID,
			auditArgs(toolName, clean), audit.OutcomePending)
		return Result{TaskID: t.ID, Status: "pending_confirmation"}
	}

	// Tool MCP (PLAN/12 §5): dieksekusi inline di gateway, bukan
	// dijadwalkan sebagai task — output-nya masuk konteks giliran
	// langsung. Ditempatkan SESUDAH confirmation gate supaya tool
	// MCP berlevel risiko tinggi tetap butuh persetujuan user, dan
	// SESUDAH applyNativeFirst supaya redirection tidak dilewati.
	if isMCPTool(toolName) {
		return g.executeMCP(ctx, toolName, clean, convID)
	}

	switch tool.Kind {
	case registry.KindUtility:
		return g.executeUtility(ctx, tool, clean, attachments, convID, sv.omitted)
	default:
		// Extra scanner: auth header + daftar target terbuang guard
		// (ScopeOmit) + closure findings (template_scan #69 melaporkan
		// temuan langsung dari task, bukan lewat finding_create manual).
		t, err := g.tasks.SubmitExtraWithRun(tool, clean, convID,
			RunIDFromContext(ctx), g.taskExtras(ctx, convID, authHdr, hasAuth, sv.omitted))
		if err != nil {
			g.log.Error("gateway: submit task", "err", err)
			return Result{Status: "error", Error: "gagal membuat task: " + err.Error()}
		}
		return Result{TaskID: t.ID, Status: "ok"}
	}
}

// taskExtras adalah Extra task SATU sumber untuk kedua jalur submit
// (langsung & parkir): auth header + daftar terbuang guard + closure
// findings + manager browser. Jalur parkir dulu hanya membawa auth —
// temuan dan daftar omitted hilang diam-diam untuk task yang disetujui;
// helper ini membuat drift itu mustahil. Browser manager wajib di sini
// (bukan hanya utilityExtra): browser_click/type ber-gate parkir dulu,
// lalu jalan di worker taskmgr dengan Extra yang sama (ADR 0002).
func (g *Gateway) taskExtras(ctx context.Context, convID string, authHdr registry.AuthHeader, hasAuth bool, omitted []string) map[string]any {
	return mergeExtra(
		// Path workspace untuk tool yang membaca aset proyek (wordlist
		// wl:<name>, ticket #66) — kosong untuk percakapan umum.
		map[string]any{"workspace_path": g.context.WorkspacePath},
		g.privateSessionExtra(convID),
		taskExtra(authHdr, hasAuth), omissionsExtra(omitted), g.findingsExtraFor(ctx, convID),
		g.projectExtrasFor(ctx, convID),
		browserExtra(g.browser),
		g.scopeSaveExtra(ctx, convID))
}

// privateSessionExtra menandai tool bahwa percakapan ini sesi Private
// (ephemeral) — browser_open memakai profil temp terpisah.
func (g *Gateway) privateSessionExtra(convID string) map[string]any {
	if !g.isEphemeralConv(context.Background(), convID) {
		return nil
	}
	return map[string]any{"private_session": true}
}

// browserExtra bungkus manager browser untuk Extra; nil → tidak ada
// yang ditambahkan (tool browser_ menolak dengan pesan jelas).
func browserExtra(b registry.BrowserManager) map[string]any {
	if b == nil {
		return nil
	}
	return map[string]any{"browser": b}
}

// scopeSaveExtra bungkus closure scope_add terikat percakapan; nil bila
// percakapan bukan proyek (tool menolak jujur).
func (g *Gateway) scopeSaveExtra(ctx context.Context, convID string) map[string]any {
	fn := g.scopeSaveFor(ctx, convID)
	if fn == nil {
		return nil
	}
	return map[string]any{"scope_save": fn}
}

// omissionsExtra membungkus daftar target terbuang guard (ScopeOmit)
// sebagai Extra task — bila kosong, tidak ada yang ditambahkan.
func omissionsExtra(omitted []string) map[string]any {
	if len(omitted) == 0 {
		return nil
	}
	return map[string]any{"scope_omitted": omitted}
}

// mergeExtra menggabungkan beberapa map Extra menjadi satu; map nil
// dilewati, hasil kosong kembali nil.
func mergeExtra(maps ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// findingsExtraFor menyuntikkan closure persistensi temuan untuk
// percakapan proyek — dipakai utilityExtra (finding tools) dan task
// scanner (template_scan melaporkan temuan langsung). Percakapan umum
// tanpa proyek: nil — tool menolak dengan pesan yang menjelaskan itu.
func (g *Gateway) findingsExtraFor(ctx context.Context, convID string) map[string]any {
	wsID := g.projectIDFor(ctx, convID)
	if wsID == "" {
		return nil
	}
	return map[string]any{
		"finding_save": registry.FindingSaveFunc(g.findingSave(convID, wsID)),
		"finding_list": registry.FindingListFunc(func(limit int) ([]registry.FindingSummary, error) {
			rows, err := g.db.ListFindingsByProject(context.Background(), wsID, limit)
			if err != nil {
				return nil, err
			}
			out := make([]registry.FindingSummary, 0, len(rows))
			for _, f := range rows {
				out = append(out, findingSummaryOf(f))
			}
			return out, nil
		}),
	}
}

// gateVerdict menghitung verdict confirmation gate sebuah pemanggilan:
// Gate func tool bila ada (klasifikasi dinamis), kalau tidak manifest
// RiskLevel=high (kebijakan statis O-2). gated=false berarti pemanggilan
// tidak pernah lewat gate — langsung dieksekusi.
func (g *Gateway) gateVerdict(tool *registry.Tool, clean map[string]any) (registry.GateVerdict, bool) {
	if tool.Offensive {
		// Kelas offensive SELALU ber-gate high (ADR 0001) — menimpa
		// verdict Gate func maupun RiskLevel manifest: kelas adalah
		// kebijakan platform, bukan klasifikasi per-pemanggilan, jadi
		// manifest yang salah menulis risk level rendah tetap ter-gate.
		return registry.GateVerdict{
			Level:   string(registry.RiskHigh),
			Reason:  "tool " + tool.Name + " kelas offensive (wajib persetujuan)",
			Subject: gateSubject(tool, clean),
		}, true
	}
	if tool.Gate != nil {
		return tool.Gate(clean), true
	}
	if tool.RiskLevel == registry.RiskHigh {
		return registry.GateVerdict{
			Level:   string(registry.RiskHigh),
			Reason:  "tool " + tool.Name + " berlevel risiko tinggi (manifest)",
			Subject: gateSubject(tool, clean),
		}, true
	}
	return registry.GateVerdict{}, false
}

// approvalRequiredEvent memilih event audit sesuai sumber gate: gate dari
// Gate func (shell) memakai event shell.*; gate dari manifest memakai
// event tool.* generik — jejak audit tidak boleh menuduh "shell" untuk
// tool yang bukan shell.
func approvalRequiredEvent(tool *registry.Tool) audit.Event {
	if tool.Gate != nil {
		return audit.EventShellApprovalRequired
	}
	return audit.EventToolApprovalRequired
}

// clampConcurrency menurunkan param "concurrency" ke batas Smart Agent bila
// tool memilikinya. Param yang tidak ada di manifest tidak disentuh: manifest
// tetap satu-satunya sumber kebenaran tentang parameter apa yang dikenal.
//
// Nilai yang diminta model bisa lebih kecil dari batas (mis. model meminta 1)
// — itu dihormati, karena tujuan mode ini adalah memakai LEBIH SEDIKIT
// resource, dan menaikkannya ke batas justru melawan permintaan.
func clampConcurrency(tool *registry.Tool, clean map[string]any) {
	for _, p := range tool.Params {
		if p.Name != "concurrency" || p.Type != registry.ParamInt {
			continue
		}
		n, ok := clean[p.Name].(int64)
		if !ok {
			return
		}
		if n > int64(perf.ToolConcurrency) {
			clean[p.Name] = int64(perf.ToolConcurrency)
		}
		return
	}
}

// gateSubject merangkum pemanggilan untuk modal persetujuan: param string
// pertama yang terisi (command, sample, target, ...) dipotong 200 char.
func gateSubject(tool *registry.Tool, clean map[string]any) string {
	for _, p := range tool.Params {
		if s, ok := clean[p.Name].(string); ok && s != "" {
			if len(s) > 200 {
				s = s[:200] + "…"
			}
			return s
		}
	}
	return tool.Name
}

// SettingNativeBypass adalah kunci settings yang mengizinkan user
// menjalankan perintah shell yang punya padanan tool native. Kunci ini
// hanya bisa ditulis lewat SettingsSave (jalur user/frontend); tidak ada
// tool yang bisa menyetelnya, jadi model tidak dapat menolak gate ini
// atas namanya sendiri.
const SettingNativeBypass = "shell.force_native_bypass"

// applyNativeFirst menolak pemanggilan yang punya padanan tool native dan
// mengarahkan model ke tool tersebut, kecuali user sudah mengaktifkan
// override — yang tetap diaudit.
//
// handled=false berarti pemanggilan boleh diteruskan ke jalur normal.
func (g *Gateway) applyNativeFirst(ctx context.Context, tool *registry.Tool, clean map[string]any) (Result, bool) {
	if tool.NativeFirst == nil {
		return Result{}, false
	}
	v := tool.NativeFirst(clean)
	if !v.Match {
		return Result{}, false
	}
	if g.nativeBypassEnabled(ctx) {
		// Override: user sudah menyalakannya, dan keputusan itu tercatat.
		g.record(audit.EventShellNativeOverride, tool.Name, "",
			audit.Detail{"tool": v.Tool, "binary": v.Binary, "why": v.Why},
			audit.OutcomeBypassed)
		return Result{}, false
	}
	g.record(audit.EventShellNativeRedirect, tool.Name, "",
		audit.Detail{"suggested_tool": v.Tool, "binary": v.Binary, "why": v.Why},
		audit.OutcomeRejected)
	return Result{
		Status: "rejected",
		Error: nativefirst.Message(nativefirst.Suggestion{
			Tool: v.Tool, Why: v.Why, Binary: v.Binary,
		}),
	}, true
}

// nativeBypassEnabled membaca override user. Default-nya MATI: tanpa
// setting eksplisit, redirection native-first berlaku.
//
// Nilai di settings disimpan sebagai JSON (frontend memakai
// JSON.stringify, dan SettingsSave memaksa json.Valid), jadi "true" tersimpan
// SEBAGAI `"true"` — lengkap dengan tanda kutip. Membandingkan nilai mentah
// dengan "true" akan selalu gagal dan toggle-nya jadi tidak berfungsi
// sama sekali; jadi nilainya harus di-parse dulu.
func (g *Gateway) nativeBypassEnabled(ctx context.Context) bool {
	all, err := g.db.AllSettings(ctx)
	if err != nil {
		// Gagal baca settings berarti kita tidak bisa membuktikan user
		// pernah menyalakan override, jadi default yang aman: menolak.
		g.log.Warn("gateway: gagal baca settings, native-first tetap aktif",
			"err", err, "setting", SettingNativeBypass)
		return false
	}
	raw, ok := all[SettingNativeBypass]
	if !ok {
		return false
	}
	return parseSettingBool(raw)
}

// parseSettingBool menerima JSON (hasil SettingsSave) maupun teks polos
// (settings yang ditulis manual / di-set lewat SQL).
func parseSettingBool(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	var v any
	if err := json.Unmarshal([]byte(s), &v); err == nil {
		switch t := v.(type) {
		case bool:
			return t
		case string:
			return truthy(t)
		case float64:
			return t != 0
		}
	}
	return truthy(s)
}

// truthy mengenali ejaan yang lazim dipakai user di kolom settings.
func truthy(s string) bool {
	switch strings.TrimSpace(strings.ToLower(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// executeUtility menjalankan tool utility inline dengan emitter nop;
// summary langsung dikembalikan untuk konteks model.
func (g *Gateway) executeUtility(ctx context.Context, tool *registry.Tool, clean map[string]any, attachments []store.Attachment, convID string, omitted []string) Result {
	files := make([]registry.AttachmentFile, 0, len(attachments))
	for _, a := range attachments {
		files = append(files, registry.AttachmentFile{ID: a.ID, Filename: a.Filename, Path: a.Path, Entries: a.LineCount})
	}
	in := registry.Input{
		TaskID:      "u_" + ulid.Make().String(),
		Params:      clean,
		Attachments: files,
		Extra:       mergeExtra(g.utilityExtraFor(ctx, convID), g.findingsExtraFor(ctx, convID), g.projectExtrasFor(ctx, convID), omissionsExtra(omitted)),
		// ConvID identitas percakapan — tool sesi browser (ADR 0002)
		// memakainya sebagai kunci sesi.
		ConvID: convID,
	}
	out, err := tool.Run(ctx, in, nopEmitter{})
	if err != nil {
		g.log.Warn("gateway: utility failed", "tool", tool.Name, "err", err)
		return Result{Status: "error", Error: err.Error()}
	}
	return Result{Status: "ok", Summary: &out.Summary, Artifacts: out.Artifacts}
}

type nopEmitter struct{}

func (nopEmitter) Log(string, string)    {}
func (nopEmitter) Counter(string, int64) {}
func (nopEmitter) Progress(int64, int64) {}
func (nopEmitter) Row(registry.Row)      {}

// utilityExtra membangun konteks untuk utility tool.
func (g *Gateway) utilityExtra(convID string) map[string]any {
	return g.utilityExtraFor(context.Background(), convID)
}

func (g *Gateway) utilityExtraFor(ctx context.Context, convID string) map[string]any {
	extra := map[string]any{
		"workspace_path": g.context.WorkspacePath,
		"db_size_bytes":  int64(0),
		// Root pencarian skill (proyek → workspace). Tool hanya menerima
		// daftar folder, tidak pernah path dari model.
		"skill_roots": g.RootsFor(convID),
		// Path deny list: tool traversal (grep_files, list_files) melewati
		// entri di bawah prefix ini — root yang diizinkan tidak boleh
		// menjadi jalan pintas ke subtree yang dilarang.
		"deny_prefixes": ParsePathDenyPatterns(
			unquoteSettingValueOrEmpty(context.Background(), g.db, SettingPathDeny)),
		"results": []registry.ConversationResults{},
	}
	// Skill opt-in/out (setelan user): nama yang dinonaktifkan tidak
	// masuk index (agent) dan ditolak skill_load (guard di tool).
	if all, err := g.db.AllSettings(context.Background()); err == nil {
		extra["skills_disabled"] = skills.ParseDisabled(all[skills.SettingDisabled])
	}
	if g.context.DBSizeBytes != nil {
		extra["db_size_bytes"] = g.context.DBSizeBytes()
	}
	if convID != "" {
		extra["results"] = g.conversationResults(convID)
	}
	// Harness interaktif: closure terikat percakapan, supaya tool tidak
	// perlu tahu store/UI. Tool tetap utility murni — efek sampingnya
	// hidup di implementasi yang disuntikkan.
	if g.isEphemeralConv(context.Background(), convID) {
		extra["private_session"] = true
	}
	if g.interact != nil && convID != "" {
		extra["todo_list"] = registry.TodoListFunc(func() ([]registry.TodoItem, error) {
			return g.interact.TodoList(convID)
		})
		extra["todo_save"] = registry.TodoSaveFunc(func(items []registry.TodoItem) error {
			return g.interact.TodoSave(convID, items)
		})
		extra["ask_user"] = registry.AskFunc(func(ctx context.Context, req registry.AskRequest) (registry.AskResult, error) {
			req.ConvID = convID
			return g.interact.AskUser(ctx, req)
		})
	}
	// Token Hacker One (issue #24): hacktivity_search memakainya untuk
	// dedup riset. Di-inject dari settings (pernah ditulis user lewat
	// panel Scope) — bukan param model, tidak masuk args/audit.
	if tok := g.hackerOneToken(); tok != "" {
		extra["h1_token"] = tok
	}
	// Sesi browser profil persisten (ADR 0002) untuk tool kategori
	// browser. Tanpa wiring (dev/test), tool browser_ menolak jujur.
	if b := browserExtra(g.browser); b != nil {
		extra["browser"] = b["browser"]
	}
	// Closure scope_add (terikat proyek percakapan): kosong untuk
	// percakapan umum — tool menolak jujur.
	if sc := g.scopeSaveExtra(ctx, convID); sc != nil {
		extra["scope_save"] = sc["scope_save"]
	}
	return extra
}

// conversationResults menggabungkan task + counter + artifact milik
// percakapan (maks 50 terakhir) untuk tool list_results.
func (g *Gateway) conversationResults(convID string) []registry.ConversationResults {
	ctx := context.Background()
	tasks, err := g.db.ListTasksByConversation(ctx, convID, 50)
	if err != nil {
		g.log.Error("gateway: list conversation tasks", "err", err)
		return nil
	}
	out := make([]registry.ConversationResults, 0, len(tasks))
	for _, t := range tasks {
		counters, _ := g.db.GetCounters(ctx, t.ID)
		arts, _ := g.db.ListArtifacts(ctx, t.ID)
		refs := make([]registry.ArtifactRef, 0, len(arts))
		for _, a := range arts {
			refs = append(refs, registry.ArtifactRef{Name: a.Name, Kind: a.Kind, Entries: a.Entries, SizeBytes: a.SizeBytes})
		}
		category := ""
		if tool, ok := registry.Get(t.Tool); ok {
			category = tool.Category
		}
		out = append(out, registry.ConversationResults{
			TaskID: t.ID, Tool: t.Tool, Status: t.Status, Category: category,
			Detection: t.Detection, Counters: counters, Artifacts: refs,
		})
	}
	return out
}

// findingSave membangun closure persistensi temuan, terikat
// percakapan+proyek. Update menggabungkan: field kosong = tidak diubah
// (kontrak finding_update); insert memakai nilai apa adanya.
func (g *Gateway) findingSave(convID, wsID string) func(registry.FindingDraft) (registry.FindingSummary, error) {
	return func(d registry.FindingDraft) (registry.FindingSummary, error) {
		ctx := context.Background()
		if d.ID == "" {
			ev, _ := json.Marshal(d.Evidence)
			row, err := g.db.InsertFinding(ctx, store.Finding{
				ProjectID: wsID, ConversationID: convID,
				Title: d.Title, Severity: d.Severity, CVSSVector: d.CVSSVector,
				VRTID: d.VRTID, CWE: d.CWE, Asset: d.Asset,
				AssetID:  g.resolveFindingAssetID(ctx, wsID, convID, d.SourceTool, d.Asset),
				Platform: d.Platform,
				BodyMD:   d.BodyMD, RemediationMD: d.RemediationMD,
				Evidence: string(ev), SourceTool: d.SourceTool,
			})
			if err != nil {
				return registry.FindingSummary{}, err
			}
			g.linkFindingEvidenceTraffic(ctx, wsID, row.ID, row.Evidence)
			return findingSummaryOf(row), nil
		}
		old, err := g.db.GetFinding(ctx, wsID, d.ID)
		if err != nil {
			return registry.FindingSummary{}, err
		}
		if d.Title != "" {
			old.Title = d.Title
		}
		if d.Severity != "" {
			old.Severity = d.Severity
		}
		if d.CVSSVector != "" {
			old.CVSSVector = d.CVSSVector
		}
		if d.VRTID != "" {
			old.VRTID = d.VRTID
		}
		if d.Asset != "" {
			old.Asset = d.Asset
			old.AssetID = g.resolveFindingAssetID(ctx, wsID, convID, d.SourceTool, old.Asset)
		}
		if d.Platform != "" {
			old.Platform = d.Platform
		}
		if d.BodyMD != "" {
			old.BodyMD = d.BodyMD
		}
		if d.RemediationMD != "" {
			old.RemediationMD = d.RemediationMD
		}
		if len(d.Evidence) > 0 {
			ev, _ := json.Marshal(d.Evidence)
			old.Evidence = string(ev)
		}
		if d.SourceTool != "" {
			old.SourceTool = d.SourceTool
		}
		if err := g.db.UpdateFinding(ctx, old); err != nil {
			return registry.FindingSummary{}, err
		}
		g.linkFindingEvidenceTraffic(ctx, wsID, old.ID, old.Evidence)
		return findingSummaryOf(old), nil
	}
}

// resolveFindingAssetID memetakan string asset temuan ke simpul graf
// aset (bila ada) — diupsert dengan kind ditebak dari bentuk nilai.
// Kegagalan tidak membatalkan simpan temuan: asset_id opsional.
func (g *Gateway) resolveFindingAssetID(ctx context.Context, wsID, convID, sourceTool, asset string) string {
	if strings.TrimSpace(asset) == "" || wsID == "" {
		return ""
	}
	row, err := g.db.ResolveAssetByValue(ctx, wsID, asset)
	if err != nil {
		return ""
	}
	source := strings.ToLower(strings.TrimSpace(sourceTool))
	if source == "" {
		source = "finding"
	}
	if _, err := g.db.RecordAssetObservation(ctx, store.AssetObservation{
		ProjectID: wsID, AssetID: row.ID, ConversationID: convID,
		SourceTool: source, ObservedAt: row.LastSeen,
	}); err != nil {
		g.log.Warn("gateway: record finding asset observation", "err", err)
	}
	return row.ID
}

// linkFindingEvidenceTraffic menautkan ref evidence "traffic:<flow_id>"
// ke join finding_traffic. Ref yang flow-nya tidak ada diabaikan.
func (g *Gateway) linkFindingEvidenceTraffic(ctx context.Context, wsID, findingID, evidenceJSON string) {
	var ev []string
	if err := json.Unmarshal([]byte(evidenceJSON), &ev); err != nil {
		return
	}
	for _, ref := range ev {
		ref = strings.TrimSpace(ref)
		if !strings.HasPrefix(ref, "traffic:") {
			continue
		}
		flowID := strings.TrimSpace(strings.TrimPrefix(ref, "traffic:"))
		if flowID == "" {
			continue
		}
		_ = g.db.LinkFindingTraffic(ctx, wsID, findingID, flowID)
	}
}

// findingSummaryOf memadatkan baris store menjadi ringkasan model.
func findingSummaryOf(f store.Finding) registry.FindingSummary {
	return registry.FindingSummary{
		ID: f.ID, Title: f.Title, Severity: f.Severity,
		VRTID: f.VRTID, Asset: f.Asset, UpdatedAt: f.UpdatedAt,
	}
}

// TaskSummary menunggu task terminal lalu membangun SummarySpec dari DB
// (counters + artifacts). Raw output tidak pernah masuk konteks model (R2).
func (g *Gateway) TaskSummary(ctx context.Context, taskID string) (registry.SummarySpec, []store.Artifact, error) {
	var row store.Task
	for {
		r, err := g.db.GetTask(ctx, taskID)
		if err != nil {
			return registry.SummarySpec{}, nil, err
		}
		row = r
		// Paused dilaporkan apa adanya (PLAN/04 §7): kalau ditunggu sampai
		// terminal, satu task yang dijeda user membekukan giliran agent
		// tanpa batas. Model melihat status "paused" + counter parsial.
		if taskmgr.Status(row.Status).Terminal() || row.Status == string(taskmgr.StatusPaused) {
			break
		}
		select {
		case <-ctx.Done():
			return registry.SummarySpec{}, nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}

	counters, err := g.db.GetCounters(ctx, taskID)
	if err != nil {
		return registry.SummarySpec{}, nil, err
	}
	arts, err := g.db.ListArtifacts(ctx, taskID)
	if err != nil {
		return registry.SummarySpec{}, nil, err
	}
	// Summary lengkap dari summary.json yang finalize tulis di workdir —
	// dulu sini hanya merekonstruksi dari counter DB, sehingga Samples
	// (URL yang ditemukan web_fuzz, dsb.), Notes, dan Fields (tail
	// stdout shell_run) HILANG dan tool result ke model tampak kosong.
	// Tool/Status/Counters tetap otoritatif dari DB (fresh), konten
	// naratif dari file.
	spec := registry.SummarySpec{Tool: row.Tool, Status: row.Status, Counters: counters}
	if file := readSummaryArtifact(row.Workdir, taskID); file != nil {
		spec.Samples = file.Samples
		spec.Notes = file.Notes
		spec.Fields = file.Fields
	}
	// Auto-upsert aset proyek dari sampel recon (P1 core-gaps).
	// onlyTerminal: task yang masih berjalan/paused bisa dibaca berulang
	// dan sampelnya belum lengkap.
	if row.Status == string(taskmgr.StatusCompleted) ||
		row.Status == string(taskmgr.StatusCompletedWithErrors) {
		convID := ""
		wsID := ""
		if row.ConversationID != nil {
			convID = *row.ConversationID
			wsID = programs.WorkspaceIDFor(ctx, g.db, convID)
		}
		if wsID == "" && row.RunID != "" {
			if run, err := g.db.GetRun(ctx, row.RunID); err == nil {
				wsID = run.ProjectID
			}
		}
		if wsID != "" {
			g.ingestReconAssets(ctx, wsID, row.ID, convID, row.Tool, spec.Samples)
		}
	}
	return spec, arts, nil
}

// readSummaryArtifact membaca summary.json dari workdir final task
// (finalizeDir me-rename <id>.tmp → <id>; baris DB bisa menyimpan
// salah satunya). Nil bila file tidak ada — task legacy/parsial.
func readSummaryArtifact(workdir, taskID string) *registry.SummarySpec {
	dir := workdir
	if strings.HasSuffix(dir, ".tmp") {
		dir = filepath.Join(filepath.Dir(dir), taskID)
	}
	if spec := readSummaryFile(dir); spec != nil {
		return spec
	}
	// Fallback: rename bisa gagal (mis. handle masih terbuka di Windows)
	// dan finalizeDir mengembalikan workdir .tmp apa adanya — coba lokasi
	// aslinya sebelum menyerah.
	if dir != workdir {
		if spec := readSummaryFile(workdir); spec != nil {
			return spec
		}
	}
	return nil
}

func readSummaryFile(dir string) *registry.SummarySpec {
	raw, err := os.ReadFile(filepath.Join(dir, "summary.json"))
	if err != nil {
		return nil
	}
	raw = raw[:min(len(raw), 1024*1024)] // bound defensif
	var spec registry.SummarySpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil
	}
	return &spec
}

// TaskStatus membaca status task TANPA menunggu. Dipakai agent loop
// untuk membedakan giliran yang benar-benar selesai dari giliran yang
// berakhir dengan task masih diparkir menunggu keputusan user
// (chat:done reason "waiting_approval"). Task yang sudah keluar dari
// memori (restart) dilaporkan tidak-diketahui, bukan pending.
func (g *Gateway) TaskStatus(taskID string) (string, bool) {
	t, ok := g.tasks.Get(taskID)
	if !ok {
		return "", false
	}
	return string(t.GetStatus()), true
}

func (g *Gateway) reject(toolName string, args map[string]any, reason string) {
	g.log.Warn("gateway: tool call rejected", "tool", toolName, "reason", reason)
	g.record(audit.EventToolReject, toolName, "", audit.Detail{
		"args": auditArgs(toolName, args)["args"], "reason": reason,
	}, audit.OutcomeRejected)
}

func (g *Gateway) record(event audit.Event, tool, taskID string, detail audit.Detail, outcome string) {
	// Recorder boleh nil (New menerimanya, dan banyak test memakainya begitu).
	// Audit gagal tidak boleh menjatuhkan scan — termasuk berarti tidak boleh
	// panic. Kalau penjaga ini hilang, satu tool call di jalur ini meledak.
	if g.audit == nil {
		return
	}
	if err := g.audit.Record(event, tool, taskID, detail, outcome); err != nil {
		// Kegagalan audit tidak menghentikan scan, tapi harus kelihatan.
		g.log.Error("gateway: audit write", "err", err)
	}
}

// RecordAgentEvent menuliskan kejadian multi-agent yang BUKAN hasil tool call.
//
// Gateway hanya mengaudit saat model memanggil tool. Worker selesai di
// goroutine background dan mengirim laporan ke mailbox induk tanpa melewati
// gateway sama sekali, sehingga tanpa hook ini ada langkah "spawn worker" di
// audit trail tapi hasil worker-nya hilang — persis bagian yang paling ingin
// ditelusuri saat menyelidiki insiden.
func (g *Gateway) RecordAgentEvent(event audit.Event, tool string, detail audit.Detail, outcome string) {
	g.record(event, tool, "", detail, outcome)
}

// TextDetail meringkas teks panjang sebagai count + sha256 + sample, mengikuti
// aturan PLAN/07 §5 "target hash bila besar". Isi laporan worker bisa besar
// dan sering memuat temuan target, jadi audit menyimpan referensinya saja.
func TextDetail(key, text string) audit.Detail {
	n := len(text)
	if n <= 512 {
		return audit.Detail{key: text}
	}
	sum := sha256.Sum256([]byte(text))
	return audit.Detail{
		key:      text[:512],
		"bytes":  n,
		"sha256": hex.EncodeToString(sum[:8]),
	}
}

// auditArgs meredaksi daftar target besar: hanya count + hash yang
// masuk audit (PLAN/07 §5 "target hash bila besar").
func auditArgs(toolName string, args map[string]any) audit.Detail {
	out := make(map[string]any, len(args))
	for k, v := range args {
		if k == "targets" {
			if list, ok := v.([]string); ok {
				out[k] = redactTargets(list)
				continue
			}
		}
		out[k] = v
	}
	return audit.Detail{"args": out}
}

func redactTargets(list []string) map[string]any {
	summary := map[string]any{"count": len(list)}
	if len(list) <= 32 {
		summary["targets"] = list
		return summary
	}
	sum := sha256.Sum256([]byte(fmt.Sprint(list)))
	summary["sha256"] = hex.EncodeToString(sum[:8])
	summary["sample"] = list[:3]
	return summary
}

// executeAgentOp menjalankan operasi multi-agent secara inline. Tidak ada
// task yang dibuat: sesuai §3.5, orkestrasi agen BUKAN manajemen task.
func (g *Gateway) executeAgentOp(ctx context.Context, toolName string, clean map[string]any, convID string) Result {
	if g.agents == nil {
		g.reject(toolName, clean, "multi-agent runtime tidak aktif")
		return Result{Status: "rejected", Error: "multi-agent runtime tidak aktif"}
	}
	summary, arts, err := g.agents.Op(ctx, toolName, clean)
	g.record(agentAuditEvent(toolName), toolName, "", auditArgs(toolName, clean),
		outcomeFor(err))
	if err != nil {
		g.log.Warn("gateway: agent op failed", "op", toolName, "err", err)
		return Result{Status: "error", Error: err.Error()}
	}
	return Result{Status: "ok", Summary: summary, Artifacts: arts}
}

// agentAuditEvent memetakan nama operasi ke event audit-nya, supaya
// gateway tidak perlu tahu detail mailbox.
func agentAuditEvent(toolName string) audit.Event {
	switch toolName {
	case "agent_spawn":
		return audit.EventAgentSpawn
	case "agent_collect":
		return audit.EventAgentCollect
	default:
		return audit.EventAgentMessage
	}
}

func outcomeFor(err error) string {
	if err != nil {
		return audit.OutcomeError
	}
	return audit.OutcomeOk
}

// findAgentTool mencari manifest operasi multi-agent by name.
// findTool mencari manifest tool by name di daftar yang diberikan. Dipakai
// untuk operasi multi-agent dan tool MCP, yang keduanya tidak ada di
// fixed registry.
func findTool(tools []*registry.Tool, name string) (*registry.Tool, bool) {
	for _, t := range tools {
		if t.Name == name {
			return t, true
		}
	}
	return nil, false
}

// Konvensi nama tool MCP disalin dari internal/mcp, bukan diimpor
// dari sana: gateway tidak boleh bergantung pada package MCP (arah
// dependensi sama seperti AgentOp di atas). Yang penting di sini
// hanya POLA nama — manager MCP yang memutuskan tool mana yang
// benar-benar ada, lewat Tools().
const (
	mcpToolPrefix = "mcp_"
	mcpToolSep    = "__"
)

// IsMCPTool adalah bentuk exported dari isMCPTool, untuk alasan yang
// sama dengan IsAgentOp: test di package lain harus bisa memastikan
// gateway mengenali nama tool MCP, kalau tidak panggilan MCP akan
// ditolak sebagai unknown tool padahal servernya hidup.
func IsMCPTool(name string) bool { return isMCPTool(name) }

// isMCPTool melapor apakah nama tool ini milik sebuah server MCP.
// Bentuknya mcp_<server>__<tool>, dengan server dan tool sama-sama
// tidak kosong. Pemeriksaan loosened Sengaja di sini: yang Sah adalah
// POLA nama, sedangkan kelayakan nama itu dicek ulang internal/mcp
// saat config disimpan.
func isMCPTool(name string) bool {
	if !strings.HasPrefix(name, mcpToolPrefix) {
		return false
	}
	rest := strings.TrimPrefix(name, mcpToolPrefix)
	i := strings.Index(rest, mcpToolSep)
	return i > 0 && i+len(mcpToolSep) < len(rest)
}

// splitMCPTool memecah mcp_<server>__<tool>. Tool boleh memuat
// __ sendiri, jadi yang dipisah adalah separator PERTAMA.
func splitMCPTool(name string) (server, tool string, ok bool) {
	if !isMCPTool(name) {
		return "", "", false
	}
	rest := strings.TrimPrefix(name, mcpToolPrefix)
	i := strings.Index(rest, mcpToolSep)
	return rest[:i], rest[i+len(mcpToolSep):], true
}

// executeMCP menjalankan satu tool MCP secara inline: tidak ada task,
// tidak ada artifact worker, hasilnya langsung dikembalikan ke
// giliran. Event audit-nya TERSISA dari tool.invoke (PLAN/12 §5)
// karena sumbernya pihak ketiga — laporan harus bisa menunjukkan
// server mana yang dipanggil, dengan outcome dan durasi berapa.
func (g *Gateway) executeMCP(ctx context.Context, toolName string, clean map[string]any, convID string) Result {
	if g.mcp == nil {
		g.reject(toolName, clean, "MCP tidak aktif")
		return Result{Status: "rejected", Error: "MCP tidak aktif"}
	}
	start := time.Now()
	summary, arts, err := g.mcp.Invoke(ctx, toolName, clean, convID)
	server, tool, _ := splitMCPTool(toolName)
	detail := mcpAuditDetail(server, tool, clean, time.Since(start))
	if err != nil {
		// Audit mendapat teks teknis; model mendapat ModelMessage bila
		// error-nya mengetahui taksonomi (PLAN/12 slice 4).
		detail["err"] = err.Error()
	}
	g.record(audit.EventMCPInvoke, toolName, "", detail, outcomeFor(err))
	if err != nil {
		var mm MCPModelError
		if errors.As(err, &mm) {
			g.log.Warn("gateway: mcp call failed", "tool", toolName, "err", err)
			return Result{Status: "error", Error: mm.ModelMessage()}
		}
		g.log.Warn("gateway: mcp call failed", "tool", toolName, "err", err)
		return Result{Status: "error", Error: err.Error()}
	}
	return Result{Status: "ok", Summary: summary, Artifacts: arts}
}

// RunExternal mengimplementasikan taskmgr.ExternalRunner: mengeksekusi
// task yang tool-nya bukan milik fixed registry — saat ini hanya tool
// MCP. Ini jalur EKOR dari confirmation gate: task MCP berisiko tinggi
// diparkir gateway sebagai pending_confirmation, dan setelah user
// menyetujui, taskmgr melepasnya ke worker — di sinilah ia harus
// dieksekusi, karena registry.Get tidak akan pernah menemukannya.
//
// Kontraknya: handled=false berarti nama tool bukan milik runner ini
// (taskmgr memakai pesan "tool not found" fallback). Error transport
// MCP dikembalikan sebagai error sehingga task berakhir failed dengan
// failReason yang jujur; hasil sukses mengalir lewat Output yang sama
// dengan tool scanner (summary → summary.json → TaskSummary → model).
func (g *Gateway) RunExternal(ctx context.Context, toolName string, in registry.Input, ev registry.Emitter) (registry.Output, bool, error) {
	if !isMCPTool(toolName) {
		return registry.Output{}, false, nil
	}
	if g.mcp == nil {
		return registry.Output{}, true, errors.New("MCP tidak aktif — server tidak dikonfigurasi")
	}
	ev.Log("info", "menjalankan tool MCP "+toolName+" (approved via gate)")
	start := time.Now()
	summary, arts, err := g.mcp.Invoke(ctx, toolName, in.Params, in.ConvID)
	server, tool, _ := splitMCPTool(toolName)
	detail := mcpAuditDetail(server, tool, in.Params, time.Since(start))
	detail["task"] = in.TaskID
	if err != nil {
		detail["err"] = err.Error()
	}
	g.record(audit.EventMCPInvoke, toolName, in.TaskID, detail, outcomeFor(err))
	if err != nil {
		msg := err.Error()
		var mm MCPModelError
		if errors.As(err, &mm) {
			msg = mm.ModelMessage()
		}
		ev.Log("error", "tool MCP gagal: "+msg)
		// Output ikut dikembalikan supaya summary.json tetap terisi
		// (status failed ditentukan taskmgr dari error ini).
		return registry.Output{Summary: registry.SummarySpec{
			Tool: toolName, Status: "failed", Notes: []string{msg},
		}}, true, err
	}
	if summary == nil {
		summary = &registry.SummarySpec{Tool: toolName, Status: "ok"}
	}
	if summary.Tool == "" || summary.Tool == "mcp" {
		summary.Tool = toolName
	}
	ev.Log("info", "tool MCP selesai dalam "+time.Since(start).Round(time.Millisecond).String())
	return registry.Output{Summary: *summary, Artifacts: arts}, true, nil
}

// mcpAuditDetail merangkum panggilan MCP untuk audit. Argumen ikut
// lewat auditArgs supaya daftar target besar direduksi jadi count +
// hash, dan server/tool dipisah supaya laporan bisa memfilter
// tanpa harus mem-parse nama "mcp_x__y".
func mcpAuditDetail(server, tool string, clean map[string]any, dur time.Duration) audit.Detail {
	d := auditArgs("", clean)
	d["server"] = server
	d["tool"] = tool
	d["duration_ms"] = dur.Milliseconds()
	return d
}
