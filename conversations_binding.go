package main

// conversations_binding.go — binding percakapan: buat, cari, daftar,
// ambil detail, dan hapus. Sesi Private/Ephemeral bertetangga di
// private_session.go (create private + purge).

import (
	"fmt"

	"agent1337/internal/store"
)

// ConversationCreate membuat percakapan baru. workspaceID mengikatnya
// ke proyek (Results/Attachments per proyek); kosong = percakapan umum.
func (a *App) ConversationCreate(workspaceID string) (store.Conversation, error) {
	if workspaceID != "" {
		list, err := a.loadWorkspaces()
		if err != nil {
			return store.Conversation{}, err
		}
		known := false
		for _, w := range list {
			if w.ID == workspaceID {
				known = true
				break
			}
		}
		if !known {
			return store.Conversation{}, fmt.Errorf("proyek %q tidak ditemukan", workspaceID)
		}
	}
	return a.db.CreateConversation(a.ctx, "", workspaceID)
}

// ConversationSearch mengembalikan id percakapan yang pesannya cocok
// dengan query (pencarian judul dilakukan di frontend; ini melengkapi isi).
func (a *App) ConversationSearch(query string) ([]string, error) {
	return a.db.SearchConversationIDsByContent(a.ctx, query, 200)
}

// ConversationList mengembalikan percakapan terbaru.
func (a *App) ConversationList() ([]store.Conversation, error) {
	return a.db.ListConversations(a.ctx, 100)
}

// ConversationGet mengembalikan pesan percakapan.
func (a *App) ConversationGet(id string) (ConversationDetail, error) {
	conv, err := a.db.GetConversation(a.ctx, id)
	if err != nil {
		return ConversationDetail{}, err
	}
	msgs, err := a.db.ListMessages(a.ctx, id)
	if err != nil {
		return ConversationDetail{}, err
	}
	return ConversationDetail{Conversation: conv, Messages: msgs}, nil
}

// ConversationDetail payload ConversationGet.
type ConversationDetail struct {
	store.Conversation
	Messages []store.Message `json:"messages"`
}

// ConversationDelete menghapus percakapan (artifact file tetap).
// Untuk percakapan Private/Ephemeral, seluruh state + artifact ikut
// dibersihkan.
func (a *App) ConversationDelete(id string) error {
	// Giliran antrean untuk percakapan ini dibuang lebih dulu: kalau
	// tidak, giliran tertunda bisa menyala untuk percakapan yang sudah
	// dihapus.
	if a.agent != nil {
		a.agent.QueueDropConversation(a.ctx, id)
	}
	if conv, err := a.db.GetConversation(a.ctx, id); err == nil && conv.Ephemeral {
		return a.purgeEphemeralConversation(a.ctx, id)
	}
	return a.db.DeleteConversation(a.ctx, id)
}
