package gateway

// Kelas offensive (ADR 0001, ticket #63): tool yang menyatakan Offensive
// wajib punya program scope proyek yang dimuat, selalu diparkir untuk
// persetujuan user, dan tidak bisa dilewati mode otonomi apa pun —
// termasuk full. Deny list tetap menang atas kelas. Populasi tool lama
// tidak menyatakan kelas ini, jadi perilakunya tidak berubah.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/taskmgr"
)

// offensiveProbeOnce: fixture tool offensive-class — utility ringan tanpa
// efek samping; cukup untuk membuktikan mekanisme kelas di gateway.
var offensiveProbeOnce sync.Once

func registerOffensiveProbe() {
	offensiveProbeOnce.Do(func() {
		registry.Register(&registry.Tool{
			Name:        "offensive_probe",
			Version:     "0.0.1",
			Category:    "utility",
			Kind:        registry.KindUtility,
			Description: "fixture offensive-class untuk test mekanisme kelas",
			Params: []registry.Param{
				{Name: "note", Type: registry.ParamString, Description: "catatan bebas"},
			},
			RiskLevel: registry.RiskHigh,
			Offensive: true,
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				return registry.Output{Summary: registry.SummarySpec{
					Tool: "offensive_probe", Status: "ok",
				}}, nil
			},
		})
	})
}

// auditHasEvent melapor apakah event muncul sebagai FIELD event di jejak
// JSONL audit workspace test (audit/audit-YYYY-MM.jsonl) — dicocokkan
// per-baris, bukan substring, supaya teks detail yang kebetulan memuat
// nama event tidak dihitung.
func auditHasEvent(t *testing.T, dir, event string) bool {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "audit", "audit-*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("file audit tidak ditemukan di %s: %v", dir, err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("baca %s: %v", f, err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if line == "" {
				continue
			}
			var rec struct {
				Event string `json:"event"`
			}
			if json.Unmarshal([]byte(line), &rec) == nil && rec.Event == event {
				return true
			}
		}
	}
	return false
}

// enableBugHunting menyalakan mode Bug Hunting Platform global untuk
// test yang menguji perilaku bug-hunting (scope/offensive class).
func enableBugHunting(t *testing.T, g *Gateway) {
	t.Helper()
	setModeSetting(t, g, g.db, programs.SettingBugHunting, `"true"`)
}

func TestOffensiveClassBlockedWithoutLoadedScope(t *testing.T) {
	registerOffensiveProbe()
	g, dir := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	// Percakapan umum (tanpa proyek) DAN proyek tanpa scope: dua-duanya
	// dianggap belum punya program scope dimuat.
	convGeneral, err := g.db.CreateConversation(ctx, "probe-umum", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	convProject, err := g.db.CreateConversation(ctx, "probe-proyek", "ws_bare")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}

	for _, conv := range []struct{ id, label string }{
		{convGeneral.ID, "percakapan umum"},
		{convProject.ID, "proyek tanpa scope"},
	} {
		res := g.Execute(ctx, "offensive_probe", map[string]any{"note": "x"}, conv.id, nil)
		if res.Status != "rejected" {
			t.Fatalf("[%s] status = %s, ingin rejected (tanpa program scope)", conv.label, res.Status)
		}
		if !strings.Contains(res.Error, "scope") {
			t.Errorf("[%s] error harus menyebut scope: %s", conv.label, res.Error)
		}
		if res.TaskID != "" {
			t.Errorf("[%s] tidak boleh ada task untuk panggilan diblok: %s", conv.label, res.TaskID)
		}
	}

	if !auditHasEvent(t, dir, "class.block") {
		t.Error("event audit class.block tidak terekam untuk blok kelas")
	}
}

// mustGuardConv membuat percakapan proyek dengan program scope dimuat
// (helper scope guard dipakai ulang: entri yang sama, guard ON).
func mustGuardConv(t *testing.T, g *Gateway) (convID string) {
	t.Helper()
	conv, err := g.db.CreateConversation(context.Background(), "probe-scope", "ws_guard")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	saveGuardScope(t, g.db, "ws_guard", true)
	return conv.ID
}

