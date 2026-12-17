package creds

import (
	"errors"

	"github.com/zalando/go-keyring"
)

// go-keyring uses Windows Credential Manager, the macOS Keychain or the Secret
// Service (libsecret), looking items up by service and user.

type keychain struct{}

// Keychain is the OS keychain.
var Keychain Store = keychain{}

func (keychain) Get(user string) (string, error) {
	v, err := keyring.Get(Service, user)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	return v, err
}

func (keychain) Set(user, value string) error { return keyring.Set(Service, user, value) }

func (keychain) Delete(user string) error {
	err := keyring.Delete(Service, user)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}
