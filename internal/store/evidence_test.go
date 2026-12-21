package store

import (
	"context"
	"fmt"
	"testing"
)

func TestAttachmentBelongsToProjectLargeProject(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	project := "ws_large"
	other := "ws_other"

	// Target attachment lives in an older conversation; create more than
	// the old fixed 500-conversation window to prove lookup is not paginated
	// by a small page.
	oldest, err := db.CreateConversation(ctx, "oldest", project)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE conversations SET updated_at = 1 WHERE id = ?`, oldest.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, Message{
		ID: "m_oldest", ConversationID: oldest.ID, Role: "user", Content: "file",
		Attachments: []string{"a_target"}, CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 520; i++ {
		conv, err := db.CreateConversation(ctx, fmt.Sprintf("newer-%d", i), project)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := db.InsertMessage(ctx, Message{
				ID: "m_other", ConversationID: conv.ID, Role: "user", Content: "other",
				Attachments: []string{"a_other"}, CreatedAt: 1,
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	otherConv, err := db.CreateConversation(ctx, "other", other)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.InsertMessage(ctx, Message{
		ID: "m_cross", ConversationID: otherConv.ID, Role: "user", Content: "cross",
		Attachments: []string{"a_cross"}, CreatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		project, att string
		want         bool
	}{
		{project, "a_target", true},
		{project, "a_other", true},
		{project, "a_cross", false},
		{other, "a_cross", true},
		{project, "a_missing", false},
		{"", "a_target", false},
	} {
		got, err := db.AttachmentBelongsToProject(ctx, tc.project, tc.att)
		if err != nil {
			t.Fatalf("AttachmentBelongsToProject(%q,%q): %v", tc.project, tc.att, err)
		}
		if got != tc.want {
			t.Errorf("AttachmentBelongsToProject(%q,%q) = %v, want %v", tc.project, tc.att, got, tc.want)
		}
	}
}
