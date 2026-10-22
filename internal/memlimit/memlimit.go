// Package memlimit memasang batas memori lunak (soft memory limit) untuk
// runtime Go.
//
// Kenapa perlu: tanpa batas, heap Go tumbuh mengikuti alokasi puncak dan
// baru menyusut lambat. Di aplikasi desktop, memori yang ditahan berarti
// tekanan pada seluruh mesin (swap, cache OS terdesak) — persis keluhan
// "device terasa berat" yang tidak terlihat di profil CPU. Soft limit
// membuat GC bekerja lebih rajin MENJELANG batas, bukan setelah OOM.
//
// Batas ini tidak pernah membunuh proses: ia hanya memandu GC. Nilai yang
// terlalu rendah memicu GC terus-menerus, jadi batasnya diambil dari RAM
// sistem dengan lantai yang longgar, dan env GOMEMLIMIT milik user selalu
// menang.
package memlimit

import (
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

const (
	// floor adalah batas bawah: di mesin kecil, memaksa GC di bawah ini
	// hanya membakar CPU tanpa menghemat memori yang berarti.
	floor = 512 << 20 // 512 MiB
	// ceiling menjaga aplikasi tetap waras di mesin dengan RAM sangat
	// besar — heap sebesar itu berarti ada kebocoran, bukan beban normal.
	ceiling = 4 << 30 // 4 GiB
	// share adalah porsi RAM yang boleh dipakai heap sebelum GC agresif.
	// 60% menyisakan ruang untuk webview, file cache, dan proses lain.
	share = 60
)

// Apply memasang soft memory limit dan mengembalikan nilai yang dipakai
// (0 berarti tidak dipasang — env GOMEMLIMIT sudah diatur user).
func Apply() int64 {
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) != "" {
		// User sudah memilih; jangan menimpanya.
		return 0
	}
	total, ok := totalMemory()
	if !ok || total <= 0 {
		return 0
	}
	limit := total / 100 * share
	if limit < floor {
		limit = floor
	}
	if limit > ceiling {
		limit = ceiling
	}
	debug.SetMemoryLimit(limit)
	return limit
}

// totalMemory membaca RAM fisik. Linux adalah target utama; platform lain
// mengembalikan false dan aplikasi berjalan dengan perilaku default Go.
func totalMemory() (int64, bool) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(line, "MemTotal:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return 0, false
		}
		kb, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			return 0, false
		}
		return kb * 1024, true
	}
	return 0, false
}
