package secrets

import (
	"fmt"

	"github.com/99designs/keyring"
)

// OpenKeychain membuka keychain OS (PLAN/07 §4): Windows Credential
// Manager, macOS Keychain, Linux Secret Service. Bila tidak ada backend
// yang tersedia, dikembalikan keychain stub (Available() false) agar
// aplikasi tetap jalan — simpan key hanya bisa setelah backend ada.
func OpenKeychain(service string) Keychain {
	kr, err := keyring.Open(keyring.Config{
		ServiceName: service,
		AllowedBackends: []keyring.BackendType{
			keyring.WinCredBackend,
			keyring.KeychainBackend,
			keyring.SecretServiceBackend,
			keyring.KWalletBackend,
		},
	})
	if err != nil {
		return &unavailableKeychain{err: err}
	}
	return &osKeychain{kr: kr}
}

type osKeychain struct{ kr keyring.Keyring }

func (o *osKeychain) Available() bool { return true }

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

// unavailableKeychain: tidak ada backend OS → operasi ditolak jelas.
type unavailableKeychain struct{ err error }

func (u *unavailableKeychain) Available() bool { return false }

func (u *unavailableKeychain) Set(name, secret string) error {
	return fmt.Errorf("secrets: keychain tidak tersedia (%v)", u.err)
}

func (u *unavailableKeychain) Get(name string) (string, error) {
	return "", ErrNotAvailable
}

func (u *unavailableKeychain) Delete(name string) error {
	return fmt.Errorf("secrets: keychain tidak tersedia (%v)", u.err)
}
