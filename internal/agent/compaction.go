package agent

// Kompaksi konteks (PLAN/13 §5 #3). Riwayat yang jatuh di luar
// HistoryBudgetChars tidak lagi hilang diam-diam: saat pemotongan
// membuang lebih dari compactionThresholdPct dari seluruh riwayat,
// bagian yang dibuang diringkas dengan SATU panggilan LLM murah, dan
// ringkasannya disuntikkan BuildContext di depan riwayat yang tersisa.
//
// Kompaksi bersifat inkremental: ringkasan lama tidak pernah diringkas
// ulang dari nol — hanya pesan yang belum tercakup (ID > covered_until)
// yang masuk transkrip, digabung dengan ringkasan sebelumnya. covered
// bergerak maju mengikuti ID pesan tersimpan; ULID monoton, jadi
// perbandingan leksikografis cukup.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"agent1337/internal/llm"
	"agent1337/internal/store"
)

var errIncompleteCompaction = errors.New("agent: provider did not complete the context summary")

// errSummaryCanceled: ringkasan dibatalkan (Stop) sebelum jawaban. Bukan
// kegagalan provider — tidak memulai jeda dan tidak dilaporkan sebagai gagal.
var errSummaryCanceled = errors.New("agent: context summary canceled")

// errSummaryTooLarge: permintaan ringkasan ditolak di lokal karena tidak muat
// di budget. Provider tidak dihubungi; bukan kegagalan provider.
var errSummaryTooLarge = errors.New("agent: context summary request does not fit the budget")

// classifySummaryError memetakan error ringkasan ke tiga kelas yang berbeda
// bagi pengguna: dibatalkan, ditolak lokal (budget), atau kegagalan provider.
// Hanya kelas terakhir yang memulai jeda satu menit.
func classifySummaryError(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, errNoSummaryClient):
		return err
	case isUserCancel(ctx, err):
		return errSummaryCanceled
	case errors.Is(err, errChatInputTooLarge):
		return fmt.Errorf("%w: %v", errSummaryTooLarge, err)
	default:
		return err
	}
}

// isUserCancel melaporkan apakah error ini adalah pembatalan oleh user
// (Stop), bukan kegagalan provider. Hanya context.Canceled yang dihitung:
// context.DeadlineExceeded pada ctx giliran berarti giliran kehabisan waktu
// (timeout), yang produk perlakukan sebagai KEGAGALAN (lihat
// endInterruptedTurn) — jadi ia tetap memulai jeda seperti kegagalan lain.
func isUserCancel(ctx context.Context, err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, errSummaryCanceled) {
		return true
	}
	// The turn's own context is gone because the user stopped it (not a
	// deadline): a store or client error caused by that is a cancellation.
	return errors.Is(ctx.Err(), context.Canceled)
}

const (
	// compactionThresholdPct: kompaksi baru berjalan hanya bila potongan
	// yang AKAN dibuang melebihi persentase ini dari seluruh riwayat.
	// Di bawah ambang, pemotongan biasa dianggap cukup — satu panggilan
	// LLM per giliran justru pemborosan.
	compactionThresholdPct = 30
	// compactionSummaryMaxChars menahan ukuran ringkasan yang disimpan:
	// ringkasan hidup DI LUAR budget riwayat (seperti ledger), jadi tanpa
	// batas ia bisa tumbuh melewati penghematan yang dituju.
	compactionSummaryMaxChars = 4_000
	// compactionTranscriptMaxChars menahan transkrip yang dikirim ke
	// penjumlah. transkrip diambil dari yang TERLAMA, dan covered_until
	// hanya maju sampai pesan yang benar-benar masuk transkrip — sisanya
	// dikompaksi ulang di giliran berikutnya (konvergen, tidak hilang).
	compactionTranscriptMaxChars = 60_000
)

// storeRowCost memperkirakan biaya konteks satu baris pesan tersimpan.
// Ini bukan tokenisasi: seluruh sistem memakai 4 char ≈ 1 token
// (PLAN/02 §4.3), dan yang penting di sini adalah KONSISTENSI —
// historyTrim dan BuildContext memakai fungsi yang sama, jadi potongan
// yang dihitung kompaksi identik dengan potongan yang benar-benar
// dibuang.
//
// Biaya tool call dihitung dari argumen JSON-nya, biaya tool result dari
// payload ringkas yang benar-benar dikirim ke model (toolResultPayload) —
// bukan dari teks mentah yang tersimpan.
func storeRowCost(m store.Message) int {
	c := len(messageBody(m.Content, m.Inputs))
	for _, tc := range m.ToolCalls {
		args, _ := json.Marshal(tc.Args)
		c += len(tc.Name) + len(args)
	}
	for _, tr := range m.ToolResults {
		c += len(toolResultPayload(tr))
	}
	return c
}

