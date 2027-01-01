package main

// conversations_binding.go — binding percakapan: buat, cari, daftar,
// ambil detail, dan hapus. Sesi Private/Ephemeral bertetangga di
// private_session.go (create private + purge).

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"agent1337/internal/agent"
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
	var activeTurn *agent.ActiveChatTurn
	if a.agent != nil {
		activeTurn = a.agent.ActiveChatTurn(id)
		for _, pending := range a.agent.UnsavedChatResponses(id) {
			found := false
			for _, saved := range msgs {
				if saved.ID == pending.ID {
					found = true
					break
				}
			}
			if !found {
				msgs = append(msgs, pending)
			}
		}
		sort.SliceStable(msgs, func(i, j int) bool {
			if msgs[i].CreatedAt == msgs[j].CreatedAt {
				return msgs[i].ID < msgs[j].ID
			}
			return msgs[i].CreatedAt < msgs[j].CreatedAt
		})
	}
	detail := ConversationDetail{Conversation: conv, Messages: msgs, ActiveTurn: activeTurn}
	if slices.ContainsFunc(msgs, func(message store.Message) bool {
		return message.Role == "user" && len(message.Attachments) > 0
	}) {
		detail.AttachmentReceipts, err = a.db.ListConversationAttachmentReceipts(a.ctx, id)
		if err != nil {
			return ConversationDetail{}, err
		}
	}
	return detail, nil
}

// ConversationDetail payload ConversationGet.
type ConversationDetail struct {
	store.Conversation
	Messages           []store.Message           `json:"messages"`
	ActiveTurn         *agent.ActiveChatTurn     `json:"activeTurn,omitempty"`
	AttachmentReceipts []store.AttachmentReceipt `json:"attachmentReceipts"`
}

// ConversationDelete menghapus percakapan (artifact file tetap).
// Untuk percakapan Private/Ephemeral, seluruh state + artifact ikut
// dibersihkan.
func (a *App) ConversationDelete(id string) error {
	remove := func() error {
		if conv, err := a.db.GetConversation(a.ctx, id); err == nil && conv.Ephemeral {
			return a.purgeEphemeralConversation(a.ctx, id)
		}
		if a.agent != nil {
			a.agent.DropUnsavedChatResponses(id)
			a.agent.DropConversationContext(id)
		}
		return a.db.DeleteConversation(a.ctx, id)
	}
	if a.agent != nil {
		ctx, cancel := context.WithTimeout(a.ctx, 10*time.Second)
		defer cancel()
		return a.agent.CloseConversation(ctx, id, remove)
	}
	return remove()
}
