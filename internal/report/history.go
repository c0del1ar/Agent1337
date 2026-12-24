package report

// Report history + compare.
//
// Export report proyek menyimpan SNAPSHOT terstruktur dari data yang
// dirender — bukan hasil parse ulang HTML. Snapshot inilah sumber
// perbandingan dua report: teknik yang baru/hilang, transisi deteksi,
// task baru/hilang, serta delta counter dan state baris hasil.
//
// Snapshot sengaja kecil: per task hanya metadata + counter + hitungan
// state baris (bukan seluruh baris). Report proyek dengan ribuan temuan
// tetap menghasilkan coverage_json yang wajar.

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

// Snapshot adalah ringkasan terstruktur satu report proyek pada saat export.
type Snapshot struct {
	GeneratedAt int64               `json:"generatedAt"`
	Tasks       []TaskSnapshot      `json:"tasks"`
	Techniques  []TechniqueSnapshot `json:"techniques"`
	// StateCounts = jumlah baris hasil per state (open, confirmed,
	// not_found, …) di seluruh task.
	StateCounts map[string]int `json:"stateCounts,omitempty"`
}

// TaskSnapshot adalah satu task di dalam snapshot.
type TaskSnapshot struct {
	ID        string           `json:"id"`
	Tool      string           `json:"tool"`
	MitreID   string           `json:"mitreId,omitempty"`
	MitreName string           `json:"mitreName,omitempty"`
	Detection string           `json:"detection,omitempty"`
	Status    string           `json:"status"`
	CreatedAt int64            `json:"createdAt,omitempty"`
	Counters  map[string]int64 `json:"counters,omitempty"`
	RowStates map[string]int   `json:"rowStates,omitempty"`
}

// TechniqueSnapshot adalah coverage satu teknik ATT&CK di dalam snapshot.
// Detection = agregat task yang memakai teknik itu: detected menang atas
// not_detected, lalu unknown, lalu kosong (belum dinilai).
type TechniqueSnapshot struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	Detection string   `json:"detection,omitempty"`
	Tasks     int      `json:"tasks"`
	Tools     []string `json:"tools,omitempty"`
}

// Coverage adalah skor coverage report: total task, task yang sudah
// dinilai deteksinya, dan yang terdeteksi.
type Coverage struct {
	Total    int `json:"total"`
	Rated    int `json:"rated"`
	Detected int `json:"detected"`
}

// ReportMeta adalah metadata satu report yang dibandingkan.
type ReportMeta struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	CreatedAt int64  `json:"createdAt"`
	TaskCount int    `json:"taskCount"`
}

// Comparison adalah hasil membandingkan dua snapshot report.
type Comparison struct {
	From ReportMeta `json:"from"`
	To   ReportMeta `json:"to"`

	FromCoverage Coverage `json:"fromCoverage"`
	ToCoverage   Coverage `json:"toCoverage"`

	TasksAdded       []TaskDelta           `json:"tasksAdded"`
	TasksRemoved     []TaskDelta           `json:"tasksRemoved"`
	TechniquesGained []TechniqueSnapshot   `json:"techniquesGained"`
	TechniquesLost   []TechniqueSnapshot   `json:"techniquesLost"`
	Transitions      []DetectionTransition `json:"transitions"`

	CounterDeltas []CounterDelta `json:"counterDeltas"`
	StateDeltas   []StateDelta   `json:"stateDeltas"`
}

// TaskDelta adalah task yang muncul/hilang di antara dua report.
type TaskDelta struct {
	ID        string `json:"id"`
	Tool      string `json:"tool"`
	Status    string `json:"status"`
	Detection string `json:"detection,omitempty"`
	CreatedAt int64  `json:"createdAt,omitempty"`
}

// DetectionTransition adalah perubahan status deteksi satu teknik yang
// ada di kedua report.
type DetectionTransition struct {
	Technique string `json:"technique"`
	Name      string `json:"name,omitempty"`
	From      string `json:"from"`
	To        string `json:"to"`
}

