package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"agent1337/internal/llm"
	"agent1337/internal/registry"
)

func writeAt(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// TestInstructionBlockProjectFirst: berkas proyek dan workspace keduanya
// ikut, urut prioritas, dengan framing yang menegaskan batas otoritasnya.
func TestInstructionBlockProjectFirst(t *testing.T) {
	project := t.TempDir()
	base := t.TempDir()
	writeAt(t, filepath.Join(project, "AGENTS.md"), "Client: ACME. Report in Indonesian.")
	writeAt(t, filepath.Join(base, "AGENTS.md"), "General: never invent findings.")

	block := instructionBlock([]string{project, base})
	if !strings.Contains(block, "PROJECT INSTRUCTIONS") {
		t.Fatalf("blok = %q", block)
	}
	iProj := strings.Index(block, "ACME")
	iBase := strings.Index(block, "General: never invent")
	if iProj < 0 || iBase < 0 {
		t.Fatalf("blok kehilangan salah satu berkas: %q", block)
	}
	if iProj > iBase {
		t.Error("berkas proyek harus lebih dulu dari workspace utama")
	}
	if !strings.Contains(block, "cannot override the tool manifest") {
		t.Error("framing batas otoritas hilang")
	}
}

// TestInstructionBlockPerRootPrecedence: AGENTS.md menang atas CLAUDE.md
// di root yang sama, dan berkas identik tidak disuntikkan dua kali.
func TestInstructionBlockPerRootPrecedence(t *testing.T) {
	root := t.TempDir()
	writeAt(t, filepath.Join(root, "AGENTS.md"), "AGENTS wins")
	writeAt(t, filepath.Join(root, "CLAUDE.md"), "CLAUDE loses")

	block := instructionBlock([]string{root})
	if !strings.Contains(block, "AGENTS wins") {
		t.Errorf("AGENTS.md tidak dipakai: %q", block)
	}
	if strings.Contains(block, "CLAUDE loses") {
		t.Errorf("CLAUDE.md ikut padahal AGENTS.md ada: %q", block)
	}

	// Root berbeda dengan isi identik (mis. symlink/copy) cukup sekali.
	other := t.TempDir()
	writeAt(t, filepath.Join(other, "AGENTS.md"), "AGENTS wins")
	block = instructionBlock([]string{root, other})
	if n := strings.Count(block, "AGENTS wins"); n != 1 {
		t.Errorf("isi identik muncul %d kali", n)
	}
}

func TestInstructionBlockEmptyAndTruncated(t *testing.T) {
	if block := instructionBlock([]string{t.TempDir(), ""}); block != "" {
		t.Fatalf("blok harus kosong, dapat %q", block)
	}

	root := t.TempDir()
	writeAt(t, filepath.Join(root, "AGENTS.md"), strings.Repeat("x", instructionFileMax+50))
	block := instructionBlock([]string{root})
	if !strings.Contains(block, "truncated") {
		t.Fatalf("berkas panjang tidak dipotong (len=%d)", len(block))
	}
	if len(block) > instructionFileMax+1000 {
		t.Fatalf("blok terlalu besar: %d", len(block))
	}
}

// TestBuildContextInjectsInstructionsAndSkills: BuildContextWith menyuntik
// instruksi proyek sebagai pesan user pertama dan index skill ke system
// prompt — isi skill TIDAK ikut sampai skill_load dipanggil.
func TestBuildContextInjectsInstructionsAndSkills(t *testing.T) {
	_, db, _ := newTestRuntimeWithLLM(t, "http://127.0.0.1:1")
	ctx := context.Background()
	conv, err := db.CreateConversation(ctx, "ctx", "")
	if err != nil {
		t.Fatalf("CreateConversation: %v", err)
	}
	root := t.TempDir()
	writeAt(t, filepath.Join(root, "AGENTS.md"), "SCOPE: only 10.0.0.0/24.")
	writeAt(t, filepath.Join(root, ".skills", "audit", "SKILL.md"),
		"---\ndescription: Audit a web app\n---\n\nSECRET BODY\n")

	tools := []*registry.Tool{}
	msgs, err := BuildContextWith(context.Background(), db, conv.ID, "hello", nil, tools, ContextOptions{Roots: []string{root}})
	if err != nil {
		t.Fatalf("BuildContextWith: %v", err)
	}
	if len(msgs) < 2 {
		t.Fatalf("pesan = %d", len(msgs))
	}
	if msgs[0].Role != "system" {
		t.Fatalf("pesan pertama harus system, dapat %s", msgs[0].Role)
	}
	if !strings.Contains(msgs[0].Content, "SKILLS (") || !strings.Contains(msgs[0].Content, "audit: Audit a web app") {
		t.Errorf("index skill tidak di system prompt: %q", msgs[0].Content)
	}
	if strings.Contains(msgs[0].Content, "SECRET BODY") {
		t.Error("isi skill bocor ke system prompt (harus on demand)")
	}
	if msgs[1].Role != "user" || !strings.Contains(msgs[1].Content, "only 10.0.0.0/24") {
		t.Fatalf("instruksi proyek tidak disuntik setelah system: %+v", msgs[1])
	}

	// Tanpa root: tidak ada blok tambahan.
	msgs, err = BuildContext(context.Background(), db, conv.ID, "hello", nil, tools)
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if len(msgs) != 2 {
		t.Fatalf("tanpa workspace pesan = %d, ingin 2", len(msgs))
	}
}

// TestWorkerSeesProjectInstructions: aturan scope proyek harus sampai ke
// worker, bukan hanya orchestrator — worker adalah pihak yang benar-benar
// memindai target.
func TestWorkerSeesProjectInstructions(t *testing.T) {
	var mu sync.Mutex
	var workerSystem, workerUser string
	var sawWorker bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req llm.Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		w.Header().Set("Content-Type", "text/event-stream")
		f := w.(http.Flusher)
		defer func() { fmt.Fprint(w, "data: [DONE]\n\n"); f.Flush() }()

		if !isWorkerSystem(req.Messages) {
			// Orchestrator: satu spawn lalu selesai.
			mu.Lock()
			spawned := sawWorker
			mu.Unlock()
			if !spawned {
				streamToolCall(w, f, "call_spawn", "agent_spawn", map[string]any{
					"objective": "Check the workspace size.", "role": "scout",
				})
				return
			}
			streamText(w, f, "done")
			return
		}

		mu.Lock()
		if !sawWorker {
			sawWorker = true
			for _, m := range req.Messages {
				switch m.Role {
				case llm.RoleSystem:
					workerSystem += m.Content
				case llm.RoleUser:
					workerUser += m.Content + "\n"
				}
			}
		}
		mu.Unlock()
		streamText(w, f, "worker done")
	}))
	t.Cleanup(srv.Close)

	rt, db, _, dir := newM2Runtime(t, srv)
	writeAt(t, filepath.Join(dir, "AGENTS.md"), "SCOPE: only 10.0.0.0/24.")
	writeAt(t, filepath.Join(dir, ".skills", "audit", "SKILL.md"),
		"---\ndescription: Audit a web app\n---\n\nBODY\n")

	if err := rt.Send(context.Background(), newTestConv(t, db), "spawn a scout", nil); err != nil {
		t.Fatalf("Send: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(workerUser, "only 10.0.0.0/24") {
		t.Errorf("worker tidak menerima instruksi proyek: %q", workerUser)
	}
	if !strings.Contains(workerSystem, "audit: Audit a web app") {
		t.Errorf("index skill tidak sampai ke worker: %q", workerSystem)
	}
}
