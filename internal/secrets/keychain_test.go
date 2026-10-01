package secrets

import (
	"strings"
	"testing"
)

// TestOpenKeychainLazy memverifikasi semantik lazy:
//  1. Available() optimistik tanpa menyentuh OS (tidak ada prompt saat
//     startup).
//  2. Resolve terjadi saat operasi nyata; bila lingkungan punya keychain
//     berfungsi → roundtrip penuh; bila tidak → error dengan alasan
//     per-backend yang jelas (bukan error dbus misterius).
func TestOpenKeychainLazy(t *testing.T) {
	kc := OpenKeychain("agent1337-test")

	// Optimistik & tanpa efek samping OS.
	if !kc.Available() {
		t.Fatal("Available harus true sebelum resolve")
	}
	if reason := reasonOf(kc); reason != "" {
		t.Fatalf("Reason harus kosong sebelum resolve, got %q", reason)
	}

	const name = "agent1337-test-key"
	setErr := kc.Set(name, "rahasia-123")
	if setErr == nil {
		// Lingkungan punya keychain berfungsi → roundtrip penuh.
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
		t.Logf("backend terpilih: %s", backendOf(kc))
		return
	}

	reason := reasonOf(kc)
	if strings.TrimSpace(reason) == "" {
		t.Fatalf("Set gagal (%v) tanpa alasan yang jelas", setErr)
	}
	if !strings.Contains(reason, "probe gagal") && !strings.Contains(reason, "not available") && !strings.Contains(reason, "timeout") {
		t.Fatalf("alasan tidak informatif: %s", reason)
	}
	t.Logf("keychain tidak tersedia di lingkungan ini (diharapkan di CI headless): %s", reason)
}

func reasonOf(kc Keychain) string {
	if r, ok := kc.(interface{ Reason() string }); ok {
		return r.Reason()
	}
	return ""
}

func backendOf(kc Keychain) string {
	if b, ok := kc.(interface{ Backend() string }); ok {
		return b.Backend()
	}
	return ""
}

// TestSetPreferredBackend memastikan urutan kandidat mengikuti preferensi.
func TestSetPreferredBackend(t *testing.T) {
	kc := OpenKeychain("agent1337-test").(*LazyKeychain)
	kc.SetPreferredBackend("kwallet")
	// Resolve dipaksa gagal cepat via preferensi yang tidak tersedia di CI
	// — cukup pastikan resolve memakai urutan preferred (error menyebutnya
	// pertama). Di mesin dengan kwallet, resolve bisa sukses; kedua hasil
	// valid.
	_, err := kc.resolve()
	if err == nil {
		t.Log("kwallet tersedia dan lolos probe")
		return
	}
	if !strings.Contains(err.Error(), "kwallet:") || !strings.HasPrefix(err.Error(), "tidak ada backend keychain yang berfungsi [kwallet:") {
		t.Fatalf("preferred backend tidak diurutkan pertama: %v", err)
	}
}
