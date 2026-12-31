package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"agent1337/internal/llm"
)

// loopCompactionPrefix menandai pesan ringkasan yang disuntikkan di
// tengah giliran. Prefix dipakai untuk mengganti ringkasan sebelumnya,
// bukan menumpuknya, saat kompaksi terjadi lagi.
const loopCompactionPrefix = "COMPACTED IN-TURN TOOL HISTORY"

type loopCompactionState struct {
	summary string
	count   int
	// revision naik sekali per penyesuaian in-turn yang berhasil; dipakai
	// event chat:context supaya UI bisa membuang pembaruan basi/duplikat.
	revision int
	// latest penyesuaian in-turn yang berhasil — nil berarti belum ada.
	latest *ContextInTurn
}

func isLoopCompactionSummary(m llm.Message) bool {
	return m.Role == llm.RoleUser && strings.HasPrefix(m.Content, loopCompactionPrefix)
}

type loopMessageGroup struct {
	start int // inclusive
	end   int // exclusive
}

// compactLoopContext meringkas pertukaran tool paling lama dari giliran
// yang sedang berjalan supaya request berikutnya kembali di bawah budget
// konteks model. Hanya pesan yang ditambahkan loop (setelah baseLen) yang
// boleh dibuang; system prompt, riwayat awal, dan pesan user giliran ini
// tidak pernah disentuh. Grup assistant(tool_calls)+tool_results selalu
// dibuang utuh agar protokol provider tetap valid.
//
// Ringkasan memakai jalur kompaksi yang sama dengan riwayat (satu
// panggilan LLM murah); bila penjumlah gagal atau tidak tersedia, transkrip
// ringkas deterministik dipakai sebagai fallback sehingga giliran tetap
// berlanjut alih-alih berhenti sebagai parsial.
func (r *Runtime) compactLoopContext(
	ctx context.Context,
	client *llm.Client,
	convID string,
	msgs []llm.Message,
	baseLen int,
	tools []llm.ToolDefinition,
	budget int,
	state *loopCompactionState,
) ([]llm.Message, bool) {
	if budget <= 0 || baseLen < 0 || baseLen > len(msgs) {
		return msgs, false
	}
	excess := estimateContextTokens(msgs, tools) - budget
	if excess <= 0 {
		return msgs, false
	}

	var groups []loopMessageGroup
	for i := baseLen; i < len(msgs); {
		if isLoopCompactionSummary(msgs[i]) {
			i++
			continue
		}
		if msgs[i].Role == llm.RoleAssistant && len(msgs[i].ToolCalls) > 0 {
			j := i + 1
			for j < len(msgs) && msgs[j].Role == llm.RoleTool {
				j++
			}
			if j > i+1 {
				groups = append(groups, loopMessageGroup{start: i, end: j})
				i = j
				continue
			}
		}
		i++
	}
	if len(groups) == 0 {
		return msgs, false
	}

	// Sisakan ruang untuk ringkasan + sedikit headroom supaya tidak
	// memanggil penjumlah di setiap iterasi.
	summaryReserve := compactionSummaryMaxChars/3 + 160
	headroom := min(4096, max(256, budget/8))
	need := excess + summaryReserve + headroom

	dropCount := 0
	freed := 0
	for dropCount < len(groups) && freed < need {
		g := groups[dropCount]
		freed += estimateContextTokens(msgs[g.start:g.end], nil)
		dropCount++
	}
	if dropCount == 0 {
		return msgs, false
	}

	dropped := make([]llm.Message, 0)
	dropSet := make([]bool, len(msgs))
	for _, g := range groups[:dropCount] {
		for i := g.start; i < g.end; i++ {
			dropSet[i] = true
			dropped = append(dropped, msgs[i])
		}
	}

	prevSummary := state.summary
	transcriptLimit := compactionTranscriptMaxChars
	overhead := estimateContextTokens(compactionRequestMessages(buildCompactionPrompt(prevSummary, "")), nil)
	if remaining := budget - overhead; remaining > 0 {
		transcriptLimit = min(transcriptLimit, remaining*3)
	} else {
		transcriptLimit = 0
	}

	transcript := ""
	if transcriptLimit > 0 {
		transcript = loopMessagesTranscript(dropped, transcriptLimit)
	}

	nextSummary := ""
	disposition := ContextInTurnCondensed
	// Bukti permintaan ke provider, dicatat terpisah dari disposisi isi.
	// "none" = tidak ada yang dikirim (belum ada client, jeda aktif, atau
	// tidak ada transkrip); "failed"/"canceled" = isi SUDAH dikirim lalu
	// tidak ada jawaban yang dipakai. UI tidak boleh menyimpulkan yang satu
	// dari yang lain.
	request := SummaryRequestNone
	paused := r.summaryPaused(convID)
	// Penjumlah dilewati selama jeda setelah kegagalan terakhir (kebijakan
	// yang sama dengan jalur riwayat tersimpan): provider yang tumbang
	// tidak menerima satu panggilan ringkasan lagi di setiap kompaksi.
	// Pembatalan (Stop) BUKAN kegagalan provider dan tidak memulai jeda.
	if transcript != "" && r.summarize != nil && !paused {
		summary, err := r.summarize(ctx, client, buildCompactionPrompt(prevSummary, transcript))
		switch {
		case isUserCancel(ctx, err):
			// Permintaan sudah dikirim lalu dibatalkan (Stop) sebelum jawaban
			// dipakai. Bukan kegagalan provider; tidak ada jeda.
			request = SummaryRequestCanceled
			r.log.Info("agent: in-turn compaction summarizer canceled, using condensed history", "conv", convID)
		case errors.Is(err, errNoSummaryClient):
			// Tidak ada client giliran: tidak ada yang dikirim, bukan gagal.
			request = SummaryRequestNone
		case errors.Is(err, errSummaryTooLarge) || errors.Is(err, errChatInputTooLarge):
			// Ditolak di lokal karena budget SEBELUM jaringan: provider tidak
			// pernah menerima isi percakapan untuk permintaan ini. Dilaporkan
			// sebagai dilewati, bukan gagal, dan tidak memulai jeda.
			request = SummaryRequestSkipped
			r.log.Info("agent: in-turn summary request does not fit the budget, using condensed history", "conv", convID)
		case err != nil || strings.TrimSpace(summary) == "":
			// Kegagalan dan jawaban kosong/tidak lengkap: provider SUDAH menerima
			// isi percakapan dan tidak mengembalikan ringkasan yang bisa dipakai.
			// Itu yang dilaporkan — dan provider tidak diminta lagi selama jeda.
			request = SummaryRequestFailed
			r.pauseSummaries(convID)
			paused = true
			r.log.Warn("agent: in-turn compaction summarizer failed, using condensed history",
				"conv", convID, "err", err)
		default:
			nextSummary = truncateStr(strings.TrimSpace(summary), compactionSummaryMaxChars)
			disposition = ContextInTurnSummary
			request = SummaryRequestSucceeded
		}
	}
	if nextSummary == "" {
		fallback := loopFallbackSummary(dropped)
		if prevSummary != "" && fallback != "" {
			nextSummary = prevSummary + "\n" + fallback
		} else if fallback != "" {
			nextSummary = fallback
		} else {
			nextSummary = prevSummary
		}
	}
	if nextSummary == "" {
		nextSummary = fmt.Sprintf("%d earlier tool exchange(s) were omitted.", dropCount)
	}
	nextSummary = truncateStr(nextSummary, compactionSummaryMaxChars)

	nextCount := state.count + dropCount
	summaryMsg := llm.Message{
		Role: llm.RoleUser,
		Content: fmt.Sprintf(
			"%s — %d tool exchange(s) from this turn were compacted to stay within the model context window. "+
				"Continue the task using this digest and the remaining recent results.\n\n%s",
			loopCompactionPrefix, nextCount, nextSummary),
	}

	out := make([]llm.Message, 0, len(msgs)+1)
	out = append(out, msgs[:baseLen]...)
	out = append(out, summaryMsg)
	for i := baseLen; i < len(msgs); i++ {
		if dropSet[i] || isLoopCompactionSummary(msgs[i]) {
			continue
		}
		out = append(out, msgs[i])
	}

	if estimateContextTokens(out, tools) > budget {
		// Budget ruang awal tidak menyisakan tempat untuk ringkasan.
		// Buang pesan ringkasan dulu; kalau pesan awal sendiri sudah muat,
		// giliran masih bisa lanjut tanpa ringkasan.
		withoutSummary := make([]llm.Message, 0, len(out)-1)
		withoutSummary = append(withoutSummary, out[:baseLen]...)
		withoutSummary = append(withoutSummary, out[baseLen+1:]...)
		if estimateContextTokens(withoutSummary, tools) > budget {
			return msgs, false
		}
		out = withoutSummary
		disposition = ContextInTurnOmitted
	}

	state.summary = nextSummary
	state.count = nextCount
	state.revision++
	// Laporkan apa yang BENAR-BENAR muat di request ini, bukan apa yang
	// dicoba: ringkasan bisa jadi dibuang di atas kalau budget terlalu ketat.
	state.latest = &ContextInTurn{
		Revision:        state.revision,
		Exchanges:       nextCount,
		LatestExchanges: dropCount,
		Disposition:     disposition,
		SummaryRequest:  request,
		Paused:          paused,
		EstimatedTokens: estimateContextTokens(out, tools),
		InputBudget:     budget,
	}
	return out, true
}

