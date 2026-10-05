package gateway

import (
	"fmt"
	"net"
	"sort"
	"strings"
)

// ParseHostlist mengekspansi nilai param hostlist (PLAN/03 §5):
// CIDR, IP, atau hostname — dipisah koma/baris baru, `#` = komentar.
// Semua host hasil ekspansi harus lolos sebelum eksekusi (T2).
func ParseHostlist(value string, max int) ([]string, error) {
	var out []string
	seen := make(map[string]bool)
	add := func(host string) {
		host = strings.TrimSpace(host)
		if host == "" || seen[host] {
			return
		}
		seen[host] = true
		out = append(out, host)
	}

	for _, line := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		entry := strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if entry == "" {
			continue
		}
		switch {
		case strings.Contains(entry, "/"):
			hosts, err := expandCIDR(entry, max)
			if err != nil {
				return nil, fmt.Errorf("hostlist: %w", err)
			}
			for _, h := range hosts {
				add(h)
			}
		default:
			host, err := normalizeTarget(entry)
			if err != nil {
				return nil, fmt.Errorf("hostlist: %w", err)
			}
			if max > 0 && len(out) >= max {
				return nil, fmt.Errorf("hostlist: melebihi batas %d host", max)
			}
			add(host)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("hostlist: tidak ada target valid")
	}
	return out, nil
}

// normalizeTarget menormalkan satu entri hostlist ke bentuk kanonik:
// IP literal → bentuk String() IP tersebut ( sehingga "::1" dan
// "0:0:0:0:0:0:0:1" dedup jadi satu dan hasil stabil), bentuk kurung
// IPv6 ("[::1]", "[::1]:8080") dibuka ke IP telanjang — hostlist
// menyimpan HOST, port punya param sendiri — dan hostname divalidasi.
func normalizeTarget(entry string) (string, error) {
	// Bentuk kurung IPv6: [v6] atau [v6]:port.
	if strings.HasPrefix(entry, "[") {
		end := strings.Index(entry, "]")
		if end < 0 {
			return "", fmt.Errorf("entri tidak valid (kurung tanpa tutup): %q", entry)
		}
		inner := entry[1:end]
		rest := entry[end+1:]
		if rest != "" && !strings.HasPrefix(rest, ":") {
			return "", fmt.Errorf("entri tidak valid: %q", entry)
		}
		ip := net.ParseIP(inner)
		if ip == nil {
			return "", fmt.Errorf("entri tidak valid: %q", entry)
		}
		return ip.String(), nil
	}
	if ip := net.ParseIP(entry); ip != nil {
		return ip.String(), nil
	}
	if !validHostname(entry) {
		return "", fmt.Errorf("entri tidak valid: %q", entry)
	}
	return entry, nil
}

// expandCIDR mengembalikan daftar IP usable dalam CIDR: /31-/32 dan
// IPv6 memakai semua alamat; lainnya skip network+broadcast. max < 1
// berarti tanpa batas.
func expandCIDR(cidr string, max int) ([]string, error) {
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return nil, fmt.Errorf("CIDR tidak valid: %q", cidr)
	}
	if ip.To4() == nil {
		// IPv6: jumlah alamat bisa raksasa — tolak lebih besar dari /112.
		ones, _ := ipnet.Mask.Size()
		if ones < 112 {
			return nil, fmt.Errorf("CIDR IPv6 terlalu lebar: %q", cidr)
		}
		var out []string
		cur := make([]byte, len(ipnet.IP))
		copy(cur, ipnet.IP.To16())
		// ones >= 112 di atas menjamin 128-ones <= 16, jadi total di
		// sini paling besar 65536 dan tidak mungkin melebihi batas. Cek
		// "total > 65536" pernah ada di sini dan tidak pernah benar --
		// batas yang berlaku sudah ditegakkan guard ones < 112.
		total := 1 << (128 - ones)
		for i := 0; i < total; i++ {
			out = append(out, net.IP(cur).String())
			incIP(cur)
		}
		return out, nil
	}

	ones, bits := ipnet.Mask.Size()
	if bits-ones >= 16 {
		// Guard ini menolak /16 dan yang lebih lebar (bits-ones >= 16),
		// jadi batas sebenarnya /17. Pesan lama "/16" justru menyebut
		// prefix yang DITOLAK: user yang memindai /16 biasa (256 alamat)
		// diberi tahu dia melewati batas yang tidak ada.
		return nil, fmt.Errorf("CIDR IPv4 terlalu lebar (minimal /17): %q", cidr)
	}

	base := ipnet.IP.To4()
	total := 1 << (bits - ones)
	var out []string
	start := 0
	end := total
	if bits-ones > 1 { // skip network+broadcast untuk subnet normal
		start = 1
		end = total - 1
	}
	for i := start; i < end; i++ {
		if max > 0 && len(out) >= max {
			return nil, fmt.Errorf("ekspansi melebihi batas %d host", max)
		}
		ip4 := make(net.IP, 4)
		n := toUint32(base) + uint32(i)
		ip4[0] = byte(n >> 24)
		ip4[1] = byte(n >> 16)
		ip4[2] = byte(n >> 8)
		ip4[3] = byte(n)
		out = append(out, ip4.String())
	}
	return out, nil
}

func incIP(b []byte) {
	for i := len(b) - 1; i >= 0; i-- {
		b[i]++
		if b[i] != 0 {
			break
		}
	}
}

func toUint32(ip net.IP) uint32 {
	return uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])
}

// validHostname menerima hostname sederhana (diperiksa scope di Phase 3).
func validHostname(s string) bool {
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	labels := strings.Split(s, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 {
			return false
		}
		for _, r := range l {
			if !(r == '-' || r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
				return false
			}
		}
	}
	return true
}

// SortIPs util kecil untuk output yang stabil.
func SortIPs(list []string) { sort.Strings(list) }
