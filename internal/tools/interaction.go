package tools

// interaction — tool harness untuk kerja bertahap dan klarifikasi.
//
// todo_read / todo_write memberi model daftar kerja yang PERSISTEN per
// percakapan. Tanpa ini, rencana multi-langkah hanya hidup di dalam satu
// giliran: begitu giliran selesai (atau kena iteration cap), urutan
// langkahnya hilang dan model mulai lagi dari nol.
//
// ask_user menanyakan satu keputusan terstruktur ke user dan MEMBLOKIR
// giliran sampai dijawab. Ini menutup celah "model menebak parameter":
// pertanyaan yang tidak bisa dijawab tool adalah pertanyaan yang harus
// dijawab manusia, dan jawabannya masuk ke konteks sebagai tool result
// biasa.
//
// Keduanya utility (sinkron) dan RiskInfo: tidak menyentuh target, tidak
// mengubah apa pun di luar aplikasi. Efek sampingnya (persist todo,
// menunggu user) disediakan gateway lewat Extra — tool tetap tidak
// mengenal store, UI, atau LLM.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"agent1337/internal/registry"
)

const (
	// todoMaxItems membatasi panjang daftar: daftar 500 baris bukan
	// rencana kerja, itu log.
	todoMaxItems = 100
	// todoContentMax panjang satu item.
	todoContentMax = 500
	// todoEchoMax batas JSON daftar yang dikembalikan ke model; di atas
	// ini hanya counter + sampel yang dikirim (model sudah menulisnya
	// sendiri, echo penuh bukan kebutuhan).
	todoEchoMax = 8 << 10

	// askQuestionMax / askHeaderMax / askLabelMax / askDescMax /
	// askPreviewMax membatasi payload pertanyaan supaya kartu UI tetap
	// terbaca dan konteks tidak dibanjiri.
	askQuestionMax = 2000
	askHeaderMax   = 12
	askLabelMax    = 80
	askDescMax     = 300
	askPreviewMax  = 800
	askMinOptions  = 2
	askMaxOptions  = 4
)

// todoSchema adalah fragmen JSON Schema untuk param `todos`.
func todoSchema() map[string]any {
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"content": map[string]any{
					"type":        "string",
					"description": "Imperative description of the step",
				},
				"status": map[string]any{
					"type": "string",
					"enum": []string{registry.TodoPending, registry.TodoInProgress, registry.TodoCompleted},
				},
				"priority": map[string]any{
					"type": "string",
					"enum": []string{registry.TodoHigh, registry.TodoMedium, registry.TodoLow},
				},
			},
			"required": []string{"content", "status", "priority"},
		},
	}
}

// askOptionsSchema adalah fragmen JSON Schema untuk param `options`.
func askOptionsSchema() map[string]any {
	return map[string]any{
		"type": "array",
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"label":       map[string]any{"type": "string", "description": "Short choice label (1-5 words)"},
				"description": map[string]any{"type": "string", "description": "What this choice means / implies"},
				"preview":     map[string]any{"type": "string", "description": "Optional monospace preview (code, config, diagram)"},
			},
			"required": []string{"label", "description"},
		},
	}
}

// TodoRead mengembalikan definisi tool `todo_read`.
func TodoRead() *registry.Tool {
	return &registry.Tool{
		Name:        "todo_read",
		Version:     "1.0.0",
		Category:    "utility",
		Kind:        registry.KindUtility,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		Description: "Read the current task list for this conversation. Use it at the start of a multi-step job (or after a restart) to see what is already planned, in progress, and done before deciding the next step.",
		Run:         runTodoRead,
	}
}

// TodoWrite mengembalikan definisi tool `todo_write`.
func TodoWrite() *registry.Tool {
	return &registry.Tool{
		Name:      "todo_write",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Create or replace the task list for this conversation. Send the FULL list every time — it overwrites the previous one, so keep finished items with status=completed. " +
			"Use it for any job with three or more distinct steps: mark exactly the step you are working on as in_progress, flip it to completed when it is verified, and add steps you discover along the way. " +
			"Do not use it for a single quick action. The list is visible to the user, so keep items short and concrete.",
		Params: []registry.Param{
			{Name: "todos", Type: registry.ParamJSON, Required: true, Schema: todoSchema(),
				Description: "Full task list: [{content, status: pending|in_progress|completed, priority: high|medium|low}]"},
		},
		Run: runTodoWrite,
	}
}

