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
