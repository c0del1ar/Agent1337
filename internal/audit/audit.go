// Package audit merekam kejadian yang berdampak keamanan/konfigurasi
// ke audit trail append-only: file JSONL per bulan di workspace
// (audit/audit-YYYY-MM.jsonl) plus cermin di tabel audit SQLite.
// Lihat PLAN/07-SECURITY.md §5.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"agent1337/internal/store"
)

// Event adalah jenis kejadian yang direkam.
type Event string

const (
	EventToolInvoke  Event = "tool.invoke"
	EventToolReject  Event = "tool.reject"
	EventScopeChange Event = "scope.change"
	// Scope guard proyek (issue #21): panggilan tool yang targetnya di
	// luar scope program DITOLAK sebelum eksekusi — jejaknya wajib
	// terpisah dari tool.reject supaya laporan bisa membedakan "schema
	// salah" dari "menyentuh aset di luar program".
	EventScopeBlock Event = "scope.block"
	// Kelas offensive (ADR 0001): panggilan tool offensive-class ditolak
	// karena proyek belum punya program scope yang dimuat. Jejaknya
	// terpisah dari scope.block: ini blok AUTORISASI (tidak ada scope
	// dimuat sama sekali), bukan blok target per-target.
	EventClassBlock Event = "class.block"
	// Transisi state temuan (issue #23) — isi laporan TIDAK ikut
	// direkam, hanya perpindahan state + id temuan.
	EventFindingState Event = "finding.state"
	// Delta scope program dari watcher (issue #30).
	EventProgramsDelta   Event = "programs.delta"
	EventSettingsChange  Event = "settings.change"
	EventProviderTest    Event = "provider.test"
	EventDetectionChange Event = "detection.change"
	// Perubahan mode otonomi agent (PLAN/13) — jejak "kapan mode penuh
	// dinyalakan" wajib ada di audit sama seperti keputusan gate.
	EventModeChange Event = "mode.change"

	// Kejadian confirmation gate shell_run (PLAN/11 §2.4). Ketiganya wajib
	// ada: tanpa mereka, jejak "perintah mana yang dinilai berisiko
	// tinggi, dan siapa yang menyetujui" tidak bisa direkonstruksi dari
	// audit log.
	EventShellApprovalRequired Event = "shell.approval_required"
	EventShellApproved         Event = "shell.approved"
	EventShellDenied           Event = "shell.denied"

	// Gate seragam manifest (M-A, PLAN/10 §3/O-2): tool dengan
	// RiskLevel=high memakai mekanisme persetujuan yang sama seperti
	// shell, tapi event-nya generik — jejaknya bukan soal shell.
	EventToolApprovalRequired Event = "tool.approval_required"
	EventToolApproved         Event = "tool.approved"
	EventToolDenied           Event = "tool.denied"

	// Penolakan karena deny list kebijakan user (PLAN/13 §5 #6). Terpisah
	// dari tool.reject (argumen tidak valid) dan tool.denied (keputusan
	// gate) supaya laporan bisa membedakan "model keliru memanggil" dari
	// "user melarang tool ini sama sekali".
	EventPolicyDeny Event = "policy.deny"

	// Panggilan tool MCP (PLAN/12 §5). Event terpisah dari tool.invoke
	// karena sumbernya pihak ketiga: audit harus bisa menunjukkan server
	// MCP mana yang dipanggil, dengan outcome apa, dan combien lama.
	// Argumen tidak direkam mentah — redaksi rahasia diterapkan di Recorder
	// (redactDetail), bukan di pemanggil.
	EventMCPInvoke Event = "mcp.invoke"
	// Perubahan daftar server MCP yang disimpan user (Settings).
	EventMCPServerSaved Event = "mcp.server_saved"
	// Resources & prompts MCP (PLAN/12 slice 6). User-initiated, tapi
	// tetap terekam: apa yang dibaca dari server pihak ketiga, dan
	// template prompt apa yang dipakai, harus bisa direkonstruksi.
	EventMCPResourceRead Event = "mcp.resource_read"
	EventMCPPromptGet    Event = "mcp.prompt_get"

	// Proyek multi-workspace (PLAN/08 post-MVP): pendaftaran/pelepasan
	// folder proyek mengubah TEMPAT bukti file ditulis — wajib berjejak.
	EventWorkspaceAdd    Event = "workspace.add"
	EventWorkspaceRemove Event = "workspace.remove"

	// Playbook (PLAN/08 post-MVP): perubahan definisi dan eksekusi run.
	// Langkah-langkahnya sendiri teraudit sebagai tool.invoke biasa di
	// gateway — playbook tidak punya jalur samping.
	EventPlaybookChange Event = "playbook.change"
	EventPlaybookRun    Event = "playbook.run"

	// Export deliverable (SECURITY §6: report exports are evidence).
	// Event terpisah dari tool.invoke karena export adalah aksi user di
	// bridge, bukan panggilan model. Detail mencatat jenis + jumlah
	// task, BUKAN path absolut (path folder proyek bisa memuat nama
	// klien — audit sentral cukup menunjuk proyek + report ID).
	EventReportExport Event = "report.export"
	// Native-first redirect (PLAN/11 §2b). Diekspos saat perintah shell
	// ditolak karena sudah punya padanan tool native; Outcome "bypassed"
	// kalau user menjalankan override dari Settings. Dua kejadian ini
	// yang membuat jelas "kenapa perintah ini tidak jalan" bisa
	// direkonstruksi tanpa menebak.
	EventAgentSpawn   Event = "agent.spawn"
	EventAgentMessage Event = "agent.message"
	EventAgentCollect Event = "agent.collect"
	EventAgentCancel  Event = "agent.cancel"
	// EventAgentResult dikirim worker ke mailbox induk dari goroutine
	// background. Tidak pernah lewat tool call, jadi tidak bisa tertangkap
	// event agent.* di executeAgentOp.
	EventAgentResult Event = "agent.result"

	EventShellNativeRedirect Event = "shell.native_redirect"
	EventShellNativeOverride Event = "shell.native_override"

	// Sesi browser + platform login (ADR 0004). Aksi USER di bridge
	// (bukan panggilan model — tool.invoke browser_* tercatat di gateway):
	// membuka/menutup jendela login dan menghapus cookie platform. Detail
	// hanya platform ID — kredensial dan isi cookie TIDAK PERNAH masuk.
	EventBrowserLoginStart Event = "browser.login_start"
	EventBrowserLoginDone  Event = "browser.login_done"
	EventBrowserLogout     Event = "browser.logout"

	// Traffic capture proxy (P0 core-gaps): siklus hidup listener proxy
	// proyek + replay request. Detail hanya alamat/proyek/flow id — isi
	// body tidak pernah masuk audit (bisa memuat kredensial/secret).
	EventProxyStart  Event = "proxy.start"
	EventProxyStop   Event = "proxy.stop"
	EventProxyReplay Event = "proxy.replay"

	// Retest temuan (P1 core-gaps): verifikasi ulang lewat task baru.
	EventFindingRetest Event = "finding.retest"

	// Graf aset + coverage ledger (P1 core-gaps).
	EventAssetUpsert  Event = "asset.upsert"
	EventCoverageMark Event = "coverage.mark"

	// Outcome khusus native-first.
	OutcomeBypassed = "bypassed"
)