// CounterDelta adalah perubahan total satu counter antar report.
type CounterDelta struct {
	Key   string `json:"key"`
	From  int64  `json:"from"`
	To    int64  `json:"to"`
	Delta int64  `json:"delta"`
}

// StateDelta adalah perubahan jumlah baris hasil untuk satu state.
type StateDelta struct {
	State string `json:"state"`
	From  int    `json:"from"`
	To    int    `json:"to"`
	Delta int    `json:"delta"`
}

// BuildSnapshot merangkum grup percakapan proyek menjadi snapshot yang
// bisa disimpan dan dibandingkan.
func BuildSnapshot(groups []ConvGroup) Snapshot {
	var b SnapshotBuilder
	for _, g := range groups {
		for _, tr := range g.Tasks {
			b.Add(tr)
		}
	}
	return b.Snapshot()
}

// SnapshotBuilder mengakumulasi snapshot satu task pada satu waktu.
//
// Ekspor proyek besar memakainya untuk menghitung snapshot dari ringkasan
// task (yang membawa RowStates hasil GROUP BY), tanpa pernah memuat baris
// hasil ke memori. BuildSnapshot adalah bentuk ringkasnya untuk pemanggil
// yang memang sudah punya semua task di tangan.
type SnapshotBuilder struct {
	stateCounts map[string]int
	tasks       []TaskSnapshot
	techs       map[string]*techAcc
}

type techAcc struct {
	name      string
	tools     map[string]bool
	detection string
	tasks     int
}

// Add memasukkan satu task ke snapshot.
func (b *SnapshotBuilder) Add(tr TaskReport) {
	if b.stateCounts == nil {
		b.stateCounts = map[string]int{}
		b.techs = map[string]*techAcc{}
	}

	ts := TaskSnapshot{
		ID:        tr.Task.ID,
		Tool:      tr.Task.Tool,
		MitreID:   tr.MitreID,
		MitreName: tr.MitreName,
		Detection: tr.Task.Detection,
		Status:    tr.Task.Status,
		CreatedAt: tr.Task.CreatedAt,
	}
	if len(tr.Counters) > 0 {
		ts.Counters = make(map[string]int64, len(tr.Counters))
		for k, v := range tr.Counters {
			ts.Counters[k] = v
		}
	}
	// RowStates lebih dipercaya daripada Rows: exporter mengisinya dari
	// GROUP BY, jadi baris yang dipotong dari laporan tetap terhitung.
	states := tr.RowStates
	if len(states) == 0 && len(tr.Rows) > 0 {
		states = make(map[string]int, 8)
		for _, row := range tr.Rows {
			states[row.State]++
		}
	}
	if len(states) > 0 {
		ts.RowStates = make(map[string]int, len(states))
		for state, n := range states {
			ts.RowStates[state] = n
			b.stateCounts[state] += n
		}
	}
	b.tasks = append(b.tasks, ts)

	if tr.MitreID == "" {
		return
	}
	acc := b.techs[tr.MitreID]
	if acc == nil {
		acc = &techAcc{tools: map[string]bool{}}
		b.techs[tr.MitreID] = acc
	}
	acc.tasks++
	acc.tools[tr.Task.Tool] = true
	if acc.name == "" {
		acc.name = tr.MitreName
	}
	acc.detection = strongerDetection(acc.detection, tr.Task.Detection)
}

