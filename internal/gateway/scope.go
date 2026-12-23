package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/oklog/ulid/v2"

	"agent1337/internal/audit"
	"agent1337/internal/programs"
	"agent1337/internal/registry"
	"agent1337/internal/store"
)

// Catatan kebijakan (PLAN/07, keputusan S9): penegakan scope CIDR GLOBAL
// dihapus — target ditentukan user, internal maupun eksternal. Yang
// tersisa di gateway adalah validasi BENTUK (param diketahui, tipe
// benar, hostlist/URL well-formed) dan ekspansi referensi task, bukan
// pembatasan tujuan.
//
// SCOPE GUARD (issue #21 + mode Bug Hunting Platform): di mode Bug
// Hunting ON, guard menegakkan scope program proyek secara otomatis
// selama scope dimuat; di mode OFF (toolkit netral) guard tidak aktif.
// Guard dievaluasi SETELAH finalizeTargets (target sudah diekspansi
// penuh, termasuk hasil task:<id> chaining) dan SEBELUM audit invoke —
// seperti deny list, tidak bisa dilewati mode otonomi apa pun, termasuk
// full access.
//
// shortcut: shell_run tidak dicek guard (perintah shell tidak punya
// param host/url); perintah itu sudah melewati Gate-nya sendiri.

// attRefPattern menangkap referensi file attachment di hostlist, mis.
// "att:a_01HX…" — dengan prefiks mention "@" opsional (user mengetik
// "@targets.txt" lewat picker composer; model bisa menyalinnya apa
// adanya). File target dilampirkan user lewat chat; isinya dibaca
// gateway (bukan model — R5) dan digabung ke hostlist.
var attRefPattern = regexp.MustCompile(`@?att:a_[0-9A-Za-z]+`)

// taskRefPattern menangkap referensi hasil task di hostlist, mis.
// "task:t_01HX…". Chaining: model tidak menyalin ratusan IP ke konteks;
// ia cukup merujuk task sebelumnya (raw output tetap tidak masuk model).
var taskRefPattern = regexp.MustCompile(`task:t_[0-9A-Za-z]+`)

