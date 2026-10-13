package tools

// oob.go — pendengar callback out-of-band TRANSIEN untuk cve_poc (T7).
//
// PENGECUALIAN TERBATAS (DESIGN/SECURITY.md §8 "No C2 infrastructure"):
// satu-satunya primitif "mendengarkan" di toolset. Batas keras yang
// ditegakkan kode:
//   - Bind HANYA alamat IP literal dari user (IP:port) — hostname dan
//     0.0.0.0/:: ditolak: alamat harus alamat yang bisa dijangkau target.
//   - Hidup hanya selama satu task: ditutup saat Run selesai (defer) atau
//     ctx task dibatalkan.
//   - Menerima koneksi, membaca <=512 byte (deadline 2 dtk), MENCATAT
//     metadata + kecocokan canary — dan MENULIS NOL BYTE. Klien melihat
//     EOF. Tidak ada respons, tidak ada tasking, tidak ada persistensi:
//     bukan C2.
//   - Maksimal 16 koneksi tercatat; listener ditutup setelahnya.
//   - Race-tested: hits di bawah mutex, lifecycle goroutine via WaitGroup.

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

const (
	// oobMaxRead: byte maksimum yang dibaca dari satu koneksi masuk.
	oobMaxRead = 512
	// oobReadTimeout: batas tunggu baca per koneksi (koneksi connect-only
	// tetap tercatat setelah timeout).
	oobReadTimeout = 2 * time.Second
	// oobMaxHits: jumlah koneksi tercatat maksimum sebelum listener tutup.
	oobMaxHits = 16
	// oobFirstBytes: panjang first-bytes yang disimpan (setelah sanitasi).
	oobFirstBytes = 128
)

// oobSanitize membersihkan byte pertama koneksi masuk untuk laporan: byte
// printable (0x20..0x7e) dipertahankan, sisanya diganti '.' supaya
// struktur payload biner (mis. paket LDAP bind) tetap terbaca tanpa
// menyisipkan byte kontrol ke konteks model. Dipotong max karakter.
func oobSanitize(s string, max int) string {
	if len(s) > max {
		s = s[:max]
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch >= 0x20 && ch < 0x7f {
			b.WriteByte(ch)
		} else {
			b.WriteByte('.')
		}
	}
	return b.String()
}

// oobHit satu koneksi masuk yang tercatat. CanaryMatch hanya true bila
// canary per-run muncul di byte pertama — port scanner yang hanya
// connect tidak pernah lolos sebagai konfirmasi.
type oobHit struct {
	RemoteAddr  string    `json:"remote_addr"`
	Time        time.Time `json:"time"`
	FirstBytes  string    `json:"first_bytes,omitempty"`
	CanaryMatch bool      `json:"canary_match"`

	// raw: byte pertama mentah (<=512) — pencarian substring internal
	// (HitContaining), tidak pernah diserialisasi.
	raw string
}

// oobListener pendengar transien. Zero value tidak valid; pakai
// newOOBListener.
type oobListener struct {
	ln      net.Listener
	canary  string
	maxHits int

	mu   sync.Mutex
	hits []oobHit

	once sync.Once
	done chan struct{} // ditutup oleh Close
	wg   sync.WaitGroup
}

// oobValidateAddr memvalidasi alamat bind callback: WAJIB IP literal IP:port
// (IPv6 dalam kurung: [::1]:1389); hostname dan alamat unspecified ditolak
// (alamat harus alamat yang bisa dijangkau target).
func oobValidateAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("alamat callback %q tidak valid: %v (bentuk IP:port, mis. 192.168.1.10:1389)", addr, err)
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("callback harus alamat IP literal, bukan hostname: %q", host)
	}
	if ip.IsUnspecified() {
		return fmt.Errorf("callback %q tidak boleh alamat unspecified (0.0.0.0/::) — pakai IP yang bisa dijangkau target, mis. IP LAN mesin ini", addr)
	}
	return nil
}

// newOOBListener membind alamat callback untuk satu task dan mulai accept
// loop. Alamat divalidasi oobValidateAddr; listener ditutup saat ctx
// dibatalkan atau Close dipanggil.
func newOOBListener(ctx context.Context, addr, canary string) (*oobListener, error) {
	if err := oobValidateAddr(addr); err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("gagal bind callback %s: %v", addr, err)
	}
	l := &oobListener{ln: ln, canary: canary, maxHits: oobMaxHits, done: make(chan struct{})}
	l.wg.Add(1)
	go l.serve()
	go func() {
		select {
		case <-ctx.Done():
			l.Close()
		case <-l.done:
		}
	}()
	return l, nil
}

// serve accept loop; keluar saat listener ditutup.
func (l *oobListener) serve() {
	defer l.wg.Done()
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			return
		}
		l.wg.Add(1)
		go func() {
			defer l.wg.Done()
			l.handle(conn)
		}()
	}
}

// handle membaca (paling banyak oobMaxRead byte, deadline oobReadTimeout),
// mencatat, lalu menutup — tanpa menulis apa pun. Koneksi connect-only
// (0 byte) tetap tercatat sebagai observasi, bukan konfirmasi.
func (l *oobListener) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(oobReadTimeout))
	buf := make([]byte, oobMaxRead)
	n, _ := conn.Read(buf)
	first := string(buf[:n])
	l.record(oobHit{
		RemoteAddr:  conn.RemoteAddr().String(),
		Time:        time.Now().UTC(),
		FirstBytes:  oobSanitize(first, oobFirstBytes),
		CanaryMatch: n > 0 && l.canary != "" && strings.Contains(first, l.canary),
		raw:         first,
	})
}

// record menyimpan hit (maks maxHits) dan menutup listener saat penuh.
func (l *oobListener) record(h oobHit) {
	l.mu.Lock()
	if len(l.hits) < l.maxHits {
		l.hits = append(l.hits, h)
	}
	full := len(l.hits) >= l.maxHits
	l.mu.Unlock()
	if full {
		l.Close()
	}
}

// Addr alamat bind aktual (port 0 → port efektif yang dipakai payload).
func (l *oobListener) Addr() string { return l.ln.Addr().String() }

// Hits salinan hit yang tercatat (urutan kedatangan).
func (l *oobListener) Hits() []oobHit {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]oobHit, len(l.hits))
	copy(out, l.hits)
	return out
}

// HitCount jumlah hit tercatat.
func (l *oobListener) HitCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.hits)
}

// CanaryHits jumlah hit yang memuat canary di byte pertama.
func (l *oobListener) CanaryHits() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, h := range l.hits {
		if h.CanaryMatch {
			n++
		}
	}
	return n
}

// HitContaining mengembalikan hit pertama yang byte pertama mentahnya
// memuat needle (canary per-target), plus remote addr-nya. needle kosong →
// tidak pernah cocok. Dipakai cve_poc untuk mengatribusikan koneksi masuk
// ke target yang memicunya saat satu listener melayani banyak target.
func (l *oobListener) HitContaining(needle string) (oobHit, bool) {
	if needle == "" {
		return oobHit{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, h := range l.hits {
		if strings.Contains(h.raw, needle) {
			return h, true
		}
	}
	return oobHit{}, false
}

// Close menutup listener (idempoten). Handler yang sedang membaca deadline
// 2 dtk selesai sendiri; Wait menjungkitkan mereka.
func (l *oobListener) Close() {
	l.once.Do(func() {
		close(l.done)
		_ = l.ln.Close()
	})
}

// Wait menunggu accept loop + semua handler selesai (dipakai test).
func (l *oobListener) Wait() { l.wg.Wait() }
