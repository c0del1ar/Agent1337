package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestCreatePrivateConversationAndPurge(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()

	priv, err := db.CreatePrivateConversation(ctx, "private", "ws_p")
	if err != nil {
		t.Fatalf("CreatePrivateConversation: %v", err)
	}
	if !priv.Ephemeral {
		t.Fatal("CreatePrivateConversation harus Ephemeral=true")
	}
	normal, _ := db.CreateConversation(ctx, "normal", "ws_p")
	if normal.Ephemeral {
		t.Fatal("CreateConversation biasa tidak boleh Ephemeral")
	}
	got, err := db.GetConversation(ctx, priv.ID)
	if err != nil || !got.Ephemeral {
		t.Fatalf("GetConversation ephemeral=%v err=%v", got.Ephemeral, err)
	}
	list, _ := db.ListConversations(ctx, 10)
	found := false
	for _, c := range list {
		if c.ID == priv.ID && c.Ephemeral {
			found = true
		}
	}
	if !found {
		t.Fatalf("ListConversations tidak membawa ephemeral: %+v", list)
	}
	ids, _ := db.ListEphemeralConversationIDs(ctx)
	if len(ids) != 1 || ids[0] != priv.ID {
		t.Fatalf("ListEphemeralConversationIDs = %v", ids)
	}

	// Seed state milik percakapan private.
	if err := db.InsertMessage(ctx, Message{
		ConversationID: priv.ID, Role: "user", Content: "hi", Attachments: []string{"a_priv1"},
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	if err := db.InsertAttachment(ctx, Attachment{
		ID: "a_priv1", Filename: "t.txt", Path: "/tmp/t.txt", SHA256: "x", SizeBytes: 1, Kind: "targets", CreatedAt: 1,
	}); err != nil {
		t.Fatalf("InsertAttachment: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO tasks (id, conversation_id, tool, tool_version, status, params, workdir, created_at)
		VALUES ('t_priv1', ?, 'port_scan', '1', 'completed', '{}', '/tmp/priv-task', 1)`, priv.ID); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	if _, err := db.InsertTrafficFlow(ctx, TrafficFlow{
		ProjectID: "ws_p", ConversationID: priv.ID, Method: "GET", URL: "https://example.com/", Host: "example.com",
	}); err != nil {
		t.Fatalf("InsertTrafficFlow: %v", err)
	}
	if err := db.SaveCompaction(ctx, CompactionRow{
		ConversationID: priv.ID, Summary: "s", CoveredUntil: "m1", MessageCount: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatalf("SaveCompaction: %v", err)
	}

	// Purge non-ephemeral ditolak.
	if _, err := db.PurgeEphemeralConversation(ctx, normal.ID); err == nil {
		t.Fatal("purge percakapan non-ephemeral harus ditolak")
	}

	rep, err := db.PurgeEphemeralConversation(ctx, priv.ID)
	if err != nil {
		t.Fatalf("PurgeEphemeralConversation: %v", err)
	}
	if rep.Tasks != 1 || len(rep.Workdirs) != 1 || rep.Workdirs[0] != "/tmp/priv-task" {
		t.Errorf("report task/workdir salah: %+v", rep)
	}
	if rep.TrafficFlows != 1 || len(rep.AttachmentIDs) != 1 || rep.Messages != 1 {
		t.Errorf("report traffic/attachment/messages salah: %+v", rep)
	}

	if _, err := db.GetConversation(ctx, priv.ID); err == nil {
		t.Error("conversation private masih ada setelah purge")
	}
	if msgs, _ := db.ListMessages(ctx, priv.ID); len(msgs) != 0 {
		t.Errorf("messages tersisa: %d", len(msgs))
	}
	var n int
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM attachments WHERE id='a_priv1'`).Scan(&n)
	if n != 0 {
		t.Error("attachment row tersisa")
	}
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE id='t_priv1'`).Scan(&n)
	if n != 0 {
		t.Error("task row tersisa")
	}
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM traffic_flows WHERE conversation_id=?`, priv.ID).Scan(&n)
	if n != 0 {
		t.Error("traffic flow tersisa")
	}
	_ = db.QueryRowContext(ctx, `SELECT count(*) FROM compaction WHERE conversation_id=?`, priv.ID).Scan(&n)
	if n != 0 {
		t.Error("compaction tersisa")
	}
	// Percakapan normal tidak tersentuh.
	if _, err := db.GetConversation(ctx, normal.ID); err != nil {
		t.Errorf("percakapan normal ikut hilang: %v", err)
	}
}

func TestMessageErrorKindRoundTripAndSearch(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "app.db"), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	ctx := context.Background()
	conv, _ := db.CreateConversation(ctx, "err", "")
	if err := db.InsertMessage(ctx, Message{
		ConversationID: conv.ID, Role: "system_error",
		Content: "Connection lost while contacting the provider", ErrorKind: "network",
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	msgs, err := db.ListMessages(ctx, conv.ID)
	if err != nil || len(msgs) != 1 || msgs[0].ErrorKind != "network" {
		t.Fatalf("ErrorKind round-trip = %+v err=%v", msgs, err)
	}
	ids, err := db.SearchConversationIDsByContent(ctx, "connection lost", 10)
	if err != nil || len(ids) != 1 || ids[0] != conv.ID {
		t.Fatalf("SearchConversationIDsByContent = %v err=%v", ids, err)
	}
}
