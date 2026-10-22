package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// interactionExtra membangun Extra seperti yang disuntikkan gateway:
// closure todo_list/todo_save di atas slice lokal, plus ask_user palsu.
type interactionState struct {
	items []registry.TodoItem
	asks  []registry.AskRequest
}

func (s *interactionState) extra(ask registry.AskFunc) map[string]any {
	extra := map[string]any{
		"todo_list": registry.TodoListFunc(func() ([]registry.TodoItem, error) {
			return append([]registry.TodoItem(nil), s.items...), nil
		}),
		"todo_save": registry.TodoSaveFunc(func(items []registry.TodoItem) error {
			s.items = append([]registry.TodoItem(nil), items...)
			return nil
		}),
	}
	if ask != nil {
		extra["ask_user"] = ask
	}
	return extra
}

func TestTodoWriteThenRead(t *testing.T) {
	st := &interactionState{}
	extra := st.extra(nil)

	out, err := TodoWrite().Run(context.Background(), registry.Input{
		Params: map[string]any{"todos": []any{
			map[string]any{"content": "Enumerate live hosts", "status": "completed", "priority": "high"},
			map[string]any{"content": "Scan top 1000 ports", "status": "in_progress", "priority": "high"},
			map[string]any{"content": "Probe HTTP", "status": "pending", "priority": "medium"},
		}},
		Extra: extra,
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("todo_write: %v", err)
	}
	if got := out.Summary.Counters["total"]; got != 3 {
		t.Fatalf("total = %d, ingin 3", got)
	}
	if got := out.Summary.Counters["in_progress"]; got != 1 {
		t.Fatalf("in_progress = %d, ingin 1", got)
	}
	if len(st.items) != 3 {
		t.Fatalf("tersimpan %d item, ingin 3", len(st.items))
	}
	// Urutan sampel: yang belum selesai dulu.
	if !strings.Contains(out.Summary.Samples[0], "in_progress") {
		t.Fatalf("sampel pertama harus item in_progress, dapat %q", out.Summary.Samples[0])
	}

	read, err := TodoRead().Run(context.Background(), registry.Input{Extra: extra}, nopEmitter{})
	if err != nil {
		t.Fatalf("todo_read: %v", err)
	}
	if got := read.Summary.Counters["pending"]; got != 1 {
		t.Fatalf("pending = %d, ingin 1", got)
	}
	if len(read.Summary.Notes) == 0 || !strings.Contains(read.Summary.Notes[0], "Scan top 1000 ports") {
		t.Fatalf("note tidak memuat item tersimpan: %v", read.Summary.Notes)
	}
}

func TestTodoReadEmpty(t *testing.T) {
	st := &interactionState{}
	out, err := TodoRead().Run(context.Background(), registry.Input{Extra: st.extra(nil)}, nopEmitter{})
	if err != nil {
		t.Fatalf("todo_read: %v", err)
	}
	if len(out.Summary.Notes) == 0 || !strings.Contains(out.Summary.Notes[0], "no task list") {
		t.Fatalf("notes = %v", out.Summary.Notes)
	}
}

func TestTodoWriteClearsWithEmptyList(t *testing.T) {
	st := &interactionState{items: []registry.TodoItem{{Content: "x", Status: "pending", Priority: "low"}}}
	out, err := TodoWrite().Run(context.Background(), registry.Input{
		Params: map[string]any{"todos": []any{}},
		Extra:  st.extra(nil),
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("todo_write: %v", err)
	}
	if len(st.items) != 0 {
		t.Fatalf("daftar kosong harus mengosongkan, dapat %v", st.items)
	}
	if out.Summary.Counters["total"] != 0 {
		t.Fatalf("total = %d", out.Summary.Counters["total"])
	}
}

func TestTodoWriteValidation(t *testing.T) {
	cases := []struct {
		name string
		raw  any
		want string
	}{
		{"bukan array", map[string]any{"content": "x"}, "array objek"},
		{"content kosong", []any{map[string]any{"content": "  ", "status": "pending", "priority": "high"}}, "content kosong"},
		{"status asing", []any{map[string]any{"content": "x", "status": "blocked", "priority": "high"}}, "status"},
		{"prioritas asing", []any{map[string]any{"content": "x", "status": "pending", "priority": "urgent"}}, "priority"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &interactionState{}
			_, err := TodoWrite().Run(context.Background(), registry.Input{
				Params: map[string]any{"todos": tc.raw}, Extra: st.extra(nil),
			}, nopEmitter{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, ingin memuat %q", err, tc.want)
			}
			if len(st.items) != 0 {
				t.Fatalf("validasi gagal tidak boleh menyimpan apa pun, dapat %v", st.items)
			}
		})
	}
}

func TestTodoWriteDefaultsPriority(t *testing.T) {
	st := &interactionState{}
	if _, err := TodoWrite().Run(context.Background(), registry.Input{
		Params: map[string]any{"todos": []any{
			map[string]any{"content": "step", "status": "pending"},
		}},
		Extra: st.extra(nil),
	}, nopEmitter{}); err != nil {
		t.Fatalf("todo_write: %v", err)
	}
	if st.items[0].Priority != registry.TodoMedium {
		t.Fatalf("priority default = %q, ingin medium", st.items[0].Priority)
	}
}

func TestTodoWriteWithoutConversation(t *testing.T) {
	_, err := TodoWrite().Run(context.Background(), registry.Input{
		Params: map[string]any{"todos": []any{
			map[string]any{"content": "x", "status": "pending", "priority": "low"},
		}},
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak tersedia") {
		t.Fatalf("err = %v, ingin 'tidak tersedia'", err)
	}
}

func TestAskUserReturnsAnswer(t *testing.T) {
	st := &interactionState{}
	var got registry.AskRequest
	ask := registry.AskFunc(func(_ context.Context, req registry.AskRequest) (registry.AskResult, error) {
		got = req
		return registry.AskResult{Answers: []string{"Internal range"}}, nil
	})
	out, err := AskUserTool().Run(context.Background(), registry.Input{
		Params: map[string]any{
			"question": "Which range should I scan?",
			"header":   "Scope",
			"options": []any{
				map[string]any{"label": "Internal range", "description": "192.168.0.0/16"},
				map[string]any{"label": "DMZ only", "description": "Just the exposed hosts"},
			},
		},
		Extra: st.extra(ask),
	}, nopEmitter{})
	if err != nil {
		t.Fatalf("ask_user: %v", err)
	}
	if got.Header != "Scope" || got.Question == "" || len(got.Options) != 2 {
		t.Fatalf("request tidak diteruskan utuh: %+v", got)
	}
	if out.Summary.Status != "ok" {
		t.Fatalf("status = %q", out.Summary.Status)
	}
	answers, _ := out.Summary.Fields["answers"].([]string)
	if len(answers) != 1 || answers[0] != "Internal range" {
		t.Fatalf("answers = %v", out.Summary.Fields["answers"])
	}
}

func TestAskUserDeclinedAndTimeout(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result registry.AskResult
		want   string
	}{
		{"declined", registry.AskResult{Declined: true}, "declined"},
		{"timeout", registry.AskResult{TimedOut: true}, "timeout"},
		{"empty", registry.AskResult{Answers: []string{"   "}}, "declined"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &interactionState{}
			ask := registry.AskFunc(func(context.Context, registry.AskRequest) (registry.AskResult, error) {
				return tc.result, nil
			})
			out, err := AskUserTool().Run(context.Background(), registry.Input{
				Params: map[string]any{
					"question": "Pick one",
					"header":   "Choice",
					"options": []any{
						map[string]any{"label": "A", "description": "a"},
						map[string]any{"label": "B", "description": "b"},
					},
				},
				Extra: st.extra(ask),
			}, nopEmitter{})
			if err != nil {
				t.Fatalf("ask_user: %v", err)
			}
			if out.Summary.Status != tc.want {
				t.Fatalf("status = %q, ingin %q", out.Summary.Status, tc.want)
			}
			if len(out.Summary.Notes) == 0 || !strings.Contains(out.Summary.Notes[0], "assum") {
				t.Fatalf("notes harus mengarahkan model lanjut dengan asumsi: %v", out.Summary.Notes)
			}
		})
	}
}

func TestAskUserValidation(t *testing.T) {
	ask := registry.AskFunc(func(context.Context, registry.AskRequest) (registry.AskResult, error) {
		t.Fatal("ask tidak boleh dipanggil saat validasi gagal")
		return registry.AskResult{}, nil
	})
	base := func() map[string]any {
		return map[string]any{
			"question": "Q?",
			"header":   "Hdr",
			"options": []any{
				map[string]any{"label": "A", "description": "a"},
				map[string]any{"label": "B", "description": "b"},
			},
		}
	}
	cases := []struct {
		name string
		mut  func(map[string]any)
		want string
	}{
		{"header terlalu panjang", func(m map[string]any) { m["header"] = "TwelveChars!!" }, "header maksimal"},
		{"satu opsi", func(m map[string]any) {
			m["options"] = []any{map[string]any{"label": "A", "description": "a"}}
		}, "2-4 pilihan"},
		{"lima opsi", func(m map[string]any) {
			m["options"] = []any{
				map[string]any{"label": "A"}, map[string]any{"label": "B"},
				map[string]any{"label": "C"}, map[string]any{"label": "D"},
				map[string]any{"label": "E"},
			}
		}, "2-4 pilihan"},
		{"label duplikat", func(m map[string]any) {
			m["options"] = []any{
				map[string]any{"label": "Same"}, map[string]any{"label": "same"},
			}
		}, "duplikat"},
		{"label kosong", func(m map[string]any) {
			m["options"] = []any{
				map[string]any{"label": " "}, map[string]any{"label": "B"},
			}
		}, "label kosong"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			params := base()
			tc.mut(params)
			st := &interactionState{}
			_, err := AskUserTool().Run(context.Background(), registry.Input{
				Params: params, Extra: st.extra(ask),
			}, nopEmitter{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, ingin memuat %q", err, tc.want)
			}
		})
	}
}

func TestAskUserUnavailable(t *testing.T) {
	_, err := AskUserTool().Run(context.Background(), registry.Input{
		Params: map[string]any{
			"question": "Q?",
			"header":   "Hdr",
			"options": []any{
				map[string]any{"label": "A"}, map[string]any{"label": "B"},
			},
		},
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "tidak tersedia") {
		t.Fatalf("err = %v, ingin 'tidak tersedia'", err)
	}
}

func TestAskUserPropagatesError(t *testing.T) {
	st := &interactionState{}
	ask := registry.AskFunc(func(context.Context, registry.AskRequest) (registry.AskResult, error) {
		return registry.AskResult{}, errors.New("giliran dihentikan")
	})
	_, err := AskUserTool().Run(context.Background(), registry.Input{
		Params: map[string]any{
			"question": "Q?",
			"header":   "Hdr",
			"options": []any{
				map[string]any{"label": "A"}, map[string]any{"label": "B"},
			},
		},
		Extra: st.extra(ask),
	}, nopEmitter{})
	if err == nil || !strings.Contains(err.Error(), "dihentikan") {
		t.Fatalf("err = %v", err)
	}
}
