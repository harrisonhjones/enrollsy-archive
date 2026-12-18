package main

import (
	"path/filepath"
	"testing"
)

func TestShortenHome(t *testing.T) {
	sep := string(filepath.Separator)
	home := filepath.Join(sep+"home", "pat")
	for in, want := range map[string]string{
		filepath.Join(home, "Documents", "Archive"): "~" + sep + filepath.Join("Documents", "Archive"),
		home: "~",
		filepath.Join(sep+"home", "patrick", "x"): filepath.Join(sep+"home", "patrick", "x"), // not a sub-folder
		filepath.Join(sep+"data", "archive"):      filepath.Join(sep+"data", "archive"),
	} {
		if got := shortenHome(in, home, false); got != want {
			t.Errorf("shortenHome(%q) = %q, want %q", in, got, want)
		}
	}
	if got := shortenHome(`C:\USERS\Pat\Docs`, `C:\Users\pat`, true); filepath.Separator == '\\' && got != `~\Docs` {
		t.Errorf("case-insensitive: %q", got)
	}
}
