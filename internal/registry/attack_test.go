package registry

import "testing"

// TestTacticForKnownFamilies memastikan keluarga teknik yang benar-benar
// dipakai manifest tool punya taktik. Kalau tabel ini ketinggalan saat
// tool baru ditambahkan, sel matriks akan jatuh ke "Unmapped" dan
// coverage-nya diam-diam bolong — tes ini menangkapnya di sini.
func TestTacticForKnownFamilies(t *testing.T) {
	cases := map[string]Tactic{
		"T1590.002": TacticReconnaissance,
		"T1593.001": TacticReconnaissance,
		"T1596.005": TacticReconnaissance,
		"T1595.003": TacticReconnaissance,
		"T1589.002": TacticReconnaissance,
		"T1592":     TacticReconnaissance,
		"T1592.002": TacticReconnaissance,
		"T1018":     TacticDiscovery,
		"T1046":     TacticDiscovery,
		"T1087":     TacticDiscovery,
		"T1135":     TacticDiscovery,
		"T1190":     TacticInitialAccess,
		"T1059.004": TacticExecution,
		"T1027.002": TacticDefenseEvasion,
		"T1550.001": TacticDefenseEvasion,
		"T1552.001": TacticCredentialAccess,
		"T1110.002": TacticCredentialAccess,
		"T1583.001": TacticResourceDev,
		"T1588.005": TacticResourceDev,
		"T1588.006": TacticResourceDev,
		"T1602":     TacticCollection,
	}
	for id, want := range cases {
		if got := TacticFor(id); got != want {
			t.Errorf("TacticFor(%q) = %q, ingin %q", id, got, want)
		}
	}
}

// TestTacticForSubTechniqueInherits memastikan sub-teknik tidak perlu
// didaftarkan ulang: T1590.002 harus mewarisi T1590.
func TestTacticForSubTechniqueInherits(t *testing.T) {
	if got, want := TacticFor("T1590.999"), TacticFor("T1590"); got != want {
		t.Fatalf("sub-teknik tidak mewarisi induk: %q != %q", got, want)
	}
	if got := TacticFor("T1590.999"); got == "" {
		t.Fatal("T1590.999 seharusnya mewarisi Reconnaissance")
	}
}

func TestTacticForUnknown(t *testing.T) {
	for _, id := range []string{"", "  ", "T9999", "T9999.001", "not-a-technique"} {
		if got := TacticFor(id); got != "" {
			t.Errorf("TacticFor(%q) = %q, ingin kosong (jangan menebak)", id, got)
		}
	}
}

func TestTacticForTrimsSpace(t *testing.T) {
	if got := TacticFor("  T1190  "); got != TacticInitialAccess {
		t.Fatalf("TacticFor dengan spasi = %q", got)
	}
}

// TestTacticRankMatchesOrder memastikan rank mengikuti TacticOrder dan
// teknik tak dikenal mendapat -1 supaya UI bisa memisahkannya.
func TestTacticRankMatchesOrder(t *testing.T) {
	for i, tactic := range TacticOrder {
		if got := TacticRankOf("T1046"); tactic == TacticDiscovery && got != i {
			t.Fatalf("rank Discovery = %d, ingin %d", got, i)
		}
	}
	if got := TacticRankOf("T9999"); got != -1 {
		t.Fatalf("rank teknik tak dikenal = %d, ingin -1", got)
	}
	if got := TacticRankOf(""); got != -1 {
		t.Fatalf("rank string kosong = %d, ingin -1", got)
	}
}

// TestTacticOrderIsUnique memastikan tidak ada kolom ganda: dua taktik
// dengan rank sama akan membuat urutan kolom bergantung pada map, dan
// matriks akan berubah tata letak antar render.
func TestTacticOrderIsUnique(t *testing.T) {
	seen := map[Tactic]bool{}
	for _, tactic := range TacticOrder {
		if seen[tactic] {
			t.Errorf("taktik ganda di TacticOrder: %q", tactic)
		}
		seen[tactic] = true
	}
	// Setiap nilai Tactic yang dipakai tabel harus ada di TacticOrder,
	// kalau tidak ia tidak akan pernah tampil sebagai kolom.
	for id, tactic := range techniqueTactics {
		if !seen[tactic] {
			t.Errorf("teknik %s memakai taktik %q yang tidak ada di TacticOrder", id, tactic)
		}
	}
}
