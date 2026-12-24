package main

// chat_binding.go — binding giliran chat: kirim, retry, lanjut, antrean,
// dan stop percakapan. Otorisasi tool tetap di gateway; file ini hanya
// menjembatani UI ke runtime agent.

import (
	"context"
	"fmt"
	"strings"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"

	"agent1337/internal/agent"
)

// ChatStop membatalkan giliran aktif percakapan ini beserta SELURUH worker
// yang masih hidup — tombol Stop di composer. Gagal karena memang tidak
// ada giliran berjalan bukan error aplikasi.
func (a *App) ChatStop(convID string) error {
	return a.agent.StopTurn(a.ctx, convID)
}

// ChatSend menjalankan satu giliran agent di goroutine terpisah; UI
// mengikuti lewat event chat:delta / chat:tool / chat:done. Return
// error hanya untuk kegagalan awal (mis. giliran lain berjalan).
func (a *App) ChatSend(convID, text string, attachmentIDs []string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("pesan kosong")
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := a.agent.Send(ctx, convID, text, attachmentIDs); err != nil {
			a.logger.Warn("app: chat send failed", "err", err)
			if a.ctx != nil && a.ctx.Value("events") != nil {
				wailsruntime.EventsEmit(a.ctx, "chat:done", map[string]any{
					"convId": convID, "reason": "error", "error": err.Error(),
				})
			}
		}
	}()
	return nil
}

// ChatRetry re-executes a failed/stopped user turn as a retry Run linked
// to the conversation's latest Run.
func (a *App) ChatRetry(convID, text string, attachmentIDs []string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("pesan kosong")
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := a.agent.Retry(ctx, convID, text, attachmentIDs); err != nil {
			a.logger.Warn("app: chat retry failed", "err", err)
			if a.ctx != nil && a.ctx.Value("events") != nil {
				wailsruntime.EventsEmit(a.ctx, "chat:done", map[string]any{
					"convId": convID, "reason": "error", "error": err.Error(),
				})
			}
		}
	}()
	return nil
}

// ChatContinue melanjutkan giliran yang berhenti karena iteration cap
// (tombol "Continue" di UI) tanpa menambah pesan user baru. UI mengikuti
// lewat event chat:delta / chat:tool / chat:done, sama seperti ChatSend.
func (a *App) ChatContinue(convID string) error {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		if err := a.agent.Continue(ctx, convID); err != nil {
			a.logger.Warn("app: chat continue failed", "err", err)
			if a.ctx != nil && a.ctx.Value("events") != nil {
				wailsruntime.EventsEmit(a.ctx, "chat:done", map[string]any{
					"convId": convID, "reason": "error", "error": err.Error(),
				})
			}
		}
	}()
	return nil
}

// ChatQueueList mengembalikan giliran yang menunggu di antrean runtime.
// UI memakainya untuk menyusun ulang tampilan setelah reload: event
// chat:queue yang sudah terjadi tidak akan diulang.
func (a *App) ChatQueueList() []agent.QueueInfo {
	return a.agent.Queue()
}

// ChatQueueRemove membatalkan satu giliran antrean, termasuk pesan user
// yang sudah tercatat di riwayat.
func (a *App) ChatQueueRemove(id string) bool {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return a.agent.QueueRemove(ctx, id)
}
