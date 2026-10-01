package audit

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agent1337/internal/store"
)

func newRecorder(t *testing.T) (*Recorder, string) {
	t.Helper()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "app.db"), nil)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	r, err := Open(root, db, nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return r, root
}

func TestRecordWritesJSONLAndDB(t *testing.T) {
	r, root := newRecorder(t)

	err := r.Record(EventSettingsChange, "", "", Detail{
		"key":   "theme",
		"value": "dark",
	}, OutcomeOk)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}

	month := time.Now().Format("2006-01")
	path := filepath.Join(root, "audit", "audit-"+month+".jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read jsonl: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("jsonl lines = %d, want 1", len(lines))
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got["event"] != "settings.change" || got["outcome"] != "ok" {
		t.Fatalf("jsonl line = %v", got)
	}

	var n int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM audit`).Scan(&n); err != nil {
		t.Fatalf("count db: %v", err)
	}
	if n != 1 {
		t.Fatalf("db audit rows = %d, want 1", n)
	}
}

func TestRecordConcurrent(t *testing.T) {
	r, _ := newRecorder(t)
	const n = 50
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = r.Record(EventProviderTest, "", "", Detail{"attempt": i}, OutcomeOk)
		}(i)
	}
	wg.Wait()

	var rows int
	if err := r.db.QueryRow(`SELECT COUNT(*) FROM audit`).Scan(&rows); err != nil {
		t.Fatalf("count: %v", err)
	}
	if rows != n {
		t.Fatalf("rows = %d, want %d", rows, n)
	}
}
