package taskmgr

// Siklus hidup confirmation gate (PLAN/11 §2.2). Inilah satu-satunya hal yang
// mencegah tool BERISIKO TINGGI berjalan tanpa persetujuan user, dan sebelum
// suite ini tidak ada satu pun testnya di level taskmgr.
//
// Invariant yang diuji: decideGate() adalah compare-and-set di bawah gateMu —
// keputusan pertama menang. Approve setelah deny (atau sebaliknya, atau
// timer-vs-user) harus ditolak, bukan menimpa.

import (
	"context"
	"testing"
	"time"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

func gateTool() *registry.Tool {
	return &registry.Tool{Name: "web_vuln_probe", Version: "1.0.0"}
}

func gateVerdict() registry.GateVerdict {
	return registry.GateVerdict{
		Level:   "high",
		Reason:  "tool menarget host nyata",
		Subject: "10.0.0.5",
	}
}

func TestSubmitPendingParksTaskAndAsksForApproval(t *testing.T) {
	m, db := newTestManager(t)
	sink := newCollector()
	m.SetSink(sink)

	task, err := m.SubmitPending(gateTool(), map[string]any{"targets": "10.0.0.5"}, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if got := task.GetStatus(); got != StatusPendingConfirmation {
		t.Errorf("status = %q, ingin %q", got, StatusPendingConfirmation)
	}
	if sink.count("task:created") != 1 {
		t.Errorf("task:created = %d, ingin 1", sink.count("task:created"))
	}
	if sink.count("task:approval_required") != 1 {
		t.Errorf("task:approval_required = %d, ingin 1", sink.count("task:approval_required"))
	}

	// Status harus TERPARKIR di DB juga. Kalau hanya di memori, restart akan
	// me-resurrect task jadi running dan menjalankan tool tanpa persetujuan.
	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.Status != string(StatusPendingConfirmation) {
		t.Errorf("status di DB = %q, ingin %q", row.Status, StatusPendingConfirmation)
	}
	if row.GateLevel != "high" || row.GateSubject != "10.0.0.5" {
		t.Errorf("gate di DB = %q/%q, ingin high/10.0.0.5", row.GateLevel, row.GateSubject)
	}
	if row.GateDecision != "" {
		t.Errorf("GateDecision = %q sebelum ada keputusan, ingin kosong", row.GateDecision)
	}

	// Gate harus terbaca lewat aksesor juga, bukan cuma kolom DB.
	level, _, subject, decision := task.GateSnapshot()
	if level != "high" || subject != "10.0.0.5" || decision != "" {
		t.Errorf("GateSnapshot = %q/%q/%q, ingin high/10.0.0.5/kosong", level, subject, decision)
	}
}

func TestApproveQueuesTaskAndRecordsDecision(t *testing.T) {
	m, db := newTestManager(t)
	sink := newCollector()
	m.SetSink(sink)

	task, err := m.SubmitPending(gateTool(), nil, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if err := m.Approve(task.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if got := task.GetStatus(); got != StatusQueued {
		t.Errorf("status = %q, ingin %q", got, StatusQueued)
	}
	if sink.count("task:gate_decision") != 1 {
		t.Errorf("task:gate_decision = %d, ingin 1", sink.count("task:gate_decision"))
	}
	if _, _, _, decision := task.GateSnapshot(); decision != "approved" {
		t.Errorf("keputusan di memori = %q, ingin approved", decision)
	}

	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.GateDecision != "approved" {
		t.Errorf("GateDecision = %q, ingin approved", row.GateDecision)
	}
	// Waktu keputusan harus TERBACA KEMBALI. Kolom ini dulu ditulis tapi tidak
	// pernah di-select, jadi selalu nil (lihat internal/store roundtrip_test.go).
	if row.GateDecidedAt == nil {
		t.Error("GateDecidedAt = nil, ingin terisi (approve mencatat waktunya)")
	}
	if row.Status != string(StatusQueued) {
		t.Errorf("status di DB = %q, ingin %q", row.Status, StatusQueued)
	}
	if row.FailReason != nil {
		t.Errorf("FailReason = %v pada task yang disetujui, ingin nil", *row.FailReason)
	}
}

func TestDenyCancelsTaskWithReason(t *testing.T) {
	m, db := newTestManager(t)
	sink := newCollector()
	m.SetSink(sink)

	task, err := m.SubmitPending(gateTool(), nil, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if err := m.Deny(task.ID, "user tidak setuju"); err != nil {
		t.Fatalf("Deny: %v", err)
	}
	if got := task.GetStatus(); got != StatusCanceled {
		t.Errorf("status = %q, ingin %q", got, StatusCanceled)
	}
	// Alasan harus sampai ke agent supaya bisa dijelaskan ke user.
	if got := task.SnapshotDTO().FailReason; got != "user tidak setuju" {
		t.Errorf("FailReason = %q, ingin \"user tidak setuju\"", got)
	}
	if sink.count("task:gate_decision") != 1 {
		t.Errorf("task:gate_decision = %d, ingin 1", sink.count("task:gate_decision"))
	}

	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.GateDecision != "denied" {
		t.Errorf("GateDecision = %q, ingin denied", row.GateDecision)
	}
	if row.FailReason == nil || *row.FailReason != "user tidak setuju" {
		t.Errorf("FailReason = %v, ingin \"user tidak setuju\"", row.FailReason)
	}
	if row.Status != string(StatusCanceled) {
		t.Errorf("status di DB = %q, ingin %q", row.Status, StatusCanceled)
	}
	if row.FinishedAt == nil {
		t.Error("FinishedAt = nil pada task yang dibatalkan, ingin terisi")
	}
}

// TestGateDecisionIsMutuallyExclusive menguji decideGate() sebagai
// compare-and-set: hanya keputusan pertama yang berlaku.
func TestGateDecisionIsMutuallyExclusive(t *testing.T) {
	cases := []struct {
		name   string
		first  func(m *Manager, id string) error
		second func(m *Manager, id string) error
	}{
		{"approve-lalu-approve",
			func(m *Manager, id string) error { return m.Approve(id) },
			func(m *Manager, id string) error { return m.Approve(id) }},
		{"deny-lalu-deny",
			func(m *Manager, id string) error { return m.Deny(id, "x") },
			func(m *Manager, id string) error { return m.Deny(id, "y") }},
		{"approve-lalu-deny",
			func(m *Manager, id string) error { return m.Approve(id) },
			func(m *Manager, id string) error { return m.Deny(id, "terlambat") }},
		// deny-lalu-approve adalah yang paling penting: tanpa compare-and-set,
		// tool berisiko tinggi bisa berjalan SETELAH user menolaknya.
		{"deny-lalu-approve",
			func(m *Manager, id string) error { return m.Deny(id, "tolak") },
			func(m *Manager, id string) error { return m.Approve(id) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, db := newTestManager(t)
			task, err := m.SubmitPending(gateTool(), nil, "", gateVerdict())
			if err != nil {
				t.Fatalf("SubmitPending: %v", err)
			}
			if err := tc.first(m, task.ID); err != nil {
				t.Fatalf("keputusan pertama: %v", err)
			}
			if err := tc.second(m, task.ID); err == nil {
				t.Fatal("keputusan kedua seharusnya ditolak")
			}

			// Yang penting: keputusan PERTAMA yang bertahan.
			row, err := db.GetTask(context.Background(), task.ID)
			if err != nil {
				t.Fatalf("GetTask: %v", err)
			}
			switch tc.name {
			case "deny-lalu-approve":
				if row.GateDecision != "denied" {
					t.Errorf("GateDecision = %q, ingin denied (approve setelah deny tidak boleh menimpa)", row.GateDecision)
				}
				if row.Status == string(StatusQueued) {
					t.Error("task ter-denied tidak boleh berakhir queued")
				}
				if got := task.GetStatus(); got != StatusCanceled {
					t.Errorf("status di memori = %q, ingin canceled", got)
				}
			case "approve-lalu-deny":
				if row.GateDecision != "approved" {
					t.Errorf("GateDecision = %q, ingin approved", row.GateDecision)
				}
			}
		})
	}
}

func TestApproveAndDenyRejectUnknownTask(t *testing.T) {
	m, _ := newTestManager(t)
	if err := m.Approve("t_hantu"); err == nil {
		t.Error("Approve(task tidak ada) = nil, ingin error")
	}
	if err := m.Deny("t_hantu", "x"); err == nil {
		t.Error("Deny(task tidak ada) = nil, ingin error")
	}
	if err := m.autoDeny("t_hantu"); err == nil {
		t.Error("autoDeny(task tidak ada) = nil, ingin error")
	}
	// Task yang berstatus success tapi tidak ber-gate juga harus ditolak,
	// bukan diperlakukan sebagai bisa-disetujui.
}

// TestAutoDenyAfterUserAnsweredIsNoop: timer bisa membakar tepat ketika user
// menekan tombol. Kalau autoDeny menimpa, keputusan user hilang diam-diam.
func TestAutoDenyAfterUserAnsweredIsNoop(t *testing.T) {
	m, db := newTestManager(t)

	task, err := m.SubmitPending(gateTool(), nil, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if err := m.Approve(task.ID); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if err := m.autoDeny(task.ID); err != nil {
		t.Fatalf("autoDeny setelah approve = %v, ingin no-op (nil)", err)
	}

	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.GateDecision != "approved" {
		t.Errorf("GateDecision = %q, ingin approved (timer tidak boleh menimpa)", row.GateDecision)
	}
	if row.Status != string(StatusQueued) {
		t.Errorf("status = %q, ingin queued", row.Status)
	}
}

func TestAutoDenyCancelsTaskWithTimeoutReason(t *testing.T) {
	m, db := newTestManager(t)

	task, err := m.SubmitPending(gateTool(), nil, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}
	if err := m.autoDeny(task.ID); err != nil {
		t.Fatalf("autoDeny: %v", err)
	}
	if got := task.GetStatus(); got != StatusCanceled {
		t.Errorf("status = %q, ingin %q", got, StatusCanceled)
	}
	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	// Alasan timeout harus TERBEDA dari penolakan user, supaya laporan bisa
	// bilang "tidak dijawab" dan bukan "ditolak".
	if row.FailReason == nil || *row.FailReason != "approval_timeout" {
		t.Errorf("FailReason = %v, ingin approval_timeout", row.FailReason)
	}
}

// TestGateTimerStoppedAndClearedOnDecision: setelah keputusan, timer harus
// dihentikan DAN dikosongkan. Kosongkan yang penting — timer yang masih
// non-nil menyimpan closure autoDeny (dan task yang dicapture) hidup selama
// penuh ApprovalTimeout, dan bisa menembak lagi pada task yang sudah selesai.
func TestGateTimerStoppedAndClearedOnDecision(t *testing.T) {
	for _, decide := range []struct {
		name string
		fn   func(m *Manager, id string) error
	}{
		{"approve", func(m *Manager, id string) error { return m.Approve(id) }},
		{"deny", func(m *Manager, id string) error { return m.Deny(id, "tolak") }},
	} {
		t.Run(decide.name, func(t *testing.T) {
			m, _ := newTestManager(t)
			task, err := m.SubmitPending(gateTool(), nil, "", gateVerdict())
			if err != nil {
				t.Fatalf("SubmitPending: %v", err)
			}
			task.gateMu.Lock()
			before := task.gateTimer
			task.gateMu.Unlock()
			if before == nil {
				t.Fatal("gateTimer = nil sebelum keputusan, ingin timer aktif")
			}

			if err := decide.fn(m, task.ID); err != nil {
				t.Fatalf("keputusan: %v", err)
			}

			task.gateMu.Lock()
			after := task.gateTimer
			task.gateMu.Unlock()
			if after != nil {
				t.Error("gateTimer masih non-nil setelah keputusan (closure autoDeny tetap hidup)")
			}
		})
	}
}

// TestApprovalTimeoutFiresAutoDeny memakai timer sungguhan, bukan memanggil
// autoDeny langsung, supaya jalur time.AfterFunc ikut tercakup.
func TestApprovalTimeoutFiresAutoDeny(t *testing.T) {
	m, db := newTestManager(t)
	old := ApprovalTimeout
	ApprovalTimeout = 30 * time.Millisecond
	t.Cleanup(func() { ApprovalTimeout = old })

	task, err := m.SubmitPending(gateTool(), nil, "", gateVerdict())
	if err != nil {
		t.Fatalf("SubmitPending: %v", err)
	}

	// autoDeny menulis GateDecision DULU, status canceled SESUDAHNYA
	// (finishDenied). Menunggu decision lalu langsung membaca status
	// berarti balapan di sela dua penulisan itu — sumber flake. Tunggu
	// status terminal (langkah terakhir), barulah decision dijamin
	// sudah tertulis.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if task.GetStatus() == StatusCanceled {
			break
		}
		if time.Now().After(deadline) {
			row, err := db.GetTask(context.Background(), task.ID)
			if err != nil {
				t.Fatalf("GetTask: %v", err)
			}
			t.Fatalf("timer tidak menembak dalam 5s; status=%q decision=%q", row.Status, row.GateDecision)
		}
		time.Sleep(5 * time.Millisecond)
	}
	row, err := db.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if row.GateDecision != "denied" {
		t.Errorf("decision = %q, ingin denied (approval_timeout)", row.GateDecision)
	}
}

func TestRingBufferSnapshotBeforeFull(t *testing.T) {
	r := NewRingBuffer(4)
	r.Add(store.LogRow{Seq: 1})
	r.Add(store.LogRow{Seq: 2})
	got := r.Snapshot()
	if len(got) != 2 {
		t.Fatalf("Snapshot = %d rows, ingin 2", len(got))
	}
	if got[0].Seq != 1 || got[1].Seq != 2 {
		t.Errorf("urutan = %d,%d; ingin 1,2", got[0].Seq, got[1].Seq)
	}
}

// TestRingBufferSnapshotWrapsInChronologicalOrder: saat buffer penuh, posisi
// tulis berputar dan Snapshot harus tetap mengembalikan urutan lama->baru.
func TestRingBufferSnapshotWrapsInChronologicalOrder(t *testing.T) {
	r := NewRingBuffer(3)
	for seq := int64(1); seq <= 5; seq++ {
		r.Add(store.LogRow{Seq: seq})
	}
	got := r.Snapshot()
	if len(got) != 3 {
		t.Fatalf("Snapshot = %d rows, ingin 3 (kapasitas penuh)", len(got))
	}
	for i, want := range []int64{3, 4, 5} {
		if got[i].Seq != want {
			t.Errorf("Snapshot[%d].Seq = %d, ingin %d (wraparound harus tetap kronologis)", i, got[i].Seq, want)
		}
	}
}

func TestRingBufferAfterRespectsCursorAndLimit(t *testing.T) {
	r := NewRingBuffer(10)
	for seq := int64(1); seq <= 6; seq++ {
		r.Add(store.LogRow{Seq: seq})
	}
	got := r.After(3, 10)
	if len(got) != 3 {
		t.Fatalf("After(3,10) = %d rows, ingin 3 (seq 4,5,6)", len(got))
	}
	if got[0].Seq != 4 {
		t.Errorf("After(3)[0].Seq = %d, ingin 4", got[0].Seq)
	}
	if capped := r.After(3, 2); len(capped) != 2 {
		t.Errorf("After(3,2) = %d rows, ingin 2 (limit dipatuhi)", len(capped))
	}
	if none := r.After(99, 10); len(none) != 0 {
		t.Errorf("After(99) = %d rows, ingin 0", len(none))
	}
}

func TestNewRingBufferClampsCapacity(t *testing.T) {
	// Kapasitas <= 0 harus jadi 1, bukan 0 — buf kosong membuat Add panic
	// dengan index -1.
	r := NewRingBuffer(0)
	r.Add(store.LogRow{Seq: 1})
	if got := r.Snapshot(); len(got) != 1 {
		t.Errorf("Snapshot setelah Add = %d rows, ingin 1", len(got))
	}
}

func TestManagerStopIsIdempotentAndCancelsActiveTasks(t *testing.T) {
	m, _ := newTestManager(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.Start(ctx)

	// convID "" mengikuti konvensi manager_test.go: kolom conversation_id
	// ber-FK, dan percakapan "" tidak ada.
	task, err := m.Submit(gateTool(), nil, "")
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	task.setStatus(StatusRunning, "")

	m.Stop()
	// Stop kedua harus aman (sync.Once) — app menutup bisa memanggil dua kali.
	m.Stop()

	if got := task.GetStatus(); !got.Terminal() {
		t.Errorf("status setelah Stop = %q, ingin terminal", got)
	}
}
