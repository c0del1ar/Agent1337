package skills

// Seed copy-once: file baru ditulis, file yang sudah ada (editan user)
// tidak pernah ditimpa, dan hasilnya ditemukan Discover.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSeedCopiesOnceAndPreservesEdits(t *testing.T) {
	root := t.TempDir()
	if err := Seed(root); err != nil {
		t.Fatalf("Seed: %v", err)
	}
	// Empat skill bawaan tersalin dan terbaca Discover.
	list := Discover([]string{root})
	if len(list) < 4 {
		t.Fatalf("discovered = %d, ingin >= 4", len(list))
	}
	names := map[string]bool{}
	for _, s := range list {
		names[s.Name] = true
		if s.Description == "" {
			t.Errorf("skill %s tanpa deskripsi", s.Name)
		}
	}
	for _, want := range []string{"recon-methodology", "report-writing", "scope-discipline", "authenticated-testing", "pentest-playbook", "defense-hardening", "hacking-resources", "dork-cheatsheet", "wordlist-payload-resources", "exploit-reference-resources", "proxy-egress-resources", "secure-coding-resources", "domain-list-resources", "free-proxy-resources", "osint-resources", "ctf-tactics", "cloud-container-resources", "social-engineering", "report-templates", "webshell-resources", "search-engine-dorks-advanced", "binary-re-playbook", "mobile-playbook", "browser-use"} {
		if !names[want] {
			t.Errorf("skill bawaan %s hilang", want)
		}
	}

	// Edit satu file → Seed ulang TIDAK menimpa.
	p := filepath.Join(root, DirName, "recon-methodology", FileName)
	if err := os.WriteFile(p, []byte("---\nname: recon-methodology\ndescription: mine\n---\nmy edits"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Seed(root); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(p)
	if string(after) != "---\nname: recon-methodology\ndescription: mine\n---\nmy edits" {
		t.Error("Seed menimpa editan user")
	}
}
