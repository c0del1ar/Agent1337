package store

// Proyek multi-workspace (PLAN/08 post-MVP): kolom conversations.
// workspace_id + DAO-nya. Kosong = percakapan umum ("Tasks").

import (
	"context"
	"testing"
)

func TestConversationWorkspaceRoundTrip(t *testing.T) {
	db := openCompactionDB(t)
	ctx := context.Background()

	general, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatalf("CreateConversation umum: %v", err)
	}
	project, err := db.CreateConversation(ctx, "", "ws_abc")
	if err != nil {
		t.Fatalf("CreateConversation proyek: %v", err)
	}

	got, err := db.GetConversation(ctx, general.ID)
	if err != nil || got.WorkspaceID != "" {
		t.Fatalf("general = %+v/%v, ingin workspace kosong", got, err)
	}
	got, err = db.GetConversation(ctx, project.ID)
	if err != nil || got.WorkspaceID != "ws_abc" {
		t.Fatalf("project = %+v/%v, ingin ws_abc", got, err)
	}

	list, err := db.ListConversations(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]string{}
	for _, c := range list {
		byID[c.ID] = c.WorkspaceID
	}
	if byID[general.ID] != "" || byID[project.ID] != "ws_abc" {
		t.Fatalf("list = %v, workspace_id salah", byID)
	}
}

func TestListConversationsByWorkspace(t *testing.T) {
	db := openCompactionDB(t)
	ctx := context.Background()

	for _, ws := range []string{"ws_a", "ws_a", "ws_b", ""} {
		if _, err := db.CreateConversation(ctx, "", ws); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListConversationsByWorkspace(ctx, "ws_a", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("ws_a = %d percakapan, ingin 2", len(got))
	}
	for _, c := range got {
		if c.WorkspaceID != "ws_a" {
			t.Errorf("workspaceID = %q, ingin ws_a", c.WorkspaceID)
		}
	}
	if other, err := db.ListConversationsByWorkspace(ctx, "ws_b", 10); err != nil || len(other) != 1 {
		t.Fatalf("ws_b = %d/%v, ingin 1", len(other), err)
	}
	if none, err := db.ListConversationsByWorkspace(ctx, "ws_x", 10); err != nil || len(none) != 0 {
		t.Fatalf("ws_x = %d/%v, ingin 0", len(none), err)
	}
}