// Snapshot menyelesaikan akumulasi. Builder tidak boleh dipakai lagi
// sesudahnya.
func (b *SnapshotBuilder) Snapshot() Snapshot {
	snap := Snapshot{
		GeneratedAt: time.Now().Unix(),
		StateCounts: map[string]int{},
		Tasks:       b.tasks,
	}
	for k, v := range b.stateCounts {
		snap.StateCounts[k] = v
	}

	sort.Slice(snap.Tasks, func(i, j int) bool {
		if snap.Tasks[i].CreatedAt != snap.Tasks[j].CreatedAt {
			return snap.Tasks[i].CreatedAt < snap.Tasks[j].CreatedAt
		}
		return snap.Tasks[i].ID < snap.Tasks[j].ID
	})
	for id, acc := range b.techs {
		tech := TechniqueSnapshot{
			ID:        id,
			Name:      acc.name,
			Detection: acc.detection,
			Tasks:     acc.tasks,
			Tools:     make([]string, 0, len(acc.tools)),
		}
		for tool := range acc.tools {
			tech.Tools = append(tech.Tools, tool)
		}
		sort.Strings(tech.Tools)
		snap.Techniques = append(snap.Techniques, tech)
	}
	sort.Slice(snap.Techniques, func(i, j int) bool {
		return snap.Techniques[i].ID < snap.Techniques[j].ID
	})
	return snap
}

// detectionRank memberi urutan agregasi: detected > unknown >
// not_detected > belum dinilai.
//
// Urutan ini sama dengan matriks ATT&CK di aplikasi (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md):
// "detected" menang karena satu run yang terdeteksi membuktikan defender
// punya jalur melihat teknik itu; "unknown" menang atas "not_detected"
// karena ketidaktahuan tidak boleh menyamar sebagai keamanan. Kalau kedua
// tempat berbeda urutan, laporan dan aplikasi memberi verdict berbeda
// untuk data yang sama.
func detectionRank(d string) int {
	switch d {
	case "detected":
		return 3
	case "unknown":
		return 2
	case "not_detected":
		return 1
	default:
		return 0
	}
}

func strongerDetection(a, b string) string {
	if detectionRank(b) > detectionRank(a) {
		return b
	}
	return a
}

// Coverage menghitung skor coverage snapshot.
func (s Snapshot) Coverage() Coverage {
	c := Coverage{Total: len(s.Tasks)}
	for _, t := range s.Tasks {
		switch t.Detection {
		case "detected":
			c.Rated++
			c.Detected++
		case "not_detected", "unknown":
			c.Rated++
		}
	}
	return c
}

// JSON men-serialisasi snapshot untuk kolom coverage_json.
func (s Snapshot) JSON() (string, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("report: marshal snapshot: %w", err)
	}
	return string(b), nil
}

// ParseSnapshot membaca snapshot dari coverage_json.
func ParseSnapshot(raw string) (Snapshot, error) {
	var s Snapshot
	if raw == "" {
		return s, nil
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return Snapshot{}, fmt.Errorf("report: parse snapshot: %w", err)
	}
	return s, nil
}

