package store

// GetConversationAttachmentIDs: himpunan attachment hidup per percakapan.
// Ini yang membuat file yang dilampirkan user di giliran sebelumnya masih
// bisa dirujuk model sepanjang sesi — jadi kebocor antar percakapan adalah
// bug yang harus tertangkap test, bukan hal yang subtle.

import (
	"context"
	"reflect"
	"testing"
)

func TestGetConversationAttachmentIDs(t *testing.T) {
	db := openRTDB(t)
	ctx := context.Background()

	first, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}

	// CreatedAt eksplisit supaya urutan kronologis tidak bergantung pada
	// monotonisitas ULID.
	msgs := []Message{
		{ConversationID: first.ID, Role: "user", Content: "lihat ini", CreatedAt: 100,
			Attachments: []string{"att_a"}},
		{ConversationID: first.ID, Role: "assistant", Content: "ok", CreatedAt: 200},
		{ConversationID: first.ID, Role: "user", Content: "dan ini", CreatedAt: 300,
			Attachments: []string{"att_b", "att_a"}},
		{ConversationID: second.ID, Role: "user", Content: "milik lain", CreatedAt: 400,
			Attachments: []string{"att_z"}},
	}
	for _, m := range msgs {
		if err := db.InsertMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}

	// Kronologis + unik: att_a muncul sekali, di posisi attachment pertamanya.
	got, err := db.GetConversationAttachmentIDs(ctx, first.ID)
	if err != nil {
		t.Fatalf("GetConversationAttachmentIDs: %v", err)
	}
	if want := []string{"att_a", "att_b"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ids = %v, mau %v", got, want)
	}

	// Percakapan lain tidak boleh ikut melihat attachment milik ini.
	got, err = db.GetConversationAttachmentIDs(ctx, second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"att_z"}; !reflect.DeepEqual(got, want) {
		t.Errorf("ids percakapan kedua = %v, mau %v", got, want)
	}

	// Percakapan tanpa attachment: kosong, bukan error.
	empty, err := db.CreateConversation(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	got, err = db.GetConversationAttachmentIDs(ctx, empty.ID)
	if err != nil {
		t.Fatalf("percakapan kosong: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("ids percakapan kosong = %v, mau kosong", got)
	}

	// Id percakapan yang tidak ada: kosong, bukan error — pemanggil tidak
	// boleh gagal hanya karena percakapan belum ada.
	got, err = db.GetConversationAttachmentIDs(ctx, "tidak-ada")
	if err != nil {
		t.Fatalf("id percakapan asing: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("ids percakapan asing = %v, mau kosong", got)
	}
}
