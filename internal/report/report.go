// Package report merender laporan HTML satu task dari data store.
// Self-contained: satu file HTML, screenshot di-embed sebagai base64 —
// mudah dikirim/disimpan tanpa folder terpisah.
package report

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agent1337/internal/store"
)

// MaxRowsPerTask membatasi baris hasil yang ditulis untuk satu task.
// Satu port scan atau crawl bisa menghasilkan ratusan ribu baris; laporan
// yang membawa semuanya berubah dari deliverable menjadi salinan database.
// Sisa baris tetap ada di aplikasi dan jumlah yang dipotong disebut di
// laporan, jadi pembaca tahu tabelnya tidak lengkap.
const MaxRowsPerTask = 5000

// Batas embed screenshot per task. Screenshot membuat laporan tetap satu
// file, tapi satu task web_crawl bisa menyimpan PNG 1280x800 untuk sampai
// 200 halaman — sekitar 150-200 MB base64 di satu dokumen. File sebesar itu
// tidak bisa dibuka atau dikirim lewat email, jadi yang tidak muat
// dirujuk dengan nama saja.
const (
	MaxEmbeddedShots     = 12
	MaxEmbeddedShotBytes = 8 << 20
)

// htmlWriter adalah bagian *strings.Builder yang dipakai renderer. Lewat
// interface ini kode yang sama bisa menulis langsung ke file, sehingga
// laporan sebesar apa pun tidak harus pernah utuh di memori.
type htmlWriter interface {
	WriteString(string) (int, error)
	Write([]byte) (int, error)
}

// TaskProvider memasok task sebuah percakapan dalam dua tahap.
//
// Summary dipanggil sekali per percakapan sebelum HTML ditulis dan
// mengembalikan task tanpa baris hasil — kecuali task ber-kategori
// "hardening", yang barisnya dibutuhkan checklist agregat. Detail
// dipanggil sekali per task saat section-nya ditulis dan melengkapi task
// itu dengan baris hasil (dipotong ke MaxRowsPerTask).
//
// Pemisahan ini yang membuat ekspor proyek besar aman: baris hasil hanya
// pernah ada untuk satu task pada satu waktu.
type TaskProvider interface {
	Summary(convID string) ([]TaskReport, error)
	Detail(TaskReport) (TaskReport, error)
}

// RunTaskProvider is the optional companion for project reports that contain
// conversationless Runs (Playbook runs). Groups with RunID set use
// RunSummary instead of fabricating a conversation.
type RunTaskProvider interface {
	RunSummary(runID string) ([]TaskReport, error)
}

// detailFunc adalah Detail tanpa provider, supaya jalur in-memory dan jalur
// streaming memakai satu implementasi penulisan.
type detailFunc func(TaskReport) (TaskReport, error)

func identityDetail(tr TaskReport) (TaskReport, error) { return tr, nil }

// reportFile menulis laporan lewat file sementara di folder tujuan lalu
// me-rename-nya saat selesai. Ekspor yang gagal di tengah jalan tidak
// meninggalkan file setengah jadi yang terlihat seperti deliverable valid.
type reportFile struct {
	file *os.File
	buf  *bufio.Writer
	dst  string
	tmp  string
	done bool
}

func createReport(dst string) (*reportFile, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, err
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return nil, err
	}
	return &reportFile{
		file: f,
		buf:  bufio.NewWriterSize(f, 64*1024),
		dst:  dst,
		tmp:  tmp,
	}, nil
}

func (w *reportFile) WriteString(s string) (int, error) { return w.buf.WriteString(s) }
func (w *reportFile) Write(p []byte) (int, error)       { return w.buf.Write(p) }

func (w *reportFile) commit() error {
	if err := w.buf.Flush(); err != nil {
		return err
	}
	if err := w.file.Close(); err != nil {
		return err
	}
	if err := os.Rename(w.tmp, w.dst); err != nil {
		// Windows menolak rename ke path yang sudah ada. Ekspor ulang ke
		// file yang sama tetap harus bekerja seperti os.WriteFile dulu.
		if rmErr := os.Remove(w.dst); rmErr != nil && !os.IsNotExist(rmErr) {
			return err
		}
		if err := os.Rename(w.tmp, w.dst); err != nil {
			return err
		}
	}
	w.done = true
	return nil
}

// abort membersihkan file sementara. Aman dipanggil setelah commit.
func (w *reportFile) abort() {
	if w.done {
		return
	}
	w.file.Close()
	os.Remove(w.tmp)
}

// RenderTask menulis laporan HTML satu task ke path tujuan.
func RenderTask(dst string, t store.Task, counters map[string]int64,
	rows []store.ResultRow, arts []store.Artifact) error {
	return RenderTaskReport(dst, TaskReport{Task: t, Counters: counters, Rows: rows, Arts: arts})
}

// RenderTaskReport sama dengan RenderTask, tapi menerima paket data lengkap
// termasuk RowsTotal (jumlah baris sebelum dipotong).
func RenderTaskReport(dst string, tr TaskReport) error {
	w, err := createReport(dst)
	if err != nil {
		return err
	}
	defer w.abort()

	writeHTMLHead(w, displayName(tr.Task.Tool)+" — "+tr.Task.ID)
	w.WriteString(`<header><h1>` + html.EscapeString(displayName(tr.Task.Tool)) + `</h1>`)
	writeTaskMeta(w, tr.Task)
	w.WriteString(`</header>`)
	// Laporan satu task berdiri sendiri, jadi rollup severity-nya ikut di
	// sini — tanpa ini pembaca harus menghitung sendiri dari tabel Results.
	writeSeveritySummary(w, []TaskReport{tr})
	writeTaskSection(w, tr, true)
	w.WriteString(`<footer>Generated by Agent1337 · ` +
		time.Now().Format("2006-01-02 15:04:05") + `</footer></body></html>`)
	return w.commit()
}

