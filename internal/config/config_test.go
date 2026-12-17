package config

import (
	"path/filepath"
	"testing"
)

// All data here is made up.

func TestAddChildAndSafeName(t *testing.T) {
	c := &Config{Children: []Child{{Name: "Sam", EnrollmentID: "e1"}}}
	if n := c.AddChild("e2", "Ava Rose"); n != "Ava" {
		t.Errorf("got %q", n)
	}
	if n := c.AddChild("e3", "sam"); n != "sam-2" {
		t.Errorf("got %q", n)
	}
	if n := c.AddChild("e4", ` "/: `); n != "Child" {
		t.Errorf("got %q", n)
	}
}

func TestCompanyIDFrom(t *testing.T) {
	id := "cabcdefghijklmnopqrstuvwx"
	if got := CompanyIDFrom("https://app.enrollsy.com/x/" + id + "/activities"); got != id {
		t.Errorf("got %q", got)
	}
	if got := CompanyIDFrom("https://app.enrollsy.com/portal/some-school/activities"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestSaveLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	c := &Config{CompanyID: "co", ArchiveDir: "x", Timezone: "Europe/London"}
	if err := c.Save(p); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil || got.Timezone != "Europe/London" || got.Validate() != nil {
		t.Fatal(got, err)
	}
}
