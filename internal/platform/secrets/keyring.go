// Package secrets stores credential values outside the CentralWatch workspace database.
package secrets

import (
	"fmt"

	"github.com/zalando/go-keyring"
)

const serviceName = "CentralWatch"

type Store interface {
	Get(reference string) (string, error)
	Set(reference, value string) error
	Delete(reference string) error
}

type KeyringStore struct{}

func NewKeyringStore() KeyringStore { return KeyringStore{} }

func (KeyringStore) Get(reference string) (string, error) {
	value, err := keyring.Get(serviceName, reference)
	if err != nil {
		return "", fmt.Errorf("read secret from system keychain: %w", err)
	}
	return value, nil
}

func (KeyringStore) Set(reference, value string) error {
	if reference == "" {
		return fmt.Errorf("secret reference is required")
	}
	if value == "" {
		return fmt.Errorf("secret value is required")
	}
	if err := keyring.Set(serviceName, reference, value); err != nil {
		return fmt.Errorf("save secret to system keychain: %w", err)
	}
	return nil
}

func (KeyringStore) Delete(reference string) error {
	if err := keyring.Delete(serviceName, reference); err != nil && err != keyring.ErrNotFound {
		return fmt.Errorf("delete secret from system keychain: %w", err)
	}
	return nil
}