// TaskReport adalah paket data satu task untuk render laporan.
type TaskReport struct {
	Task      store.Task
	Counters  map[string]int64
	Rows      []store.ResultRow
	Arts      []store.Artifact
	MitreID   string
	MitreName string
	// Category domain tool (M-A, PLAN/10 §3): dari manifest registry.
	// Task "hardening" dirender sebagai checklist pass/fail.
	Category string
	// RowStates = jumlah baris per state, dihitung dengan GROUP BY oleh
	// exporter. Kalau terisi, snapshot memakainya alih-alih menghitung
	// Rows — sehingga baris yang dipotong tetap terhitung.
	RowStates map[string]int
	// Severity = jumlah temuan per tingkat severity, juga dari GROUP BY.
	// Ringkasan engagement memakainya untuk menjawab "berapa critical"
	// tanpa memuat baris hasil tiap task.
	Severity map[string]int
	// RowsTotal = jumlah baris SEBELUM dipotong ke MaxRowsPerTask.
	// 0 berarti Rows sudah lengkap.
	RowsTotal int
}

// RenderConversation menulis laporan HTML satu percakapan: semua task
// di dalamnya, dengan daftar isi — deliverable satu file per engagement.
func RenderConversation(dst string, conv store.Conversation, tasks []TaskReport) error {
	return renderConversation(dst, conv, tasks, identityDetail)
}

// RenderConversationFrom memuat ringkasan percakapan lebih dulu, lalu
// melengkapi tiap task dengan baris hasil satu per satu saat section-nya
// ditulis. Dipakai exporter: memori puncaknya satu task, bukan seluruh
// isi percakapan. Summary yang dipakai dikembalikan untuk audit.
func RenderConversationFrom(dst string, conv store.Conversation, p TaskProvider) ([]TaskReport, error) {
	tasks, err := p.Summary(conv.ID)
	if err != nil {
		return nil, err
	}
	if err := renderConversation(dst, conv, tasks, p.Detail); err != nil {
		return nil, err
	}
	return tasks, nil
}

func renderConversation(dst string, conv store.Conversation, tasks []TaskReport, detail detailFunc) error {
	w, err := createReport(dst)
	if err != nil {
		return err
	}
	defer w.abort()

	title := conv.Title
	if strings.TrimSpace(title) == "" {
		title = "Untitled engagement"
	}
	writeHTMLHead(w, "Agent1337 — "+title)
	w.WriteString(`<header><h1>` + html.EscapeString(title) + `</h1>`)
	w.WriteString(`<div class="meta">` + fmt.Sprint(len(tasks)) + ` tasks · created ` +
		html.EscapeString(time.Unix(conv.CreatedAt, 0).Format("2006-01-02 15:04")) + `</div></header>`)

	// Temuan per severity: pertanyaan pertama yang ditanyakan pembaca
	// deliverable, jadi ditaruh sebelum daftar task.
	writeSeveritySummary(w, tasks)

	// Daftar isi.
	if len(tasks) > 0 {
		w.WriteString(`<section><h2>Tasks</h2><ol class="toc">`)
		for _, tr := range tasks {
			w.WriteString(`<li><a href="#` + html.EscapeString(tr.Task.ID) + `">` +
				html.EscapeString(displayName(tr.Task.Tool)) + `</a> — ` +
				`<span class="pill ` + statusClass(tr.Task.Status) + `">` +
				html.EscapeString(tr.Task.Status) + `</span></li>`)
		}
		w.WriteString(`</ol></section>`)
	}

	// Detection coverage matrix (purple team) + coverage score (M-A).
	writeAttackMatrix(w, tasks)

	// Checklist hardening (M-A): task ber-kategori hardening dirender
	// sebagai daftar pass/fail — bentuk section M-D, isi menyusul.
	writeHardeningSections(w, tasks)

	// Shell trace agregat (M-4, PLAN/11 §5): semua perintah shell yang
	// dijalankan selama engagement, satu tabel — jejak "apa yang shell
	// lakukan di mesin ini" tanpa membuka tiap task.
	writeShellTraceSummary(w, tasks)

	for i, summary := range tasks {
		tr, err := detail(summary)
		if err != nil {
			return err
		}
		w.WriteString(`<hr>`)
		w.WriteString(`<h1 id="` + html.EscapeString(tr.Task.ID) + `">` +
			html.EscapeString(fmt.Sprintf("%d. ", i+1)) + html.EscapeString(displayName(tr.Task.Tool)) + `</h1>`)
		writeTaskMeta(w, tr.Task)
		writeTaskSection(w, tr, true)
	}

	w.WriteString(`<footer>Generated by Agent1337 · ` +
		time.Now().Format("2006-01-02 15:04:05") + `</footer></body></html>`)
	return w.commit()
}

// ConvGroup adalah satu percakapan (atau conversationless Run) di dalam
// laporan proyek. RunID non-kosong menandai kelompok Run tanpa percakapan.
type ConvGroup struct {
	Conv  store.Conversation
	RunID string
	Tasks []TaskReport
}

// RenderProject menulis laporan HTML satu PROYEK multi-workspace
// (PLAN/08 post-MVP): agregat seluruh task dari seluruh percakapan
// proyek. Matrix ATT&CK, checklist hardening, dan shell trace
// dirangkan di level proyek; task dikelompokkan per percakapan di
// bawahnya. Ini deliverable yang dibawa ke klien.
func RenderProject(dst, projectName string, groups []ConvGroup) error {
	return renderProject(dst, projectName, groups, identityDetail, nil, nil)
}

// RenderProjectFrom adalah jalur exporter untuk proyek besar: tiap
// percakapan dimuat ringkasannya lebih dulu, lalu baris hasil dimuat satu
// task pada satu waktu. Groups yang dikembalikan sudah berisi summary,
// supaya pemanggil bisa menyusun snapshot tanpa query ulang. Findings
// (issue #22) dirender sebagai section sebelum agregat task.
func RenderProjectFrom(dst, projectName string, groups []ConvGroup, p TaskProvider, findings []store.Finding) ([]ConvGroup, error) {
	return RenderProjectFromTraffic(dst, projectName, groups, p, findings, nil)
}

// RenderProjectFromTraffic seperti RenderProjectFrom, ditambah bukti
// traffic capture per temuan (P0 core-gaps): mapa finding ID → flow yang
// ditautkan lewat evidence `traffic:<id>`.
func RenderProjectFromTraffic(dst, projectName string, groups []ConvGroup, p TaskProvider, findings []store.Finding, traffic map[string][]store.TrafficFlow) ([]ConvGroup, error) {
	filled := make([]ConvGroup, 0, len(groups))
	for _, g := range groups {
		var (
			tasks []TaskReport
			err   error
		)
		if g.RunID != "" {
			rp, ok := p.(RunTaskProvider)
			if !ok {
				return nil, fmt.Errorf("report: provider does not support Run group %s", g.RunID)
			}
			tasks, err = rp.RunSummary(g.RunID)
		} else {
			tasks, err = p.Summary(g.Conv.ID)
		}
		if err != nil {
			return nil, err
		}
		filled = append(filled, ConvGroup{Conv: g.Conv, RunID: g.RunID, Tasks: tasks})
	}
	if err := renderProject(dst, projectName, filled, p.Detail, findings, traffic); err != nil {
		return nil, err
	}
	return filled, nil
}

