package tools

import (
	"context"
	"net"
	"os"
	"sync/atomic"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

var icmpSeq atomic.Uint32

// icmpCapable memeriksa apakah proses boleh membuka socket ICMP
// (privileged ip4 atau unprivileged udp4 via ping_group_range).
// Dipanggil sekali per run untuk memutuskan degrade ke TCP.
func icmpCapable() bool {
	c, err := openICMP()
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func openICMP() (*icmp.PacketConn, error) {
	// Unprivileged dulu (Linux ping_group_range), lalu privileged.
	if c, err := icmp.ListenPacket("udp4:icmp", "0.0.0.0"); err == nil {
		return c, nil
	}
	return icmp.ListenPacket("ip4:icmp", "0.0.0.0")
}

// pingICMP mengirim ICMP echo dan menunggu reply per host. Socket
// dibuka per probe agar bisa paralel tanpa pencocokan ID antar goroutine.
func pingICMP(ctx context.Context, ip string, timeout time.Duration) (string, int64) {
	conn, err := openICMP()
	if err != nil {
		return "error", 0
	}
	defer conn.Close()

	deadline := time.Now().Add(timeout)
	if err := conn.SetDeadline(deadline); err != nil {
		return "error", 0
	}

	dst := &net.IPAddr{IP: net.ParseIP(ip)}
	if dst.IP == nil {
		return "error", 0
	}

	body := &icmp.Echo{
		ID:   os.Getpid() & 0xffff,
		Seq:  int(icmpSeq.Add(1)) & 0xffff,
		Data: []byte("agent1337-probe"),
	}
	msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Code: 0, Body: body}
	wb, err := msg.Marshal(nil)
	if err != nil {
		return "error", 0
	}

	start := time.Now()
	if _, err := conn.WriteTo(wb, dst); err != nil {
		if ctx.Err() != nil {
			return "canceled", 0
		}
		return "error", 0
	}

	rb := make([]byte, 1500)
	for {
		n, peer, err := conn.ReadFrom(rb)
		if err != nil {
			if ctx.Err() != nil {
				return "canceled", 0
			}
			return "no_response", time.Since(start).Milliseconds()
		}
		rtt := time.Since(start).Milliseconds()
		if peerAddr, ok := peer.(*net.IPAddr); ok && !peerAddr.IP.Equal(dst.IP) {
			continue // reply host lain — baca ulang sampai deadline
		}
		m, err := icmp.ParseMessage(1, rb[:n]) // protokol ICMPv4 = 1
		if err != nil {
			continue
		}
		// Balasan harus milik probe ini. Tanpa cek ID/Seq, echo reply dari
		// probe lain yang kebetulan lewat di socket yang sama akan dipakai
		// sebagai bukti host hidup.
		if echo, ok := m.Body.(*icmp.Echo); ok {
			if m.Type == ipv4.ICMPTypeEchoReply &&
				echo.ID == body.ID && echo.Seq == body.Seq {
				return "live", rtt
			}
		}
		// Destination unreachable: router/host menjawab, jadi host tidak hidup
		// — laporkan sekarang, jangan tunggu sampai deadline habis.
		//
		// Kode sebelumnya wrote `errors.Is(err, os.ErrDeadlineExceeded)`
		// di titik ini, padahal `err` sudah pasti nil (casus di atas sudah
		// continue). Percabangan itu tidak pernah bisa true — sama seperti
		// kolom gate_decided_at yang tidak pernah terseleksi.
		if m.Type == ipv4.ICMPTypeDestinationUnreachable {
			return "no_response", rtt
		}
		// Selain itu (mis. echo reply milik probe lain): baca lagi.
	}
}