// compactableHistory menyaring baris yang tidak pernah masuk konteks
// model. system_error difilter SEBELUM perhitungan budget supaya
// akuntansi biaya identik dengan proto yang dibangun BuildContext —
// historyToProto melewatkannya.
func compactableHistory(history []store.Message) []store.Message {
	out := history[:0:0]
	for _, m := range history {
		if m.Role == "user" || m.Role == "assistant" {
			out = append(out, m)
		}
	}
	return out
}

// historyTrim memotong riwayat TERSIMPAN dari yang terbaru sampai budget
// habis. Satuan pemotongan adalah BARIS TERSIMPAN, bukan pesan proto:
// hasil tool tersimpan di baris yang sama dengan panggilannya, jadi
// pemotongan per baris secara konstruksi tidak mungkin meninggalkan
// pesan tool tanpa pasangan — bug yang mungkin terjadi di pemotongan
// lama yang memotong per pesan proto.
//
// Baris TERBARU tidak pernah dibuang: kalau ia sendiri melebihi budget,
// budget dilampaui oleh satu baris itu saja. Konteks terbaru adalah
// yang paling bernilai, dan mengosongkan seluruh riwayat akan memicu
// kompaksi ulang di setiap giliran tanpa memberi model apa pun.
//
// totalChars adalah biaya seluruh riwayat sebelum pemotongan; dipakai
// kompaksi untuk ambang 30%.
func historyTrim(history []store.Message, budget int) (kept []store.Message, droppedChars, totalChars int) {
	if len(history) == 0 {
		return nil, 0, 0
	}
	// Biaya dihitung SEKALI per baris. storeRowCost memarshal argumen tool
	// call dan payload tool result, jadi menghitungnya tiga kali untuk
	// baris yang sama (total, pemotongan, kept) membuang kerja pada setiap
	// giliran.
	costs := make([]int, len(history))
	for i, m := range history {
		costs[i] = storeRowCost(m)
		totalChars += costs[i]
	}
	remaining := budget
	i := len(history) - 1
	for ; i >= 0; i-- {
		cost := costs[i]
		if cost > remaining && i < len(history)-1 {
			break
		}
		remaining -= cost
	}
	kept = history[i+1:]
	keptChars := 0
	for j := i + 1; j < len(history); j++ {
		keptChars += costs[j]
	}
	return kept, totalChars - keptChars, totalChars
}

// uncoveredMessages mengembalikan pesan yang belum tercakup ringkasan:
// ID-nya > coveredUntil. coveredUntil kosong berarti belum pernah
// dikompaksi — semuanya belum tercakup.
func uncoveredMessages(history []store.Message, coveredUntil string) []store.Message {
	if coveredUntil == "" {
		return history
	}
	for i, m := range history {
		if m.ID > coveredUntil {
			return history[i:]
		}
	}
	return nil
}

// compactionTranscript merender pesan yang belum tercakup menjadi
// transkrip teks untuk penjumlah, dibatasi compactionTranscriptMaxChars.
// Mengembalikan transkrip, ID pesan tersimpan TERAKHIR yang masuk, dan
// jumlah pesannya.
func compactionTranscript(history []store.Message, limit int) (text, lastID string, count int) {
	var b strings.Builder
	included := 0
	const separator = "\n\n"
	for _, m := range history {
		var block string
		switch m.Role {
		case "user":
			block = "[user] " + messageBody(m.Content, m.Inputs)
		case "assistant":
			if len(m.ToolCalls) == 0 {
				block = "[assistant] " + m.Content
				break
			}
			var calls []string
			for _, tc := range m.ToolCalls {
				args, _ := json.Marshal(tc.Args)
				calls = append(calls, tc.Name+"("+string(args)+")")
			}
			block = "[assistant] (" + strings.Join(calls, "; ") + ")"
			if m.Content != "" {
				block += " " + m.Content
			}
			for _, tr := range m.ToolResults {
				block += "\n[tool result] " + toolResultPayload(tr)
			}
		default:
			continue
		}
		if b.Len()+len(block)+len(separator) > limit {
			const marker = "\n[Long message excerpt]"
			if b.Len() > 0 || limit <= len(marker)+len(separator) {
				break
			}
			block = strings.ToValidUTF8(block[:limit-len(marker)-len(separator)], "") + marker
		}
		b.WriteString(block)
		b.WriteString(separator)
		included++
		lastID = m.ID
	}
	return b.String(), lastID, included
}

// compactionSummarizer adalah seam test: satu panggilan LLM murah yang
// mengubah transkrip menjadi ringkasan. Pemanggil selalu menyerahkan client
// giliran yang SUDAH ditangkap (route + kredensial yang sama dengan chat);
// penjumlah tidak pernah menyelesaikan ulang route sendiri. Ia mengembalikan
// errNoSummaryClient bila client nil — ringkasan dilewati, bukan dikirim ke
// route lain. Test menukarnya dengan fungsi palsu.
type compactionSummarizer func(ctx context.Context, client *llm.Client, transcript string) (string, error)

