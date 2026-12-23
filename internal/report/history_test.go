package report

import (
	"encoding/json"
	"reflect"
	"testing"

	"agent1337/internal/store"
)

func historyTask(id, tool, mitreID string, detection string, counters map[string]int64, rows []store.ResultRow) TaskReport {
	return TaskReport{
		Task: store.Task{
			ID: id, Tool: tool, Status: "completed", Detection: detection,
			CreatedAt: 100,
		},
		Counters: counters,
		Rows:     rows,
		MitreID:  mitreID,
	}
}

func TestBuildSnapshotAggregates(t *testing.T) {
	groups := []ConvGroup{{
		Conv: store.Conversation{ID: "c1"},
		Tasks: []TaskReport{
			historyTask("t1", "port_scan", "T1046", "not_detected",
				map[string]int64{"open": 3, "errors": 1},
				[]store.ResultRow{{State: "open"}, {State: "open"}, {State: "closed"}}),
			historyTask("t2", "discover_hosts", "T1018", "detected",
				map[string]int64{"hosts": 2},
				[]store.ResultRow{{State: "responded"}}),
			// Teknik sama, deteksi lebih kuat → agregat detected.
			historyTask("t3", "port_scan", "T1046", "detected", nil, nil),
			// Tanpa teknik: tetap masuk task list, bukan techniques.
			historyTask("t4", "shell_run", "", "", nil, nil),
		},
	}}

	snap := BuildSnapshot(groups)
	if len(snap.Tasks) != 4 {
		t.Fatalf("tasks = %d, ingin 4", len(snap.Tasks))
	}
	if len(snap.Techniques) != 2 {
		t.Fatalf("techniques = %+v, ingin 2", snap.Techniques)
	}
	// Terurut ID: T1018, T1046.
	if snap.Techniques[0].ID != "T1018" || snap.Techniques[0].Detection != "detected" || snap.Techniques[0].Tasks != 1 {
		t.Errorf("T1018 = %+v", snap.Techniques[0])
	}
	if snap.Techniques[1].ID != "T1046" || snap.Techniques[1].Tasks != 2 ||
		snap.Techniques[1].Detection != "detected" ||
		!reflect.DeepEqual(snap.Techniques[1].Tools, []string{"port_scan"}) {
		t.Errorf("T1046 = %+v", snap.Techniques[1])
	}
	if snap.StateCounts["open"] != 2 || snap.StateCounts["closed"] != 1 || snap.StateCounts["responded"] != 1 {
		t.Errorf("StateCounts = %+v", snap.StateCounts)
	}
	if cov := snap.Coverage(); cov != (Coverage{Total: 4, Rated: 3, Detected: 2}) {
		t.Errorf("Coverage = %+v", cov)
	}
}

func TestSnapshotJSONRoundTrip(t *testing.T) {
	snap := BuildSnapshot([]ConvGroup{{Tasks: []TaskReport{
		historyTask("t1", "port_scan", "T1046", "detected",
			map[string]int64{"open": 2}, []store.ResultRow{{State: "open"}}),
	}}})
	raw, err := snap.JSON()
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	got, err := ParseSnapshot(raw)
	if err != nil {
		t.Fatalf("ParseSnapshot: %v", err)
	}
	if !reflect.DeepEqual(got.Tasks, snap.Tasks) || !reflect.DeepEqual(got.Techniques, snap.Techniques) ||
		!reflect.DeepEqual(got.StateCounts, snap.StateCounts) {
		t.Fatalf("round-trip = %+v, ingin %+v", got, snap)
	}

	// JSON kosong/legacy tidak boleh error — snapshot lama tanpa data.
	if empty, err := ParseSnapshot(""); err != nil || len(empty.Tasks) != 0 {
		t.Fatalf("ParseSnapshot(\"\") = %+v/%v", empty, err)
	}
	if _, err := ParseSnapshot("{rusak"); err == nil {
		t.Error("snapshot rusak harus error")
	}
}

