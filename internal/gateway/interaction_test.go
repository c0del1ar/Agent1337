package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/registry"
	"agent1337/internal/tools"
)

// registerInteractionTools mendaftarkan ketiga tool harness sekali saja —
// registry.Register panic pada duplikat, dan test lain di paket ini juga
// memakai registry global.
var interactionOnce sync.Once

func registerInteractionTools() {
	interactionOnce.Do(func() {
		registry.Register(tools.TodoRead())
		registry.Register(tools.TodoWrite())
		registry.Register(tools.AskUserTool())
	})
}

// fakeInteraction merekam panggilan todo/ask dari tool.
type fakeInteraction struct {
	todos map[string][]registry.TodoItem
	asks  []registry.AskRequest
	reply registry.AskResult
	err   error
}

func (f *fakeInteraction) TodoList(convID string) ([]registry.TodoItem, error) {
	return f.todos[convID], nil
}

func (f *fakeInteraction) TodoSave(convID string, items []registry.TodoItem) error {
	if f.todos == nil {
		f.todos = map[string][]registry.TodoItem{}
	}
	f.todos[convID] = items
	return nil
}

func (f *fakeInteraction) AskUser(_ context.Context, req registry.AskRequest) (registry.AskResult, error) {
	f.asks = append(f.asks, req)
	return f.reply, f.err
}

// TestValidateParamsJSON: nilai JSON terstruktur lolos apa adanya, dan
// string berisi JSON di-decode (provider kadang mengirim array sebagai
// string).
func TestValidateParamsJSON(t *testing.T) {
	min, max := int64(1), int64(2)
	tool := &registry.Tool{
		Name: "json_tool", Kind: registry.KindUtility, RiskLevel: registry.RiskInfo,
		Params: []registry.Param{
			{Name: "list", Type: registry.ParamJSON, Required: true},
			{Name: "opt", Type: registry.ParamJSON, Min: &min, Max: &max},
		},
	}

	got, err := ValidateParams(tool, map[string]any{
		"list": []any{map[string]any{"a": 1.0}},
	})
	if err != nil {
		t.Fatalf("ValidateParams: %v", err)
	}
	arr, ok := got["list"].([]any)
	if !ok || len(arr) != 1 {
		t.Fatalf("list = %#v, ingin array satu elemen", got["list"])
	}

	// String JSON (bentuk yang sering dikirim model) harus di-decode.
	got, err = ValidateParams(tool, map[string]any{"list": `[{"a":1}]`})
	if err != nil {
		t.Fatalf("ValidateParams string JSON: %v", err)
	}
	if arr, ok := got["list"].([]any); !ok || len(arr) != 1 {
		t.Fatalf("string JSON tidak di-decode: %#v", got["list"])
	}

	// String rusak ditolak dengan pesan yang menyebut param-nya.
	if _, err := ValidateParams(tool, map[string]any{"list": `[{`}); err == nil ||
		!strings.Contains(err.Error(), "JSON yang valid") {
		t.Fatalf("err = %v, ingin 'JSON yang valid'", err)
	}

	// Required kosong ditolak.
	if _, err := ValidateParams(tool, map[string]any{"list": "   "}); err == nil ||
		!strings.Contains(err.Error(), "wajib") {
		t.Fatalf("err = %v, ingin 'wajib'", err)
	}
}

// TestUtilityExtraInjectsInteraction memastikan gateway menyuntikkan
// closure yang SUDAH terikat percakapan — tool tidak pernah memilih
// conversation sendiri.
func TestUtilityExtraInjectsInteraction(t *testing.T) {
	g := newTestGateway(t)
	fi := &fakeInteraction{}
	g.SetInteraction(fi)

	extra := g.utilityExtra("c_1")
	save, ok := extra["todo_save"].(registry.TodoSaveFunc)
	if !ok {
		t.Fatal("todo_save tidak disuntikkan")
	}
	if err := save([]registry.TodoItem{{Content: "x", Status: "pending", Priority: "low"}}); err != nil {
		t.Fatalf("todo_save: %v", err)
	}
	if len(fi.todos["c_1"]) != 1 {
		t.Fatalf("todo tidak tersimpan untuk c_1: %+v", fi.todos)
	}

	ask, ok := extra["ask_user"].(registry.AskFunc)
	if !ok {
		t.Fatal("ask_user tidak disuntikkan")
	}
	fi.reply = registry.AskResult{Answers: []string{"yes"}}
	res, err := ask(context.Background(), registry.AskRequest{Question: "Q?"})
	if err != nil {
		t.Fatalf("ask_user: %v", err)
	}
	if len(res.Answers) != 1 {
		t.Fatalf("res = %+v", res)
	}
	// convID diisi gateway, bukan model.
	if len(fi.asks) != 1 || fi.asks[0].ConvID != "c_1" {
		t.Fatalf("asks = %+v", fi.asks)
	}

	// Tanpa percakapan, tidak ada closure: tool menolak, bukan diam-diam
	// menulis ke conversation kosong.
	anon := g.utilityExtra("")
	if _, exists := anon["todo_save"]; exists {
		t.Fatal("todo_save tidak boleh ada tanpa convID")
	}
}