func renderProject(dst, projectName string, groups []ConvGroup, detail detailFunc, findings []store.Finding, traffic map[string][]store.TrafficFlow) error {
	var all []TaskReport
	totalTasks := 0
	for _, g := range groups {
		all = append(all, g.Tasks...)
		totalTasks += len(g.Tasks)
	}

	w, err := createReport(dst)
	if err != nil {
		return err
	}
	defer w.abort()

	chatCount, runCount := 0, 0
	for _, g := range groups {
		if g.RunID != "" {
			runCount++
		} else {
			chatCount++
		}
	}
	meta := fmt.Sprint(chatCount) + ` chats`
	if runCount > 0 {
		meta += ` · ` + fmt.Sprint(runCount) + ` runs`
	}
	writeHTMLHead(w, "Agent1337 — Project: "+projectName)
	w.WriteString(`<header><h1>Project: ` + html.EscapeString(projectName) + `</h1>`)
	w.WriteString(`<div class="meta">` + meta + ` · ` +
		fmt.Sprint(totalTasks) + ` tasks · generated ` +
		html.EscapeString(time.Now().Format("2006-01-02 15:04")) + `</div></header>`)

	if totalTasks == 0 {
		w.WriteString(`<section><p>No tasks in this project yet.</p></section>`)
	}

	// Temuan terstruktur (issue #22) duluan — itu inti deliverable bug
	// bounty; agregat task menyusul.
	writeFindingsSection(w, findings, traffic)

	// Agregat lintas percakapan: severity, coverage, hardening, shell trace.
	writeSeveritySummary(w, all)
	writeAttackMatrix(w, all)
	writeHardeningSections(w, all)
	writeShellTraceSummary(w, all)

	for _, g := range groups {
		if len(g.Tasks) == 0 {
			continue
		}
		title := g.Conv.Title
		if strings.TrimSpace(title) == "" {
			title = "Untitled chat (" + time.Unix(g.Conv.CreatedAt, 0).Format("2006-01-02") + ")"
		}
		w.WriteString(`<hr><section>`)
		w.WriteString(`<h1>` + html.EscapeString(title) + `</h1>`)
		w.WriteString(`<div class="meta">` + fmt.Sprint(len(g.Tasks)) + ` tasks</div>`)
		w.WriteString(`<ol class="toc">`)
		for _, tr := range g.Tasks {
			w.WriteString(`<li><a href="#` + html.EscapeString(tr.Task.ID) + `">` +
				html.EscapeString(displayName(tr.Task.Tool)) + `</a> — ` +
				`<span class="pill ` + statusClass(tr.Task.Status) + `">` +
				html.EscapeString(tr.Task.Status) + `</span></li>`)
		}
		w.WriteString(`</ol></section>`)
		for _, summary := range g.Tasks {
			tr, err := detail(summary)
			if err != nil {
				return err
			}
			w.WriteString(`<hr>`)
			w.WriteString(`<h2 id="` + html.EscapeString(tr.Task.ID) + `">` +
				html.EscapeString(displayName(tr.Task.Tool)) + `</h2>`)
			writeTaskMeta(w, tr.Task)
			writeTaskSection(w, tr, true)
		}
	}

	w.WriteString(`<footer>Generated by Agent1337 · ` +
		time.Now().Format("2006-01-02 15:04:05") + `</footer></body></html>`)
	return w.commit()
}

