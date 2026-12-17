package config

import (
	"path/filepath"
	"testing"
)

// All data here is made up.

func TestAddChildAndSafeName(t *testing.T) {
	c := &Config{Children: []Child{{Name: "Sam", EnrollmentID: "e1"}}}
	if n := c.AddChild("e2", "Ava Rose", "Doe"); n != "Ava" {
		t.Errorf("got %q", n)
	}
	if got := c.Children[len(c.Children)-1].LastName; got != "Doe" {
		t.Errorf("last name = %q", got)
	}
	if n := c.AddChild("e3", "sam", ""); n != "sam-2" {
		t.Errorf("got %q", n)
	}
	if n := c.AddChild("e4", ` "/: `, ""); n != "Child" {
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

func TestMergeSyncResult(t *testing.T) {
	disk := &Config{Theme: "dark", ParentAccountID: "p1", Children: []Child{
		{Name: "Ava", EnrollmentID: "e1"}, {Name: "Sam", EnrollmentID: "e2"}}}
	done := &Config{Theme: "light", ParentAccountID: "p2", Children: []Child{
		{Name: "Ava", EnrollmentID: "e1", LastSynced: "2026-01-02T03:04:05Z"},
		{Name: "Sam", EnrollmentID: "e2", LastError: "boom"},
		{Name: "Gone", EnrollmentID: "e3", LastSynced: "x"}}}
	disk.MergeSyncResult(done)
	if disk.Theme != "dark" || disk.ParentAccountID != "p2" || len(disk.Children) != 2 {
		t.Fatalf("unexpected merge: %+v", disk)
	}
	if disk.Children[0].LastSynced != "2026-01-02T03:04:05Z" || disk.Children[1].LastError != "boom" {
		t.Errorf("sync results not copied: %+v", disk.Children)
	}
	done.ParentAccountID = ""
	disk.MergeSyncResult(done)
	if disk.ParentAccountID != "p2" {
		t.Errorf("an empty parent ID must not overwrite: %q", disk.ParentAccountID)
	}
}
