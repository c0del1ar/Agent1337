package secrets

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/99designs/keyring"
)

// OpenKeychain membuka keychain OS (PLAN/07 §4) dengan PROBE:
// setiap backend kandidat diuji Set/Get/Delete canary sebelum dipakai.
//
// Alasan probe: beberapa backend "terbuka" tapi gagal saat operasi nyata —
// contoh nyata: gnome-keyring yang berjalan tanpa komponen secrets
// (Hyprland tanpa PAM integration) melaporkan error dbus misterius
// ("Object does not exist at path") baru saat Set. Dengan probe, kita
// jatuh ke backend lain atau melaporkan unavailable dengan alasan jelas.
func OpenKeychain(service string) Keychain {
	candidates := []keyring.BackendType{
		keyring.SecretServiceBackend, // Linux (gnome-keyring)
		keyring.KWalletBackend,       // Linux (KDE)
		keyring.KeychainBackend,      // macOS
		keyring.WinCredBackend,       // Windows
	}

	var attempts []string
	for _, backend := range candidates {
		kr, err := keyring.Open(keyring.Config{
			ServiceName:     service,
			AllowedBackends: []keyring.BackendType{backend},
		})
		if err != nil {
			attempts = append(attempts, fmt.Sprintf("%s: %v", backend, err))
			continue
		}
		if err := probeWithTimeout(kr); err != nil {
			attempts = append(attempts, fmt.Sprintf("%s: probe gagal (%v)", backend, err))
			continue
		}
		return &osKeychain{kr: kr, name: string(backend)}
	}
	return &unavailableKeychain{
		err: fmt.Errorf("tidak ada backend keychain yang berfungsi [%s]", strings.Join(attempts, "; ")),
	}
}

// probeWithTimeout menjalankan probe dalam goroutine dengan batas waktu —
// dbus activation (mis. kwalletd) bisa menggantung tanpa sesi GUI.
func probeWithTimeout(kr keyring.Keyring) error {
	done := make(chan error, 1)
	go func() { done <- probeKeychain(kr) }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		return errors.New("timeout 5s")
	}
}

const probeKey = "__agent1337_probe"

func probeKeychain(kr keyring.Keyring) error {
	if err := kr.Set(keyring.Item{Key: probeKey, Data: []byte("1")}); err != nil {
		return err
	}
	item, err := kr.Get(probeKey)
	if err != nil {
		return err
	}
	if string(item.Data) != "1" {
		return errors.New("probe read mismatch")
	}
	return kr.Remove(probeKey)
}

// osKeychain adalah backend keychain yang lolos probe.
type osKeychain struct {
	kr   keyring.Keyring
	name string
}

func (o *osKeychain) Available() bool { return true }

// Backend melaporkan backend yang terpilih (untuk pesan UI).
func (o *osKeychain) Backend() string { return o.name }

func (o *osKeychain) Set(name, secret string) error {
	if err := o.kr.Set(keyring.Item{Key: name, Data: []byte(secret)}); err != nil {
		return fmt.Errorf("secrets: set %s: %w", name, err)
	}
	return nil
}

func (o *osKeychain) Get(name string) (string, error) {
	item, err := o.kr.Get(name)
	if err != nil {
		if err == keyring.ErrKeyNotFound {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("secrets: get %s: %w", name, err)
	}
	return string(item.Data), nil
}

func (o *osKeychain) Delete(name string) error {
	err := o.kr.Remove(name)
	if err == keyring.ErrKeyNotFound {
		return ErrNotFound
	}
	return err
}

// unavailableKeychain: tidak ada backend yang berfungsi → operasi
// ditolak dengan alasan lengkap (dicek juga sisi UI: chip peringatan
// di Settings + jalur env AGENT1337_API_KEY tetap tersedia).
type unavailableKeychain struct{ err error }

func (u *unavailableKeychain) Available() bool { return false }

func (u *unavailableKeychain) Reason() string { return u.err.Error() }

func (u *unavailableKeychain) Set(name, secret string) error {
	return fmt.Errorf("secrets: keychain tidak tersedia: %v", u.err)
}

func (u *unavailableKeychain) Get(name string) (string, error) {
	return "", ErrNotAvailable
}

func (u *unavailableKeychain) Delete(name string) error {
	return fmt.Errorf("secrets: keychain tidak tersedia: %v", u.err)
}
