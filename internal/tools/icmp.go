package tools

import (
	"context"
	"net"
	"os"
	"sync/atomic"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

var icmpSeq atomic.Uint32

// icmpCapable memeriksa apakah proses boleh membuka socket ICMP
// (privileged ip4/ip6 atau unprivileged udp via ping_group_range).
// Dipakai sekali per run untuk memutuskan degrade ke TCP.
func icmpCapable() bool {
	c4, c6 := icmpCaps()
	return c4 || c6
}

// icmpCaps memeriksa kapabilitas PER KELUARGA: IPv4 dan IPv6 butuh
// socket berbeda, dan host bisa punya satu tanpa yang lain.
func icmpCaps() (v4, v6 bool) {
	if c, err := openICMP4(); err == nil {
		c.Close()
		v4 = true
	}
	if c, err := openICMP6(); err == nil {
		c.Close()
		v6 = true
	}
	return v4, v6
}

func openICMP4() (*icmp.PacketConn, error) {
	// Unprivileged dulu (Linux ping_group_range), lalu privileged.
	if c, err := icmp.ListenPacket("udp4:icmp", "0.0.0.0"); err == nil {
		return c, nil
	}
	return icmp.ListenPacket("ip4:icmp", "0.0.0.0")
}

func openICMP6() (*icmp.PacketConn, error) {
	if c, err := icmp.ListenPacket("udp6:icmp", "::"); err == nil {
		return c, nil
	}
	return icmp.ListenPacket("ip6:ipv6-icmp", "::")
}

// icmp6Proto = 58 (ICMPv6). Konstanta bernama di x/net: iana.ProtocolICMP
// untuk v4, ProtocolIPv6ICMP untuk v6.
const icmp6Proto = 58

// pingICMP mengirim ICMP echo dan menunggu reply per host. Socket
// dibuka per probe agar bisa paralel tanpa pencocokan ID antar goroutine.
// Keluarga socket mengikuti alamat target: IPv4 → ICMPv4, IPv6 → ICMPv6.
func pingICMP(ctx context.Context, ip string, timeout time.Duration) (string, int64) {
	dst := net.ParseIP(ip)
	if dst == nil {
		return "error", 0
	}
	if dst.To4() != nil {
		return pingICMPFamily(ctx, dst, timeout, openICMP4, ipv4.ICMPTypeEcho, ipv4.ICMPTypeEchoReply,
			ipv4.ICMPTypeDestinationUnreachable, 1)
	}
	return pingICMPFamily(ctx, dst, timeout, openICMP6, ipv6.ICMPTypeEchoRequest, ipv6.ICMPTypeEchoReply,
		ipv6.ICMPTypeDestinationUnreachable, icmp6Proto)
}

// pingICMPFamily adalah badan probe ICMP generik — satu implementasi
// untuk kedua keluarga; yang membedakan hanya socket, tipe pesan, dan
// nomor protokol parser.
func pingICMPFamily(ctx context.Context, dst net.IP, timeout time.Duration,
	open func() (*icmp.PacketConn, error),
	echoReq, echoReply, dstUnreach icmp.Type, proto int) (string, int64) {

	conn, err := open()
	if err != nil {
		return "error", 0
	}
	defer conn.Close()

	deadline := time.Now().Add(timeout)
	if err := conn.SetDeadline(deadline); err != nil {
		return "error", 0
	}

	addr := &net.IPAddr{IP: dst}

	body := &icmp.Echo{
		ID:   os.Getpid() & 0xffff,
		Seq:  int(icmpSeq.Add(1)) & 0xffff,
		Data: []byte("agent1337-probe"),
	}
	msg := icmp.Message{Type: echoReq, Code: 0, Body: body}
	wb, err := msg.Marshal(nil)
	if err != nil {
		return "error", 0
	}

	start := time.Now()
	if _, err := conn.WriteTo(wb, addr); err != nil {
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
		if peerAddr, ok := peer.(*net.IPAddr); ok && !peerAddr.IP.Equal(dst) {
			continue // reply host lain — baca ulang sampai deadline
		}
		m, err := icmp.ParseMessage(proto, rb[:n])
		if err != nil {
			continue
		}
		// Balasan harus milik probe ini. Tanpa cek ID/Seq, echo reply dari
		// probe lain yang kebetulan lewat di socket yang sama akan dipakai
		// sebagai bukti host hidup.
		if echo, ok := m.Body.(*icmp.Echo); ok {
			if m.Type == echoReply && echo.ID == body.ID && echo.Seq == body.Seq {
				return "live", rtt
			}
		}
		// Destination unreachable: router/host menjawab, jadi host tidak hidup
		// — laporkan sekarang, jangan tunggu sampai deadline habis.
		if m.Type == dstUnreach {
			return "no_response", rtt
		}
		// Selain itu (mis. echo reply milik probe lain): baca lagi.
	}
}
