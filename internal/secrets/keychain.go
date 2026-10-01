package secrets

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/99designs/keyring"
)

// LazyKeychain menunda seluruh interaksi keychain sampai benar-benar
// dibutuhkan (Set/Get saat user menyimpan/pakai API key) — TIDAK saat
// aplikasi start. Alasan: probe/akses keychain bisa memunculkan dialog
// OS (buat/buka wallet) atau menggantung pada sesi tanpa keychain yang
// berfungsi; keduanya tidak pantas terjadi tiap aplikasi dibuka.
//
// Setelah resolve berhasil, backend yang bekerja diingat melalui
// SetPreferredBackend (persist di settings oleh bridge) sehingga start
// berikutnya langsung ke backend itu tanpa probing ulang.
type LazyKeychain struct {
	service string

	mu          sync.Mutex
	inner       Keychain
	resolved    bool
	resolveErr  error
	preferred   string
	preferGiven bool
}

// OpenKeychain mengembalikan keychain lazy. Membuatnya murah dan tanpa
// efek samping OS; operasi nyata pertama yang memicu resolve.
func OpenKeychain(service string) Keychain {
	return &LazyKeychain{service: service}
}

// SetPreferredBackend menetapkan backend yang terbukti bekerja pada
// sesi sebelumnya (persist via settings oleh bridge).
func (l *LazyKeychain) SetPreferredBackend(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.preferred = name
	l.preferGiven = name != ""
}

// Backend melaporkan backend yang terpilih ("" bila belum resolve).
func (l *LazyKeychain) Backend() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.resolved && l.inner != nil {
		if b, ok := l.inner.(interface{ Backend() string }); ok {
			return b.Backend()
		}
	}
	return l.preferred
}

// Reason melaporkan alasan unavailable setelah resolve gagal.
func (l *LazyKeychain) Reason() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.resolved && l.resolveErr != nil {
		return l.resolveErr.Error()
	}
	return ""
}

// Available optimistik: true sampai resolve terbukti gagal. UI tidak
// boleh menakut-nakuti user sebelum ada percobaan nyata.
func (l *LazyKeychain) Available() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.resolved {
		return l.resolveErr == nil
	}
	return true
}

var keychainCandidates = []keyring.BackendType{
	keyring.SecretServiceBackend, // Linux (gnome-keyring)
	keyring.KWalletBackend,       // Linux (KDE)
	keyring.KeychainBackend,      // macOS
	keyring.WinCredBackend,       // Windows
}

// resolve memilih backend yang benar-benar berfungsi via probe canary.
func (l *LazyKeychain) resolve() (Keychain, error) {
	l.mu.Lock()
	if l.resolved {
		inner, err := l.inner, l.resolveErr
		l.mu.Unlock()
		return inner, err
	}
	preferred, preferGiven := l.preferred, l.preferGiven
	l.mu.Unlock()

	candidates := keychainCandidates
	if preferGiven {
		// Start dari backend yang sudah terbukti — probing lain hanya
		// fallback jika itu gagal.
		candidates = orderFirst(candidates, preferred)
	}

	var attempts []string
	for _, backend := range candidates {
		kr, err := keyring.Open(keyring.Config{
			ServiceName:     l.service,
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
		chosen := &osKeychain{kr: kr, name: string(backend)}

		l.mu.Lock()
		l.inner = chosen
		l.resolved = true
		l.resolveErr = nil
		l.mu.Unlock()
		return chosen, nil
	}

	err := fmt.Errorf("tidak ada backend keychain yang berfungsi [%s]", strings.Join(attempts, "; "))
	l.mu.Lock()
	l.inner = nil
	l.resolved = true
	l.resolveErr = err
	l.mu.Unlock()
	return nil, err
}

func orderFirst(all []keyring.BackendType, first string) []keyring.BackendType {
	out := make([]keyring.BackendType, 0, len(all))
	for _, b := range all {
		if string(b) == first {
			out = append([]keyring.BackendType{b}, out...)
		} else {
			out = append(out, b)
		}
	}
	return out
}

// probeWithTimeout menjalankan probe dalam goroutine dengan batas waktu —
// akses keychain bisa menggantung menunggu prompt/unlock tanpa sesi GUI.
func probeWithTimeout(kr keyring.Keyring) error {
	done := make(chan error, 1)
	go func() { done <- probeKeychain(kr) }()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		return errors.New("timeout 5s (keychain meminta sesuatu tanpa merespons)")
	}
}

const probeKey = "__agent1337_probe"

func probeKeychain(kr keyring.Keyring) error {
	// Bersihkan sisa probe yang mungkin tertinggal dari run terlewat.
	_ = kr.Remove(probeKey)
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

// LazyKeychain implements Keychain — Set/Get/Delete memicu resolve.

func (l *LazyKeychain) Set(name, secret string) error {
	inner, err := l.resolve()
	if err != nil {
		return fmt.Errorf("secrets: keychain tidak tersedia: %v", err)
	}
	return inner.Set(name, secret)
}

func (l *LazyKeychain) Get(name string) (string, error) {
	inner, err := l.resolve()
	if err != nil {
		return "", ErrNotAvailable
	}
	return inner.Get(name)
}

func (l *LazyKeychain) Delete(name string) error {
	inner, err := l.resolve()
	if err != nil {
		return err
	}
	return inner.Delete(name)
}

// osKeychain adalah backend yang lolos probe.
type osKeychain struct {
	kr   keyring.Keyring
	name string
}

func (o *osKeychain) Available() bool { return true }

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