// loopMessagesTranscript merender pesan-pesan tool dari giliran berjalan
// yang akan dibuang menjadi transkrip ringkas untuk penjumlah. Argumen
// tool dan hasil dipotong per blok supaya nama tool tetap terlihat walau
// payload-nya besar.
func loopMessagesTranscript(messages []llm.Message, limit int) string {
	if limit <= 0 {
		return ""
	}
	const blockLimit = 1500
	var b strings.Builder
	const sep = "\n\n"
	for _, m := range messages {
		var block string
		switch m.Role {
		case llm.RoleAssistant:
			if len(m.ToolCalls) > 0 {
				var calls []string
				for _, tc := range m.ToolCalls {
					args := tc.Function.Arguments
					if len(args) > 300 {
						args = truncateUTF8(args, 300) + "…"
					}
					calls = append(calls, tc.Function.Name+"("+args+")")
				}
				block = "[assistant tools] " + strings.Join(calls, "; ")
				if strings.TrimSpace(m.Content) != "" {
					block += " " + m.Content
				}
			} else {
				block = "[assistant] " + m.Content
			}
		case llm.RoleTool:
			block = "[tool result " + m.ToolCallID + "] " + m.Content
		default:
			block = "[" + m.Role + "] " + m.Content
		}
		block = truncateUTF8(block, blockLimit)
		if b.Len()+len(block)+len(sep) > limit {
			remaining := limit - b.Len() - len(sep)
			if remaining > 160 {
				b.WriteString(truncateUTF8(block, remaining))
				b.WriteString(sep)
			}
			break
		}
		b.WriteString(block)
		b.WriteString(sep)
	}
	return strings.TrimSpace(b.String())
}

func loopFallbackSummary(messages []llm.Message) string {
	const fallbackLimit = 2000
	text := loopMessagesTranscript(messages, fallbackLimit)
	if strings.TrimSpace(text) == "" {
		return fmt.Sprintf("%d earlier messages were omitted.", len(messages))
	}
	return "Condensed earlier tool activity:\n" + text
}

func truncateUTF8(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "")
}
