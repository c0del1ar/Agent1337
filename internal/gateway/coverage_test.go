package gateway

// Hardening-pass: menutup coverage gateway (target PLAN/08 §5.2: >=90%)
// pada fungsi yang sebelumnya hanya tersentuh dari package agent (yang
// tidak dihitung dalam -cover package ini) — URL validation, task refs,
// agent-op dispatch, dan helper murni.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"agent1337/internal/audit"
	"agent1337/internal/registry"
	"agent1337/internal/store"
	"agent1337/internal/tools"
)

func TestFinalizeURLsValidation(t *testing.T) {
	g := newTestGateway(t)
	cases := []struct {
		name    string
		raw     string
		wantN   int
		wantErr string
	}{
		{"single", "http://h.t/a", 1, ""},
		{"multi + dedup", "http://a.t, http://b.t/, http://a.t", 2, ""},
		{"bad scheme", "ftp://a.t", 0, "tidak diizinkan"},
		{"no host", "http://", 0, "punya host"},
		{"parse error", "http://a.t:port", 0, "tidak valid"},
		{"empty result", " , ", 0, "tidak ada target"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			urls, err := g.finalizeURLs(context.Background(), tc.raw, 10)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, ingin mengandung %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if len(urls) != tc.wantN {
				t.Errorf("urls = %v, ingin %d", urls, tc.wantN)
			}
		})
	}
}

func TestFinalizeURLsTaskRefAndCap(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()

	// Task ref: task tanpa hasil usable → error.
	res := g.Execute(context.Background(), "http_probe",
		map[string]any{"targets": "task:t_nonexistent"}, "", nil)
	if res.Status != "rejected" {
		t.Errorf("status = %s, ingin rejected (task ref mati)", res.Status)
	}
}

func TestSortIPs(t *testing.T) {
	ips := []string{"10.0.0.2", "10.0.0.10"}
	SortIPs(ips) // leksikal — dipanggil hanya untuk determinisme hasil DB
	if ips[0] != "10.0.0.10" || ips[1] != "10.0.0.2" {
		t.Errorf("SortIPs = %v", ips)
	}
}

func TestExpandCIDREdges(t *testing.T) {
	// /31 dan /32.
	ips, err := expandCIDR("192.168.1.0/31", 16)
	if err != nil || len(ips) != 2 {
		t.Errorf("/31 = %v, %v", ips, err)
	}
	ips, err = expandCIDR("192.168.1.5/32", 16)
	if err != nil || len(ips) != 1 {
		t.Errorf("/32 = %v, %v", ips, err)
	}
	if _, err := expandCIDR("bukan-cidr", 16); err == nil {
		t.Error("cidr invalid harus error")
	}
	if _, err := expandCIDR("10.0.0.1/8", 16); err == nil {
		t.Error("host bit ter-set dalam /8 harus error")
	}
	if _, err := expandCIDR("10.0.0.0/8", 100); err == nil {
		t.Error("ekspansi melebihi cap harus error")
	}
}

func TestAgentOpDispatchViaFake(t *testing.T) {
	g := newTestGateway(t)
	g.SetAgentOps(&fakeAgentOp{})

	// isAgentOp path: tool manifest diambil dari provider, bukan registry.
	res := g.Execute(context.Background(), "agent_collect",
		map[string]any{"agent_id": "ag_x"}, "conv", nil)
	if res.Status != "ok" {
		t.Fatalf("status = %s (%s), ingin ok", res.Status, res.Error)
	}

	// findAgentTool: nama tak dikenal dalam provider → rejected "unknown".
	res = g.Execute(context.Background(), "agent_send",
		map[string]any{"agent_id": "ag_x", "text": "hi"}, "conv", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak tersedia") {
		t.Errorf("status = %s err = %s, ingin unknown-tool rejection", res.Status, res.Error)
	}

	// IsAgentOp exported.
	if !IsAgentOp("agent_spawn") || IsAgentOp("port_scan") {
		t.Error("IsAgentOp salah")
	}

	// RecordAgentEvent + TextDetail (preview pendek & panjang).
	g.RecordAgentEvent(audit.EventAgentResult, "agent",
		audit.Detail{"report": TextDetail("preview", strings.Repeat("a", 600))}, audit.OutcomeOk)
	short := TextDetail("preview", "short")
	if _, ok := short["preview"]; !ok {
		t.Error("TextDetail pendek harus menyimpan teks langsung")
	}
	long := TextDetail("preview", strings.Repeat("b", 600))
	if _, ok := long["sha256"]; !ok {
		t.Error("TextDetail panjang harus menyimpan sha256")
	}
}

