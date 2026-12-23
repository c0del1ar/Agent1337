package main

// Vertical slice (ticket #83): bukti dua kredensial-family end-to-end
// di gateway — spray menemukan pasangan valid (baris exploitable,
// password direaksi) dan dump inventaris terinventaris (baris
// discovered, hash-type evidence, plaintext tidak pernah masuk konteks
// model). Keduanya parkir dulu (kelas offensive) lalu disetujui.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/programs"
	"agent1337/internal/store"
	"agent1337/internal/testutil"
)

// authFixture JSON login endpoint: satu pasangan valid di antara 2 user
// × 2 password.
func authFixture(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var creds struct {
			User string `json:"u"`
			Pass string `json:"p"`
		}
		_ = json.NewDecoder(r.Body).Decode(&creds)
		if creds.User == "bob" && creds.Pass == "Summer2024!" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"page":"dashboard"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"bad credentials"}`))
	}))
}

func TestCredentialAccessSliceTwoTierEvidence(t *testing.T) {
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
	// Scope memuat fixture auth (kelas offensive butuh program scope).
	if _, err := app.ScopeSave(entry.ID, programs.ScopeConfig{
		Guard: true, Platform: "hackerone", Handle: "lab",
		Entries: []programs.ScopeEntry{
			{Kind: programs.KindURL, Value: "http://127.0.0.1", Bounty: true},
		},
	}); err != nil {
		t.Fatalf("ScopeSave: %v", err)
	}

	runAndApprove := func(tool string, args map[string]any, atts []store.Attachment) string {
		res := app.gateway.Execute(ctx, tool, args, conv.ID, atts)
		if res.Status != "pending_confirmation" {
			t.Fatalf("%s status = %s, ingin pending_confirmation", tool, res.Status)
		}
		if err := app.tasks.Approve(res.TaskID); err != nil {
			t.Fatalf("Approve %s: %v", tool, err)
		}
		testutil.WaitTerminal(t, db, res.TaskID)
		task, err := db.GetTask(ctx, res.TaskID)
		if err != nil {
			t.Fatalf("GetTask %s: %v", tool, err)
		}
		if task.Status != "completed" && task.Status != "completed_with_errors" {
			t.Fatalf("%s status akhir = %s, ingin completed", tool, task.Status)
		}
		return res.TaskID
	}

	// ============ LEG 1: password_spray → exploitable (direaksi) ========
	srv := authFixture(t)
	usersFile := filepath.Join(t.TempDir(), "users.txt")
	passFile := filepath.Join(t.TempDir(), "pass.txt")
	if err := os.WriteFile(usersFile, []byte("alice\nbob\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(passFile, []byte("Winter2024!\nSummer2024!\nSpring2025!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	atts := []store.Attachment{
		{ID: "a_cu1", Filename: "users.txt", Path: usersFile, Kind: "file", CreatedAt: 1},
		{ID: "a_cu2", Filename: "pass.txt", Path: passFile, Kind: "file", CreatedAt: 2},
	}
	sprayTask := runAndApprove("password_spray", map[string]any{
		"login_url":      srv.URL + "/login",
		"users":          "att:a_cu1",
		"passwords":      "att:a_cu2",
		"body_template":  `{"u":"{{user}}","p":"{{pass}}"}`,
		"success_marker": "dashboard",
		"interval_ms":    int64(0),
	}, atts)

	sprayRows, err := db.QueryContext(ctx,
		`SELECT state, detail, extra FROM task_results WHERE task_id = ?`, sprayTask)
	if err != nil {
		t.Fatalf("query spray rows: %v", err)
	}
	defer sprayRows.Close()
	exploitable := 0
	for sprayRows.Next() {
		var state, detail, extra string
		if err := sprayRows.Scan(&state, &detail, &extra); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if state != "exploitable" {
			t.Errorf("state = %s, ingin exploitable (satu pasangan valid)", state)
		}
		exploitable++
		// Password TIDAK boleh masuk konteks model; user boleh.
		if strings.Contains(detail+extra, "Summer2024!") {
			t.Errorf("password bocor ke konteks model: %s|%s", detail, extra)
		}
		if !strings.Contains(detail, "bob") {
			t.Errorf("proof harus menyebut user: %s", detail)
		}
		var ex struct {
			Password  string `json:"password"`
			Technique string `json:"technique"`
		}
		if err := json.Unmarshal([]byte(extra), &ex); err != nil {
			t.Fatalf("extra rusak: %v", err)
		}
		if ex.Password == "" || strings.Contains(ex.Password, "Summer2024!") {
			t.Errorf("password direaksi salah: %q", ex.Password)
		}
		if ex.Technique != "T1110.003" {
			t.Errorf("technique = %s, ingin T1110.003", ex.Technique)
		}
	}
	if exploitable != 1 {
		t.Errorf("baris exploitable = %d, ingin 1 (tepat satu pasangan valid)", exploitable)
	}

	// ============ LEG 2: cred_dump_inventory → discovered (hash-type) ====
	dumpPath := filepath.Join(t.TempDir(), "dump.txt")
	os.WriteFile(dumpPath, []byte("admin:$6$salt$abcdef\nbob:SuperPlain2024\n"), 0o644)
	dumpAtts := []store.Attachment{
		{ID: "a_cd9", Filename: "dump.txt", Path: dumpPath, Kind: "file", CreatedAt: 9},
	}
	dumpTask := runAndApprove("cred_dump_inventory", map[string]any{
		"dump": "att:a_cd9",
	}, dumpAtts)

	dumpRows, err := db.QueryContext(ctx,
		`SELECT state, detail, extra FROM task_results WHERE task_id = ?`, dumpTask)
	if err != nil {
		t.Fatalf("query dump rows: %v", err)
	}
	defer dumpRows.Close()
	entries, sawHashType := 0, false
	for dumpRows.Next() {
		var state, detail, extra string
		if err := dumpRows.Scan(&state, &detail, &extra); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if state != "discovered" {
			t.Errorf("state = %s, ingin discovered (inventaris)", state)
		}
		entries++
		// Plaintext TIDAK BOLEH masuk konteks model; hash-type terlihat.
		if strings.Contains(detail+extra, "SuperPlain2024") {
			t.Errorf("plaintext password bocor ke konteks model: %s|%s", detail, extra)
		}
		var ex struct {
			HashType  string `json:"hash_type"`
			Technique string `json:"technique"`
		}
		if err := json.Unmarshal([]byte(extra), &ex); err != nil {
			t.Fatalf("extra rusak: %v", err)
		}
		if ex.Technique != "T1003" {
			t.Errorf("technique = %s, ingin T1003", ex.Technique)
		}
		if ex.HashType == "sha512crypt" {
			sawHashType = true
		}
	}
	if entries != 2 || !sawHashType {
		t.Errorf("inventaris salah: %d entri, sha512crypt terlihat=%v", entries, sawHashType)
	}

	// Model channel PENUH: Notes ringkasan juga harus bebas plaintext,
	// dan lockout tidak boleh terpicu (tidak ada attempt lockout marker).
	verifySpec, _, err := app.gateway.TaskSummary(ctx, dumpTask)
	if err != nil {
		t.Fatalf("TaskSummary dump: %v", err)
	}
	joined := strings.Join(verifySpec.Notes, " ")
	if strings.Contains(joined, "SuperPlain2024") {
		t.Errorf("plaintext password bocor ke Notes: %v", verifySpec.Notes)
	}
	spraySpec, _, err := app.gateway.TaskSummary(ctx, sprayTask)
	if err != nil {
		t.Fatalf("TaskSummary spray: %v", err)
	}
	if spraySpec.Counters["lockouts"] != 0 {
		t.Errorf("lockouts = %d, ingin 0 (fixture tanpa lockout marker)", spraySpec.Counters["lockouts"])
	}

	// Artifact inventaris PENUH di workdir (di disk, bukan konteks model).
	dumpRow, err := db.GetTask(ctx, dumpTask)
	if err != nil {
		t.Fatalf("GetTask dump: %v", err)
	}
	inv, err := os.ReadFile(filepath.Join(strings.TrimSuffix(dumpRow.Workdir, ".tmp"), "cred-inventory.json"))
	if err != nil {
		t.Fatalf("artifact inventaris tidak ada: %v", err)
	}
	if !strings.Contains(string(inv), "SuperPlain2024") {
		t.Error("artifact harus memuat nilai asli (di disk)")
	}
}