func TestCompareSnapshots(t *testing.T) {
	from := BuildSnapshot([]ConvGroup{{Tasks: []TaskReport{
		historyTask("t_keep", "port_scan", "T1046", "not_detected",
			map[string]int64{"open": 1}, []store.ResultRow{{State: "open"}}),
		historyTask("t_gone", "discover_hosts", "T1018", "unknown", nil, nil),
		historyTask("t_old", "dns_lookup", "T1590", "", nil, nil),
	}}})
	// Snapshot "to" dibuat manual supaya ID task stabil (BuildSnapshot
	// memakai CreatedAt yang sama; ID yang dipakai di sini eksplisit).
	to := Snapshot{
		Tasks: []TaskSnapshot{
			{ID: "t_keep", Tool: "port_scan", MitreID: "T1046", Detection: "detected",
				Counters: map[string]int64{"open": 4}, RowStates: map[string]int{"open": 3}},
			{ID: "t_new", Tool: "sql_inject", MitreID: "T1190", Detection: "detected",
				Counters: map[string]int64{"confirmed": 1}},
		},
		Techniques: []TechniqueSnapshot{
			{ID: "T1046", Detection: "detected", Tasks: 1},
			{ID: "T1190", Detection: "detected", Tasks: 1},
		},
		StateCounts: map[string]int{"open": 3, "confirmed": 1},
	}
	cmp := CompareSnapshots(from, to,
		ReportMeta{ID: "r1", CreatedAt: 1}, ReportMeta{ID: "r2", CreatedAt: 2})

	if len(cmp.TasksAdded) != 1 || cmp.TasksAdded[0].ID != "t_new" {
		t.Errorf("TasksAdded = %+v", cmp.TasksAdded)
	}
	if len(cmp.TasksRemoved) != 2 || cmp.TasksRemoved[0].ID != "t_gone" || cmp.TasksRemoved[1].ID != "t_old" {
		t.Errorf("TasksRemoved = %+v", cmp.TasksRemoved)
	}
	if len(cmp.TechniquesGained) != 1 || cmp.TechniquesGained[0].ID != "T1190" {
		t.Errorf("TechniquesGained = %+v", cmp.TechniquesGained)
	}
	if len(cmp.TechniquesLost) != 2 || cmp.TechniquesLost[0].ID != "T1018" || cmp.TechniquesLost[1].ID != "T1590" {
		t.Errorf("TechniquesLost = %+v", cmp.TechniquesLost)
	}
	if len(cmp.Transitions) != 1 || cmp.Transitions[0].From != "not_detected" || cmp.Transitions[0].To != "detected" {
		t.Errorf("Transitions = %+v", cmp.Transitions)
	}
	// Counter: open 1→4 (+3), confirmed baru (+1). Delta terbesar dulu.
	if len(cmp.CounterDeltas) != 2 {
		t.Fatalf("CounterDeltas = %+v", cmp.CounterDeltas)
	}
	if cmp.CounterDeltas[0].Key != "open" || cmp.CounterDeltas[0].Delta != 3 {
		t.Errorf("counter[0] = %+v", cmp.CounterDeltas[0])
	}
	if cmp.CounterDeltas[1].Key != "confirmed" || cmp.CounterDeltas[1].Delta != 1 {
		t.Errorf("counter[1] = %+v", cmp.CounterDeltas[1])
	}
	// State: open 1→3 (+2), confirmed baru (+1); closed hilang tidak ada
	// di "to" tapi juga tidak ada di "from" — tidak muncul.
	if len(cmp.StateDeltas) != 2 || cmp.StateDeltas[0].State != "open" || cmp.StateDeltas[0].Delta != 2 {
		t.Errorf("StateDeltas = %+v", cmp.StateDeltas)
	}
	if cmp.FromCoverage != (Coverage{Total: 3, Rated: 2, Detected: 0}) ||
		cmp.ToCoverage != (Coverage{Total: 2, Rated: 2, Detected: 2}) {
		t.Errorf("coverage = %+v → %+v", cmp.FromCoverage, cmp.ToCoverage)
	}

	// Serialisasi untuk binding frontend harus stabil (field JSON).
	if _, err := json.Marshal(cmp); err != nil {
		t.Fatalf("marshal comparison: %v", err)
	}
}

