package taskmgr

import (
	"sync"

	"agent1337/internal/store"
)

// RingBuffer menyimpan N baris log terakhir di memori (default 10.000,
// ≈4MB) untuk re-attach UI ke task yang sedang jalan tanpa query DB.
type RingBuffer struct {
	mu    sync.Mutex
	buf   []store.LogRow
	head  int // posisi tulis berikutnya
	size  int
	count int
}

// NewRingBuffer membuat ring buffer berkapasitas cap.
func NewRingBuffer(cap int) *RingBuffer {
	if cap <= 0 {
		cap = 1
	}
	return &RingBuffer{buf: make([]store.LogRow, cap), size: cap}
}

// Add menambah satu baris (menimpa terlama bila penuh).
func (r *RingBuffer) Add(row store.LogRow) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf[r.head] = row
	r.head = (r.head + 1) % r.size
	if r.count < r.size {
		r.count++
	}
}

// Snapshot mengembalikan baris terurut (lama → baru).
func (r *RingBuffer) Snapshot() []store.LogRow {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]store.LogRow, 0, r.count)
	if r.count < r.size {
		out = append(out, r.buf[:r.count]...)
		return out
	}
	out = append(out, r.buf[r.head:]...)
	out = append(out, r.buf[:r.head]...)
	return out
}

// After mengembalikan baris dengan seq > afterSeq (terurut naik, maks limit).
func (r *RingBuffer) After(afterSeq int64, limit int) []store.LogRow {
	all := r.Snapshot()
	var out []store.LogRow
	for _, row := range all {
		if row.Seq > afterSeq {
			out = append(out, row)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}