type fakeAgentOp struct{}

func (f *fakeAgentOp) Op(ctx context.Context, op string, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	return &registry.SummarySpec{Tool: op, Status: "ok"}, nil, nil
}

func (f *fakeAgentOp) Tools() []*registry.Tool {
	return []*registry.Tool{{
		Name: "agent_collect", Kind: registry.KindUtility,
		Params: []registry.Param{{Name: "agent_id", Type: registry.ParamString, Required: true}},
	}}
}

func TestTaskSummaryWaitsForTerminal(t *testing.T) {
	g := newTestGateway(t)
	registerDiscoverHosts()
	g.SetContext(ContextProvider{WorkspacePath: t.TempDir()})
	g.SetAgentOps(nil)

	res := g.Execute(context.Background(), "discover_hosts",
		map[string]any{"targets": "127.0.0.1", "method": "tcp", "probe_port": 1, "timeout_ms": 100}, "", nil)
	if res.TaskID == "" {
		t.Fatalf("task id kosong: %+v", res)
	}

	// TaskSummary menunggu task terminal (poll internal) — task cepat
	// harus selesai dan summary membawa counter.
	summary, arts, err := g.TaskSummary(context.Background(), res.TaskID)
	if err != nil {
		t.Fatalf("TaskSummary: %v", err)
	}
	if summary.Status != "completed" {
		t.Errorf("status = %s", summary.Status)
	}
	if len(arts) == 0 {
		t.Error("artifacts kosong dari TaskSummary")
	}
}

func TestValidateParamsBranches(t *testing.T) {
	registerDiscoverHosts()
	tool := tools.DiscoverHosts()
	// int dari string, bool dari string, enum salah, min/max.
	if _, err := ValidateParams(tool, map[string]any{
		"targets": "127.0.0.1", "timeout_ms": "500", "probe_port": json.Number("80"),
	}); err != nil {
		t.Fatalf("string-int / json.Number ditolak: %v", err)
	}
	if _, err := ValidateParams(tool, map[string]any{"targets": "127.0.0.1", "timeout_ms": "abc"}); err == nil {
		t.Error("timeout_ms non-angka harus ditolak")
	}
	if _, err := ValidateParams(tool, map[string]any{"targets": "127.0.0.1", "unknown": 1}); err == nil {
		t.Error("param tak dikenal harus ditolak")
	}
	if _, err := ValidateParams(tool, map[string]any{}); err == nil {
		t.Error("required hilang harus ditolak")
	}
}

func TestAuditArgsRedaction(t *testing.T) {
	d := auditArgs("discover_hosts", map[string]any{
		"targets": []string{"10.0.0.1", "10.0.0.2", strings.Repeat("a", 10)},
	})
	args := d["args"].(map[string]any)
	tg := args["targets"].(map[string]any)
	if tg["count"].(int) != 3 {
		t.Errorf("redaksi targets salah: %v", tg)
	}
}

func TestOutcomeAndAgentAuditEvent(t *testing.T) {
	if outcomeFor(nil) != audit.OutcomeOk || outcomeFor(errTest) != audit.OutcomeError {
		t.Error("outcomeFor salah")
	}
	if agentAuditEvent("agent_spawn") != audit.EventAgentSpawn ||
		agentAuditEvent("agent_collect") != audit.EventAgentCollect ||
		agentAuditEvent("agent_send") != audit.EventAgentMessage {
		t.Error("agentAuditEvent salah")
	}
}

