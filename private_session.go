package main

// Sesi Private/Ephemeral: percakapan yang berjalan normal selama aktif
// tetapi seluruh state lokalnya dibuang saat ditutup atau saat aplikasi
// start/shutdown berikutnya. Audit + approval tetap berlaku.

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/store"
)

// ConversationCreatePrivate membuat percakapan ephemeral (Private mode).
func (a *App) ConversationCreatePrivate(workspaceID string) (store.Conversation, error) {
	if err := a.validateConversationWorkspace(workspaceID); err != nil {
		return store.Conversation{}, err
	}
	return a.db.CreatePrivateConversation(a.ctx, "", workspaceID)
}

func (a *App) validateConversationWorkspace(workspaceID string) error {
	if workspaceID == "" {
		return nil
	}
	list, err := a.loadWorkspaces()
	if err != nil {
		return err
	}
	for _, w := range list {
		if w.ID == workspaceID {
			return nil
		}
	}
	return errWorkspaceNotFound(workspaceID)
}

// purgeEphemeralConversation membersihkan seluruh state percakapan
// ephemeral: DB rows, workdir task, folder screenshot browser, flow
// in-memory gateway, dan sesi browser private.
func (a *App) purgeEphemeralConversation(ctx context.Context, convID string) error {
	if a.agent != nil {
		a.agent.QueueDropConversation(ctx, convID)
		a.agent.DropUnsavedChatResponses(convID)
		a.agent.DropConversationContext(convID)
	}
	if a.browser != nil {
		_ = a.browser.Close(ctx, convID)
	}
	root, hasProject := workspaceRootForConversation(ctx, a.db, convID)
	rep, err := a.db.PurgeEphemeralConversation(ctx, convID)
	if err != nil {
		return err
	}
	if a.gateway != nil {
		a.gateway.DropEphemeralTraffic(convID)
	}
	for _, wd := range rep.Workdirs {
		paths := []string{wd}
		if strings.HasSuffix(wd, ".tmp") {
			paths = append(paths, strings.TrimSuffix(wd, ".tmp"))
		}
		for _, p := range paths {
			if err := os.RemoveAll(p); err != nil {
				a.logger.Warn("private: remove workdir", "path", p, "err", err)
			}
		}
	}
	roots := []string{a.workspace}
	if hasProject && root != "" {
		roots = append(roots, root)
	}
	for _, r := range roots {
		if r == "" {
			continue
		}
		for _, sub := range []string{"browser", "computer"} {
			dir := filepath.Join(r, "Attachments", sub, convID)
			if err := os.RemoveAll(dir); err != nil {
				a.logger.Warn("private: remove captured screenshots", "path", dir, "err", err)
			}
		}
	}
	return nil
}

// purgeStaleEphemeralSessions membersihkan sisa sesi private dari run
// sebelumnya (crash/forced quit) — sesi private tidak boleh bertahan
// melewati restart.
func (a *App) purgeStaleEphemeralSessions(ctx context.Context) {
	ids, err := a.db.ListEphemeralConversationIDs(ctx)
	if err != nil {
		a.logger.Warn("private: list stale sessions", "err", err)
		return
	}
	for _, id := range ids {
		if err := a.purgeEphemeralConversation(ctx, id); err != nil {
			a.logger.Warn("private: purge stale session", "id", id, "err", err)
		}
	}
	if len(ids) > 0 {
		a.logger.Info("private: purged stale ephemeral sessions", "count", len(ids))
	}
}

func errWorkspaceNotFound(id string) error {
	return &workspaceNotFoundError{id: id}
}

type workspaceNotFoundError struct{ id string }

func (e *workspaceNotFoundError) Error() string { return "proyek " + e.id + " tidak ditemukan" }