// CompareSnapshots membandingkan dua snapshot. Semua daftar hasil
// deterministik; delta nol tidak dimasukkan.
func CompareSnapshots(from, to Snapshot, fromMeta, toMeta ReportMeta) Comparison {
	cmp := Comparison{
		From:         fromMeta,
		To:           toMeta,
		FromCoverage: from.Coverage(),
		ToCoverage:   to.Coverage(),
	}

	fromTasks := make(map[string]TaskSnapshot, len(from.Tasks))
	for _, t := range from.Tasks {
		fromTasks[t.ID] = t
	}
	toTasks := make(map[string]TaskSnapshot, len(to.Tasks))
	for _, t := range to.Tasks {
		toTasks[t.ID] = t
	}
	for _, t := range to.Tasks {
		if _, ok := fromTasks[t.ID]; !ok {
			cmp.TasksAdded = append(cmp.TasksAdded, taskDelta(t))
		}
	}
	for _, t := range from.Tasks {
		if _, ok := toTasks[t.ID]; !ok {
			cmp.TasksRemoved = append(cmp.TasksRemoved, taskDelta(t))
		}
	}
	sortTaskDeltas(cmp.TasksAdded)
	sortTaskDeltas(cmp.TasksRemoved)

	fromTechs := make(map[string]TechniqueSnapshot, len(from.Techniques))
	for _, t := range from.Techniques {
		fromTechs[t.ID] = t
	}
	toTechs := make(map[string]TechniqueSnapshot, len(to.Techniques))
	for _, t := range to.Techniques {
		toTechs[t.ID] = t
	}
	for _, t := range to.Techniques {
		if _, ok := fromTechs[t.ID]; !ok {
			cmp.TechniquesGained = append(cmp.TechniquesGained, t)
			continue
		}
		old := fromTechs[t.ID]
		if old.Detection != t.Detection {
			cmp.Transitions = append(cmp.Transitions, DetectionTransition{
				Technique: t.ID,
				Name:      t.Name,
				From:      old.Detection,
				To:        t.Detection,
			})
		}
	}
	for _, t := range from.Techniques {
		if _, ok := toTechs[t.ID]; !ok {
			cmp.TechniquesLost = append(cmp.TechniquesLost, t)
		}
	}
	sort.Slice(cmp.TechniquesGained, func(i, j int) bool {
		return cmp.TechniquesGained[i].ID < cmp.TechniquesGained[j].ID
	})
	sort.Slice(cmp.TechniquesLost, func(i, j int) bool {
		return cmp.TechniquesLost[i].ID < cmp.TechniquesLost[j].ID
	})
	sort.Slice(cmp.Transitions, func(i, j int) bool {
		return cmp.Transitions[i].Technique < cmp.Transitions[j].Technique
	})

	// Counter: total per key lintas task (bukan per task) — "berapa
	// temuan/observasi yang dilaporkan" adalah jumlah engagement.
	fromCounters := sumCounters(from.Tasks)
	toCounters := sumCounters(to.Tasks)
	for key, old := range fromCounters {
		now := toCounters[key]
		if now != old {
			cmp.CounterDeltas = append(cmp.CounterDeltas, CounterDelta{
				Key: key, From: old, To: now, Delta: now - old,
			})
		}
	}
	for key, now := range toCounters {
		if _, ok := fromCounters[key]; ok {
			continue
		}
		cmp.CounterDeltas = append(cmp.CounterDeltas, CounterDelta{
			Key: key, From: 0, To: now, Delta: now,
		})
	}
	sort.Slice(cmp.CounterDeltas, func(i, j int) bool {
		ai, aj := abs64(cmp.CounterDeltas[i].Delta), abs64(cmp.CounterDeltas[j].Delta)
		if ai != aj {
			return ai > aj
		}
		return cmp.CounterDeltas[i].Key < cmp.CounterDeltas[j].Key
	})

	// State baris hasil: union key, delta nol dibuang.
	states := map[string]bool{}
	for s := range from.StateCounts {
		states[s] = true
	}
	for s := range to.StateCounts {
		states[s] = true
	}
	for state := range states {
		old, now := from.StateCounts[state], to.StateCounts[state]
		if old != now {
			cmp.StateDeltas = append(cmp.StateDeltas, StateDelta{
				State: state, From: old, To: now, Delta: now - old,
			})
		}
	}
	sort.Slice(cmp.StateDeltas, func(i, j int) bool {
		ai, aj := abs64(int64(cmp.StateDeltas[i].Delta)), abs64(int64(cmp.StateDeltas[j].Delta))
		if ai != aj {
			return ai > aj
		}
		return cmp.StateDeltas[i].State < cmp.StateDeltas[j].State
	})

	return cmp
}

func taskDelta(t TaskSnapshot) TaskDelta {
	return TaskDelta{
		ID: t.ID, Tool: t.Tool, Status: t.Status,
		Detection: t.Detection, CreatedAt: t.CreatedAt,
	}
}

func sortTaskDeltas(list []TaskDelta) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt < list[j].CreatedAt
		}
		return list[i].ID < list[j].ID
	})
}

func sumCounters(tasks []TaskSnapshot) map[string]int64 {
	out := map[string]int64{}
	for _, t := range tasks {
		for k, v := range t.Counters {
			out[k] += v
		}
	}
	return out
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
