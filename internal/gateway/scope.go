package gateway

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// Aturan scope (PLAN/07 §2): deny-by-default, all-or-nothing.
//  1. Scope kosong → tidak ada scan boleh jalan.
//  2. Satu host di luar scope → seluruh call ditolak, pesan menunjuk
//     host pertama yang melanggar. Tidak ada "skip and continue".
//  3. Hostname di-resolve; semua hasil resolusinya wajib dalam scope
//     (mengurangi vektor DNS rebinding; pemeriksaan penuh menyusul
//     di test suite §10).

// taskRefPattern menangkap referensi hasil task di hostlist, mis.
// "task:t_01HX…". Chaining: model tidak menyalin ratusan IP ke konteks;
// ia cukup merujuk task sebelumnya (raw output tetap tidak masuk model).
var taskRefPattern = regexp.MustCompile(`task:t_[0-9A-Za-z]+`)

// finalizeTargets mengubah param hostlist (masih string mentah hasil
// ValidateParams) menjadi []string final: task-ref expansion → parse →
// scope check. Dimutasi langsung pada clean.
func (g *Gateway) finalizeTargets(ctx context.Context, tool *registry.Tool, clean map[string]any) error {
	for _, p := range tool.Params {
		raw, ok := clean[p.Name].(string)
		if !ok {
			continue
		}
		switch p.Type {
		case registry.ParamHostlist:
			expanded, err := g.expandTaskRefs(ctx, raw)
			if err != nil {
				return err
			}
			hosts, err := ParseHostlist(expanded, tool.MaxTargets)
			if err != nil {
				return err
			}
			if err := g.checkScope(ctx, hosts); err != nil {
				return err
			}
			clean[p.Name] = hosts

		case registry.ParamURL:
			urls, err := g.finalizeURLs(ctx, raw, tool.MaxTargets)
			if err != nil {
				return err
			}
			if err := g.checkScope(ctx, urlHosts(urls)); err != nil {
				return err
			}
			clean[p.Name] = urls
		}
	}
	return nil
}

// finalizeURLs memvalidasi daftar URL (dipisah koma/baris baru), mendukung
// referensi task:<id> yang menghasilkan scheme://host untuk tiap host
// usable task, dan menegakkan hanya scheme http/https.
func (g *Gateway) finalizeURLs(ctx context.Context, raw string, max int) ([]string, error) {
	// Tiap entri bisa berupa URL penuh atau task:<id>.
	var out []string
	seen := map[string]bool{}
	add := func(u string) error {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return nil
		}
		parsed, err := url.Parse(u)
		if err != nil {
			return fmt.Errorf("url: %q tidak valid", u)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return fmt.Errorf("url: scheme %q tidak diizinkan (hanya http/https)", parsed.Scheme)
		}
		if parsed.Host == "" || parsed.Hostname() == "" {
			return fmt.Errorf("url: %q tidak punya host", u)
		}
		seen[u] = true
		out = append(out, u)
		return nil
	}

	for _, entry := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	}) {
		entry = strings.TrimSpace(strings.SplitN(entry, "#", 2)[0])
		if entry == "" {
			continue
		}
		if strings.HasPrefix(entry, "task:") {
			taskID := strings.TrimPrefix(entry, "task:")
			hosts, err := g.taskUsableHosts(ctx, taskID)
			if err != nil {
				return nil, err
			}
			for _, h := range hosts {
				if err := add("http://" + h); err != nil {
					return nil, err
				}
			}
			continue
		}
		if err := add(entry); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("url: tidak ada target valid")
	}
	if max > 0 && len(out) > max {
		return nil, fmt.Errorf("url: %d melebihi batas %d", len(out), max)
	}
	return out, nil
}

// urlHosts mengekstrak hostname (tanpa port) dari daftar URL untuk scope.
func urlHosts(urls []string) []string {
	out := make([]string, 0, len(urls))
	for _, u := range urls {
		if parsed, err := url.Parse(u); err == nil && parsed.Hostname() != "" {
			out = append(out, parsed.Hostname())
		}
	}
	return out
}

