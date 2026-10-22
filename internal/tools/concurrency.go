package tools

import "runtime"

// defaultConcurrencyCap adalah batas atas untuk nilai `concurrency` default
// yang diskalakan dengan jumlah CPU.
//
// Nilai default NumCPU×2 (dan ×4 untuk DNS) masuk akal di server yang hanya
// menjalankan scanner, tapi app ini desktop: renderer WebKit dan scanner
// berbagi CPU, file descriptor, dan bandwidth yang sama. Di mesin 16 core
// default ×4 berarti 64 koneksi serentak — cukup untuk membuat UI tersendat
// saat scan dimulai. Batas ini hanya menyentuh DEFAULT; plafon manifest
// (Max) tidak berubah, jadi pemanggil yang memang ingin agresif tetap bisa
// memintanya eksplisit, dan Smart Agent tetap menurunkannya ke 2.
const defaultConcurrencyCap = 32

// defaultConcurrency mengembalikan default `concurrency` = NumCPU×multiplier,
// dibatasi defaultConcurrencyCap dan minimal 1.
func defaultConcurrency(multiplier int) int64 {
	n := runtime.NumCPU() * multiplier
	if n > defaultConcurrencyCap {
		n = defaultConcurrencyCap
	}
	if n < 1 {
		n = 1
	}
	return int64(n)
}
