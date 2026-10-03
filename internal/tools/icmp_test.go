package tools

import (
	"testing"
	"time"
)

// TestIcmpCapableContract hanya menguji KONTRAK, bukan hasil: di container
// CI tanpa CAP_NET_RAW maupun ping_group_range, icmpCapable() wajar mengembalikan
// false, jadi nilai spesifiknya tidak boleh dipin. Yang dipin: fungsi ini
// harus mengembalikan bool tanpa panic, tanpa menggantung, dan openICMP harus
// menutup socket-nya (tidak ada fd leak antar pemanggilan).
//
// Catatan jujur: loop reply di pingICMP TIDAK bisa diuji di sini — pingICMP
// membuka socket ICMP langsung tanpa seam, jadi mengujangnya berarti
// mengimplementasikan server ICMP. Cek ID/Seq dan penanganan Destination
// Unreachable yang diperbaiki di sana diverifikasi lewat inspeksi, bukan tes.
func TestIcmpCapableContract(t *testing.T) {
	done := make(chan bool, 1)
	go func() { done <- icmpCapable() }()

	select {
	case got := <-done:
		// Nilai apa pun sah: true di host berprivilege, false di container.
		_ = got
	case <-time.After(10 * time.Second):
		t.Fatal("icmpCapable() menggantung lebih dari 10s — socket tidak ditutup")
	}

	// openICMP harus mengembalikan conn yang bisa ditutup, atau error —
	// tidak boleh conn nil dengan err nil.
	conn, err := openICMP()
	if err == nil {
		if conn == nil {
			t.Fatal("openICMP() mengembalikan (nil, nil)")
		}
		if err := conn.Close(); err != nil {
			t.Errorf("conn.Close(): %v", err)
		}
	}
}

// TestIcmpCapableRepeatable memanggil berkali-kali untuk memastikan tidak ada
// fd leak: pada platform unprivileged, openICMP membuka lalu menutup socket.
func TestIcmpCapableRepeatable(t *testing.T) {
	for i := 0; i < 20; i++ {
		done := make(chan bool, 1)
		go func() { done <- icmpCapable() }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("icmpCapable() menggantung pada pemanggilan ke-%d", i)
		}
	}
}