// errNoSummaryClient: tidak ada client giliran untuk penjumlahan (mis. worker
// tanpa emitter). Ringkasan dilewati supaya isi percakapan tidak pernah
// dikirim ke route yang diselesaikan ulang dari settings.
var errNoSummaryClient = errors.New("agent: no turn client available for the context summary")

const compactionSystemPrompt = `You summarize the earlier history of a security-scanning agent's conversation, for the agent's own context (its budget had to drop these messages). Write a compact factual digest of at most 400 words: the user's goals, decisions made, tools invoked with their key parameters, task IDs worth chaining (as task:<id>), findings with their numbers, errors, and anything left unresolved. Bullet style, no padding, no advice to the agent. Never invent anything that is not in the transcript. If a previous summary is provided, extend it — do not repeat it verbatim.`

func compactionRequestMessages(prompt string) []llm.Message {
	return []llm.Message{
		{Role: llm.RoleSystem, Content: compactionSystemPrompt},
		{Role: llm.RoleUser, Content: prompt},
	}
}

// buildCompactionPrompt menyusun pesan user untuk panggilan penjumlah.
// Ringkasan sebelumnya ikut supaya hasilnya kumulatif.
func buildCompactionPrompt(prevSummary, transcript string) string {
	var b strings.Builder
	if prevSummary != "" {
		b.WriteString("Previous summary (covers messages OLDER than the transcript below):\n")
		b.WriteString(prevSummary)
		b.WriteString("\n\n")
	}
	b.WriteString("TRANSCRIPT of messages not covered yet (oldest first):\n\n")
	b.WriteString(transcript)
	b.WriteString("\nReturn ONLY the updated summary text.")
	return b.String()
}

// compactHistory memeriksa ambang dan menjalankan kompaksi atas riwayat
// yang SUDAH dimuat. Return error hanya untuk pemanggil yang mau mencatat —
// pemanggil di runtime TIDAK menggagalkan giliran karena kompaksi gagal;
// giliran tetap berjalan dengan pemotongan diam seperti dulu.
//
// Jalur giliran memuat riwayat sekali lalu memakai snapshot yang sama untuk
// kompaksi dan perakitan konteks (contextForTurn). Riwayat tidak berubah di
// antara keduanya: kompaksi hanya menulis tabel compactions, bukan messages.
func (r *Runtime) compactHistory(ctx context.Context, client *llm.Client, convID string, history []store.Message) error {
	rows := compactableHistory(history)
	kept, dropped, total := historyTrim(rows, HistoryBudgetChars)
	if total == 0 || dropped*100 <= compactionThresholdPct*total {
		return nil
	}
	return r.summarizeDroppedHistory(ctx, client, convID, rows[:len(rows)-len(kept)], 0)
}

func (r *Runtime) summarizeDroppedHistory(ctx context.Context, client *llm.Client, convID string, droppedRows []store.Message, budget int) error {
	if r.summarize == nil {
		return nil
	}
	if client == nil {
		// Tidak ada client giliran: lewati tanpa dianggap gagal. Isi
		// percakapan tidak pernah dikirim ke route yang diselesaikan ulang.
		return errNoSummaryClient
	}
	// Pembatalan oleh user kapan pun — termasuk sebelum provider dihubungi —
	// bukan kegagalan provider. Bungkus seluruh fungsi supaya error store
	// yang muncul karena ctx dibatalkan pun diklasifikasikan sebagai cancel.
	if isUserCancel(ctx, ctx.Err()) {
		return errSummaryCanceled
	}
	return r.summarizeDroppedHistoryLive(ctx, client, convID, droppedRows, budget)
}

