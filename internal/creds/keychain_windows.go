//go:build windows

package creds

import (
	"encoding/binary"
	"errors"
	"unicode/utf16"

	"github.com/danieljoos/wincred"
)

// On Windows this follows Python keyring's WinVaultKeyring scheme rather than
// go-keyring's, so the app reads what the prototype saved: a credential under
// target "<service>" whose UserName is the user, or else under target
// "<user>@<service>"; the secret is UTF-16LE.

type keychain struct{}

// Keychain is the OS keychain.
var Keychain Store = keychain{}

func read(target, user string) (string, bool, error) {
	c, err := wincred.GetGenericCredential(target)
	if errors.Is(err, wincred.ErrElementNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if c.UserName != user {
		return "", false, nil
	}
	return decodeUTF16(c.CredentialBlob), true, nil
}

func (keychain) Get(user string) (string, error) {
	if v, ok, err := read(Service, user); err != nil || ok {
		return v, err
	}
	v, _, err := read(user+"@"+Service, user)
	return v, err
}

func (keychain) Set(user, value string) error {
	// Like Python keyring: reuse the plain target when it already belongs to
	// this user or is free; otherwise use "<user>@<service>".
	target := Service
	c, err := wincred.GetGenericCredential(Service)
	switch {
	case err == nil && c.UserName != user:
		target = user + "@" + Service
	case err != nil && !errors.Is(err, wincred.ErrElementNotFound):
		return err
	}
	nc := wincred.NewGenericCredential(target)
	nc.UserName = user
	nc.CredentialBlob = encodeUTF16(value)
	nc.Persist = wincred.PersistEnterprise
	return nc.Write()
}

func encodeUTF16(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, r := range u {
		binary.LittleEndian.PutUint16(b[2*i:], r)
	}
	return b
}

func decodeUTF16(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(u))
}