// TestAskUserManifest: ask_user RiskInfo/utility, jadi plan mode tidak
// menolaknya — merencanakan memang butuh bertanya.
func TestAskUserManifest(t *testing.T) {
	registerInteractionTools()
	tool, ok := registry.Get("ask_user")
	if !ok {
		t.Fatal("ask_user tidak terdaftar")
	}
	if tool.RiskLevel != registry.RiskInfo {
		t.Fatalf("ask_user risk = %s, ingin info", tool.RiskLevel)
	}
	if tool.Kind != registry.KindUtility {
		t.Fatalf("ask_user kind = %s, ingin utility", tool.Kind)
	}
}

// TestTodoToolManifests memastikan kedua tool todo tetap utility/info
// dan todo_write memakai param JSON dengan schema array.
func TestTodoToolManifests(t *testing.T) {
	registerInteractionTools()
	for _, name := range []string{"todo_read", "todo_write"} {
		tool, ok := registry.Get(name)
		if !ok {
			t.Fatalf("%s tidak terdaftar", name)
		}
		if tool.Kind != registry.KindUtility || tool.RiskLevel != registry.RiskInfo {
			t.Fatalf("%s kind/risk = %s/%s", name, tool.Kind, tool.RiskLevel)
		}
	}
	w, ok := registry.Get("todo_write")
	if !ok {
		t.Fatal("todo_write tidak terdaftar")
	}
	p, ok := w.ParamByName("todos")
	if !ok || p.Type != registry.ParamJSON {
		t.Fatalf("todo_write.todos = %+v", p)
	}
	if p.Schema["type"] != "array" {
		t.Fatalf("schema todos = %v", p.Schema)
	}
}

// TestAskUserEndToEnd lewat gateway: pertanyaan sampai ke implementasi
// dan jawabannya kembali sebagai summary.
func TestAskUserEndToEnd(t *testing.T) {
	registerInteractionTools()
	g := newTestGateway(t)
	fi := &fakeInteraction{reply: registry.AskResult{Answers: []string{"DMZ only"}}}
	g.SetInteraction(fi)

	res := g.Execute(context.Background(), "ask_user", map[string]any{
		"question": "Which scope?",
		"header":   "Scope",
		"options": []any{
			map[string]any{"label": "Internal", "description": "everything"},
			map[string]any{"label": "DMZ only", "description": "exposed hosts"},
		},
	}, "c_e2e", nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("res = %+v", res)
	}
	answers, _ := res.Summary.Fields["answers"].([]string)
	if len(answers) != 1 || answers[0] != "DMZ only" {
		t.Fatalf("answers = %v", res.Summary.Fields["answers"])
	}
	if len(fi.asks) != 1 || fi.asks[0].ConvID != "c_e2e" {
		t.Fatalf("asks = %+v", fi.asks)
	}
}

// TestAskUserErrorSurfaces: implementasi yang menolak (mis. dipanggil
// worker) menjadi error tool yang bisa dibaca model.
func TestAskUserErrorSurfaces(t *testing.T) {
	registerInteractionTools()
	g := newTestGateway(t)
	g.SetInteraction(&fakeInteraction{err: errors.New("sub-agent tidak bisa bertanya")})

	res := g.Execute(context.Background(), "ask_user", map[string]any{
		"question": "Q?",
		"header":   "Hdr",
		"options": []any{
			map[string]any{"label": "A"}, map[string]any{"label": "B"},
		},
	}, "c_err", nil)
	if res.Status != "error" || !strings.Contains(res.Error, "sub-agent") {
		t.Fatalf("res = %+v", res)
	}
}

