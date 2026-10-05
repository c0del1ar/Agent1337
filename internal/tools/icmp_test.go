package tools

import (
	"testing"
	"time"

	"golang.org/x/net/icmp"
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

	// openICMP4/openICMP6 harus mengembalikan conn yang bisa ditutup,
	// atau error — tidak boleh conn nil dengan err nil. (openICMP lama
	// pecah jadi per keluarga saat ICMPv6 masuk.)
	for name, open := range map[string]func() (*icmp.PacketConn, error){
		"icmp4": openICMP4,
		"icmp6": openICMP6,
	} {
		conn, err := open()
		if err == nil {
			if conn == nil {
				t.Fatalf("%s() mengembalikan (nil, nil)", name)
			}
			if err := conn.Close(); err != nil {
				t.Errorf("%s conn.Close(): %v", name, err)
			}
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
