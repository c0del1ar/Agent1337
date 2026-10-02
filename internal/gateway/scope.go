package gateway

import (
	"bufio"
	"context"
	"fmt"
	"net/url"
	"os"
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
		}
	}
	return nil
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
