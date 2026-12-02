package linecitation

import (
	"slices"
	"testing"
)

// TestFindAndStrip drives the rule over the citation forms it judges.
//
// VALIDATES: a file:line and a file:line-range citation are found, a URL
// #L anchor is found as its fragment, an standards/rfc/full/ line and a bare file are
// not, and Strip removes only the line part of what Find answers.
// PREVENTS: the write hook and an le action that writes prose disagreeing on
// what a line citation is, or a fix line that drops the file it cited.
func TestFindAndStrip(t *testing.T) {
	for _, row := range []struct {
		line     string
		found    []string
		stripped string
	}{
		{line: "see move.go:42 for it", found: []string{"move.go:42"}, stripped: "see move.go for it"},
		{line: "(internal/le/x.go:10-20)", found: []string{"(internal/le/x.go:10-20"}, stripped: "(internal/le/x.go)"},
		{line: "standards/rfc/full/rfc4271.txt:1200 says so", stripped: "standards/rfc/full/rfc4271.txt:1200 says so"},
		{line: "cite move.go and Move()", stripped: "cite move.go and Move()"},
		{line: "https://example.com/a.go#L12", found: []string{"#L12"}, stripped: "https://example.com/a.go"},
		{line: "https://example.com/a#L3-L9 then b.md:4", found: []string{"b.md:4", "#L3-L9"}, stripped: "https://example.com/a then b.md"},
	} {
		if got := Find(row.line); !slices.Equal(got, row.found) {
			t.Errorf("Find(%q) = %q, want %q", row.line, got, row.found)
		}
		if got := Strip(row.line); got != row.stripped {
			t.Errorf("Strip(%q) = %q, want %q", row.line, got, row.stripped)
		}
		if found := Find(Strip(row.line)); len(found) != 0 {
			t.Errorf("Find(Strip(%q)) = %q, want none", row.line, found)
		}
	}
}
