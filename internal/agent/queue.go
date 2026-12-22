package agent

import (
	"context"
	"time"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/store"
)

// Antrean giliran (PLAN/13 §5 #2).
//
// Dulu pesan kedua saat giliran pertama berjalan berakhir sebagai
// ErrTurnInProgress: user sudah mengetik dan mengirakannya terkirim,
// lalu pesannya hilang begitu saja. Sekarang pesan diantre, dan antrean
// dikuras berurutan oleh goroutine yang sedang memegang turnMu.
//
// Dua keputusan yang tidak bisa ditawar di sini:
//
//   - Pesan user ditulis ke riwayat SAAT antrean dibuat, bukan saat
//     giliran dijalankan. Kalau tidak, satu reload pesan (chat:done
//     memuat ulang dari DB) menghapus dari layar tepat bubble yang baru
//     diketik user.
//   - Giliran dari antrean memakai konteks sendiri. Item bisa menunggu
//     jauh melewati deadline pemanggil yang menaruhnya di sana; memakai
//     ctx pemanggil berarti menjalankan giliran yang sudah kedaluwarsa.

// queuedTurnTimeout batas giliran yang dijalankan dari antrean — sama
// dengan batas yang dipasang bridge (app.go ChatSend) supaya antrean
// tidak jadi jalur untuk melewati batas waktu.
const queuedTurnTimeout = 15 * time.Minute

// queuedTurn satu pesan user yang menunggu giliran.
type queuedTurn struct {
	id            string
	messageID     string
	convID        string
	text          string
	attachmentIDs []string
}

// QueueInfo isi event chat:queue dan hasil ChatQueueList. Position 0
// berarti dikeluarkan dari antrean — dikirim atau dibatalkan user.
type QueueInfo struct {
	ID       string `json:"id"`
	ConvID   string `json:"convId"`
	Text     string `json:"text"`
	Position int    `json:"position"`
}

// emitQueue memberi tahu UI perubahan antrean. Event opsional: tanpa
// emitter (unit test) diam saja.
func (r *Runtime) emitQueue(info QueueInfo) {
	if r.emit == nil {
		return
	}
	r.emit.Emit("chat:queue", info)
}

// enqueue menaruh satu giliran di antrean lalu memastikan ada yang
// menguras. Pesan user ditulis ke riwayat lebih dulu supaya antrean
// yang belum dijalankan tetap terlihat di percakapan.
func (r *Runtime) enqueue(ctx context.Context, convID, text string, attachmentIDs []string) error {
	msgID, err := r.persistUserMessage(ctx, convID, text, attachmentIDs)
	if err != nil {
		return err
	}
	item := queuedTurn{
		id:            "q_" + ulid.Make().String(),
		messageID:     msgID,
		convID:        convID,
		text:          text,
		attachmentIDs: attachmentIDs,
	}
	r.queueMu.Lock()
	r.queue = append(r.queue, item)
	pos := len(r.queue)
	r.queueMu.Unlock()
	r.emitQueue(QueueInfo{ID: item.id, ConvID: convID, Text: text, Position: pos})
	// Giliran yang sedang berjalan akan menguras antrean saat selesai
	// (defer pump). Kalau tidak ada giliran yang berjalan — mis. giliran
	// yang baru saja melepas turnMu tanpa sempat melihat antrean ini —
	// tugas pengurasan jatuh ke pemanggil; tanpa ini antrean menggantung.
	r.ensurePump()
	return nil
}

// queueEmpty melapor antrean kosong (dijaga queueMu).
func (r *Runtime) queueEmpty() bool {
	r.queueMu.Lock()
	defer r.queueMu.Unlock()
	return len(r.queue) == 0
}

// pop melepas kepala antrean.
func (r *Runtime) pop() (queuedTurn, bool) {
	r.queueMu.Lock()
	defer r.queueMu.Unlock()
	if len(r.queue) == 0 {
		return queuedTurn{}, false
	}
	item := r.queue[0]
	r.queue = r.queue[1:]
	return item, true
}

