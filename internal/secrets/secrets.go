// Package secrets menyimpan rahasia pengguna (API key provider LLM).
//
// Phase 0: implementasi stub in-memory. Kontrak Keychain sudah final
// (Set/Get/Delete/Available) supaya pemanggil tidak berubah ketika
// integrasi OS keychain (99designs/keyring: Windows Credential
// Manager, macOS Keychain, Linux Secret Service) dipasang di Phase 2
// bersama settings provider. Lihat PLAN/07-SECURITY.md §4.
package secrets

import (
	"errors"
	"sync"
)

// ErrNotAvailable menandakan backend keychain belum tersedia/diaktifkan.
var ErrNotAvailable = errors.New("secrets: keychain backend not available")

// ErrNotFound menandakan nama rahasia tidak ada di keychain.
var ErrNotFound = errors.New("secrets: secret not found")

// Keychain adalah kontrak penyimpanan rahasia. Implementasi nyata
// harus tidak pernah menulis rahasia ke file polos, DB, atau log.
type Keychain interface {
	// Available melaporkan apakah backend OS siap dipakai.
	Available() bool
	// Set menyimpan (menimpa) rahasia bernama name.
	Set(name, secret string) error
	// Get mengambil rahasia bernama name.
	Get(name string) (string, error)
	// Delete menghapus rahasia bernama name.
	Delete(name string) error
}

type stubKeychain struct {
	mu   sync.Mutex
	data map[string]string
}

// OpenStub mengembalikan keychain stub (Phase 0). Rahasia hilang saat
// proses berakhir — dapat diterima selama belum ada provider settings.
func OpenStub() Keychain {
	return &stubKeychain{data: make(map[string]string)}
}

func (s *stubKeychain) Available() bool { return false }

func (s *stubKeychain) Set(name, secret string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[name] = secret
	return nil
}

func (s *stubKeychain) Get(name string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[name]
	if !ok {
		return "", ErrNotFound
	}
	return v, nil
}

func (s *stubKeychain) Delete(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, name)
	return nil
}
