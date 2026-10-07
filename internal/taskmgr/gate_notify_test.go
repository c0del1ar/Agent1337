package taskmgr

// Notifier resolusi gate: setiap task ber-gate yang selesai diputuskan
// wajib dilaporkan ke runtime agent — approve (setelah task berjalan
// sampai terminal), deny, cancel-while-pending, dan cancel-queued.
// Inilah pemicu giliran lanjutan; tanpa ini percakapan mati sebagai
// "menunggu persetujuan" setelah user memutuskan (bug gate lama).

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"agent1337/internal/registry"
)

// notifyTool membuat tool runnable dengan nama unik (Register panic
// untuk duplicate, dan test binary bisa dijalankan >1 kali).
func notifyTool() *registry.Tool {
	tool := &registry.Tool{
		Name:    fmt.Sprintf("gate_notify_%d", fakeToolSeq.Add(1)),
		Version: "0.1.0", Kind: registry.KindUtility, Params: []registry.Param{},
		Run: func(_ context.Context, _ registry.Input, _ registry.Emitter) (registry.Output, error) {
			return registry.Output{Summary: registry.SummarySpec{Status: "ok", Samples: []string{"ran"}}}, nil
		},
	}
	registry.Register(tool)
	return tool
}

func collectResolutions(m *Manager) func() []GateResolution {
	var mu sync.Mutex
	var got []GateResolution
	m.SetGateNotifier(func(gr GateResolution) {
		mu.Lock()
		got = append(got, gr)
		mu.Unlock()
	})
	return func() []GateResolution {
		mu.Lock()
		defer mu.Unlock()
		return append([]GateResolution(nil), got...)
	}
}

func waitForResolutions(t *testing.T, fn func() []GateResolution, n int, msg string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(fn()) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestGateResolutionNotifier(t *testing.T) {
	t.Run("approved task notifies after terminal", func(t *testing.T) {
		m, db := newTestManager(t)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		m.Start(ctx)
		resolutions := collectResolutions(m)

		conv, err := db.CreateConversation(context.Background(), "", "")
		if err != nil {
			t.Fatalf("CreateConversation: %v", err)
		}
		tool := notifyTool()
		task, err := m.SubmitPending(tool, nil, conv.ID, gateVerdict())
		if err != nil {
			t.Fatalf("SubmitPending: %v", err)
		}
		if err := m.Approve(task.ID); err != nil {
			t.Fatalf("Approve: %v", err)
		}
		waitForResolutions(t, resolutions, 1, "notifier tidak dipanggil setelah approve+finalize")

		gr := resolutions()[0]
		if !gr.Approved || gr.TaskID != task.ID || gr.ConvID != conv.ID || gr.Tool != tool.Name || gr.Reason != "" {
			t.Fatalf("resolusi = %+v, ingin approved lengkap", gr)
		}
	})

	t.Run("denied task notifies with reason", func(t *testing.T) {
		m, db := newTestManager(t)
		resolutions := collectResolutions(m)

		conv, err := db.CreateConversation(context.Background(), "", "")
		if err != nil {
			t.Fatalf("CreateConversation: %v", err)
		}
		task, err := m.SubmitPending(notifyTool(), nil, conv.ID, gateVerdict())
		if err != nil {
			t.Fatalf("SubmitPending: %v", err)
		}
		if err := m.Deny(task.ID, "user menolak"); err != nil {
			t.Fatalf("Deny: %v", err)
		}
		waitForResolutions(t, resolutions, 1, "notifier tidak dipanggil setelah deny")

		gr := resolutions()[0]
		if gr.Approved || gr.TaskID != task.ID || gr.Reason != "user menolak" {
			t.Fatalf("resolusi = %+v, ingin denied dengan alasan", gr)
		}
	})

	t.Run("cancel while pending notifies", func(t *testing.T) {
		m, db := newTestManager(t)
		resolutions := collectResolutions(m)

		conv, err := db.CreateConversation(context.Background(), "", "")
		if err != nil {
			t.Fatalf("CreateConversation: %v", err)
		}
		task, err := m.SubmitPending(notifyTool(), nil, conv.ID, gateVerdict())
		if err != nil {
			t.Fatalf("SubmitPending: %v", err)
		}
		if err := m.Cancel(task.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		waitForResolutions(t, resolutions, 1, "notifier tidak dipanggil setelah cancel pending")

		gr := resolutions()[0]
		if gr.Approved || gr.Reason != "canceled_by_user" {
			t.Fatalf("resolusi = %+v, ingin canceled_by_user", gr)
		}
	})

	t.Run("plain task without gate does not notify", func(t *testing.T) {
		m, db := newTestManager(t)
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		m.Start(ctx)
		resolutions := collectResolutions(m)

		conv, err := db.CreateConversation(context.Background(), "", "")
		if err != nil {
			t.Fatalf("CreateConversation: %v", err)
		}
		tool := notifyTool()
		if _, err := m.Submit(tool, nil, conv.ID); err != nil {
			t.Fatalf("Submit: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
		if got := resolutions(); len(got) != 0 {
			t.Fatalf("task tanpa gate menotifikasi: %+v", got)
		}
	})
}