// severityTotals menjumlahkan temuan per severity di seluruh task.
//
// Sumbernya TaskReport.Severity (GROUP BY di SQL) kalau tersedia, dan
// kalau tidak, baris yang sedang dipegang. Dua jalur itu harus sepakat:
// jalur in-memory dipakai tes dan pemanggil lama, jalur streaming dipakai
// exporter. Karena Severity dihitung dari SELURUH baris, angka di laporan
// tetap utuh walau tabelnya dipotong ke MaxRowsPerTask.
func severityTotals(tasks []TaskReport) (map[string]int, int) {
	counts := make(map[string]int, len(store.SeverityLevels))
	for _, tr := range tasks {
		if tr.Severity != nil {
			for level, n := range tr.Severity {
				counts[level] += n
			}
			continue
		}
		for _, r := range tr.Rows {
			if level := store.SeverityOfExtra(r.Extra); level != "" {
				counts[level]++
			}
		}
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	return counts, total
}

// writeSeveritySummary menulis rollup "berapa temuan, seberapa berat".
//
// Sebelumnya laporan hanya menyebut jumlah baris per state, jadi
// pembaca harus menyimpulkan sendiri apakah engagement ini berisi satu
// credential critical atau dua puluh temuan low. Angkanya diambil dari
// rating yang dikeluarkan tool, bukan dari tebakan atas nama state.
func writeSeveritySummary(b htmlWriter, tasks []TaskReport) {
	counts, total := severityTotals(tasks)
	if total == 0 {
		// Tidak ada tool yang memberi rating. Diam lebih baik daripada
		// menulis "0 temuan", yang akan terbaca sebagai "engagement bersih".
		return
	}
	b.WriteString(`<section><h2>Findings by severity</h2><div class="counters">`)
	for _, level := range store.SeverityLevels {
		fmt.Fprintf(b, `<div class="counter sev-%s"><span class="n">%d</span><span class="k">%s</span></div>`,
			level, counts[level], level)
	}
	b.WriteString(`</div>`)
	fmt.Fprintf(b, `<p class="note"><strong>%d</strong> findings rated by severity. `+
		`Counts come from each tool's own rating; unrated rows are not included.</p>`, total)
	b.WriteString(`</section>`)
}

// techAgg mengumpulkan semua task yang menjalankan satu teknik ATT&CK.
// Satu baris tabel = satu teknik, karena pertanyaan yang dijawab tabel ini
// ("apakah defender melihat teknik ini?") berlaku per teknik, bukan per
// eksekusi.
type techAgg struct {
	id        string
	name      string
	tools     map[string]bool
	rules     map[string]bool
	detection string
	runs      int
	rated     int
	detected  int
}

// writeAttackMatrix menulis tabel coverage MITRE ATT&CK: emulasi vs
// deteksi — inti deliverable purple team.
//
// Teknik yang dijalankan lebih dari sekali digabung jadi SATU baris dengan
// verdict agregat. Sebelumnya tabel menulis satu baris per task, jadi T1046
// yang dijalankan dua kali muncul dua kali dengan verdict berlawanan —
// pembaca tidak bisa menyimpulkan apa pun dari tabel yang justru ada untuk
// menjawab pertanyaan itu. Aturan agregasinya sama dengan matriks di
// aplikasi (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md): detected menang, lalu unknown, lalu
// not_detected, supaya ketidaktahuan tidak menyamar sebagai keamanan.
func writeAttackMatrix(b htmlWriter, tasks []TaskReport) {
	if len(tasks) == 0 {
		return
	}
	aggs := make(map[string]*techAgg, len(tasks))
	var order []string
	var unmapped []string
	seenTool := map[string]bool{}

	for _, tr := range tasks {
		id := strings.TrimSpace(tr.MitreID)
		if id == "" {
			// Tool tanpa pemetaan teknik tetap dilaporkan — menghilangkannya
			// membuat tabel seolah mencakup seluruh engagement.
			if !seenTool[tr.Task.Tool] {
				seenTool[tr.Task.Tool] = true
				unmapped = append(unmapped, tr.Task.Tool)
			}
			continue
		}
		agg := aggs[id]
		if agg == nil {
			agg = &techAgg{
				id: id, name: tr.MitreName,
				tools: map[string]bool{}, rules: map[string]bool{},
			}
			aggs[id] = agg
			order = append(order, id)
		}
		if agg.name == "" {
			agg.name = tr.MitreName
		}
		agg.tools[tr.Task.Tool] = true
		if rule := strings.TrimSpace(tr.Task.DetectionRule); rule != "" {
			agg.rules[rule] = true
		}
		agg.runs++
		switch tr.Task.Detection {
		case "detected":
			agg.rated++
			agg.detected++
		case "not_detected", "unknown":
			agg.rated++
		}
		agg.detection = strongerDetection(agg.detection, tr.Task.Detection)
	}

	if len(aggs) == 0 && len(unmapped) == 0 {
		return
	}
	sort.Strings(order)

	b.WriteString(`<section><h2>Detection coverage (MITRE ATT&CK)</h2>`)
	b.WriteString(`<table><thead><tr><th>Technique</th><th>Runs</th><th>Tools</th><th>Detected</th><th>Detection rule</th></tr></thead><tbody>`)
	for _, id := range order {
		agg := aggs[id]
		tech := id
		if agg.name != "" {
			tech += " " + agg.name
		}
		tools := make([]string, 0, len(agg.tools))
		for tool := range agg.tools {
			tools = append(tools, displayName(tool))
		}
		sort.Strings(tools)
		// Aturan deteksi di-escape per entri lalu digabung: meng-escape
		// string gabungan akan ikut meng-escape pemisahnya.
		rules := make([]string, 0, len(agg.rules))
		for rule := range agg.rules {
			rules = append(rules, html.EscapeString(rule))
		}
		sort.Strings(rules)
		rule := "—"
		if len(rules) > 0 {
			rule = strings.Join(rules, "<br>")
		}
		label, cls := detectionLabel(agg.detection)
		fmt.Fprintf(b, `<tr><td class="mono">%s</td><td>%d</td><td>%s</td><td><span class="pill %s">%s</span></td><td class="mono">%s</td></tr>`,
			html.EscapeString(tech), agg.runs,
			html.EscapeString(strings.Join(tools, ", ")),
			cls, label, rule)
	}
	b.WriteString(`</tbody></table>`)

	// Coverage score (M-A, PLAN/10 §3 item 5): seberapa besar bagian
	// engagement yang SUDAH dinilai deteksinya, dan berapa yang terdeteksi.
	// Dihitung per teknik — satuan yang sama dengan tabel di atas dan dengan
	// matriks di aplikasi, supaya kedua angka bisa dibandingkan langsung.
	rated, detected := 0, 0
	for _, id := range order {
		agg := aggs[id]
		if agg.rated > 0 {
			rated++
		}
		if agg.detected > 0 {
			detected++
		}
	}
	b.WriteString(`<div class="meta coverage">Coverage: <strong>` + fmt.Sprint(rated) + `/` + fmt.Sprint(len(order)) +
		`</strong> techniques rated · <strong>` + fmt.Sprint(detected) + `</strong> detected</div>`)
	if len(unmapped) > 0 {
		sort.Strings(unmapped)
		names := make([]string, 0, len(unmapped))
		for _, tool := range unmapped {
			names = append(names, html.EscapeString(displayName(tool)))
		}
		b.WriteString(`<p class="note">Not in the ATT&CK table — these tools have no technique mapping: ` +
			strings.Join(names, ", ") + `.</p>`)
	}
	b.WriteString(`</section>`)
}

// writeHardeningSections merender task ber-kategori "hardening" sebagai
// checklist pass/fail (M-A, PLAN/10 §3 item 5; tools-nya menyusul di M-D).
// Kontraknya generik: baris hasil hardening memakai State pass|fail|warn.
func writeHardeningSections(b htmlWriter, tasks []TaskReport) {
	for _, tr := range tasks {
		if tr.Category != "hardening" {
			continue
		}
		if len(tr.Rows) == 0 {
			continue
		}
		b.WriteString(`<section><h2>Hardening — ` + html.EscapeString(displayName(tr.Task.Tool)) + `</h2>`)
		b.WriteString(`<table><thead><tr><th>Check</th><th>Status</th><th>Detail</th></tr></thead><tbody>`)
		for _, r := range tr.Rows {
			fmt.Fprintf(b, `<tr><td class="mono">%s</td><td><span class="pill %s">%s</span></td><td>%s</td></tr>`,
				html.EscapeString(r.Target), hardeningClass(r.State), html.EscapeString(r.State), html.EscapeString(r.Detail))
		}
		b.WriteString(`</tbody></table></section>`)
	}
}

// hardeningClass memetakan status check hardening → kelas pill.
func hardeningClass(state string) string {
	switch strings.ToLower(state) {
	case "pass", "ok", "compliant":
		return "completed"
	case "fail", "non_compliant", "noncompliant":
		return "missed"
	case "warn", "review":
		return "warn"
	default:
		return "muted"
	}
}

// detectionLabel memetakan status deteksi → teks + kelas pill.
func detectionLabel(d string) (string, string) {
	switch d {
	case "detected":
		return "detected", "detected"
	case "not_detected":
		return "NOT detected", "missed"
	case "unknown":
		return "unknown", "muted"
	default:
		return "unrated", "muted"
	}
}

// ---------------------------------------------------------------------------
// Shell trace (M-4, PLAN/11 §5): jejak eksekusi shell_run dalam laporan.
//
// Alasannya di PLAN/11 §1: tool native deterministik, shell TIDAK — dan itu
// harus dinyatakan eksplisit di laporan. Laporan shell bukan prosedur yang
// bisa direproduksi; ia adalah CATATAN apa yang berjalan, dengan exit code,
// klasifikasi risiko, dan keputusan gate-nya.
// ---------------------------------------------------------------------------

// shellTailMax membatasi berapa byte stdout/stderr yang di-embed per stream.
// Output penuh tetap ada di artifact (stdout.txt / stderr.txt) yang tercantum
// di section Artifacts.
const shellTailMax = 2048

// shellMetaLite adalah subset command.meta.json yang dibutuhkan laporan.
type shellMetaLite struct {
	Shell      string `json:"shell"`
	Resolved   string `json:"resolvedBinary"`
	Cwd        string `json:"cwd"`
	RiskLevel  string `json:"riskLevel"`
	RiskReason string `json:"riskReason"`
	Killed     bool   `json:"killed"`
	KilledBy   string `json:"killedBy"`
	Sandboxed  bool   `json:"sandboxed"`
}

// ShellTrace adalah jejak satu task shell_run.
type ShellTrace struct {
	Command    string
	Shell      string
	Resolved   string
	Cwd        string
	ExitCode   int64
	DurationMS int64
	RiskLevel  string // high|medium|low|unknown
	RiskReason string
	Killed     bool
	KilledBy   string
	Sandboxed  bool
	// Gate = confirmation gate (PLAN/11 §2.2). Kosong untuk perintah yang
	// tidak pernah lewat gate (low/medium).
	GateLevel    string
	GateReason   string
	GateDecision string
	StdoutBytes  int64
	StderrBytes  int64
	StdoutTail   string
	StderrTail   string
	StdoutTrunc  bool
	StderrTrunc  bool
}

// shellTraceOf mengekstrak jejak shell dari data task. Nil = bukan task
// shell. Data diambil dari tiga sumber: Params (command), Counters (exit,
// durasi, byte), dan command.meta.json di disk (risiko, cwd, killed —
// laporan sudah membaca file dari disk untuk screenshot, pola yang sama).
func shellTraceOf(t store.Task, counters map[string]int64, arts []store.Artifact) *ShellTrace {
	if t.Tool != "shell_run" {
		return nil
	}
	tr := &ShellTrace{ExitCode: -1}

	// Command dari snapshot parameter.
	var params map[string]any
	if t.Params != "" {
		_ = json.Unmarshal([]byte(t.Params), &params)
	}
	tr.Command, _ = params["command"].(string)
	tr.Shell, _ = params["shell"].(string)
	if tr.Shell == "" || tr.Shell == "system" {
		tr.Shell = "system default"
	}

	if counters != nil {
		if v, ok := counters["exit_code"]; ok {
			tr.ExitCode = v
		}
		tr.DurationMS = counters["duration_ms"]
		tr.StdoutBytes = counters["stdout_bytes"]
		tr.StderrBytes = counters["stderr_bytes"]
	}

	// command.meta.json: sumber risiko/killed/cwd terbaik. Missing (task
	// gagal sebelum exec, data lama) bukan error — fallback di bawah.
	meta, err := readShellMeta(arts)
	if err == nil && meta != nil {
		tr.Shell = firstNonEmpty(meta.Shell, tr.Shell)
		tr.Resolved = meta.Resolved
		tr.Cwd = meta.Cwd
		tr.RiskLevel = meta.RiskLevel
		tr.RiskReason = meta.RiskReason
		tr.Killed = meta.Killed
		tr.KilledBy = meta.KilledBy
		tr.Sandboxed = meta.Sandboxed
	} else if t.GateLevel == "high" {
		// Task ber-gate tinggi yang dibatalkan/ditolak mungkin tidak pernah
		// exec — level dari keputusan gate tetap lebih jujur daripada
		// "unknown".
		tr.RiskLevel = t.GateLevel
		tr.RiskReason = t.GateReason
	} else {
		tr.RiskLevel = "unknown"
	}

	tr.GateLevel = t.GateLevel
	tr.GateReason = t.GateReason
	tr.GateDecision = t.GateDecision

	tr.StdoutTail, tr.StdoutBytes, tr.StdoutTrunc = artifactTail(arts, "stdout.txt")
	tr.StderrTail, tr.StderrBytes, tr.StderrTrunc = artifactTail(arts, "stderr.txt")
	if tr.StdoutBytes == 0 {
		tr.StdoutBytes = counters0(counters, "stdout_bytes")
	}
	if tr.StderrBytes == 0 {
		tr.StderrBytes = counters0(counters, "stderr_bytes")
	}
	return tr
}

// counters0 membaca counter dengan aman (counters bisa nil).
func counters0(counters map[string]int64, key string) int64 {
	if counters == nil {
		return 0
	}
	return counters[key]
}

// readShellMeta membaca command.meta.json dari daftar artifact.
func readShellMeta(arts []store.Artifact) (*shellMetaLite, error) {
	for _, a := range arts {
		if a.Name != "command.meta.json" {
			continue
		}
		b, err := os.ReadFile(a.Path)
		if err != nil {
			return nil, err
		}
		var m shellMetaLite
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, err
		}
		return &m, nil
	}
	return nil, os.ErrNotExist
}

