package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// homeShort shows a path under the home folder as "~" plus the rest, e.g.
// C:\Users\pat\Documents\Enrollsy Archive -> ~\Documents\Enrollsy Archive.
// Other paths are returned as they are.
func homeShort(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" || path == "" {
		return path
	}
	return shortenHome(path, home, runtime.GOOS == "windows")
}

func shortenHome(path, home string, foldCase bool) string {
	p, hm := filepath.Clean(path), filepath.Clean(home)
	cmp := func(a, b string) bool { return a == b }
	if foldCase {
		cmp = strings.EqualFold
	}
	if cmp(p, hm) {
		return "~"
	}
	prefix := hm + string(filepath.Separator)
	if len(p) > len(prefix) && cmp(p[:len(prefix)], prefix) {
		return "~" + string(filepath.Separator) + p[len(prefix):]
	}
	return path
}