func (r *Runtime) summarizeDroppedHistoryLive(ctx context.Context, client *llm.Client, convID string, droppedRows []store.Message, budget int) error {
	prev, hasPrev, err := r.db.GetCompaction(ctx, convID)
	if err != nil {
		// Gagal baca lokal sebelum provider dihubungi: bukan kegagalan
		// provider. Stop tetap Stop; selain itu "tidak tersedia".
		return classifyReadError(ctx, err)
	}
	prevSummary := ""
	prevCount := 0
	if hasPrev {
		if prev.FormatVersion != store.CurrentCompactionFormat {
			return fmt.Errorf("agent: unsupported saved compaction format %d", prev.FormatVersion)
		}
		prevSummary = prev.Summary
		prevCount = prev.MessageCount
	}

	// Yang perlu diringkas HANYA bagian yang jatuh keluar budget dan
	// belum tercakup ringkasan lama. Pesan yang masih di dalam budget
	// tidak perlu — model tetap melihat teks aslinya.
	toSummarize := uncoveredMessages(droppedRows, prevCoveredUntil(hasPrev, prev))
	if len(toSummarize) == 0 {
		// Ambang kena tapi tidak ada pesan baru di luar cakupan (semua
		// yang dibuang sudah diringkas giliran sebelumnya) — tidak ada
		// kerja baru, jangan buang panggilan LLM.
		return nil
	}

	if budget <= 0 {
		budget = llm.ChatInputBudget(0)
	}
	overhead := estimateContextTokens(compactionRequestMessages(buildCompactionPrompt(prevSummary, "")), nil)
	remaining := budget - overhead
	if remaining <= 0 {
		return fmt.Errorf("%w: no room for the summary request", errSummaryTooLarge)
	}
	// The text estimator charges one token per three bytes, rounded up
	// per message. The two wrapper messages are already accounted for.
	limit := min(remaining, compactionTranscriptMaxChars/3) * 3
	transcript, lastID, included := compactionTranscript(toSummarize, limit)
	if lastID == "" {
		return fmt.Errorf("%w: no transcript fits", errSummaryTooLarge)
	}
	summary, err := r.summarize(ctx, client, buildCompactionPrompt(prevSummary, transcript))
	if err != nil {
		if classified := classifySummaryError(ctx, err); classified != err {
			return classified
		}
		return fmt.Errorf("agent: compaction summarizer: %w", err)
	}
	if strings.TrimSpace(summary) == "" {
		return fmt.Errorf("agent: compaction returned an empty summary")
	}
	summary = truncateStr(summary, compactionSummaryMaxChars)
	// Penyimpanan adalah bagian dari penjumlahan, bukan langkah terpisah:
	// Stop atau batas waktu yang jatuh saat MENULIS harus diklasifikasikan
	// persis seperti saat meminta ke provider. Sebaliknya, kegagalan
	// penyimpanan lokal (disk penuh, dsb.) bukan kegagalan provider —
	// provider sudah menjawab dengan baik.
	if err := r.db.SaveCompaction(ctx, store.CompactionRow{
		ConversationID: convID,
		Summary:        summary,
		FormatVersion:  store.CurrentCompactionFormat,
		CoveredUntil:   lastID,
		MessageCount:   prevCount + included,
		UpdatedAt:      time.Now().Unix(),
	}); err != nil {
		return classifyPersistenceError(ctx, err)
	}
	return nil
}

// classifyPersistenceError membedakan apa yang bisa gagal saat MENYIMPAN
// ringkasan yang sudah berhasil dibuat:
//   - Stop (context.Canceled dari user) → errSummaryCanceled. Bukan kegagalan
//     provider; tidak ada jeda.
//   - apa pun lain (disk penuh, batas waktu giliran, dsb.) → errSummaryStore.
//     Provider SUDAH menjawab dengan baik — penyimpanan lokal yang gagal —
//     jadi ini tidak boleh memulai jeda provider.
var errSummaryStore = errors.New("agent: context summary could not be saved")

// errSummaryUnavailable: ringkasan tersimpan TIDAK BISA DIBACA dari
// penyimpanan lokal SEBELUM provider dihubungi. Bukan kegagalan provider
// (tidak ada yang dikirim), bukan Stop, dan bukan gagal simpan. Tidak ada
// jeda; tapi riwayat yang tidak bisa diakses tidak boleh dianggap "tidak
// ada ringkasan" lalu dibuang diam-diam.
var errSummaryUnavailable = errors.New("agent: saved context summary could not be read")

// classifyReadError menglasifikasikan kegagalan baca lokal SEBELUM ada
// percobaan ke provider. Stop tetap Stop (bukan kegagalan); batas waktu
// giliran dan error store lain adalah "tidak tersedia" — provider sehat,
// tidak ada jeda.
func classifyReadError(ctx context.Context, err error) error {
	if isUserCancel(ctx, err) || errors.Is(err, context.Canceled) {
		return errSummaryCanceled
	}
	return fmt.Errorf("%w: %v", errSummaryUnavailable, err)
}

func classifyPersistenceError(ctx context.Context, err error) error {
	if isUserCancel(ctx, err) || errors.Is(err, context.Canceled) {
		return errSummaryCanceled
	}
	return fmt.Errorf("%w: %v", errSummaryStore, err)
}

// prevCoveredUntil mengekstrak penanda cakupan dari baris yang sudah
// ada. Dipisah supaya compactIfNeeded tetap terbaca: cakupan baru
// dimulai SETELAH cakupan lama.
func prevCoveredUntil(hasPrev bool, prev store.CompactionRow) string {
	if !hasPrev {
		return ""
	}
	return prev.CoveredUntil
}