var errTest = &testError{}

type testError struct{}

func (*testError) Error() string { return "test" }

// SetAgentOps(nil) kemudian Execute agent op → rejection runtime.
func TestAgentOpRejectedWhenOpsCleared(t *testing.T) {
	g := newTestGateway(t)
	g.SetAgentOps(nil)
	res := g.Execute(context.Background(), "agent_spawn",
		map[string]any{"objective": "x"}, "conv", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "runtime tidak aktif") {
		t.Errorf("status = %s, ingin rejection runtime tidak aktif", res.Status)
	}
}

// guard: store dipakai di file lain dari package test ini.
var _ = store.Attachment{}

// ---- hardening-pass lanjutan: menutup sisa gap ----

func TestIncIPBytes(t *testing.T) {
	b := []byte{10, 0, 0, 255}
	incIP(b)
	if b[2] != 1 || b[3] != 0 {
		t.Errorf("incIP = %v, ingin 10.0.1.0", b)
	}
}

func TestExpandCIDRIPv6(t *testing.T) {
	// IPv6 lebar → ditolak.
	if _, err := expandCIDR("fe80::/64", 16); err == nil || !strings.Contains(err.Error(), "terlalu lebar") {
		t.Errorf("err = %v, ingin penolakan IPv6 lebar", err)
	}
	// IPv6 sempit → OK.
	ips, err := expandCIDR("fe80::/126", 16)
	if err != nil || len(ips) != 4 {
		t.Errorf("/126 = %v, %v, ingin 4", ips, err)
	}
}

func TestValidateParamsBoolAndEnum(t *testing.T) {
	reg := &registry.Tool{
		Name: "cv_probe", Kind: registry.KindUtility,
		Params: []registry.Param{
			{Name: "flag", Type: registry.ParamBool, Required: true},
			{Name: "level", Type: registry.ParamEnum, Enum: []string{"low", "high"}},
			{Name: "n", Type: registry.ParamInt, Min: i64p(1), Max: i64p(10)},
		},
	}
	if _, err := ValidateParams(reg, map[string]any{"flag": "yes", "level": "high", "n": 5}); err != nil {
		t.Fatalf("string bool/enum valid ditolak: %v", err)
	}
	if _, err := ValidateParams(reg, map[string]any{"flag": true, "level": "medium", "n": 5}); err == nil {
		t.Error("enum di luar daftar harus ditolak")
	}
	if _, err := ValidateParams(reg, map[string]any{"flag": 3.14, "level": "low", "n": 5}); err == nil {
		t.Error("bool non-bool harus ditolak")
	}
	if _, err := ValidateParams(reg, map[string]any{"flag": true, "level": "low", "n": 99}); err == nil {
		t.Error("int di atas max harus ditolak")
	}
	if _, err := ValidateParams(reg, map[string]any{"flag": true, "level": "low", "n": []int{1}}); err == nil {
		t.Error("int dari slice harus ditolak")
	}
}

func i64p(v int64) *int64 { return &v }

func TestToIntBranches(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want int64
		ok   bool
	}{{int32(7), 7, true}, {int64(9), 9, true}, {float64(3), 3, true}, {float64(3.5), 0, false},
		{json.Number("42"), 42, true}, {"17", 17, true}, {struct{}{}, 0, false}, {nil, 0, false}} {
		got, err := toInt(tc.in)
		if tc.ok && (err != nil || got != tc.want) {
			t.Errorf("toInt(%v) = %d, %v; ingin %d", tc.in, got, err, tc.want)
		}
		if !tc.ok && err == nil {
			t.Errorf("toInt(%v) harus gagal", tc.in)
		}
	}
}

