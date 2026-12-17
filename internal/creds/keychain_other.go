//go:build !windows

package creds

import (
	"errors"

	"github.com/zalando/go-keyring"
)

// macOS Keychain and Secret Service: go-keyring looks items up by service and
// account/username, the same as Python keyring does.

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