// AskUserTool mengembalikan definisi tool `ask_user`.
func AskUserTool() *registry.Tool {
	return &registry.Tool{
		Name:      "ask_user",
		Version:   "1.0.0",
		Category:  "utility",
		Kind:      registry.KindUtility,
		RiskLevel: registry.RiskInfo,
		InputKind: registry.InputNone,
		Description: "Ask the user a structured question and WAIT for the answer. Use it only when the next step genuinely depends on a decision you cannot derive from the conversation or tool results — a missing target, an ambiguous scope, a choice between two materially different approaches, or permission to widen the work. " +
			"Never use it to ask for confirmation of something you were already told to do, and never use it for facts a tool can find. Prefer a short question with 2-4 concrete options.",
		Params: []registry.Param{
			{Name: "question", Type: registry.ParamString, Required: true,
				Description: "The full question, self-contained and specific"},
			{Name: "header", Type: registry.ParamString, Required: true,
				Description: "Very short label shown as a chip (max 12 characters), e.g. \"Scope\" or \"Approach\""},
			{Name: "options", Type: registry.ParamJSON, Required: true, Schema: askOptionsSchema(),
				Description: "2-4 choices: [{label, description, preview?}]. The user may still type a free-form answer"},
			{Name: "multi_select", Type: registry.ParamBool, Required: false, Default: false,
				Description: "Allow selecting more than one option"},
		},
		Run: runAskUser,
	}
}

// ---------------------------------------------------------------------------
// todo_read
// ---------------------------------------------------------------------------

func runTodoRead(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	list, err := todoList(in)
	if err != nil {
		return registry.Output{}, err
	}
	if len(list) == 0 {
		return registry.Output{Summary: registry.SummarySpec{
			Tool:   "todo_read",
			Status: "ok",
			Notes:  []string{"no task list yet for this conversation — create one with todo_write if the job has three or more steps"},
		}}, nil
	}
	summary := registry.SummarySpec{
		Tool:     "todo_read",
		Status:   "ok",
		Counters: todoCounters(list),
		Samples:  todoSamples(list, 20),
	}
	if b, err := json.Marshal(list); err == nil && len(b) <= todoEchoMax {
		summary.Notes = []string{string(b)}
	}
	return registry.Output{Summary: summary}, nil
}

// ---------------------------------------------------------------------------
// todo_write
// ---------------------------------------------------------------------------

func runTodoWrite(_ context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	list, err := parseTodoItems(in.Params["todos"])
	if err != nil {
		return registry.Output{}, err
	}
	if err := todoSave(in, list); err != nil {
		return registry.Output{}, err
	}
	summary := registry.SummarySpec{
		Tool:     "todo_write",
		Status:   "ok",
		Counters: todoCounters(list),
		Samples:  todoSamples(list, 20),
	}
	if b, err := json.Marshal(list); err == nil && len(b) <= todoEchoMax {
		summary.Notes = []string{string(b)}
	}
	return registry.Output{Summary: summary}, nil
}

// parseTodoItems menerima nilai JSON apa pun dari decoder ([]any /
// map[string]any) maupun pemanggil Go langsung ([]registry.TodoItem).
// Normalisasi lewat JSON membuat kedua bentuk itu satu jalur.
func parseTodoItems(raw any) ([]registry.TodoItem, error) {
	if raw == nil {
		return nil, errors.New("todos wajib diisi")
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("todos bukan JSON yang valid: %w", err)
	}
	var list []registry.TodoItem
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, errors.New("todos harus berupa array objek {content, status, priority}")
	}
	if len(list) == 0 {
		// Daftar kosong sah: menghapus rencana yang sudah tidak relevan.
		return nil, nil
	}
	if len(list) > todoMaxItems {
		return nil, fmt.Errorf("todos maksimal %d item (dikirim %d) — ringkas rencananya", todoMaxItems, len(list))
	}
	for i := range list {
		it := &list[i]
		it.Content = strings.TrimSpace(it.Content)
		if it.Content == "" {
			return nil, fmt.Errorf("todos[%d].content kosong", i)
		}
		if len([]rune(it.Content)) > todoContentMax {
			return nil, fmt.Errorf("todos[%d].content melebihi %d karakter — ringkas jadi satu langkah", i, todoContentMax)
		}
		switch it.Status {
		case registry.TodoPending, registry.TodoInProgress, registry.TodoCompleted:
		default:
			return nil, fmt.Errorf("todos[%d].status %q tidak dikenal (pending|in_progress|completed)", i, it.Status)
		}
		switch it.Priority {
		case "":
			it.Priority = registry.TodoMedium
		case registry.TodoHigh, registry.TodoMedium, registry.TodoLow:
		default:
			return nil, fmt.Errorf("todos[%d].priority %q tidak dikenal (high|medium|low)", i, it.Priority)
		}
	}
	return list, nil
}

func todoCounters(list []registry.TodoItem) map[string]int64 {
	c := map[string]int64{"total": int64(len(list))}
	for _, it := range list {
		c[it.Status]++
	}
	return c
}

// todoSamples mengutamakan item yang belum selesai: yang completed
// terakhir yang dipotong, bukan pekerjaan yang masih berjalan.
func todoSamples(list []registry.TodoItem, max int) []string {
	var open, done []string
	for _, it := range list {
		line := fmt.Sprintf("[%s] %s (%s)", it.Status, it.Content, it.Priority)
		if it.Status == registry.TodoCompleted {
			done = append(done, line)
		} else {
			open = append(open, line)
		}
	}
	out := append(open, done...)
	if len(out) > max {
		out = out[:max]
	}
	return out
}

func todoList(in registry.Input) ([]registry.TodoItem, error) {
	if in.Extra == nil {
		return nil, nil
	}
	fn, _ := in.Extra["todo_list"].(registry.TodoListFunc)
	if fn == nil {
		return nil, nil
	}
	return fn()
}

