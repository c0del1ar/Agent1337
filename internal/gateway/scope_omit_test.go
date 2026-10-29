package gateway

// ScopeOmit (ticket #69): mode filter per-target untuk scanner luas —
// target di luar scope DIBUANG (bukan menolak panggilan), daftarnya
// sampai ke tool via Extra, dan SEMUA terbuang tetap ditolak. Tool
// literal dipakai di checkScope langsung (tanpa registry) supaya
// semantiknya bisa diuji terisolasi; template_scan sungguhan dibuktikan
// end-to-end di bawah.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/tools"
)

func omitTool() *registry.Tool {
	return &registry.Tool{
		Name: "omit_probe", Category: "web", Kind: registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist},
		},
		ScopeOmit: true,
	}
}

func TestScopeOmitFiltersOutOfScopeTargets(t *testing.T) {
	g := newTestGateway(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "omit", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	tool := omitTool()
	clean := map[string]any{"targets": []string{
		"example.com", "evil.com", "forbidden.example.com", "api.example.com",
	}}
	v := g.applyScopeGuard(ctx, conv.ID, tool, clean)
	if !v.ok {
		t.Fatalf("ScopeOmit tidak boleh menolak: %+v", v)
	}
	got := clean["targets"].([]string)
	if len(got) != 2 || got[0] != "example.com" || got[1] != "api.example.com" {
		t.Errorf("target tersisa salah: %v", got)
	}
	if len(v.omitted) != 2 {
		t.Errorf("omitted = %v, ingin 2 entri", v.omitted)
	}
}

func TestScopeOmitAllTargetsStillRejected(t *testing.T) {
	g := newTestGateway(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "omit-semua", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	tool := omitTool()
	clean := map[string]any{"targets": []string{"evil.com", "other.net"}}
	v := g.applyScopeGuard(ctx, conv.ID, tool, clean)
	if v.ok || !v.allOmitted {
		t.Fatalf("semua target terbuang harus tetap ditolak: %+v", v)
	}
	if !strings.Contains(v.blockError(tool.Name), "SEMUA") {
		t.Errorf("pesan harus menyebut SEMUA: %s", v.blockError(tool.Name))
	}
}

// registerTemplateScan memasang tool produksi template_scan sekali —
// Register panic untuk duplicate.
var templateScanOnce sync.Once

// TestTemplateScanEndToEnd adalah alur operator lengkap: scope dimuat →
// template_scan dipanggil dengan target campuran (in-scope + luar) →
// diparkir (kelas offensive) → disetujui → binary fixture jalan →
// rows masuk task_results, temuan ber-VRT masuk ledger, omitted masuk
// Notes. Satu jalur, semua lapisan.
func TestTemplateScanEndToEnd(t *testing.T) {
	templateScanOnce.Do(func() { registry.Register(tools.TemplateScan()) })
	fakeWrapperBinary(t, "nuclei", `echo '{"host":"example.com","url":"http://example.com/login","template-id":"sqli-login","info":{"name":"SQL Injection","severity":"high","tags":["sql-injection"]},"matcher-status":true,"curl":"curl http://example.com/login?x=1"}'
`)
	g := newTestGateway(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "ts-e2e", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	res := g.Execute(ctx, "template_scan", map[string]any{
		"targets": "example.com,evil.com",
	}, conv.ID, nil)
	// Kelas offensive: diparkir untuk approval, bukan jalan.
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	terminal := false
	for time.Now().Before(deadline) {
		if task, ok := g.tasks.Get(res.TaskID); ok && task.GetStatus().Terminal() {
			terminal = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !terminal {
		t.Fatal("task template_scan tidak terminal")
	}

	// Row match masuk task_results.
	rows, err := g.db.QueryContext(ctx,
		`SELECT target, state FROM task_results WHERE task_id = ?`, res.TaskID)
	if err != nil {
		t.Fatalf("query task_results: %v", err)
	}
	defer rows.Close()
	sawRow := false
	for rows.Next() {
		var target, state string
		if err := rows.Scan(&target, &state); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if target == "http://example.com/login" && state == "confirmed" {
			sawRow = true
		}
	}
	if !sawRow {
		t.Error("row match template_scan tidak masuk task_results")
	}

	// Temuan ber-VRT masuk ledger proyek.
	findings, err := g.db.ListFindingsByProject(ctx, "ws_guard", 10)
	if err != nil {
		t.Fatalf("ListFindingsByProject: %v", err)
	}
	found := false
	for _, f := range findings {
		if f.SourceTool == "template_scan" && f.VRTID == "server_side_injection.sql_injection" {
			found = true
		}
	}
	if !found {
		t.Errorf("temuan template_scan tidak masuk ledger: %d findings", len(findings))
	}

	// Summary: omitted tercatat (evil.com dibuang sebelum scan).
	spec, _, err := g.TaskSummary(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	if spec.Counters["omitted"] != 1 {
		t.Errorf("counter omitted = %d, ingin 1", spec.Counters["omitted"])
	}
	joined := strings.Join(spec.Notes, " ")
	if !strings.Contains(joined, "evil.com") {
		t.Errorf("Notes harus menyebut target terbuang: %v", spec.Notes)
	}
}

// TestTemplateScanChainsFromPriorTask membuktikan AC chaining: target
// "task:<id>" diekspansi dari hasil step recon sebelumnya, scope guard
// menyaring per-target, dan hanya host in-scope yang sampai ke binary
// (targets.txt artifact). Tanpa ini, chaining "gratis dari finalizeTargets"
// hanya klaim, bukan bukti.
func TestTemplateScanChainsFromPriorTask(t *testing.T) {
	templateScanOnce.Do(func() { registry.Register(tools.TemplateScan()) })
	// Binary fixture: salin -l-nya ke file yang bisa dibaca test.
	fakeWrapperBinary(t, "nuclei", `cp "$2" list-copy.txt 2>/dev/null || true
echo '{"host":"example.com","url":"http://example.com/a","template-id":"tpl-x","info":{"name":"X","severity":"low","tags":[]},"matcher-status":true}'
`)
	g := newTestGateway(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "ts-chain", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)

	// Producer task selesai + baris chainable. http_probe daftarkan
	// eksplisit: chainStatesFor membaca ChainStates manifest producer
	// ("responded") — fallback live/open hanya untuk tool tak terdaftar,
	// dan suite penuh mungkin sudah mendaftarkannya dengan ChainStates
	// aslinya. State fixture mengikuti manifest supaya deterministik.
	ensureHTTPProbe(t) // ChainStates "responded" jadi otoritatif
	now := time.Now().Unix()
	if _, err := g.db.ExecContext(ctx,
		`INSERT INTO tasks (id, conversation_id, tool, tool_version, status, params, workdir, created_at)
		 VALUES ('t_prod', ?, 'http_probe', '0.0.0', 'completed', '{}', '', ?)`, conv.ID, now); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	for i, tt := range []struct{ target, state string }{
		{"example.com", "responded"},
		{"evil.com", "responded"},
	} {
		if _, err := g.db.ExecContext(ctx,
			`INSERT INTO task_results (task_id, seq, target, state) VALUES (?, ?, ?, ?)`,
			"t_prod", i, tt.target, tt.state); err != nil {
			t.Fatalf("insert row: %v", err)
		}
	}

	res := g.Execute(ctx, "template_scan", map[string]any{
		"targets": "task:t_prod",
	}, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	terminal := false
	for time.Now().Before(deadline) {
		if task, ok := g.tasks.Get(res.TaskID); ok && task.GetStatus().Terminal() {
			terminal = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !terminal {
		t.Fatal("task tidak terminal")
	}

	task, err := g.db.GetTask(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(strings.TrimSuffix(task.Workdir, ".tmp"), "list-copy.txt"))
	if err != nil {
		t.Fatalf("list-copy.txt (salinan -l nuclei): %v", err)
	}
	if !strings.Contains(string(raw), "example.com") {
		t.Errorf("host in-scope dari chaining harus sampai ke binary: %s", raw)
	}
	if strings.Contains(string(raw), "evil.com") {
		t.Errorf("host di luar scope harus dibuang sebelum binary: %s", raw)
	}
}