// artifactTail membaca N byte TERAKHIR artifact teks (error biasanya di
// akhir output). Total = ukuran file sebenarnya dari disk (bukan counter,
// yang bisa stale) — label "last N of M bytes" harus jujur tentang apa yang
// di-embed. Trunc=true berarti dipotong dan itu harus disebut.
func artifactTail(arts []store.Artifact, name string) (string, int64, bool) {
	var path string
	for _, a := range arts {
		if a.Name == name {
			path = a.Path
			break
		}
	}
	if path == "" {
		return "", 0, false
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", 0, false
	}
	total := fi.Size()
	f, err := os.Open(path)
	if err != nil {
		return "", total, false
	}
	defer f.Close()

	trunc := total > shellTailMax
	if trunc {
		if _, err := f.Seek(total-shellTailMax, io.SeekStart); err != nil {
			return "", total, false
		}
	}
	// Guard tambahan: file bisa berubah setelah Stat; jangan pernah baca
	// lebih dari shellTailMax.
	b, err := io.ReadAll(io.LimitReader(f, shellTailMax))
	if err != nil {
		return "", total, false
	}
	return strings.TrimRight(string(b), "\n"), total, trunc
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// writeShellTraceSummary menulis tabel agregat semua shell_run di laporan
// percakapan. Section dilewati kalau tidak ada shell sama sekali.
func writeShellTraceSummary(b htmlWriter, tasks []TaskReport) {
	var shells []TaskReport
	for _, tr := range tasks {
		if tr.Task.Tool == "shell_run" {
			shells = append(shells, tr)
		}
	}
	if len(shells) == 0 {
		return
	}
	b.WriteString(`<section><h2>Shell trace (` + fmt.Sprint(len(shells)) + `)</h2>`)
	b.WriteString(`<p class="note">Shell output is <strong>not deterministic</strong> — ` +
		`this section records what ran on this machine, not a reproducible procedure. ` +
		`Native tool results in this report are deterministic.</p>`)
	b.WriteString(`<table><thead><tr><th>Command</th><th>Exit</th><th>Duration</th><th>Risk</th><th>Gate</th></tr></thead><tbody>`)
	for _, tr := range shells {
		st := shellTraceOf(tr.Task, tr.Counters, tr.Arts)
		if st == nil {
			continue
		}
		gate := "—"
		if st.GateLevel != "" {
			decision := st.GateDecision
			if decision == "" {
				decision = "pending"
			}
			gate = `<span class="pill ` + riskClass(st.GateLevel) + `">` + html.EscapeString(st.GateLevel) + `</span> ` +
				html.EscapeString(decision)
		}
		fmt.Fprintf(b, `<tr><td class="mono shell-cmd">%s</td><td>%d</td><td>%dms</td><td><span class="pill %s">%s</span></td><td>%s</td></tr>`,
			html.EscapeString(st.Command),
			st.ExitCode,
			st.DurationMS,
			riskClass(st.RiskLevel), html.EscapeString(st.RiskLevel),
			gate)
	}
	b.WriteString(`</tbody></table></section>`)
}

// riskClass memetakan level risiko shell → kelas pill.
func riskClass(level string) string {
	switch level {
	case "high":
		return "missed" // merah: butuh persetujuan / paling berisiko
	case "medium":
		return "warn"
	case "low":
		return "completed"
	default:
		return "muted"
	}
}

// writeShellTrace menulis section jejak shell detail untuk satu task.
func writeShellTrace(b htmlWriter, st *ShellTrace) {
	b.WriteString(`<section><h2>Shell trace</h2>`)
	if st.Sandboxed {
		b.WriteString(`<p class="note">Shell output is <strong>not deterministic</strong> — ` +
			`what follows is a record of this execution, not a reproducible procedure ` +
			`(native tools are deterministic; shell is not). This command ran inside the ` +
			`proctree sandbox (filesystem containment + scope egress allowlist).</p>`)
	} else {
		b.WriteString(`<p class="note">Shell output is <strong>not deterministic</strong> — ` +
			`what follows is a record of this execution, not a reproducible procedure ` +
			`(native tools are deterministic; shell is not). shell_run is not a sandbox: ` +
			`the command ran with the invoking user's privileges.</p>`)
	}

	b.WriteString(`<pre class="shell-cmd">$ ` + html.EscapeString(st.Command) + `</pre>`)
	b.WriteString(`<div class="meta">`)
	b.WriteString(`<span class="pill ` + riskClass(st.RiskLevel) + `">risk: ` + html.EscapeString(st.RiskLevel) + `</span>`)
	if st.RiskReason != "" {
		b.WriteString(` · ` + html.EscapeString(st.RiskReason))
	}
	exitCls := "completed"
	if st.ExitCode != 0 {
		exitCls = "missed"
	}
	b.WriteString(` · exit <span class="pill ` + exitCls + `">` + fmt.Sprint(st.ExitCode) + `</span>`)
	b.WriteString(` · ` + html.EscapeString(st.Shell))
	if st.Resolved != "" {
		b.WriteString(` (<code>` + html.EscapeString(st.Resolved) + `</code>)`)
	}
	if st.DurationMS > 0 {
		b.WriteString(` · ` + fmt.Sprint(st.DurationMS) + `ms`)
	}
	if st.Cwd != "" {
		b.WriteString(` · cwd <code>` + html.EscapeString(st.Cwd) + `</code>`)
	}
	if st.Killed && st.KilledBy != "" {
		b.WriteString(` · <strong>killed by ` + html.EscapeString(st.KilledBy) + `</strong>`)
	}
	b.WriteString(`</div>`)

	if st.GateLevel != "" {
		decision := st.GateDecision
		if decision == "" {
			decision = "pending"
		}
		b.WriteString(`<div class="meta">confirmation gate: <span class="pill ` + riskClass(st.GateLevel) + `">` +
			html.EscapeString(st.GateLevel) + `</span> — ` + html.EscapeString(decision))
		if st.GateReason != "" {
			b.WriteString(` (` + html.EscapeString(st.GateReason) + `)`)
		}
		b.WriteString(`</div>`)
	}

	for _, tail := range []struct {
		name  string
		body  string
		trunc bool
		bytes int64
	}{{name: "stdout", body: st.StdoutTail, trunc: st.StdoutTrunc, bytes: st.StdoutBytes},
		{name: "stderr", body: st.StderrTail, trunc: st.StderrTrunc, bytes: st.StderrBytes}} {
		if tail.body == "" {
			continue
		}
		label := tail.name
		if tail.trunc {
			label += fmt.Sprintf(" — last %d of %d bytes", shellTailMax, tail.bytes)
		}
		fmt.Fprintf(b, `<div class="tail-label mono">%s</div><pre>%s</pre>`,
			html.EscapeString(label), html.EscapeString(tail.body))
	}
	b.WriteString(`</section>`)
}

func writeHTMLHead(b htmlWriter, title string) {
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width,initial-scale=1">`)
	b.WriteString(`<title>` + html.EscapeString(title) + `</title>`)
	b.WriteString(style)
	b.WriteString(`</head><body>`)
}

func writeTaskMeta(b htmlWriter, t store.Task) {
	finished := "—"
	if t.FinishedAt != nil {
		finished = time.Unix(*t.FinishedAt, 0).Format("2006-01-02 15:04:05")
	}
	b.WriteString(`<div class="meta">task <code>` + html.EscapeString(t.ID) + `</code> · `)
	b.WriteString(`<span class="pill ` + statusClass(t.Status) + `">` + html.EscapeString(t.Status) + `</span>`)
	if t.FailReason != nil && *t.FailReason != "" {
		b.WriteString(` · fail: ` + html.EscapeString(*t.FailReason))
	}
	b.WriteString(` · finished ` + html.EscapeString(finished) + `</div>`)
}

// writeTaskSection menulis summary/counters/parameters/results/artifacts
// (termasuk screenshot ter-embed) untuk satu task. Task shell_run mendapat
// section Shell trace tambahan (M-4).
func writeTaskSection(b htmlWriter, tr TaskReport, withShots bool) {
	t, counters, rows, arts := tr.Task, tr.Counters, tr.Rows, tr.Arts

	// Jejak shell diekstrak di sini supaya section-nya bisa disisipkan
	// tepat setelah Parameters (command memang parameternya).
	var trace *ShellTrace
	if t.Tool == "shell_run" {
		trace = shellTraceOf(t, counters, arts)
	}

	b.WriteString(`<section><h2>Summary</h2><div class="counters">`)
	keys := make([]string, 0, len(counters))
	for k := range counters {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(b, `<div class="counter"><span class="n">%d</span><span class="k">%s</span></div>`,
			counters[k], html.EscapeString(strings.ReplaceAll(k, "_", " ")))
	}
	if len(counters) == 0 {
		b.WriteString(`<em>No counters recorded.</em>`)
	}
	b.WriteString(`</div></section>`)

	// Parameters.
	b.WriteString(`<section><h2>Parameters</h2><pre>` +
		html.EscapeString(t.Params) + `</pre></section>`)

	// Shell trace (M-4): command, exit, risiko, gate, tail output —
	// ditempatkan setelah Parameters karena command memang parameternya.
	if trace != nil {
		writeShellTrace(b, trace)
	}

	// Results table. Judul menyebut jumlah baris TOTAL, bukan jumlah yang
	// dirender: pembaca harus bisa membedakan tabel lengkap dari tabel
	// yang dipotong, dan catatan di bawahnya menyebut sisanya.
	total := tr.RowsTotal
	if total < len(rows) {
		total = len(rows)
	}
	b.WriteString(`<section><h2>Results (` + fmt.Sprint(total) + `)</h2>`)
	if len(rows) > 0 {
		b.WriteString(`<table><thead><tr><th>Target</th><th>Port</th><th>State</th><th>Detail</th><th>ms</th></tr></thead><tbody>`)
		for _, r := range rows {
			port := "—"
			if r.Port != 0 {
				port = fmt.Sprint(r.Port)
			}
			dur := "—"
			if r.DurMS != 0 {
				dur = fmt.Sprint(r.DurMS)
			}
			fmt.Fprintf(b, `<tr><td class="mono">%s</td><td>%s</td><td><span class="pill %s">%s</span></td><td>%s</td><td>%s</td></tr>`,
				html.EscapeString(r.Target), port,
				stateClass(r.State), html.EscapeString(r.State),
				html.EscapeString(r.Detail), dur)
		}
		b.WriteString(`</tbody></table>`)
	} else {
		b.WriteString(`<em>No result rows.</em>`)
	}
	if omitted := total - len(rows); omitted > 0 {
		fmt.Fprintf(b, `<p class="note">Showing the first %d of %d rows. `+
			`The remaining %d are in the app, not in this file — open the task there for the full table.</p>`,
			len(rows), total, omitted)
	}
	b.WriteString(`</section>`)

	// Artifacts + screenshots.
	b.WriteString(`<section><h2>Artifacts</h2><ul>`)
	var shots []store.Artifact
	for _, a := range arts {
		fmt.Fprintf(b, `<li><code>%s</code> <span class="dim">(%s, %d bytes)</span></li>`,
			html.EscapeString(a.Name), html.EscapeString(a.Kind), a.SizeBytes)
		if strings.HasSuffix(a.Name, ".png") || a.Kind == "image" {
			shots = append(shots, a)
		}
	}
	b.WriteString(`</ul></section>`)

	if len(shots) > 0 && withShots {
		b.WriteString(`<section><h2>Screenshots</h2>`)
		// Screenshot di-embed supaya laporan tetap satu file, tapi tanpa
		// batas satu task crawl (200 halaman) bisa menyuntik ratusan MB
		// base64 ke satu HTML yang lalu dibangun di memori. Yang tidak
		// ikut tetap disebut namanya — file-nya ada di workspace.
		var (
			embedded      int
			embeddedBytes int64
			skipped       []string
		)
		for _, a := range shots {
			if embedded >= MaxEmbeddedShots || embeddedBytes >= MaxEmbeddedShotBytes {
				skipped = append(skipped, a.Name)
				continue
			}
			// Ukuran diperiksa dari disk, bukan dari kolom artifact: file
			// bisa sudah berubah sejak task selesai.
			st, err := os.Stat(a.Path)
			if err != nil || st.Size() > MaxEmbeddedShotBytes-embeddedBytes {
				skipped = append(skipped, a.Name)
				continue
			}
			data, err := os.ReadFile(a.Path)
			if err != nil {
				skipped = append(skipped, a.Name)
				continue
			}
			embedded++
			embeddedBytes += int64(len(data))
			fmt.Fprintf(b, `<figure><img alt="%s" src="data:image/png;base64,%s"><figcaption>%s</figcaption></figure>`,
				html.EscapeString(a.Name),
				base64.StdEncoding.EncodeToString(data),
				html.EscapeString(a.Name))
		}
		if len(skipped) > 0 {
			names := make([]string, 0, len(skipped))
			for _, name := range skipped {
				names = append(names, "<code>"+html.EscapeString(name)+"</code>")
			}
			fmt.Fprintf(b, `<p class="note">Embedded %d of %d screenshots to keep this file openable. `+
				`The rest are in the task workspace: %s.</p>`,
				embedded, len(shots), strings.Join(names, ", "))
		}
		b.WriteString(`</section>`)
	}
}

const style = `<style>
:root{color-scheme:light}
body{font-family:-apple-system,Segoe UI,Roboto,Arial,sans-serif;max-width:960px;margin:0 auto;padding:24px;color:#1a2430;background:#f7f8f9}
h1{font-size:22px;margin:0 0 4px}h2{font-size:15px;text-transform:uppercase;letter-spacing:.06em;color:#52616f;margin:28px 0 8px}
.meta{color:#52616f;font-size:13px}code{font-family:ui-monospace,Menlo,Consolas,monospace;font-size:12px;background:#eef1f3;padding:1px 5px;border-radius:4px}
pre{background:#eef1f3;padding:12px;border-radius:8px;font-size:12px;overflow:auto}
table{border-collapse:collapse;width:100%;font-size:13px;background:#fff;border-radius:8px;overflow:hidden}
th,td{text-align:left;padding:6px 10px;border-bottom:1px solid #e3e7ea}
th{background:#f1f3f5;color:#52616f;font-weight:600}
.mono{font-family:ui-monospace,Menlo,Consolas,monospace;font-size:12px}
.dim{color:#8a97a4}
.pill{display:inline-block;padding:1px 8px;border-radius:6px;font-size:11px;font-weight:600}
.pill.completed,.pill.completed_with_errors,.pill.ok,.pill.open,.pill.live,.pill.responded,.pill.checked,.pill.crawled,.pill.banner,.pill.found{background:#d8efdf;color:#227a41}
.pill.running,.pill.queued,.pill.canceling{background:#dcecfa;color:#2d6ca8}
.pill.failed,.pill.error{background:#f7dcd8;color:#a83a30}
.pill.canceled,.pill.no_response,.pill.closed{background:#e6e9ec;color:#52616f}
.pill.detected{background:#d8efdf;color:#227a41}
.pill.missed{background:#f7dcd8;color:#a83a30}
.pill.muted{background:#e6e9ec;color:#52616f}
.counters{display:flex;flex-wrap:wrap;gap:8px}
.counter{background:#fff;border:1px solid #e3e7ea;border-radius:8px;padding:8px 14px;min-width:90px}
.counter .n{display:block;font-size:20px;font-weight:700}
.counter .k{font-size:11px;color:#8a97a4;text-transform:uppercase;letter-spacing:.04em}
.counter.sev-critical{border-color:#e0b4ae;background:#f7dcd8}.counter.sev-critical .n{color:#a83a30}
.counter.sev-high{border-color:#e6c8a8;background:#fbebd9}.counter.sev-high .n{color:#9a5a1c}
.counter.sev-medium{border-color:#e6dca8;background:#f8f3dc}.counter.sev-medium .n{color:#8a6a1f}
.counter.sev-low{border-color:#ccd6e0;background:#eef3f8}.counter.sev-low .n{color:#2d6ca8}
figure{margin:12px 0}figure img{max-width:100%;border:1px solid #e3e7ea;border-radius:8px}
figcaption{font-size:12px;color:#8a97a4}
footer{margin-top:32px;color:#8a97a4;font-size:12px}
.note{background:#fdf6e3;border:1px solid #ece0c0;border-radius:8px;padding:8px 12px;font-size:12px;color:#6b5b2a}
.shell-cmd{background:#1a2430;color:#d7e2ec;border-radius:8px;padding:10px 12px;font-family:ui-monospace,Menlo,Consolas,monospace;font-size:12px;overflow:auto}
td.shell-cmd{background:#1a2430;color:#d7e2ec}
.tail-label{margin:10px 0 4px;color:#52616f;font-size:11px;text-transform:uppercase;letter-spacing:.04em}
.coverage{margin-top:8px;font-size:13px}
.pill.warn{background:#f7ecd4;color:#8a6a1f}
a{color:#1f5f9e;text-decoration:none}
a:hover{text-decoration:underline}
.toc{margin:8px 0 0;padding-left:20px}
.toc li{margin:3px 0;font-size:13px}
/* Laporan ini deliverable: sering dicetak atau disimpan sebagai PDF.
   Aturan di bawah hanya berlaku saat dicetak, supaya layar tetap nyaman
   dibaca tapi hasil cetak tidak memotong baris tabel di tengah dan tidak
   menghabiskan tinta untuk latar abu-abu. */
@media print{
  @page{margin:16mm}
  body{max-width:none;padding:0;background:#fff;color:#000}
  a{color:#000;text-decoration:underline}
  h1,h2{break-after:avoid}
  figure,pre,tr{break-inside:avoid}
  thead{display:table-header-group}
  .note{background:#fff;border-color:#999}
  .pill{border:1px solid #999;-webkit-print-color-adjust:exact;print-color-adjust:exact}
  footer{display:none}
}
</style>`

func statusClass(s string) string {
	switch s {
	case "completed", "completed_with_errors":
		return "completed"
	case "failed":
		return "failed"
	case "canceled":
		return "canceled"
	default:
		return "running"
	}
}

func stateClass(s string) string {
	switch s {
	case "open", "live", "ok", "found", "responded", "crawled", "checked", "banner", "grabbed":
		return "ok"
	case "confirmed", "metadata", "cmd_output", "file_read", "engine":
		// Eksploitasi native (T1–T5): temuan terkonfirmasi + turunannya
		// dirender sebagai temuan (hijau), bukan muted.
		return "ok"
	case "redirect_only":
		// Observasi, bukan konfirmasi — tetap terlihat sebagai peringatan.
		return "warn"
	case "error", "failed":
		return "error"
	default:
		return "muted"
	}
}

func displayName(tool string) string {
	parts := strings.Split(tool, "_")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " ")
}
