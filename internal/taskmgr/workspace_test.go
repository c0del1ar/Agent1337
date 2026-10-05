package taskmgr

// Multi-workspace (PLAN/08 post-MVP): task milik percakapan terikat
// proyek menulis folder kerjanya di root proyek, bukan workspace utama.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateRoutesWorkdirToProjectWorkspace(t *testing.T) {
	m, db := newTestManager(t)
	ctx := context.Background()
	// conversations bersifat FK: ID percakapan harus benar-benar ada.
	projectConv, err := db.CreateConversation(ctx, "project", "ws_clientA")
	if err != nil {
		t.Fatal(err)
	}
	generalConv, err := db.CreateConversation(ctx, "general", "")
	if err != nil {
		t.Fatal(err)
	}

	project := filepath.Join(t.TempDir(), "clientA")
	resultsPrefix := filepath.Join(project, "Results")
	m.SetWorkspaceResolver(func(convID string) (string, bool) {
		if convID == projectConv.ID {
			return project, true
		}
		return "", false
	})

	// Task terikat proyek → workdir di bawah folder proyek.
	pt, err := m.Submit(gateTool(), nil, projectConv.ID)
	if err != nil {
		t.Fatalf("Submit proyek: %v", err)
	}
	if !strings.HasPrefix(pt.Workdir, resultsPrefix) {
		t.Errorf("workdir proyek = %s, ingin di bawah %s", pt.Workdir, resultsPrefix)
	}

	// Percakapan umum → workspace utama (perilaku lama).
	ut, err := m.Submit(gateTool(), nil, generalConv.ID)
	if err != nil {
		t.Fatalf("Submit umum: %v", err)
	}
	if strings.HasPrefix(ut.Workdir, project) {
		t.Errorf("workdir umum = %s, tidak boleh di folder proyek", ut.Workdir)
	}

	// Tanpa resolver sama sekali → perilaku lama penuh walau percakapan
	// punya workspace_id (percakapan + task di DB manager kedua).
	m2, db2 := newTestManager(t)
	soloConv, err := db2.CreateConversation(ctx, "solo", "ws_clientA")
	if err != nil {
		t.Fatal(err)
	}
	t3, err := m2.Submit(gateTool(), nil, soloConv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(t3.Workdir, "clientA") {
		t.Errorf("tanpa resolver workdir = %s, tidak boleh menyentuh proyek", t3.Workdir)
	}
}
