// Package perf adalah satu sumber kebenaran untuk mode "Smart Agent":
// pengaturan user yang menurunkan pemakaian CPU, memori, dan jaringan saat
// agent menjalankan tool.
//
// Kenapa package terpisah: batas konkurensi hidup di tiga tempat berbeda —
// agent (tool call serentak), gateway (worker paralel di dalam satu tool),
// dan taskmgr (worker pool + laju event). Ketiganya harus membaca angka yang
// SAMA, dan tidak boleh ada yang mengimpor yang lain (agent → gateway →
// taskmgr sudah berlapis). Package ini hanya bergantung pada store.
//
// Setting dibaca per keputusan, bukan di-cache: satu SELECT primary-key ke
// SQLite jauh lebih murah daripada pekerjaan yang dihematnya, dan mode yang
// baru dinyalakan harus langsung berlaku pada giliran berikutnya — bukan
// setelah restart.
package perf

import (
	"context"
	"strings"

	"agent1337/internal/store"
)

// SettingSmartAgent adalah kunci settings mode hemat resource.
//
// Hanya ditulis lewat SettingsSave (jalur user/frontend). Tidak ada tool
// yang bisa menyalakannya, jadi model tidak dapat mengubah batas resource
// atas namanya sendiri.
const SettingSmartAgent = "perf.smart_agent"

// Nilai yang dipakai saat Smart Agent aktif.
//
// Angkanya sengaja kecil, bukan sekadar "setengah": tujuan mode ini adalah
// perangkat tetap responsif saat scan berat berjalan, dan tool-tool ini
// menghabiskan waktu di jaringan — menurunkan paralelisme hampir tidak
// memperlambat hasil, tapi memotong jumlah koneksi dan goroutine aktif
// secara drastis.
const (
	// ToolConcurrency adalah batas atas param "concurrency" per tool
	// (discover_hosts, web_fuzz, dns_records, ...). Model boleh meminta
	// lebih; gateway yang menurunkan.
	ToolConcurrency = 2

	// ParallelToolCalls adalah jumlah tool call yang dijalankan serentak
	// dalam satu iterasi model.
	ParallelToolCalls = 2

	// ConcurrentWorkers adalah jumlah worker multi-agent yang boleh hidup
	// bersamaan. Cap penuh 10 worker berarti 10 loop LLM + 10 taskmgr job
	// sekaligus — beban terberat yang bisa dibuat aplikasi ini sendiri.
	ConcurrentWorkers = 3

	// StreamFlushIntervalMS adalah jeda minimum antar event stream ke UI.
	// 120 ms ≈ 8 pembaruan/detik: masih terasa hidup, tapi seperempat
	// jumlah lintasan bridge + render dibanding 50 ms.
	StreamFlushIntervalMS = 120

	// TaskBatchIntervalMS adalah interval flush event task ke UI. Task log
	// bisa sangat ramai pada scan besar; 500 ms memotong jumlah event
	// setengah tanpa mengubah isi akhirnya.
	TaskBatchIntervalMS = 500
)

// Enabled membaca setting perf.smart_agent. Gagal baca diperlakukan
// fail-open ke perilaku penuh: mode hemat yang aktif tanpa sengaja akan
// memperlambat pekerjaan user tanpa ia tahu sebabnya.
func Enabled(ctx context.Context, db *store.DB) bool {
	if db == nil {
		return false
	}
	raw, ok, err := db.GetSetting(ctx, SettingSmartAgent)
	if err != nil || !ok {
		return false
	}
	switch strings.ToLower(unquote(raw)) {
	case "true", "1", "on", "yes":
		return true
	}
	return false
}

// unquote menerima nilai JSON (`"true"`, hasil SettingsSave) maupun teks
// polos (settings yang ditulis manual lewat SQL).
func unquote(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, `"`)
	s = strings.TrimSuffix(s, `"`)
	return strings.TrimSpace(s)
}

// ToolConcurrencyLimit mengembalikan batas konkurensi untuk satu tool:
// nilai default-nya sendiri saat mode normal, atau ToolConcurrency saat
// Smart Agent aktif.
func ToolConcurrencyLimit(ctx context.Context, db *store.DB, normal int) int {
	if !Enabled(ctx, db) {
		return normal
	}
	if normal > ToolConcurrency {
		return ToolConcurrency
	}
	return normal
}

// ParallelToolLimit mengembalikan jumlah tool call serentak untuk satu
// iterasi, dengan default normal yang diberikan pemanggil.
func ParallelToolLimit(ctx context.Context, db *store.DB, normal int) int {
	if !Enabled(ctx, db) {
		return normal
	}
	if normal > ParallelToolCalls {
		return ParallelToolCalls
	}
	return normal
}

// WorkerLimit mengembalikan cap worker multi-agent.
func WorkerLimit(ctx context.Context, db *store.DB, normal int) int {
	if !Enabled(ctx, db) {
		return normal
	}
	if normal > ConcurrentWorkers {
		return ConcurrentWorkers
	}
	return normal
}

// StreamFlushInterval mengembalikan jeda flush stream untuk UI.
func StreamFlushInterval(ctx context.Context, db *store.DB, normalMS int) int {
	if !Enabled(ctx, db) {
		return normalMS
	}
	if normalMS < StreamFlushIntervalMS {
		return StreamFlushIntervalMS
	}
	return normalMS
}

// TaskBatchInterval mengembalikan interval flush event task.
func TaskBatchInterval(ctx context.Context, db *store.DB, normalMS int) int {
	if !Enabled(ctx, db) {
		return normalMS
	}
	if normalMS < TaskBatchIntervalMS {
		return TaskBatchIntervalMS
	}
	return normalMS
}