// expandTaskRefs mengganti tiap referensi task:<id> di nilai hostlist
// dengan daftar target usable dari task tersebut (state live/open).
func (g *Gateway) expandTaskRefs(ctx context.Context, value string) (string, error) {
	if !strings.Contains(value, "task:") {
		return value, nil
	}
	matches := taskRefPattern.FindAllString(value, -1)
	out := value
	for _, ref := range matches {
		taskID := strings.TrimPrefix(ref, "task:")
		hosts, err := g.taskUsableHosts(ctx, taskID)
		if err != nil {
			return "", err
		}
		if len(hosts) == 0 {
			return "", fmt.Errorf("hostlist: task %s tidak punya target usable (state live/open)", taskID)
		}
		out = strings.ReplaceAll(out, ref, strings.Join(hosts, ","))
	}
	return out, nil
}

// taskUsableHosts mengambil target usable (live/open) dari task selesai.
func (g *Gateway) taskUsableHosts(ctx context.Context, taskID string) ([]string, error) {
	row, err := g.db.GetTask(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("hostlist: task %s tidak ditemukan", taskID)
	}
	switch row.Status {
	case "completed", "completed_with_errors":
		// ok
	default:
		return nil, fmt.Errorf("hostlist: task %s status %s — hanya task selesai yang bisa dirujuk", taskID, row.Status)
	}
	rows, err := g.db.QueryContext(ctx, `
		SELECT DISTINCT target FROM task_results
		WHERE task_id = ? AND state IN ('live','open') ORDER BY target ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hosts := make([]string, 0, 16)
	for rows.Next() {
		var h string
		if err := rows.Scan(&h); err != nil {
			return nil, err
		}
		hosts = append(hosts, h)
	}
	return hosts, rows.Err()
}

// checkScope memvalidasi seluruh host terhadap scope (all-or-nothing).
func (g *Gateway) checkScope(ctx context.Context, hosts []string) error {
	var scope []string
	if g.context.ScopeList != nil {
		scope = g.context.ScopeList()
	}
	if len(scope) == 0 {
		return fmt.Errorf("scope: belum ada target yang diizinkan — buka Scope manager dan tambahkan CIDR milik organisasi Anda (deny-by-default)")
	}
	nets := make([]*net.IPNet, 0, len(scope))
	for _, c := range scope {
		_, ipnet, err := net.ParseCIDR(c)
		if err != nil {
			return fmt.Errorf("scope: entry %q tidak valid — perbaiki di Scope manager", c)
		}
		nets = append(nets, ipnet)
	}

	inScope := func(ip net.IP) (string, bool) {
		for _, n := range nets {
			if n.Contains(ip) {
				return "", true
			}
		}
		return ip.String(), false
	}

	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			if bad, ok := inScope(ip); !ok {
				return fmt.Errorf("scope: host %s di luar scope yang diizinkan (all-or-nothing — perbaiki scope atau target)", bad)
			}
			continue
		}
		// Hostname: resolve lalu cek semua hasilnya.
		ips, err := g.resolveHost(ctx, h)
		if err != nil {
			return fmt.Errorf("scope: gagal resolve %q: %v", h, err)
		}
		for _, ip := range ips {
			if bad, ok := inScope(ip); !ok {
				return fmt.Errorf("scope: hostname %s → %s di luar scope (all-or-nothing)", h, bad)
			}
		}
	}
	return nil
}

// resolveHost resolve hostname dengan batas waktu ketat.
func (g *Gateway) resolveHost(ctx context.Context, host string) ([]net.IP, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("tidak ada alamat")
	}
	ips := make([]net.IP, 0, len(addrs))
	for _, a := range addrs {
		ips = append(ips, a.IP)
	}
	return ips, nil
}
