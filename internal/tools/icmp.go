package tools

import (
	"context"
	"errors"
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
		if m.Type == ipv4.ICMPTypeEchoReply {
			return "live", rtt
		}
		// Destination unreachable dsb: host atau router menjawab —
		// tetap tanda host tak hidup; lanjut baca sampai deadline.
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return "no_response", rtt
		}
	}
}
