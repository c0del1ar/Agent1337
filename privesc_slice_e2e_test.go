package main

// Vertical slice (ticket #79): bukti dua tingkat spek #75 — baris
// `discovered` lokal dari privesc_linux dan kandidat exposure web yang
// diverifikasi sampai `exploitable` (proof bocoran) lewat task chaining,
// semuanya melewati gate kelas offensive (parkir → approval).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"agent1337/internal/programs"
	"agent1337/internal/store"
	"agent1337/internal/testutil"
)

// labFixture server meniru lab operator (~/Labs/vulnweb): /.env bocor
// dengan kredensial Laravel.
func labFixture(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/.env", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("APP_KEY=base64:LabSecretKey999\nDB_PASSWORD=labpass123\n"))
	})
	return httptest.NewServer(mux)
}

func TestPrivEscSliceTwoTierEvidence(t *testing.T) {
	app, db, _, _, _ := newE2EApp(t)
	ctx := context.Background()

	projRoot := t.TempDir()
	entry, err := app.workspaceAddPath(projRoot)
	if err != nil {
		t.Fatalf("workspaceAddPath: %v", err)
	}
	conv, err := app.ConversationCreate(entry.ID)
	if err != nil {
		t.Fatalf("ConversationCreate: %v", err)
	}
	// Program scope untuk kelas offensive (ADR 0001): scope memuat lab
	// fixture (URL httptest) supaya guard mengizinkan target verifikasi.
	if _, err := app.ScopeSave(entry.ID, programs.ScopeConfig{
		Guard: true, Platform: "hackerone", Handle: "lab",
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindURL, Value: "http://127.0.0.1", Bounty: true},
			{Kind: programs.KindDomain, Value: "localhost", Bounty: true},
		},
	}); err != nil {
		t.Fatalf("ScopeSave: %v", err)
	}

	// ============ LEG 1: privesc_linux (mesin lokal) ============
	res := app.gateway.Execute(ctx, "privesc_linux", nil, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("privesc_linux status = %s, ingin pending_confirmation (kelas offensive)", res.Status)
	}
	if err := app.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve privesc_linux: %v", err)
	}
	testutil.WaitTerminal(t, db, res.TaskID)

	// Semua baris lokal valid dalam kosakata dua tingkat + technique
	// ter-tag (jumlahnya host-dependent: mesin test bersih bisa 0 rows —
	// yang dibuktikan adalah MEKANISMENYA lewat jalur gateway penuh).
	rows, err := db.QueryContext(ctx,
		`SELECT state, extra FROM task_results WHERE task_id = ?`, res.TaskID)
	if err != nil {
		t.Fatalf("query task_results: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var state, extra string
		if err := rows.Scan(&state, &extra); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if state != "discovered" && state != "exploitable" {
			t.Errorf("state lokal di luar kosakata: %s", state)
		}
		var ex struct {
			Technique string `json:"technique"`
		}
		if err := json.Unmarshal([]byte(extra), &ex); err != nil {
			t.Fatalf("extra rusak: %v", err)
		}
		if ex.Technique == "" {
			t.Errorf("row lokal tanpa technique (ATT&CK matrix butuh ini): %s", extra)
		}
	}
	spec, _, err := app.gateway.TaskSummary(ctx, res.TaskID)
	if err != nil {
		t.Fatalf("TaskSummary privesc: %v", err)
	}
	if spec.Counters["discovered"]+spec.Counters["exploitable"] != spec.Counters["checks"] {
		t.Errorf("counter privesc tidak konsisten: %v", spec.Counters)
	}

	// ============ LEG 2: kandidat web → privesc_verify → exploitable ====
	// Producer task web_vuln_probe (rows state candidate* — ChainStates
	// manifestnya) dengan kandidat exposure dari lab fixture.
	lab := labFixture(t)
	now := time.Now().Unix()
	if err := db.CreateTask(ctx, store.Task{
		ID: "t_probe_lab", ConversationID: &conv.ID,
		Tool: "web_vuln_probe", ToolVersion: "1.0.0", Status: "completed",
		Params: `{"targets":["` + lab.URL + `/.env"]}`, Workdir: t.TempDir(),
		CreatedAt: now, FinishedAt: &now,
	}); err != nil {
		t.Fatal(err)
	}
	// Producer row disisipkan langsung (SINTETIS): tidak ada tool yang
	// memproduksi kandidat exposure chainable — credential_exposed sengaja
	// tidak mendeklarasikan ChainStates (kredensial tidak boleh mengalir
	// otomatis). Gap kandidat-producer adalah follow-up ticket.
	if err := db.InsertResults(ctx, "t_probe_lab", []store.ResultRow{
		{Target: lab.URL + "/.env", State: "candidate_exposure", Detail: "laravel .env exposure"},
	}); err != nil {
		t.Fatalf("insert candidate row: %v", err)
	}

	// privesc_verify mengonsumsi kandidat via task:<id> chaining.
	res = app.gateway.Execute(ctx, "privesc_verify", map[string]any{
		"targets": "task:t_probe_lab", "kind": "exposure",
	}, conv.ID, nil)
	if res.Status != "pending_confirmation" {
		t.Fatalf("privesc_verify status = %s, ingin pending_confirmation", res.Status)
	}
	if err := app.tasks.Approve(res.TaskID); err != nil {
		t.Fatalf("Approve privesc_verify: %v", err)
	}
	testutil.WaitTerminal(t, db, res.TaskID)

	// Baris EXPLOITABLE dengan proof bocoran (pola + nilai direaksi).
	verifyRows, err := db.QueryContext(ctx,
		`SELECT state, detail, extra FROM task_results WHERE task_id = ?`, res.TaskID)
	if err != nil {
		t.Fatalf("query verify rows: %v", err)
	}
	defer verifyRows.Close()
	exploitable := false
	for verifyRows.Next() {
		var state, detail, extra string
		if err := verifyRows.Scan(&state, &detail, &extra); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if state != "exploitable" {
			t.Errorf("state = %s, ingin exploitable (fixture bocor pasti)", state)
		}
		exploitable = true
		if !strings.Contains(detail, "APP_KEY") {
			t.Errorf("proof harus menyebut pola bocoran: %s", detail)
		}
		if strings.Contains(detail, "LabSecretKey999") {
			t.Errorf("nilai rahasia tidak boleh masuk proof: %s", detail)
		}
		var ex struct {
			Technique string `json:"technique"`
			Kind      string `json:"kind"`
		}
		if err := json.Unmarshal([]byte(extra), &ex); err != nil {
			t.Fatalf("extra verify rusak: %v", err)
		}
		if ex.Technique != "T1552.001" || ex.Kind != "exposure" {
			t.Errorf("provenance salah: %s", extra)
		}
	}
	if !exploitable {
		t.Fatal("tidak ada baris exploitable — dua tingkat tidak terbukti")
	}
}