func TestCompareSnapshotsEmpty(t *testing.T) {
	cmp := CompareSnapshots(Snapshot{}, Snapshot{}, ReportMeta{}, ReportMeta{})
	if len(cmp.TasksAdded) != 0 || len(cmp.TasksRemoved) != 0 ||
		len(cmp.TechniquesGained) != 0 || len(cmp.TechniquesLost) != 0 ||
		len(cmp.CounterDeltas) != 0 || len(cmp.StateDeltas) != 0 {
		t.Fatalf("compare kosong = %+v", cmp)
	}
	if cmp.FromCoverage.Total != 0 || cmp.ToCoverage.Total != 0 {
		t.Fatalf("coverage kosong = %+v → %+v", cmp.FromCoverage, cmp.ToCoverage)
	}
}

// TestSnapshotBuilderCountsTruncatedRows: exporter memotong baris hasil di
// laporan, tapi snapshot coverage harus tetap menghitung semuanya. RowStates
// (hasil GROUP BY) lebih dipercaya daripada Rows yang sudah dipotong.
func TestSnapshotBuilderCountsTruncatedRows(t *testing.T) {
	tr := TaskReport{
		Task: store.Task{ID: "t_big", Tool: "port_scan", Status: "completed"},
		// Hanya dua baris yang dirender...
		Rows: []store.ResultRow{{State: "open"}, {State: "closed"}},
		// ...tapi database berisi 10.000 baris.
		RowsTotal: 10000,
		RowStates: map[string]int{"open": 9000, "closed": 1000},
	}

	var b SnapshotBuilder
	b.Add(tr)
	snap := b.Snapshot()

	if snap.StateCounts["open"] != 9000 || snap.StateCounts["closed"] != 1000 {
		t.Errorf("StateCounts = %+v, ingin open=9000 closed=1000", snap.StateCounts)
	}
	if got := snap.Tasks[0].RowStates["open"]; got != 9000 {
		t.Errorf("RowStates task = %+v", snap.Tasks[0].RowStates)
	}
}

// TestBuildSnapshotFallsBackToRows: pemanggil in-memory (tanpa RowStates)
// tetap mendapat hitungan dari baris yang ia bawa.
func TestBuildSnapshotFallsBackToRows(t *testing.T) {
	snap := BuildSnapshot([]ConvGroup{{Tasks: []TaskReport{
		historyTask("t1", "port_scan", "", "", nil,
			[]store.ResultRow{{State: "open"}, {State: "open"}, {State: "filtered"}}),
	}}})
	if snap.StateCounts["open"] != 2 || snap.StateCounts["filtered"] != 1 {
		t.Errorf("StateCounts = %+v", snap.StateCounts)
	}
}

// TestDetectionPrecedenceMatchesApp: urutan agregasi verdict harus sama
// dengan matriks ATT&CK di aplikasi (DESIGN/history/visual/UI_OBSIDIAN_SOLID.md). Dua tempat dengan
// urutan berbeda memberi verdict berbeda untuk data yang sama.
func TestDetectionPrecedenceMatchesApp(t *testing.T) {
	cases := []struct{ a, b, want string }{
		{"detected", "not_detected", "detected"},
		{"not_detected", "detected", "detected"},
		// Ketidaktahuan tidak boleh menyamar sebagai keamanan.
		{"not_detected", "unknown", "unknown"},
		{"unknown", "not_detected", "unknown"},
		{"unknown", "detected", "detected"},
		{"", "not_detected", "not_detected"},
		{"not_detected", "", "not_detected"},
		{"", "", ""},
	}
	for _, c := range cases {
		if got := strongerDetection(c.a, c.b); got != c.want {
			t.Errorf("strongerDetection(%q, %q) = %q, ingin %q", c.a, c.b, got, c.want)
		}
	}
}