// pump melepas turnMu lalu menguras antrean. Dipanggil sebagai defer
// oleh siapa pun yang baru saja memegang turnMu (Send / Continue).
//
// Urutan FIFO dijamin oleh "satu goroutine memegang turnMu sepanjang
// pengurangan": antrean tidak pernah diurus dua goroutine sekaligus.
// TryLock yang gagal berarti giliran lain sempat grabbing di antara
// lepas dan ambil-kembali; item dibiarkan di kepala antrean dan giliran
// yang menang yang mengurasnya, jadi tidak ada item yang hilang atau
// dijalankan dua kali.
func (r *Runtime) pump() {
	for {
		r.turnMu.Unlock()
		if r.queueEmpty() {
			return
		}
		if !r.turnMu.TryLock() {
			return
		}
		item, ok := r.pop()
		if !ok {
			continue
		}
		// Konteks sendiri: giliran ini bisa menunggu di antrean jauh
		// melewati deadline pemanggil yang menaruhnya di sana.
		ctx, cancel := context.WithTimeout(context.Background(), queuedTurnTimeout)
		r.emitQueue(QueueInfo{ID: item.id, ConvID: item.convID, Position: 0})
		if err := r.sendLocked(ctx, item.convID, item.text, item.attachmentIDs, item.messageID, store.RunTriggerUserMessage, ""); err != nil {
			r.log.Warn("agent: queued turn failed", "conv", item.convID, "err", err)
		}
		cancel()
	}
}

// ensurePump mengambil alih pengurasan antrean kalau memang tidak ada
// giliran yang berjalan. TurnMu dipegang sebentar lalu dilepas lagi
// oleh pump.
func (r *Runtime) ensurePump() {
	if !r.turnMu.TryLock() {
		return
	}
	r.pump()
}

// Queue mengembalikan salinan antrean. UI memakainya untuk menyusun
// ulang tampilan setelah reload, saat event chat:queue yang sudah
// terjadi tidak akan diulang.
func (r *Runtime) Queue() []QueueInfo {
	r.queueMu.Lock()
	defer r.queueMu.Unlock()
	out := make([]QueueInfo, 0, len(r.queue))
	for i, it := range r.queue {
		out = append(out, QueueInfo{ID: it.id, ConvID: it.convID, Text: it.text, Position: i + 1})
	}
	return out
}

// QueueRemove membatalkan satu giliran antrean. Pesan user-nya sudah
// tersimpan di riwayat sejak antrean dibuat, jadi pembatalan juga
// menghapus pesannya — kalau tidak, percakapan akan menyimpan pesan yang
// sudah dibatalkan user dan tidak akan pernah dibalas.
func (r *Runtime) QueueRemove(ctx context.Context, id string) bool {
	r.queueMu.Lock()
	idx := -1
	for i, it := range r.queue {
		if it.id == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		r.queueMu.Unlock()
		return false
	}
	item := r.queue[idx]
	r.queue = append(r.queue[:idx:idx], r.queue[idx+1:]...)
	r.queueMu.Unlock()
	if err := r.db.DeleteMessage(ctx, item.messageID); err != nil {
		r.log.Warn("agent: delete cancelled queued message", "err", err)
	}
	r.emitQueue(QueueInfo{ID: item.id, ConvID: item.convID, Position: 0})
	return true
}

// QueueDropConversation membuang antrean milik satu percakapan — dipakai
// saat percakapan dihapus, supaya giliran tertunda tidak menyala lagi
// untuk percakapan yang sudah tidak ada.
func (r *Runtime) QueueDropConversation(ctx context.Context, convID string) int {
	var dropped []queuedTurn
	r.queueMu.Lock()
	keep := r.queue[:0]
	for _, it := range r.queue {
		if it.convID == convID {
			dropped = append(dropped, it)
			continue
		}
		keep = append(keep, it)
	}
	r.queue = keep
	r.queueMu.Unlock()
	for _, it := range dropped {
		if err := r.db.DeleteMessage(ctx, it.messageID); err != nil {
			r.log.Warn("agent: delete dropped queued message", "err", err)
		}
		r.emitQueue(QueueInfo{ID: it.id, ConvID: it.convID, Position: 0})
	}
	return len(dropped)
}
