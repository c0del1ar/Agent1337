package vrt

// Tes korpus VRT: dimuat, id terverifikasi ada, saran tool nyata jatuh
// ke node yang benar, dan id asing ditolak.

import (
	"strings"
	"testing"
)

func TestCorpusLoads(t *testing.T) {
	if len(Leaves()) < 400 {
		t.Fatalf("korpus VRT terlalu kecil: %d varian (VRT nyata ~437)", len(Leaves()))
	}
	if ReleaseDate() == "" {
		t.Error("release date korpus harus terisi")
	}
	n, ok := Lookup("server_side_injection.sql_injection")
	if !ok || n.Priority != 1 || n.Name == "" {
		t.Errorf("Lookup sql_injection salah: %+v ok=%v", n, ok)
	}
	// Node induk juga bisa di-Lookup (priority 0 = pilih anak).
	parent, ok := Lookup("server_side_injection")
	if !ok || parent.Priority != 0 || len(parent.ID) == 0 {
		t.Errorf("Lookup node induk salah: %+v ok=%v", parent, ok)
	}
}

func TestSuggest(t *testing.T) {
	cases := []struct {
		tool, state string
		wantFirst   string
	}{
		{"sql_inject", "confirmed", "server_side_injection.sql_injection"},
		{"web_vuln_probe", "candidate_sqli", "server_side_injection.sql_injection"},
		{"web_vuln_probe", "candidate_xss", "cross_site_scripting_xss.reflected"},
		{"xxe_verify", "confirmed", "server_side_injection.xml_external_entity_injection_xxe"},
		{"grafana_path_traversal", "confirmed", "server_security_misconfiguration.path_traversal"},
	}
	for _, c := range cases {
		got := Suggest(c.tool, c.state)
		if len(got) == 0 || got[0].ID != c.wantFirst {
			t.Errorf("Suggest(%q,%q) = %v, want first %s", c.tool, c.state, got, c.wantFirst)
		}
	}
	// State spesifik mengalahkan kunci tool polos.
	got := Suggest("web_vuln_probe", "candidate_lfi")
	if len(got) == 0 || got[0].ID != "server_side_injection.file_inclusion.local" {
		t.Errorf("Suggest lfi state salah: %v", got)
	}
	// Tool tanpa pemetaan → kosong, bukan tebakan.
	if got := Suggest("port_scan", ""); got != nil {
		t.Errorf("tool tanpa pemetaan harus kosong: %v", got)
	}
	// Semua id di peta suggest harus ada di korpus — peta yang
	// kedaluwarsa terhadap korpus gagal di sini.
	for key, ids := range suggestMap() {
		for _, id := range ids {
			if !ValidID(id) {
				t.Errorf("peta suggest %q memuat id yang tidak ada di korpus: %s", key, id)
			}
		}
	}
}

func TestValidID(t *testing.T) {
	if !ValidID("server_side_injection.sql_injection") {
		t.Error("id sah ditolak")
	}
	if ValidID("totally.made_up") {
		t.Error("id asing diterima")
	}
	if !ValidID(" server_side_injection.sql_injection ") {
		t.Error("spasi harus ditrim")
	}
	// Leaves terurut id (deterministik untuk UI/echo model).
	for i := 1; i < len(Leaves()); i++ {
		if strings.Compare(Leaves()[i-1].ID, Leaves()[i].ID) > 0 {
			t.Fatal("Leaves() harus terurut id")
		}
	}
}

// suggestMap mengekspos peta untuk test konsistensi korpus.
func suggestMap() map[string][]string { return suggest }
