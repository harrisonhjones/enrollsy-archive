// Package creds keeps the token and login in the OS keychain under service "enrollsy-archive": user "token" (the JWT) and user "login" (JSON {"email","password"}).
package creds

import (
	"encoding/json"
	"errors"
)

// Service is the keychain service name (demo mode uses its own).
var Service = "enrollsy-archive"

const (
	userToken = "token"
	userLogin = "login"
)

// Login is the stored email and password.
type Login struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Store is the keychain, behind an interface so tests can use memory.
type Store interface {
	Get(user string) (string, error)
	Set(user, value string) error
	Delete(user string) error // no error if absent
}

// Clear removes the stored token and login (sign out).
func Clear(s Store) error {
	return errors.Join(s.Delete(userToken), s.Delete(userLogin))
}

// Token returns the stored JWT, or "" if none.
func Token(s Store) (string, error) { return s.Get(userToken) }

// SetToken stores the JWT.
func SetToken(s Store, tok string) error { return s.Set(userToken, tok) }

// GetLogin returns the stored login, or nil if none.
func GetLogin(s Store) (*Login, error) {
	raw, err := s.Get(userLogin)
	if err != nil || raw == "" {
		return nil, err
	}
	var l Login
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		return nil, errors.New("stored login is not valid JSON")
	}
	return &l, nil
}

// SetLogin stores the login.
func SetLogin(s Store, l Login) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	return s.Set(userLogin, string(b))
}

// Memory is an in-memory Store for tests.
type Memory map[string]string

func (m Memory) Get(user string) (string, error) { return m[user], nil }
func (m Memory) Set(user, v string) error        { m[user] = v; return nil }
func (m Memory) Delete(user string) error        { delete(m, user); return nil }
