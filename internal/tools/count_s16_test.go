package tools

import (
	"testing"

	"agent1337/internal/registry"
)

// TestToolCountS16 memastikan batch S16 terdaftar lengkap dan total katalog
// tepat 94 (sanity angka README "94+"). RegisterAll mem-panic pada
// duplicate, jadi lewat registerAllOnce seperti test lain di paket ini.
func TestToolCountS16(t *testing.T) {
	registerAllOnce.Do(RegisterAll)
	if n := len(registry.All()); n != 94 {
		t.Fatalf("jumlah tool = %d, ingin 94", n)
	}
	for _, name := range []string{"keybase_lookup", "pgp_keyserver", "gitlab_profile", "dockerhub_profile", "devto_profile", "hackernews_profile", "mastodon_profile"} {
		if _, ok := registry.Get(name); !ok {
			t.Errorf("tool %s tidak terdaftar", name)
		}
	}
}
