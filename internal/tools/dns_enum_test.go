package tools

import (
	"context"
	"testing"

	"agent1337/internal/registry"
)

func TestLoadWordlist(t *testing.T) {
	small, err := loadWordlist("small")
	if err != nil || len(small) < 5 {
		t.Fatalf("small = %d, %v", len(small), err)
	}
	def, err := loadWordlist("default")
	if err != nil || len(def) < 100 {
		t.Fatalf("default = %d, %v", len(def), err)
	}
	if _, err := loadWordlist("bogus"); err == nil {
		t.Fatal("wordlist tak dikenal harus ditolak")
	}
}

func TestDNSEnumResolvesLocalhost(t *testing.T) {
	// domain "localhost" dengan wordlist small: "localhost" sendiri tidak
	// ada sebagai <word>.localhost, jadi fokus menguji bahwa run selesai
	// dan mencatat counter (resolusi nyata bergantung lingkungan).
	em := &collectEmitter{}
	out, err := DNSEnum().Run(context.Background(), registry.Input{
		TaskID: "t_dns",
		Params: map[string]any{
			"domain":      "localhost",
			"wordlist":    "small",
			"timeout_ms":  int64(1000),
			"concurrency": int64(8),
		},
		Workdir: t.TempDir(),
	}, em)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if out.Summary.Counters["checked"] < 5 {
		t.Fatalf("checked = %d", out.Summary.Counters["checked"])
	}
}