func TestIsEmptyAndGateSubject(t *testing.T) {
	if !isEmpty("") || !isEmpty(nil) || isEmpty("x") || isEmpty(3.5) {
		t.Error("isEmpty salah")
	}
	tool := &registry.Tool{Name: "some_tool", Params: []registry.Param{
		{Name: "a", Type: registry.ParamString},
		{Name: "b", Type: registry.ParamString},
	}}
	if s := gateSubject(tool, map[string]any{"a": "", "b": "val"}); s != "val" {
		t.Errorf("gateSubject = %q, ingin val", s)
	}
	if s := gateSubject(tool, map[string]any{}); s != "some_tool" {
		t.Errorf("gateSubject fallback = %q, ingin some_tool", s)
	}
	// 200 byte + "…" (3 byte UTF-8) = 203.
	if s := gateSubject(tool, map[string]any{"a": strings.Repeat("x", 300)}); len(s) != 203 || !strings.HasSuffix(s, "…") {
		t.Errorf("gateSubject tidak memotong 200+ellipsis: %d", len(s))
	}
}

func TestExecuteAgentOpErrorPath(t *testing.T) {
	g := newTestGateway(t)
	g.SetAgentOps(&errAgentOp{})
	res := g.Execute(context.Background(), "agent_collect",
		map[string]any{"agent_id": "ag_x"}, "conv", nil)
	if res.Status != "error" {
		t.Errorf("status = %s, ingin error", res.Status)
	}
}

type errAgentOp struct{ fakeAgentOp }

func (f *errAgentOp) Op(ctx context.Context, op string, args map[string]any) (*registry.SummarySpec, []registry.ArtifactRef, error) {
	return nil, nil, fmt.Errorf("boom")
}

func TestConversationResultsAndUtility(t *testing.T) {
	registerDiscoverHosts()
	g := newTestGateway(t)
	g.SetContext(ContextProvider{WorkspacePath: t.TempDir()})

	conv, err := g.db.CreateConversation(context.Background(), "cr", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	res := g.Execute(context.Background(), "discover_hosts",
		map[string]any{"targets": "127.0.0.1", "method": "tcp", "probe_port": 1, "timeout_ms": 100},
		conv.ID, nil)
	if res.TaskID == "" {
		t.Fatal("task tidak dibuat")
	}

	results := g.conversationResults(conv.ID)
	if len(results) == 0 {
		t.Fatal("conversationResults kosong")
	}
	if results[0].Tool != "discover_hosts" || results[0].Category == "" {
		t.Errorf("hasil = %+v — category harus terisi dari manifest", results[0])
	}
}

func TestUtilityErrorPath(t *testing.T) {
	g := newTestGateway(t)
	g.SetContext(ContextProvider{WorkspacePath: t.TempDir()})
	registry.Register2(&registry.Tool{
		Name: "cv_fail_util", Kind: registry.KindUtility,
		Params: []registry.Param{},
		Run: func(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
			return registry.Output{}, fmt.Errorf("gagal sengaja")
		},
	})
	res := g.Execute(context.Background(), "cv_fail_util", map[string]any{}, "conv", nil)
	if res.Status != "error" || !strings.Contains(res.Error, "gagal sengaja") {
		t.Errorf("res = %+v, ingin error", res)
	}
}

func TestNopEmitterMethods(t *testing.T) {
	// Metode nopEmitter dipanggil untuk utility — panggil eksplisit agar
	// coverage tidak melaporkan 0 pada stub yang memang tak berisi.
	n := nopEmitter{}
	n.Log("info", "x")
	n.Counter("k", 1)
	n.Progress(1, 2)
	n.Row(registry.Row{})
	nopSink{}.Emit("e", nil)
}

func TestRecordWithNilAudit(t *testing.T) {
	// record harus toleran audit recorder nil (prinsip M-2: audit gagal
	// tidak boleh mematikan jalur eksekusi).
	g := newTestGateway(t)
	g.audit = nil
	g.record(audit.EventToolInvoke, "x", "", audit.Detail{}, audit.OutcomeOk)
}

func TestExpandTaskRefUnknown(t *testing.T) {
	g := newTestGateway(t)
	if _, err := g.expandTaskRefs(context.Background(), "task:t_missing"); err == nil {
		t.Error("task ref ke task tak dikenal harus error")
	}
}
