package gateway

// Kelas offensive (ADR 0001): tool yang menyatakan registry.Tool.Offensive
// wajib punya program scope proyek yang dimuat, dan selalu diparkir untuk
// persetujuan user. Populasi tool lama tidak menyatakan kelas ini, jadi
// perilakunya tidak berubah — penegakan hanya menyentuh tool yang opt-in.

import (
	"context"
	"fmt"

	"agent1337/internal/programs"
	"agent1337/internal/registry"
)

// checkOffensiveScope mengizinkan panggilan tool offensive-class hanya
// bila mode Bug Hunting Platform aktif untuk proyek ini DAN proyek sudah
// memuat program scope (programs.ScopeLoaded — satu definisi "dimuat"
// bersama blok prompt). Mode MATI = toolkit netral: prasyarat program
// scope dilewati (tool tetap mengikuti gate persetujuan otonomi biasa).
// Pemanggil (Execute) meletakkan ini SETELAH deny list — larangan
// kebijakan user tetap menang — dan SEBELUM mode.
func (g *Gateway) checkOffensiveScope(ctx context.Context, convID string, tool *registry.Tool) bool {
	if !tool.Offensive {
		return true
	}
	if !programs.BugHuntingEnabledForConv(ctx, g.db, convID) {
		return true
	}
	return programs.ScopeLoaded(ctx, g.db, programs.WorkspaceIDFor(ctx, g.db, convID))
}

// offensiveBlockError pesan penolakan untuk model: sebut kelasnya, kenapa
// ditolak, dan ke mana harus pergi (ask_user) — model tidak boleh
// mencoba-coba memanggil ulang.
func offensiveBlockError(toolName string) string {
	return fmt.Sprintf("tool %s termasuk kelas offensive: proyek ini belum punya program scope yang dimuat — panggilan ditolak sebelum eksekusi. Jangan coba lagi; minta user memuat scope program (panel Scope / sinkronisasi program) lewat ask_user", toolName)
}
