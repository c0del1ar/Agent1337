package tools

import (
	"testing"

	"agent1337/internal/registry"
)

// TestToolCountS15 memastikan batch S15 terdaftar lengkap dan total katalog
// tepat 87 (sanity angka README "86+"). RegisterAll mem-panic pada
// duplicate, jadi lewat registerAllOnce seperti test lain di paket ini.
func TestToolCountS15(t *testing.T) {
	registerAllOnce.Do(RegisterAll)
	if n := len(registry.All()); n != 87 {
		t.Fatalf("jumlah tool = %d, ingin 87", n)
	}
	for _, name := range []string{"cve_lookup", "osv_query", "hash_identify", "blocklist_check", "robtex_intel", "exploit_intel"} {
		if _, ok := registry.Get(name); !ok {
			t.Errorf("tool %s tidak terdaftar", name)
		}
	}
}