// finalizeTargets mengubah param hostlist/url (masih string mentah hasil
// ValidateParams) menjadi []string final: att/task-ref expansion → parse.
// attachments = file yang dilampirkan user pada giliran ini (untuk att:).
// convID dipakai untuk jalur kedua file: path yang DIKETIK user sendiri.
func (g *Gateway) finalizeTargets(ctx context.Context, convID string, tool *registry.Tool, clean map[string]any, attachments []store.Attachment) error {
	for _, p := range tool.Params {
		raw, ok := clean[p.Name].(string)
		if !ok {
			continue
		}
		switch p.Type {
		case registry.ParamHostlist:
			// Ekspansi final (nama file lampiran / att:<id>, task:<id>
			// chaining) dilakukan gateway di finalizeTargets — di sini
			// cukup validasi bentuknya.
			expanded, err := g.expandAttRefs(ctx, convID, raw, attachments)
			if err != nil {
				return err
			}
			expanded, err = g.expandTaskRefs(ctx, expanded)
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
			// Sampel file (M-A, PLAN/10 §3): nama file lampiran atau
			// "att:<id>" → path absolut. Hanya file yang dilampirkan
			// USER pada giliran ini — atau path absolut yang USER
			// ketik sendiri di chat — yang sah; model tidak pernah
			// punya jalur memilih file sembarang.
			if strings.TrimSpace(raw) == "" {
				continue // param opsional yang tidak diisi
			}
			path, err := g.resolveFileRef(ctx, convID, raw, attachments)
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

// resolveSampleRef menvalidasi referensi sampel: nama file lampiran yang
// PERSIS (atau "folder/rel-path" di bawah attachment folder, atau att:<id>
// penuh — bukan tertanam di teks lain), attachment-nya harus dilampirkan
// pada giliran ini, file-nya ada, dan ukurannya dalam batas. Lampiran
// live-reference menunjuk file ASLI milik user di mana pun ia berada —
// batas keamanan bukan lagi workspace, melainkan registry himpunan
// tertutup: hanya path yang terdaftar yang bisa di-resolve.
func (g *Gateway) resolveSampleRef(ctx context.Context, raw string, attachments []store.Attachment) (string, error) {
	att, err := findAttachmentRef(raw, attachments)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(att.Path)
	if err != nil {
		return "", fmt.Errorf("sample: file %s tidak bisa dibaca: %w", att.Filename, err)
	}
	if st.Size() > sampleMaxBytes {
		return "", fmt.Errorf("sample: %s lebih besar dari batas %d MB", att.Filename, sampleMaxBytes>>20)
	}
	// Path deny list (kebijakan user, SettingPathDeny): dicek di choke
	// point resolusi — SEBELUM mode/gate, sehingga tidak bisa dilewati
	// mode otonomi apa pun, termasuk full access.
	if reason := DeniedPath(ctx, g.db, att.Path); reason != "" {
		return "", fmt.Errorf("%s", reason)
	}
	// A user-selected file symlink must not bypass paths.deny by pointing
	// into a denied subtree.
	if resolved, rerr := filepath.EvalSymlinks(att.Path); rerr == nil && resolved != att.Path {
		if reason := DeniedPath(ctx, g.db, resolved); reason != "" {
			return "", fmt.Errorf("%s", reason)
		}
	}
	return att.Path, nil
}

// findAttachmentRef menemukan attachment untuk referensi dari model:
//   - nama file yang persis (filename-first — model menyebut file dengan
//     namanya, seperti user menyebutnya, bukan ID opak),
//   - "folder/rel/path" di bawah attachment kind folder (harness: file
//     di dalam folder kerja yang user lampirkan),
//   - "att:<id>" penuh (alias lama).
//
// Himpunan tertutup: hanya lampiran yang user lampirkan pada giliran ini;
// tidak ada pencarian path sembarang. Tabrakan nama → yang terbaru.
func findAttachmentRef(raw string, attachments []store.Attachment) (store.Attachment, error) {
	trimmed := strings.TrimSpace(raw)
	// Prefiks mention "@" yang diketik user di chat ("@flag.png")
	// dilepas di sini: bentuk yang sama dengan nama file polos — satu
	// himpunan tertutup yang sama, tidak ada kemampuan baru.
	trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "@"))
	if trimmed == "" {
		return store.Attachment{}, fmt.Errorf("sample: referensi file kosong")
	}
	if strings.HasPrefix(trimmed, "att:") {
		if !attRefPattern.MatchString(trimmed) || trimmed != attRefPattern.FindString(trimmed) {
			return store.Attachment{}, fmt.Errorf("sample: %q harus nama file lampiran atau att:<id>", raw)
		}
		id := strings.TrimPrefix(trimmed, "att:")
		for i := range attachments {
			if attachments[i].ID == id {
				return attachments[i], nil
			}
		}
		return store.Attachment{}, fmt.Errorf("sample: attachment %s tidak dilampirkan pada giliran ini", id)
	}

	var best store.Attachment
	found := false
	for i := range attachments {
		if attachments[i].Filename == trimmed {
			if !found || attachments[i].CreatedAt > best.CreatedAt {
				best = attachments[i]
				found = true
			}
		}
	}
	if found {
		return best, nil
	}

	// Referensi "folder/rel/path": segmen pertama = nama attachment folder,
	// sisanya path relatif DI BAWAH folder itu (traversal ditolak).
	if i := strings.Index(trimmed, "/"); i > 0 {
		folderName, rel := trimmed[:i], trimmed[i+1:]
		for j := range attachments {
			f := attachments[j]
			if f.Filename != folderName || f.Kind != "folder" {
				continue
			}
			cleanRel := filepath.Clean(rel)
			if cleanRel == "." || cleanRel == ".." || filepath.IsAbs(cleanRel) ||
				cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
				return store.Attachment{}, fmt.Errorf("sample: %q keluar dari folder %q", rel, folderName)
			}
			candidate := filepath.Join(f.Path, cleanRel)
			// A symlink inside an attached folder must not escape the folder
			// boundary. Validate the resolved target when it exists; missing
			// paths still fail at the subsequent stat with the normal error.
			if resolved, rerr := filepath.EvalSymlinks(candidate); rerr == nil {
				folderReal, ferr := filepath.EvalSymlinks(f.Path)
				if ferr != nil {
					return store.Attachment{}, fmt.Errorf("sample: folder %q tidak bisa dibaca", folderName)
				}
				if relTo, rerr := filepath.Rel(folderReal, resolved); rerr != nil || relTo == "." || relTo == ".." ||
					strings.HasPrefix(relTo, ".."+string(filepath.Separator)) {
					return store.Attachment{}, fmt.Errorf("sample: %q keluar dari folder %q", rel, folderName)
				}
			}
			return store.Attachment{
				ID: f.ID, Filename: cleanRel, Path: candidate,
				Kind: "file", CreatedAt: f.CreatedAt,
			}, nil
		}
	}

	return store.Attachment{}, fmt.Errorf("sample: tidak ada lampiran bernama %q pada giliran ini — pakai nama file yang dilampirkan user", trimmed)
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
			// Consumer url: URL utuh dari tool penghasil dipertahankan
			// (https, port, path) — dulu semua dipaksa http://host.
			chain, detail, err := g.chainTargetsForConsumer(ctx, taskID, true)
			if err != nil {
				return nil, err
			}
			if len(chain) == 0 {
				return nil, fmt.Errorf("url: task %s tidak punya target chainable (%s)", taskID, detail)
			}
			for _, cr := range chain {
				if err := add(cr.Target); err != nil {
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

// expandAttRefs mengganti tiap referensi file (nama yang persis ATAU
// att:<id>) dengan isi file target user (satu entri per baris, '#' =
// komentar) — digabung koma. Nilai tanpa referensi kembali apa adanya.
// Setelah lampiran, path yang diketik user sendiri ikut diekspansi
// (expandUserTypedPathRefs) dengan semantik yang sama.
func (g *Gateway) expandAttRefs(ctx context.Context, convID, value string, attachments []store.Attachment) (string, error) {
	out := normalizeFilenameRefs(value, attachments)
	for _, ref := range attRefPattern.FindAllString(out, -1) {
		id := strings.TrimPrefix(strings.TrimPrefix(ref, "@"), "att:")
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
	return g.expandUserTypedPathRefs(ctx, convID, out), nil
}

// normalizeFilenameRefs mengubah token yang persis nama sebuah lampiran
// menjadi bentuk att:<id> supaya ekspansi att: berikutnya menanganinya.
// Token = runtanjan antara spasi/tab/koma/baris baru; penggantian selalu
// whole-token, jadi hostname seperti "flag.png.evil.com" tidak tersentuh.
// Nama file dengan pemisah di dalamnya (mis. mengandung koma) tidak bisa
// dicocokkan di hostlist — jalur att:<id> dan ParamFile tetap berfungsi.
func normalizeFilenameRefs(value string, attachments []store.Attachment) string {
	latest := map[string]store.Attachment{}
	for i := range attachments {
		if cur, ok := latest[attachments[i].Filename]; !ok || attachments[i].CreatedAt > cur.CreatedAt {
			latest[attachments[i].Filename] = attachments[i]
		}
	}
	if len(latest) == 0 {
		return value
	}
	isDelim := func(r rune) bool { return r == ' ' || r == '\t' || r == ',' || r == '\n' || r == '\r' }
	var b strings.Builder
	tokStart := -1
	flush := func(end int) {
		if tokStart < 0 {
			return
		}
		tok := value[tokStart:end]
		// "@nama" (mention composer) dan "nama" menunjuk attachment
		// yang sama — penggantian tetap whole-token.
		if att, ok := latest[strings.TrimPrefix(tok, "@")]; ok {
			b.WriteString("att:" + att.ID)
		} else {
			b.WriteString(tok)
		}
		tokStart = -1
	}
	for i, r := range value {
		if isDelim(r) {
			flush(i)
			b.WriteRune(r)
		} else if tokStart < 0 {
			tokStart = i
		}
	}
	flush(len(value))
	return b.String()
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

// chainStatesFor menentukan state baris hasil mana yang boleh
// dirujuk via task:<id> untuk tool penghasil `toolName` (GATEWAY-PLAN
// chaining; dulu hardcoded live/open — web_fuzz "found" dsb. tidak
// pernah bisa dirantai). Fallback legacy live/open.
func chainStatesFor(toolName string) []string {
	if t, ok := registry.Get(toolName); ok && len(t.ChainStates) > 0 {
		return t.ChainStates
	}
	return []string{"live", "open"}
}

// chainTargets mengambil baris hasil chainable dari task selesai:
// target + state, terurut deterministik. Filter state mengikuti
// ChainStates tool penghasil; prefix "candidate" dicocokkan LIKE-style.
func (g *Gateway) chainTargets(ctx context.Context, taskID string) ([]chainRow, error) {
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
	states := chainStatesFor(row.Tool)
	// WHERE state IN (...) + prefix match untuk state berakhiran
	// (mis. "candidate" menangkap "candidate_sqli").
	conds := make([]string, 0, len(states))
	args := []any{taskID}
	for _, st := range states {
		if strings.HasSuffix(st, "*") {
			conds = append(conds, `state LIKE ?`)
			args = append(args, strings.TrimSuffix(st, "*")+"%")
		} else {
			conds = append(conds, `state = ?`)
			args = append(args, st)
		}
	}
	args = append(args, chainTargetLimit)
	rows, err := g.db.QueryContext(ctx, `
		SELECT DISTINCT target, state FROM task_results
		WHERE task_id = ? AND (`+strings.Join(conds, " OR ")+`)
		ORDER BY target ASC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]chainRow, 0, 16)
	for rows.Next() {
		var cr chainRow
		if err := rows.Scan(&cr.Target, &cr.State); err != nil {
			return nil, err
		}
		out = append(out, cr)
	}
	return out, rows.Err()
}

// chainRow satu target hasil chaining.
type chainRow struct {
	Target string
	State  string
}

// chainTargetLimit batas target hasil ekspansi task:<id> (satu task
// tidak boleh menggembungkan hostlist tanpa batas).
const chainTargetLimit = 4096

// chainHostToURL mengubah target mentah → URL untuk consumer url:
// target yang sudah URL diteruskan utuh (skema, port, path dipertahankan
// — dulu semua dipaksa http://host dan path/port hilang), host polos
// dibungkus http://.
func chainHostToURL(target string) (string, bool) {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return target, true
	}
	if target == "" || strings.ContainsAny(target, " \t") {
		return "", false
	}
	// IPv6 literal butuh kurung di authority URL ("http://[::1]") —
	// "http://::1" bukan URL yang sah.
	if ip := net.ParseIP(target); ip != nil && ip.To4() == nil {
		return "http://[" + target + "]", true
	}
	return "http://" + target, true
}

// chainURLToHost mengextrak host[:port] dari target untuk consumer
// hostlist: URL dibongkar ke authority-nya, host polos diteruskan.
func chainURLToHost(target string) (string, bool) {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		u, err := url.Parse(target)
		if err != nil || u.Host == "" {
			return "", false
		}
		// Hostname() tanpa kurung IPv6 dan tanpa port: consumer hostlist
		// menyimpan host telanjang (port punya param sendiri), dan bentuk
		// kurung "[::1]:8080" akan ditolak parser hostlist.
		return u.Hostname(), true
	}
	// CIDR (mis. baris "prefix" ripe_stat) diteruskan apa adanya: consumer
	// hostlist mengekspansinya sendiri (expandCIDR) saat dipakai, dan
	// alamat network memang target yang sah untuk pemindaian.
	if _, _, err := net.ParseCIDR(target); err == nil {
		return target, true
	}
	if target == "" || strings.ContainsAny(target, " /?\t") {
		return "", false
	}
	return target, true
}

// chainErrorDetail merangkum histogram state task untuk pesan error
// yang bisa ditindaklanjuti model (deterministik: state terurut).
func (g *Gateway) chainErrorDetail(ctx context.Context, taskID string) string {
	rows, err := g.db.QueryContext(ctx,
		`SELECT state, COUNT(*) FROM task_results WHERE task_id = ? GROUP BY state`, taskID)
	if err != nil {
		return ""
	}
	defer rows.Close()
	hist := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return ""
		}
		hist[st] = n
	}
	if len(hist) == 0 {
		return "task tanpa baris hasil"
	}
	keys := make([]string, 0, len(hist))
	for k := range hist {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%d", k, hist[k])
	}
	return "state tersedia: " + strings.Join(parts, ", ")
}

// taskUsableHosts mengambil target chainable dari task selesai untuk
// consumer hostlist (host diekstrak dari target berbentuk URL).
func (g *Gateway) taskUsableHosts(ctx context.Context, taskID string) ([]string, error) {
	chain, detail, err := g.chainTargetsForConsumer(ctx, taskID, false)
	if err != nil {
		return nil, err
	}
	if len(chain) == 0 {
		return nil, fmt.Errorf("hostlist: task %s tidak punya target chainable (%s)", taskID, detail)
	}
	hosts := make([]string, 0, len(chain))
	for _, cr := range chain {
		h, ok := chainURLToHost(cr.Target)
		if !ok {
			continue
		}
		hosts = append(hosts, h)
	}
	if len(hosts) == 0 {
		return nil, fmt.Errorf("hostlist: task %s tidak punya target chainable yang valid (%s)", taskID, detail)
	}
	return hosts, nil
}

// scopeVerdict keputusan guard untuk satu target.
type scopeVerdict struct {
	ok       bool
	target   string
	excluded bool
	// omitted terisi untuk tool ScopeOmit: target di luar scope yang
	// DIBUANG (bukan alasan penolakan — panggilan tetap jalan dengan
	// target tersisa). Daftarnya sampai ke tool via Extra.
	omitted []string
	// allOmitted: semua target terbuang — tetap ditolak, tidak ada
	// yang bisa discan.
	allOmitted bool
}

// applyScopeGuard mengevaluasi semua param jaringan (hostlist/url) yang
// sudah diekspansi finalizeTargets terhadap scope guard proyek
// percakapan — nama bukan "check" karena ia JUGA menulis: untuk tool
// ScopeOmit ia menyaring clean[p.Name] in-place (ticket #69).
// Nil verdict (ok=true) berarti guard tidak aktif atau semua target di
// dalam scope. Penolakan HARD — bukan diparkir untuk approval: batasan
// ini kepatuhan platform (menyentuh aset di luar program = ban), bukan
// preferensi risiko yang boleh disetujui sekali lalu dilewati.
func (g *Gateway) applyScopeGuard(ctx context.Context, convID string, tool *registry.Tool, clean map[string]any) scopeVerdict {
	// Mode Bug Hunting Platform MATI = toolkit netral: tidak ada
	// enforcement scope. Mode ON menegakkan scope secara otomatis
	// selama scope proyek dimuat (field Guard lama tidak lagi menjadi
	// saklar enforcement).
	wsID := g.projectIDFor(ctx, convID)
	if !programs.BugHuntingEnabled(ctx, g.db, wsID) || wsID == "" {
		return scopeVerdict{ok: true}
	}
	cfg, ok := programs.Load(ctx, g.db, wsID)
	if !ok || len(cfg.Entries) == 0 {
		return scopeVerdict{ok: true}
	}
	var omitted []string
	keptTotal := 0
	for _, p := range tool.Params {
		if p.Type != registry.ParamHostlist && p.Type != registry.ParamURL {
			continue
		}
		vals, ok := clean[p.Name].([]string)
		if !ok {
			continue
		}
		// ScopeOmit (ticket #69): filter per-target — yang di luar scope
		// dibuang, yang di dalam tetap jalan. Untuk scanner luas yang
		// targetnya hasil chaining: satu host basi tidak boleh membunuh
		// scan sehala. Jika SEMUA terbuang, tetap ditolak (tidak ada
		// yang bisa discan) supaya model tidak mengira scan berjalan.
		if tool.ScopeOmit {
			kept := make([]string, 0, len(vals))
			for _, v := range vals {
				inScope, _ := programs.Evaluate(v, cfg.Entries)
				if inScope {
					kept = append(kept, v)
				} else {
					omitted = append(omitted, v)
				}
			}
			clean[p.Name] = kept
			keptTotal += len(kept)
			continue
		}
		for _, v := range vals {
			inScope, excluded := programs.Evaluate(v, cfg.Entries)
			if !inScope {
				return scopeVerdict{target: v, excluded: excluded}
			}
		}
	}
	if len(omitted) > 0 {
		if keptTotal == 0 {
			return scopeVerdict{target: omitted[0], allOmitted: true, omitted: omitted}
		}
		return scopeVerdict{ok: true, omitted: omitted}
	}
	return scopeVerdict{ok: true}
}

// scopeBlockError pesan penolakan untuk model: sebut target, kenapa
// (exclusion vs tanpa kecocokan), dan ke mana harus pergi (ask_user) —
// model tidak boleh mencoba-coba variasi target untuk lolos.
func (v scopeVerdict) blockError(toolName string) string {
	if v.allOmitted {
		return fmt.Sprintf("scope guard aktif: SEMUA %d target di luar scope program — %s tidak punya apa pun untuk discan. Jangan coba variasi; minta user memperluas scope (ask_user) atau pilih target yang di dalam scope", len(v.omitted), toolName)
	}
	if v.excluded {
		return fmt.Sprintf("scope guard aktif: %q ada di EXCLUSION scope program — target ini tidak boleh disentuh. Jangan coba variasi lain; minta user memperluas scope (ask_user) atau pilih target lain", v.target)
	}
	return fmt.Sprintf("scope guard aktif: %q di luar scope program proyek ini — panggilan %s ditolak sebelum eksekusi. Jangan mencoba variasi target; minta user memperluas scope (ask_user) atau pilih target yang di dalam scope", v.target, toolName)
}

// hackerOneToken membaca token Hacker One dari settings (issue #24 —
// dipakai hacktivity_search lewat Extra; tidak pernah param model).
// Nilai settings selalu JSON string, jadi bungkus kutipnya dulu.
func (g *Gateway) hackerOneToken() string {
	raw, ok, err := g.db.GetSetting(context.Background(), programs.SettingHackerOneToken)
	if err != nil || !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return raw
	}
	return s
}

// chainTargetsForConsumer mengembalikan target chainable + detail error
// histogram; urlConsumer=true mempertahankan URL utuh (skema/port/path),
// false mengekstrak host.
func (g *Gateway) chainTargetsForConsumer(ctx context.Context, taskID string, urlConsumer bool) ([]chainRow, string, error) {
	chain, err := g.chainTargets(ctx, taskID)
	if err != nil {
		return nil, "", err
	}
	if len(chain) == 0 {
		return nil, g.chainErrorDetail(ctx, taskID), nil
	}
	if urlConsumer {
		urls := make([]chainRow, 0, len(chain))
		for _, cr := range chain {
			u, ok := chainHostToURL(cr.Target)
			if !ok {
				continue
			}
			urls = append(urls, chainRow{Target: u, State: cr.State})
		}
		return urls, "", nil
	}
	return chain, "", nil
}

// resolveAuthProfile me-resolve param auth_profile menjadi header sesi
// (issue #28). Alias tidak dikenal / percakapan tanpa proyek = tolak
// keras: jalan dengan sesi yang salah lebih buruk daripada error.
// Nilai sesi dikembalikan lewat Extra task, bukan params.
func (g *Gateway) resolveAuthProfile(ctx context.Context, convID string, tool *registry.Tool, clean map[string]any) (registry.AuthHeader, bool, error) {
	hasParam := false
	for _, p := range tool.Params {
		if p.Name == "auth_profile" {
			hasParam = true
			break
		}
	}
	if !hasParam {
		return registry.AuthHeader{}, false, nil
	}
	alias, _ := clean["auth_profile"].(string)
	alias = strings.TrimSpace(alias)
	if alias == "" {
		return registry.AuthHeader{}, false, nil
	}
	wsID := g.projectIDFor(ctx, convID)
	if wsID == "" {
		return registry.AuthHeader{}, false, fmt.Errorf("auth profile hanya tersedia untuk percakapan proyek")
	}
	name, value, ok := programs.ResolveAuthProfile(ctx, g.db, wsID, alias)
	if !ok {
		return registry.AuthHeader{}, false, fmt.Errorf("auth profile %q tidak dikenal di proyek ini — daftarkan di panel Scope", alias)
	}
	return registry.AuthHeader{Name: name, Value: value}, true, nil
}

// taskExtra membungkus header sesi sebagai Extra task (data-only).
func taskExtra(h registry.AuthHeader, has bool) map[string]any {
	if !has {
		return nil
	}
	return map[string]any{"auth_header": h}
}

// scopeSaveFor membangun closure ScopeSaveFunc terikat percakapan
// (tool scope_add, ADR 0004/0005 bug-bounty flow): agent membaca halaman
// program lewat browser, mengajukan daftar target, dan setelah approval
// user daftar itu ditulis ke Program Scope proyek.
//
// Aturan closure: dedupe kind+value (yang sama dilewati, dihitung),
// validasi per entri (kind dikenal, cidr sah — Validate), meta hanya
// menimpa field yang diisi agent, dan penulisan diaudit sebagai
// scope.change (jejak perubahan scope tetap satu sumber).
// Closure nil untuk percakapan tanpa proyek — tool menolak jujur.
func (g *Gateway) scopeSaveFor(ctx context.Context, convID string) registry.ScopeSaveFunc {
	wsID := g.projectIDFor(ctx, convID)
	if wsID == "" {
		return nil
	}
	return func(entries []registry.ScopeEntryDraft, meta registry.ScopeMeta) (registry.ScopeSaveResult, error) {
		cfg, ok := programs.Load(ctx, g.db, wsID)
		if !ok {
			cfg = programs.ScopeConfig{Entries: []programs.ScopeEntry{}}
		}
		existing := map[string]bool{}
		for _, e := range cfg.Entries {
			existing[strings.ToLower(e.Kind)+"\u0000"+strings.TrimSpace(e.Value)] = true
		}

		res := registry.ScopeSaveResult{Total: len(cfg.Entries)}
		added := []programs.ScopeEntry{}
		for _, d := range entries {
			d.Kind = strings.ToLower(strings.TrimSpace(d.Kind))
			d.Value = strings.TrimSpace(d.Value)
			if d.Value == "" {
				continue
			}
			if err := programs.Validate(programs.ScopeConfig{
				Entries: []programs.ScopeEntry{{Kind: d.Kind, Value: d.Value}},
			}); err != nil {
				return res, fmt.Errorf("entri %q: %w", d.Value, err)
			}
			key := d.Kind + "\u0000" + d.Value
			if existing[key] {
				res.Duplicates++
				continue
			}
			existing[key] = true
			added = append(added, programs.ScopeEntry{
				ID:       "se_" + ulid.Make().String(),
				Kind:     d.Kind,
				Value:    d.Value,
				Excluded: d.Excluded,
				Source:   "agent",
			})
			res.Added++
		}
		if len(added) == 0 && res.Duplicates == len(entries) && meta == (registry.ScopeMeta{}) {
			// Semua duplikat dan tanpa meta: tetap simpan? Tidak perlu —
			// kembalikan hasil tanpa write.
			res.Total = len(cfg.Entries)
			return res, nil
		}
		cfg.Entries = append(cfg.Entries, added...)
		if meta.Platform != "" {
			cfg.Platform = meta.Platform
		}
		if meta.Handle != "" {
			cfg.Handle = meta.Handle
		}
		if meta.Name != "" {
			cfg.Name = meta.Name
		}
		if meta.PolicyURL != "" {
			cfg.PolicyURL = meta.PolicyURL
		}
		if err := programs.Save(ctx, g.db, wsID, cfg); err != nil {
			return res, fmt.Errorf("simpan scope: %w", err)
		}
		res.Total = len(cfg.Entries)
		g.record(audit.EventScopeChange, "scope_add", "",
			audit.Detail{"added": res.Added, "duplicates": res.Duplicates, "total": res.Total},
			audit.OutcomeOk)
		return res, nil
	}
}
