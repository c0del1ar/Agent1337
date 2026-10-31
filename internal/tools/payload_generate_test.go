package tools

// payload_generate (spec #71, ticket #72): generator artifact delivery
// deterministik. Semua jaringan tetap 127.0.0.1 via listener registry.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

func TestRenderDeliveryArtifactDeterministicAndMarked(t *testing.T) {
	for _, kind := range []string{"bash-script", "powershell-script", "one-liner"} {
		a, err := renderDeliveryArtifact(kind, "http://127.0.0.1:9/beacon/lst_x", "tok123", "lst_x")
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		b, _ := renderDeliveryArtifact(kind, "http://127.0.0.1:9/beacon/lst_x", "tok123", "lst_x")
		if a != b {
			t.Fatalf("%s: tidak deterministik", kind)
		}
		if !strings.Contains(a, "agent1337 SIMULATION") {
			t.Errorf("%s: marker simulation wajib ada:\n%s", kind, a)
		}
		if !strings.Contains(a, "http://127.0.0.1:9/beacon/lst_x") {
			t.Errorf("%s: fetch URL tidak terinjeksi:\n%s", kind, a)
		}
		if strings.Contains(a, "| sh") || strings.Contains(a, "| bash") || strings.Contains(a, "IEX") {
			t.Errorf("%s: artifact fetch-only — tidak boleh pipe-to-shell/IEX:\n%s", kind, a)
		}
	}
	// PowerShell variant memakai Invoke-WebRequest + header token.
	ps, _ := renderDeliveryArtifact("powershell-script", "http://u", "tok", "lst_x")
	if !strings.Contains(ps, "Invoke-WebRequest") || !strings.Contains(ps, "X-Sim-Token") {
		t.Errorf("powershell template salah:\n%s", ps)
	}
}

func TestRenderDeliveryArtifactUnknownKind(t *testing.T) {
	_, err := renderDeliveryArtifact("implant-bin", "http://u", "tok", "lst_x")
	if err == nil || !strings.Contains(err.Error(), "bash-script") {
		t.Errorf("kind asing harus ditolak dengan daftar dari korpus: %v", err)
	}
}

func TestPayloadGenerateUsesLiveListener(t *testing.T) {
	s := listenerStartForTest(t, nil)
	id, _ := s.Fields["listener_id"].(string)
	url, _ := s.Fields["url"].(string)
	defer ListenerControl().Run(context.Background(), registry.Input{
		TaskID: "u_lst", Params: map[string]any{"action": "stop", "listener_id": id},
	}, nopEmitter{})

	workdir := t.TempDir()
	out, err := PayloadGenerate().Run(context.Background(), registry.Input{
		TaskID:  "u_pg",
		Workdir: workdir,
		Params:  map[string]any{"artifact": "bash-script", "listener_id": id},
	}, &wrapCollector{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Artifact adalah FILE di workdir + dideklarasikan (TOOLS.md §2).
	if len(out.Artifacts) != 1 {
		t.Fatalf("artifact file tidak dideklarasikan: %+v", out.Artifacts)
	}
	if _, err := os.Stat(filepath.Join(workdir, out.Artifacts[0].Name)); err != nil {
		t.Fatalf("file artifact tidak ada di workdir: %v", err)
	}
	content, _ := out.Summary.Fields["content"].(string)
	if !strings.Contains(content, url) {
		t.Errorf("content harus memuat URL listener hidup %q:\n%s", url, content)
	}
	if out.Summary.Counters["artifact_bytes"] != int64(len(content)) {
		t.Errorf("counter artifact_bytes salah: %v", out.Summary.Counters)
	}
}

func TestPayloadGenerateUnknownListenerRejected(t *testing.T) {
	if _, err := PayloadGenerate().Run(context.Background(), registry.Input{
		TaskID: "u_pg_ghost",
		Params: map[string]any{"artifact": "bash-script", "listener_id": "lst_ghost_zzzz"},
	}, &wrapCollector{}); err == nil || !strings.Contains(err.Error(), "tidak ditemukan") {
		t.Errorf("listener hantu harus ditolak jelas: %v", err)
	}
}

func FuzzRenderDeliveryArtifact(f *testing.F) {
	// Checklist §6.4: renderer menerima URL/token/id dari registry —
	// input aneh tidak boleh panic, marker wajib selalu ada, ukuran
	// harus dalam batas atau error.
	f.Add("bash-script", "http://127.0.0.1:9/b", "tok", "lst_x")
	f.Add("one-liner", "http://x/\"; rm -rf /", "tok with spaces", "lst_x")
	f.Add("implant", "", "", "")
	f.Add("one-liner", "http://x/\"; rm -rf /", "tok", "lst_x")
	f.Fuzz(func(t *testing.T, kind, fetchURL, token, listenerID string) {
		out, err := renderDeliveryArtifact(kind, fetchURL, token, listenerID)
		if err != nil {
			return
		}
		if !strings.Contains(out, "agent1337 SIMULATION") {
			t.Fatalf("marker hilang untuk kind %q", kind)
		}
		if len(out) > payloadArtifactMax {
			t.Fatalf("artifact %d byte lolos batas", len(out))
		}
		// Invariant fetch-only: tidak ada eksekusi ter-interpolasi.
		for _, bad := range []string{"| sh", "| bash", "IEX", "; rm"} {
			if strings.Contains(out, bad) {
				t.Fatalf("artifact memuat pola eksekusi %q:\n%s", bad, out)
			}
		}
	})
}
