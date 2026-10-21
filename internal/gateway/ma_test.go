package gateway

// Test M-A (PLAN/10 §3): gate seragam RiskLevel=high di manifest, dan
// param ParamFile (sampel) yang hanya bisa diisi att:<id>.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// sampleToolOnce menjaga tool test tetap unik lintas test (Register panic
// untuk duplicate name).
var (
	mARegisterOnce sync.Once
	mAHighRan      bool // dieksekusi tanpa gate? harusnya tidak pernah
)

// registerMATool mendaftarkan tool test: satu ber-RiskLevel high tanpa
// Gate func, satu utility ber-RiskLevel medium.
func registerMATool() {
	mARegisterOnce.Do(func() {
		registry.Register2(&registry.Tool{
			Name: "ma_high_probe", Version: "1.0.0", Category: "test",
			Kind: registry.KindUtility, RiskLevel: registry.RiskHigh,
			InputKind:   registry.InputFile,
			Description: "test tool (manifest high)",
			Params: []registry.Param{
				{Name: "sample", Type: registry.ParamFile, Required: true,
					Description: "sample att ref"},
			},
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				mAHighRan = true
				return registry.Output{Summary: registry.SummarySpec{Tool: "ma_high_probe", Status: "ok"}}, nil
			},
		})
		registry.Register2(&registry.Tool{
			Name: "ma_medium_probe", Version: "1.0.0", Category: "test",
			Kind: registry.KindUtility, RiskLevel: registry.RiskMedium,
			Description: "test tool (medium)",
			Params:      []registry.Param{},
			Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
				return registry.Output{Summary: registry.SummarySpec{Tool: "ma_medium_probe", Status: "ok"}}, nil
			},
		})
	})
}

// makeSampleAttachment menulis file sampel + baris attachment ke DB, lalu
// mengembalikan attachment-nya (kind=sample).
func makeSampleAttachment(t *testing.T, g *Gateway, id, content string) store.Attachment {
	t.Helper()
	att := store.Attachment{
		ID: id, Filename: "sample.bin",
		Path: "", SHA256: "x", SizeBytes: int64(len(content)),
		LineCount: 0, Kind: "sample", CreatedAt: 1,
	}
	// Path harus di dalam workspace — salin ke workspace test gateway.
	wsPath := filepath.Join(g.context.WorkspacePath, "Attachments", att.ID+".bin")
	if err := os.MkdirAll(filepath.Dir(wsPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(wsPath, []byte(content), 0o644); err != nil {
		t.Fatalf("write sample: %v", err)
	}
	att.Path = wsPath
	if err := g.db.InsertAttachment(context.Background(), att); err != nil {
		t.Fatalf("InsertAttachment: %v", err)
	}
	return att
}

// TestManifestHighRiskRequiresApproval (O-2): tool dengan RiskLevel=high
// TANPA Gate func tetap diparkir sebagai pending_confirmation — kebijakan
// manifest disetegakkan gateway, model tidak bisa melewatinya.
func TestManifestHighRiskRequiresApproval(t *testing.T) {
	registerMATool()
	g := newTestGateway(t)
	att := makeSampleAttachment(t, g, "a_sampleA1", "MZ fake binary")

	res := g.Execute(context.Background(), "ma_high_probe",
		map[string]any{"sample": "att:" + att.ID}, "", []store.Attachment{att})
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s (%s), ingin pending_confirmation", res.Status, res.Error)
	}
	if res.TaskID == "" {
		t.Fatal("task ID kosong pada task ber-gate")
	}
	if mAHighRan {
		t.Fatal("tool high-risk tereksekusi tanpa persetujuan user — gate bocor")
	}

	// Task berstatus pending di taskmgr.
	tk, err := g.db.GetTask(context.Background(), res.TaskID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if tk.Status != "pending_confirmation" {
		t.Errorf("task status = %s, ingin pending_confirmation", tk.Status)
	}
	if tk.GateLevel != "high" {
		t.Errorf("gate level = %q, ingin high", tk.GateLevel)
	}
}

// TestMediumRiskRunsInline: RiskLevel=medium TIDAK men-trigger gate.
func TestMediumRiskRunsInline(t *testing.T) {
	registerMATool()
	g := newTestGateway(t)

	res := g.Execute(context.Background(), "ma_medium_probe", map[string]any{}, "", nil)
	if res.Status != "ok" {
		t.Fatalf("status = %s (%s), ingin ok (medium tidak perlu persetujuan)", res.Status, res.Error)
	}
}

// TestSampleParamResolution (M-A §3 item 3): ParamFile hanya menerima
// att:<id> yang dilampirkan pada giliran itu; path literal ditolak.
func TestSampleParamResolution(t *testing.T) {
	registerMATool()
	g := newTestGateway(t)
	att := makeSampleAttachment(t, g, "a_sampleB2", "MZ fake binary")

	// Jalur benar: att:<id> dari giliran ini → path absolut file.
	res := g.Execute(context.Background(), "ma_high_probe",
		map[string]any{"sample": "att:" + att.ID}, "", []store.Attachment{att})
	// Tool high → tetap pending, tapi BUKAN rejection param: kalau param
	// salah, Status jadi "rejected".
	if res.Status == "rejected" {
		t.Fatalf("att:%s ditolak: %s", att.ID, res.Error)
	}
	if res.Status != "pending_confirmation" {
		t.Fatalf("status = %s (%s), ingin pending_confirmation (param valid, gate high)", res.Status, res.Error)
	}

	// Path literal dari model HARUS ditolak — nama file hanya cocok kalau
	// persis sama dengan nama lampiran giliran ini, atau path yang user
	// ketik sendiri di chat. Tanpa percakapan (convID "") tidak ada
	// otorisasi, jadi model tidak bisa memilih file sendiri.
	res = g.Execute(context.Background(), "ma_high_probe",
		map[string]any{"sample": "/etc/shadow"}, "", []store.Attachment{att})
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak disebut user") {
		t.Errorf("path literal diterima: status=%s err=%s — model tidak boleh memilih file sendiri", res.Status, res.Error)
	}

	// att:<id> yang tidak dilampirkan pada giliran ini ditolak.
	res = g.Execute(context.Background(), "ma_high_probe",
		map[string]any{"sample": "att:a_lain"}, "", []store.Attachment{att})
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak dilampirkan") {
		t.Errorf("att asing diterima: status=%s err=%s", res.Status, res.Error)
	}
}