func todoSave(in registry.Input, list []registry.TodoItem) error {
	if in.Extra == nil {
		return errors.New("todo_write tidak tersedia di luar percakapan")
	}
	fn, _ := in.Extra["todo_save"].(registry.TodoSaveFunc)
	if fn == nil {
		return errors.New("todo_write tidak tersedia di luar percakapan")
	}
	return fn(list)
}

// ---------------------------------------------------------------------------
// ask_user
// ---------------------------------------------------------------------------

func runAskUser(ctx context.Context, in registry.Input, _ registry.Emitter) (registry.Output, error) {
	question := strings.TrimSpace(rawStringParam(in.Params, "question"))
	if question == "" {
		return registry.Output{}, errors.New("question wajib diisi")
	}
	if len([]rune(question)) > askQuestionMax {
		return registry.Output{}, fmt.Errorf("question melebihi %d karakter", askQuestionMax)
	}
	header := strings.TrimSpace(rawStringParam(in.Params, "header"))
	if header == "" {
		return registry.Output{}, errors.New("header wajib diisi")
	}
	if len([]rune(header)) > askHeaderMax {
		return registry.Output{}, fmt.Errorf("header maksimal %d karakter (dikirim %d)", askHeaderMax, len([]rune(header)))
	}
	options, err := parseAskOptions(in.Params["options"])
	if err != nil {
		return registry.Output{}, err
	}
	multi, _ := in.Params["multi_select"].(bool)

	ask := askFunc(in)
	if ask == nil {
		return registry.Output{}, errors.New("ask_user tidak tersedia: tidak ada giliran interaktif untuk menampilkan pertanyaan")
	}

	res, err := ask(ctx, registry.AskRequest{
		Question:    question,
		Header:      header,
		Options:     options,
		MultiSelect: multi,
	})
	if err != nil {
		return registry.Output{}, err
	}

	summary := registry.SummarySpec{
		Tool:   "ask_user",
		Status: "ok",
		Fields: map[string]any{"header": header},
	}
	switch {
	case res.Declined:
		summary.Status = "declined"
		summary.Notes = []string{"the user dismissed the question without answering — do not repeat it; continue with the best available option and say what you assumed"}
	case res.TimedOut:
		summary.Status = "timeout"
		summary.Notes = []string{"no answer arrived before the timeout — continue with the best available option and say what you assumed"}
	default:
		answers := sanitizeAnswers(res.Answers)
		if len(answers) == 0 {
			summary.Status = "declined"
			summary.Notes = []string{"the user submitted an empty answer — continue with the best available option and say what you assumed"}
			break
		}
		summary.Fields["answers"] = answers
		summary.Samples = answers
	}
	return registry.Output{Summary: summary}, nil
}

// parseAskOptions menerima []any (JSON) atau []registry.AskOption (Go).
func parseAskOptions(raw any) ([]registry.AskOption, error) {
	if raw == nil {
		return nil, errors.New("options wajib diisi")
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("options bukan JSON yang valid: %w", err)
	}
	var opts []registry.AskOption
	if err := json.Unmarshal(b, &opts); err != nil {
		return nil, errors.New("options harus berupa array objek {label, description, preview?}")
	}
	if len(opts) < askMinOptions || len(opts) > askMaxOptions {
		return nil, fmt.Errorf("options harus berisi %d-%d pilihan (dikirim %d)", askMinOptions, askMaxOptions, len(opts))
	}
	seen := make(map[string]bool, len(opts))
	for i := range opts {
		o := &opts[i]
		o.Label = strings.TrimSpace(o.Label)
		if o.Label == "" {
			return nil, fmt.Errorf("options[%d].label kosong", i)
		}
		if len([]rune(o.Label)) > askLabelMax {
			return nil, fmt.Errorf("options[%d].label melebihi %d karakter", i, askLabelMax)
		}
		key := strings.ToLower(o.Label)
		if seen[key] {
			return nil, fmt.Errorf("options[%d].label duplikat: %q", i, o.Label)
		}
		seen[key] = true
		o.Description = strings.TrimSpace(o.Description)
		if len([]rune(o.Description)) > askDescMax {
			o.Description = truncateStr(o.Description, askDescMax)
		}
		if len([]rune(o.Preview)) > askPreviewMax {
			o.Preview = truncateStr(o.Preview, askPreviewMax)
		}
	}
	return opts, nil
}

// sanitizeAnswers membuang jawaban kosong dan membatasi panjangnya —
// jawaban user masuk konteks model, jadi ia harus berbatas.
func sanitizeAnswers(in []string) []string {
	out := make([]string, 0, len(in))
	for _, a := range in {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		out = append(out, truncateStr(a, 1000))
	}
	return out
}

func askFunc(in registry.Input) registry.AskFunc {
	if in.Extra == nil {
		return nil
	}
	fn, _ := in.Extra["ask_user"].(registry.AskFunc)
	return fn
}

func rawStringParam(params map[string]any, key string) string {
	v, _ := params[key].(string)
	return v
}