// Outcome kejadian.
const (
	OutcomeOk       = "ok"
	OutcomeRejected = "rejected"
	OutcomeError    = "error"
	OutcomePending  = "pending_approval"
)

// Detail adalah payload bebas (harus JSON-serializable, tanpa rahasia).
type Detail map[string]any

// Recorder menulis baris audit. Aman dipakai dari goroutine mana pun.
type Recorder struct {
	dir    string
	db     *store.DB
	logger *slog.Logger
	mu     sync.Mutex
}

// Open menyiapkan recorder dengan direktori output di workspaceRoot/audit.
func Open(workspaceRoot string, db *store.DB, logger *slog.Logger) (*Recorder, error) {
	if logger == nil {
		logger = slog.Default()
	}
	dir := filepath.Join(workspaceRoot, "audit")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("audit: create dir: %w", err)
	}
	return &Recorder{dir: dir, db: db, logger: logger}, nil
}

// Record menulis satu kejadian. Kegagalan penulisan tidak menghentikan
// pemanggil: dicatat di log aplikasi lalu dikembalikan sebagai error
// agar pemanggil bisa memutuskan (untuk jalur kritis: gagal berarti
// tolak aksinya — gateway yang memakai ini di Phase 1+).
func (r *Recorder) Record(event Event, tool, taskID string, detail Detail, outcome string) error {
	ts := time.Now().UTC()
	// Redaksi diterapkan di sini, bukan di pemanggil: kontrak "Detail
	// tanpa rahasia" (PLAN/07 §10) jadi properti yang dipaksakan, bukan
	// sekadar disiplin tiap call site.
	line, err := json.Marshal(auditLine{
		TS:      ts.Format(time.RFC3339Nano),
		Event:   string(event),
		Tool:    tool,
		TaskID:  taskID,
		Detail:  redactDetail(detail),
		Outcome: outcome,
	})
	if err != nil {
		return fmt.Errorf("audit: marshal: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.appendJSONL(ts, line); err != nil {
		r.logger.Error("audit: write jsonl failed", "err", err)
		return err
	}
	if r.db != nil {
		if err := r.db.InsertAudit(context.Background(), ts.Unix(), string(event), tool, taskID, string(line), outcome); err != nil {
			r.logger.Error("audit: write db row failed", "err", err)
			return err
		}
	}
	return nil
}

func (r *Recorder) appendJSONL(ts time.Time, line []byte) error {
	path := filepath.Join(r.dir, fmt.Sprintf("audit-%s.jsonl", ts.Format("2006-01")))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("audit: open %s: %w", path, err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("audit: append %s: %w", path, err)
	}
	return nil
}

type auditLine struct {
	TS      string `json:"ts"`
	Event   string `json:"event"`
	Tool    string `json:"tool,omitempty"`
	TaskID  string `json:"task_id,omitempty"`
	Detail  Detail `json:"detail"`
	Outcome string `json:"outcome"`
}
