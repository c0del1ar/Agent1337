package audit

// Pengujian dua klaim keamanan PLAN/07 §10 yang sebelumnya hanya berupa
// kata-kata: audit trail append-only, dan tidak ada rahasia/PII yang
// sampai ke file JSONL maupun tabel mirror.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestAuditJSONLAppendOnly: baris yang sudah tertulis tidak pernah
// berubah — file hanya pernah bertambah, juga setelah recorder dibuka
// ulang di atas workspace yang sama.
func TestAuditJSONLAppendOnly(t *testing.T) {
	r, root := newRecorder(t)

	if err := r.Record(EventToolInvoke, "port_scan", "task-1", Detail{"targets": 4}, OutcomeOk); err != nil {
		t.Fatalf("record 1: %v", err)
	}
	month := time.Now().Format("2006-01")
	path := filepath.Join(root, "audit", "audit-"+month+".jsonl")
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read 1: %v", err)
	}

	// Tulisan berikutnya — termasuk dari recorder baru di atas dir sama —
	// hanya boleh menambah, bukan menulis ulang.
	if err := r.Record(EventToolInvoke, "port_scan", "task-2", Detail{"targets": 9}, OutcomeOk); err != nil {
		t.Fatalf("record 2: %v", err)
	}
	r2, err := Open(root, r.db, nil)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := r2.Record(EventToolInvoke, "port_scan", "task-3", Detail{"targets": 16}, OutcomeOk); err != nil {
		t.Fatalf("record 3: %v", err)
	}

	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read 2: %v", err)
	}
	if !bytes.HasPrefix(second, first) {
		t.Error("baris lama berubah setelah penulisan baru — bukan append-only")
	}
	lines := strings.Split(strings.TrimSpace(string(second)), "\n")
	if len(lines) != 3 {
		t.Fatalf("jsonl lines = %d, want 3", len(lines))
	}
	for i, ln := range lines {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(ln), &parsed); err != nil {
			t.Fatalf("line %d bukan JSON utuh: %v", i, err)
		}
	}
}

// TestAuditDBMirrorAppendOnly: mirror SQLite juga hanya pernah bertambah;
// baris lama identik byte-per-byte setelah penulisan lanjutan.
func TestAuditDBMirrorAppendOnly(t *testing.T) {
	r, _ := newRecorder(t)
	for i := 0; i < 3; i++ {
		if err := r.Record(EventToolInvoke, "web_fuzz", "task-x", Detail{"i": i}, OutcomeOk); err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
	}
	type row struct {
		TS     int64
		Event  string
		Tool   string
		TaskID string
		Detail string
		Out    string
	}
	snapshot := func() []row {
		t.Helper()
		rows, err := r.db.Query(`SELECT ts, event, tool, task_id, detail, outcome FROM audit ORDER BY ts, rowid`)
		if err != nil {
			t.Fatalf("query: %v", err)
		}
		defer rows.Close()
		var out []row
		for rows.Next() {
			var rw row
			if err := rows.Scan(&rw.TS, &rw.Event, &rw.Tool, &rw.TaskID, &rw.Detail, &rw.Out); err != nil {
				t.Fatalf("scan: %v", err)
			}
			out = append(out, rw)
		}
		return out
	}
	before := snapshot()
	if len(before) != 3 {
		t.Fatalf("rows = %d, want 3", len(before))
	}

	if err := r.Record(EventToolInvoke, "web_fuzz", "task-y", Detail{"i": 99}, OutcomeOk); err != nil {
		t.Fatalf("record 4: %v", err)
	}
	after := snapshot()
	if len(after) != 4 {
		t.Fatalf("rows after = %d, want 4", len(after))
	}
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("baris %d berubah: %+v → %+v", i, before[i], after[i])
		}
	}
}

