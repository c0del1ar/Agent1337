package gateway

import (
	"bufio"
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// Catatan kebijakan (PLAN/07, keputusan S9): penegakan scope CIDR dihapus.
// Aplikasi ini menyasar penggunaan umum — target boleh internal maupun
// eksternal, dan sepenuhnya ditentukan user lewat chat/attachment.
// Yang tersisa di gateway adalah validasi BENTUK (param diketahui, tipe
// benar, hostlist/URL well-formed) dan ekspansi referensi task, bukan
// pembatasan tujuan.

// attRefPattern menangkap referensi file attachment di hostlist, mis.
// "att:a_01HX…". File target dilampirkan user lewat chat; isinya dibaca
// gateway (bukan model — R5) dan digabung ke hostlist.
var attRefPattern = regexp.MustCompile(`att:a_[0-9A-Za-z]+`)

// taskRefPattern menangkap referensi hasil task di hostlist, mis.
// "task:t_01HX…". Chaining: model tidak menyalin ratusan IP ke konteks;
// ia cukup merujuk task sebelumnya (raw output tetap tidak masuk model).
var taskRefPattern = regexp.MustCompile(`task:t_[0-9A-Za-z]+`)

// finalizeTargets mengubah param hostlist/url (masih string mentah hasil
// ValidateParams) menjadi []string final: att/task-ref expansion → parse.
// attachments = file yang dilampirkan user pada giliran ini (untuk att:).
func (g *Gateway) finalizeTargets(ctx context.Context, tool *registry.Tool, clean map[string]any, attachments []store.Attachment) error {
	for _, p := range tool.Params {
		raw, ok := clean[p.Name].(string)
		if !ok {
			continue
		}
		switch p.Type {
		case registry.ParamHostlist:
			expanded := raw
			if refs := attRefPattern.FindAllString(expanded, -1); len(refs) > 0 {
				var err error
				expanded, err = g.expandAttRefs(expanded, attachments)
				if err != nil {
					return err
				}
			}
			expanded, err := g.expandTaskRefs(ctx, expanded)
			if err != nil {
				return err
			}
			hosts, err := ParseHostlist(expanded, tool.MaxTargets)
			if err != nil {
				return err
			}
			clean[p.Name] = hosts

		case registry.ParamURL:
			urls, err := g.finalizeURLs(ctx, raw, tool.MaxTargets)
			if err != nil {
				return err
			}
			clean[p.Name] = urls

		case registry.ParamFile:
			// Sampel file (M-A, PLAN/10 §3): "att:<id>" → path absolut.
			// Hanya file yang dilampirkan USER pada giliran ini yang sah —
			// model tidak pernah punya jalur memilih file sembarang.
			path, err := g.resolveSampleRef(raw, attachments)
			if err != nil {
				return err
			}
			clean[p.Name] = path
		}
	}
	return nil
}

// sampleMaxBytes membatasi ukuran sampel yang bisa diteruskan ke tool.
// Cukup longgar untuk binary sungguhan; cukup ketat agar satu lampiran
// tidak membuat task menghabiskan RAM/disk tanpa batas.
const sampleMaxBytes = 256 << 20 // 256 MB

// resolveSampleRef menvalidasi referensi sampel: HARUS att:<id> penuh
// (bukan tertanam di teks lain), attachment-nya harus dilampirkan pada
// giliran ini, file-nya ada, dan path-nya tetap di dalam workspace.
func (g *Gateway) resolveSampleRef(raw string, attachments []store.Attachment) (string, error) {
	if !attRefPattern.MatchString(raw) || raw != attRefPattern.FindString(raw) {
		return "", fmt.Errorf("sample: %q harus referensi att:<id> dari file yang dilampirkan user", raw)
	}
	id := strings.TrimPrefix(raw, "att:")
	for i := range attachments {
		if attachments[i].ID != id {
			continue
		}
		att := attachments[i]
		st, err := os.Stat(att.Path)
		if err != nil {
			return "", fmt.Errorf("sample: file %s tidak bisa dibaca: %w", att.Filename, err)
		}
		if st.Size() > sampleMaxBytes {
			return "", fmt.Errorf("sample: %s lebih besar dari batas %d MB", att.Filename, sampleMaxBytes>>20)
		}
		absAtt, err := filepath.Abs(att.Path)
		if err != nil {
			return "", err
		}
		absWS, err := filepath.Abs(g.context.WorkspacePath)
		if err != nil {
			return "", err
		}
		if rel, err := filepath.Rel(absWS, absAtt); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("sample: path attachment di luar workspace")
		}
		return absAtt, nil
	}
	return "", fmt.Errorf("sample: attachment %s tidak dilampirkan pada giliran ini", id)
}

// finalizeURLs memvalidasi daftar URL (dipisah koma/baris baru), mendukung
// referensi task:<id> yang menghasilkan scheme://host untuk tiap host
// usable task, dan menegakkan hanya scheme http/https (bentuk, bukan scope).
func (g *Gateway) finalizeURLs(ctx context.Context, raw string, max int) ([]string, error) {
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

// expandAttRefs mengganti tiap att:<id> dengan isi file target user
// (satu entri per baris, '#' = komentar) — digabung koma.
func (g *Gateway) expandAttRefs(value string, attachments []store.Attachment) (string, error) {
	out := value
	for _, ref := range attRefPattern.FindAllString(value, -1) {
		id := strings.TrimPrefix(ref, "att:")
		var att *store.Attachment
		for i := range attachments {
			if attachments[i].ID == id {
				att = &attachments[i]
				break
			}
		}
		if att == nil {
			return "", fmt.Errorf("hostlist: attachment %s tidak dilampirkan pada giliran ini", id)
		}
		hosts, err := readAttachmentLines(att.Path)
		if err != nil {
			return "", fmt.Errorf("hostlist: baca attachment %s: %w", att.Filename, err)
		}
		if len(hosts) == 0 {
			return "", fmt.Errorf("hostlist: attachment %s tidak punya entri valid", att.Filename)
		}
		out = strings.ReplaceAll(out, ref, strings.Join(hosts, ","))
	}
	return out, nil
}

// readAttachmentLines membaca baris entri target (skip kosong/komentar).
func readAttachmentLines(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(strings.SplitN(sc.Text(), "#", 2)[0])
		if line != "" {
			out = append(out, line)
		}
	}
	return out, sc.Err()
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
