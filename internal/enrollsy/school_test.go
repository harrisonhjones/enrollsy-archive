package enrollsy

import (
	"strings"
	"testing"
)

func TestSlugCandidates(t *testing.T) {
	for in, want := range map[string]string{
		"https://app.enrollsy.com/sign-in/maple-tree-school":   "maple-tree-school",
		"app.enrollsy.com/portal/maple-tree-school/activities": "maple-tree-school",
		"maple-tree-school":          "maple-tree-school",
		"Sunny Hill Learning Center": "sunny-hill-learning-center",
		"  Kids' Corner ":            "kids-corner",
	} {
		got := SlugCandidates(in)
		if len(got) == 0 || !contains(got, want) {
			t.Errorf("%q: got %v, want %q among them", in, got, want)
		}
	}
	if SlugCandidates("  ") != nil {
		t.Error("blank input")
	}
}

func contains(xs []string, s string) bool {
	return strings.Contains("|"+strings.Join(xs, "|")+"|", "|"+s+"|")
}