// TestAskUserRejectsUnknownParam: jalur validasi yang sama seperti tool
// lain — model tidak bisa menyelipkan field.
func TestAskUserRejectsUnknownParam(t *testing.T) {
	registerInteractionTools()
	g := newTestGateway(t)
	g.SetInteraction(&fakeInteraction{})
	res := g.Execute(context.Background(), "ask_user", map[string]any{
		"question": "Q?",
		"header":   "Hdr",
		"options": []any{
			map[string]any{"label": "A"}, map[string]any{"label": "B"},
		},
		"conv_id": "c_other",
	}, "c_val", nil)
	if res.Status != "rejected" || !strings.Contains(res.Error, "tidak dikenal") {
		t.Fatalf("res = %+v", res)
	}
}

// TestTodoWriteThroughGateway memastikan daftar yang dikirim model
// (JSON decode) sampai utuh ke implementasi.
func TestTodoWriteThroughGateway(t *testing.T) {
	registerInteractionTools()
	g := newTestGateway(t)
	fi := &fakeInteraction{}
	g.SetInteraction(fi)

	res := g.Execute(context.Background(), "todo_write", map[string]any{
		"todos": []any{
			map[string]any{"content": "step one", "status": "in_progress", "priority": "high"},
			map[string]any{"content": "step two", "status": "pending", "priority": "low"},
		},
	}, "c_todo", nil)
	if res.Status != "ok" || res.Summary == nil {
		t.Fatalf("res = %+v", res)
	}
	list := fi.todos["c_todo"]
	if len(list) != 2 || list[0].Content != "step one" || list[1].Priority != "low" {
		t.Fatalf("todos = %+v", list)
	}
	if res.Summary.Counters["in_progress"] != 1 {
		t.Fatalf("counters = %v", res.Summary.Counters)
	}
}

// TestTodoWriteModelStringJSON: bentuk argumen yang dikirim provider
// sebagai string JSON juga berfungsi end-to-end.
func TestTodoWriteModelStringJSON(t *testing.T) {
	registerInteractionTools()
	g := newTestGateway(t)
	fi := &fakeInteraction{}
	g.SetInteraction(fi)

	raw, _ := json.Marshal([]map[string]any{
		{"content": "from string", "status": "pending", "priority": "medium"},
	})
	res := g.Execute(context.Background(), "todo_write", map[string]any{"todos": string(raw)}, "c_str", nil)
	if res.Status != "ok" {
		t.Fatalf("res = %+v", res)
	}
	if len(fi.todos["c_str"]) != 1 {
		t.Fatalf("todos = %+v", fi.todos["c_str"])
	}
}

// TestRootsFor: root proyek lebih dulu, workspace utama selalu ikut;
// percakapan umum hanya memakai workspace.
func TestRootsFor(t *testing.T) {
	dir := t.TempDir()
	g := newTestGateway(t)
	g.SetContext(ContextProvider{
		WorkspacePath: dir,
		ProjectRoot: func(convID string) (string, bool) {
			if convID == "c_proj" {
				return "/tmp/project", true
			}
			return "", false
		},
	})

	roots := g.RootsFor("c_proj")
	if len(roots) != 2 || roots[0] != "/tmp/project" || roots[1] != dir {
		t.Fatalf("roots = %v, ingin [proyek workspace]", roots)
	}
	if roots := g.RootsFor("c_general"); len(roots) != 1 || roots[0] != dir {
		t.Fatalf("roots percakapan umum = %v", roots)
	}
	if roots := g.RootsFor(""); len(roots) != 1 {
		t.Fatalf("roots tanpa conv = %v", roots)
	}
}

// TestUtilityExtraInjectsSkillRoots: skill_load menerima root dari
// gateway, bukan dari parameter model.
func TestUtilityExtraInjectsSkillRoots(t *testing.T) {
	dir := t.TempDir()
	g := newTestGateway(t)
	g.SetContext(ContextProvider{WorkspacePath: dir})

	extra := g.utilityExtra("c_1")
	roots, ok := extra["skill_roots"].([]string)
	if !ok || len(roots) != 1 || roots[0] != dir {
		t.Fatalf("skill_roots = %#v", extra["skill_roots"])
	}
}