func TestOffensiveClassParksThenRunsAfterApprove(t *testing.T) {
	registerOffensiveProbe()
	g, dir := newTestGatewayDir(t)
	convID := mustGuardConv(t, g)
	ctx := context.Background()

	res := g.Execute(ctx, "offensive_probe", map[string]any{"note": "x"}, convID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation (kelas selalu ber-gate)", res.Status)
	}
	if !auditHasEvent(t, dir, "tool.approval_required") {
		t.Error("event tool.approval_required tidak terekam saat parkir")
	}

	if err := g.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		task, ok := g.tasks.Get(res.TaskID)
		if ok && task.GetStatus().Terminal() {
			if got := task.GetStatus(); got != taskmgr.StatusCompleted {
				t.Errorf("status = %q, ingin completed setelah disetujui", got)
			}
			if _, _, _, decision := task.GateSnapshot(); decision != "approved" {
				t.Errorf("decision = %q, ingin approved", decision)
			}
			// Audit persetujuan (shell.approved) direkam lapisan binding
			// (app.go TaskApprove) — satu-satunya jalur keputusan user di
			// produksi; kelas menunggangi mekanisme yang sama tanpa
			// perubahan. Di seam gateway, yang bisa dipastikan adalah
			// parkir + keputusan + snapshot gate di atas.
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("task tidak selesai setelah disetujui")
}

func TestOffensiveClassDenyRecorded(t *testing.T) {
	registerOffensiveProbe()
	g, _ := newTestGatewayDir(t)
	convID := mustGuardConv(t, g)

	res := g.Execute(context.Background(), "offensive_probe", nil, convID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
	if err := g.tasks.Deny(res.TaskID, "belum saatnya"); err != nil {
		t.Fatalf("Deny: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		task, ok := g.tasks.Get(res.TaskID)
		if ok && task.GetStatus().Terminal() {
			if _, _, _, decision := task.GateSnapshot(); decision != "denied" {
				t.Errorf("decision = %q, ingin denied", decision)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("task tidak terminal setelah ditolak")
}

// TestOffensiveClassAutoDeniesOnApprovalTimeout membuktikan kriteria
// "timeout teraudit" di seam gateway: task parkir kelas auto-deny oleh
// taskmgr saat timer approval habis — keputusannya persist sebagai gate
// decision "denied" (baris DB), jalur yang sama untuk semua tool
// ber-gate. Audit baris approval/deny milik lapisan binding; timer
// auto-deny tidak lewat sana (prilaku lama, bukan bagian kelas).
func TestOffensiveClassAutoDeniesOnApprovalTimeout(t *testing.T) {
	registerOffensiveProbe()
	g, _ := newTestGatewayDir(t)
	convID := mustGuardConv(t, g)

	old := taskmgr.ApprovalTimeout
	taskmgr.ApprovalTimeout = 50 * time.Millisecond
	t.Cleanup(func() { taskmgr.ApprovalTimeout = old })

	res := g.Execute(context.Background(), "offensive_probe", nil, convID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s, ingin pending_confirmation", res.Status)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		task, ok := g.tasks.Get(res.TaskID)
		if ok && task.GetStatus().Terminal() {
			if _, _, _, decision := task.GateSnapshot(); decision != "denied" {
				t.Errorf("decision = %q, ingin denied (auto-deny timeout)", decision)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("task parkir tidak auto-deny sebelum batas waktu")
}

func TestOffensiveClassSkipsApprovalInFullMode(t *testing.T) {
	registerOffensiveProbe()
	g, _ := newTestGatewayDir(t)
	convID := mustGuardConv(t, g)
	setModeSetting(t, g, g.db, settingModePerConv+convID, string(ModeFull))

	res := g.Execute(context.Background(), "offensive_probe", nil, convID, nil)
	if res.Status == "pending_confirmation" {
		t.Fatalf("mode full harus melewati approval kelas, dapat pending_confirmation")
	}
	if res.Status != "ok" {
		t.Fatalf("status = %s (%s), ingin ok", res.Status, res.Error)
	}
}

// TestOffensiveClassModeOffNoScope: mode Bug Hunting MATI = toolkit
// netral — prasyarat program scope dilewati; gate approval mengikuti
// mode otonomi (standard parkir, full langsung jalan).
func TestOffensiveClassModeOffNoScope(t *testing.T) {
	registerOffensiveProbe()
	g, dir := newTestGatewayDir(t)
	ctx := context.Background()
	conv, _ := g.db.CreateConversation(ctx, "probe-neutral", "")

	res := g.Execute(ctx, "offensive_probe", map[string]any{"note": "x"}, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("mode OFF standard: status = %s (%s), ingin pending_confirmation (gate normal)", res.Status, res.Error)
	}
	if auditHasEvent(t, dir, "class.block") {
		t.Error("mode OFF tidak boleh merekam class.block")
	}

	setModeSetting(t, g, g.db, settingModePerConv+conv.ID, string(ModeFull))
	res = g.Execute(ctx, "offensive_probe", map[string]any{"note": "x"}, conv.ID, nil)
	if res.Status != "ok" {
		t.Fatalf("mode OFF full: status = %s (%s), ingin ok", res.Status, res.Error)
	}
}

func TestDenyListBeatsOffensiveClass(t *testing.T) {
	registerOffensiveProbe()
	g, _ := newTestGatewayDir(t)
	convID := mustGuardConv(t, g)
	// Nilai settings selalu JSON string — pola deny tersimpan berkutip.
	setModeSetting(t, g, g.db, SettingToolDeny, `"`+"offensive_probe"+`"`)

	res := g.Execute(context.Background(), "offensive_probe", nil, convID, nil)
	if res.Status != "rejected" {
		t.Fatalf("status = %s, ingin rejected (deny list menang)", res.Status)
	}
	if !strings.Contains(res.Error, "deny list") {
		t.Errorf("alasan harus dari deny list, bukan kelas: %s", res.Error)
	}
}

func TestOffensiveBlockPromptText(t *testing.T) {
	registerOffensiveProbe()
	g, _ := newTestGatewayDir(t)
	enableBugHunting(t, g)
	ctx := context.Background()

	convGeneral, _ := g.db.CreateConversation(ctx, "prompt-umum", "")
	if block := programs.OffensiveBlock(ctx, g.db, convGeneral.ID); !strings.Contains(block, "offensive_probe") {
		t.Errorf("prompt block harus menyebut tool kelas: %q", block)
	}

	convGuarded, _ := g.db.CreateConversation(ctx, "prompt-scope", "ws_guard")
	saveGuardScope(t, g.db, "ws_guard", true)
	if block := programs.OffensiveBlock(ctx, g.db, convGuarded.ID); block != "" {
		t.Errorf("scope dimuat → blok prompt kosong, dapat: %q", block)
	}
}
