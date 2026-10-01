package secrets

import (
	"strings"
	"testing"
)

// TestOpenKeychainProbe memverifikasi kontrak probe: keychain yang
// Available() wajib lolos roundtrip Set/Get/Delete; yang tidak available
// wajib membawa alasan yang jelas. Di mesin tanpa keychain berfungsi
// (mis. gnome-keyring tanpa komponen secrets) test ini hanya memverifikasi
// alasan — bukan kegagalan.
func TestOpenKeychainProbe(t *testing.T) {
	kc := OpenKeychain("agent1337-test")

	if !kc.Available() {
		var reason string
		if r, ok := kc.(interface{ Reason() string }); ok {
			reason = r.Reason()
		}
		if strings.TrimSpace(reason) == "" {
			t.Fatal("keychain unavailable tanpa alasan — pesan UI akan membingungkan")
		}
		t.Logf("keychain tidak tersedia di lingkungan ini (diharapkan di CI headless): %s", reason)
		return
	}

	var backend string
	if b, ok := kc.(interface{ Backend() string }); ok {
		backend = b.Backend()
	}
	t.Logf("backend terpilih: %s", backend)

	const name = "agent1337-test-key"
	if err := kc.Set(name, "rahasia-123"); err != nil {
		t.Fatalf("Set setelah probe gagal (probe bocor): %v", err)
	}
	got, err := kc.Get(name)
	if err != nil || got != "rahasia-123" {
		t.Fatalf("Get = (%q, %v)", got, err)
	}
	if err := kc.Delete(name); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := kc.Get(name); err != ErrNotFound {
		t.Fatalf("Get setelah delete = %v, want ErrNotFound", err)
	}
}