// TestRecordRedactsSensitiveDetail: nilai di balik key sensitif — juga
// yang bersarang — diganti placeholder sebelum ditulis, di kedua lapisan.
func TestRecordRedactsSensitiveDetail(t *testing.T) {
	r, root := newRecorder(t)
	detail := Detail{
		"api_key":       "sk-VERY-SECRET-123",
		"apiKey":        "sk-EQUALLY-SECRET",
		"Authorization": "Bearer abc.def.ghi",
		"user_password": "hunter2",
		"sessionToken":  "tok-123",
		"conn":          map[string]any{"cookie": "sid=xyz", "timeout": "5s"},
		"list":          []any{"plain", map[string]any{"privateKey": "-----BEGIN"}},
		"benign":        "port_scan of 10.0.0.0/24",
		"count":         42,
	}
	if err := r.Record(EventSettingsChange, "", "", detail, OutcomeOk); err != nil {
		t.Fatalf("record: %v", err)
	}

	month := time.Now().Format("2006-01")
	raw, err := os.ReadFile(filepath.Join(root, "audit", "audit-"+month+".jsonl"))
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	for _, secret := range []string{
		"sk-VERY-SECRET-123", "sk-EQUALLY-SECRET", "Bearer abc.def.ghi",
		"hunter2", "tok-123", "sid=xyz", "-----BEGIN",
	} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("rahasia %q bocor ke JSONL", secret)
		}
	}
	var dbDetail string
	if err := r.db.QueryRow(`SELECT detail FROM audit LIMIT 1`).Scan(&dbDetail); err != nil {
		t.Fatalf("db detail: %v", err)
	}
	for _, secret := range []string{"sk-VERY-SECRET-123", "hunter2", "sid=xyz", "-----BEGIN"} {
		if strings.Contains(dbDetail, secret) {
			t.Errorf("rahasia %q bocor ke tabel audit", secret)
		}
	}
	for _, want := range []string{`"api_key":"[redacted]"`, `"cookie":"[redacted]"`, `"privateKey":"[redacted]"`} {
		if !strings.Contains(dbDetail, want) {
			t.Errorf("nilai %s tidak diganti placeholder; detail=%s", want, dbDetail)
		}
	}
	if !strings.Contains(dbDetail, `"benign":"port_scan of 10.0.0.0/24"`) || !strings.Contains(dbDetail, `"count":42`) {
		t.Errorf("detail benign ikut hilang; detail=%s", dbDetail)
	}
}

// TestRedactEdgeCases: key memakai pemisah/casing berbeda tetap tertangkap;
// key benign tidak ikut tersensor (false positive merusak nilai audit).
func TestRedactEdgeCases(t *testing.T) {
	sensitive := map[string]bool{
		"api_key": true, "apiKey": true, "API-KEY": true, "X-API-Key": true,
		"token": true, "AccessToken": true, "refresh_token_id": true,
		"authorization": true, "BasicAuthorization": true,
		"cookie": true, "Session-Cookie": true,
		"password": true, "PASSWORD": true, "user_passwd": true,
		"secret": true, "clientSecret": true,
		"credential": true, "AWS-CREDENTIALS": true,
		"private_key": true, "privateKey": true,
	}
	for k, want := range sensitive {
		if got := isSensitiveKey(k); got != want {
			t.Errorf("isSensitiveKey(%q) = %v, want %v", k, got, want)
		}
	}
	// Catatan trade-off: fragmen "token" sengaja rakus (token_scanned akan
	// ikut tersensor) — over-redaksi lebih baik daripada bocor; key audit
	// yang ada hari ini tidak ada yang memakainya.
	benign := []string{
		"keys", "base_url", "model", "approver", "riskLevel", "reason",
		"subject", "denyReason", "err", "counters", "auth_log",
	}
	for _, k := range benign {
		if isSensitiveKey(k) {
			t.Errorf("key benign %q ikut tersensor — audit kehilangan informasi", k)
		}
	}
	if got := redactDetail(nil); got != nil {
		t.Errorf("redactDetail(nil) = %v, want nil", got)
	}
}
