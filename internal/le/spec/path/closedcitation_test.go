// VALIDATES: ClosedCitation writes the one form of a closed spec's citation,
// and ClosedCommit reads back exactly that form and its commit.
// PREVENTS: a second spelling of the form (no backticks, the bare stem, an
// upper-case or short commit) being read as a closed citation, and the form
// ever matching ReferenceExpression, which would make it a dangling path.
package specpath

import (
	"regexp"
	"testing"
)

// TestClosedCitationRoundTrips writes the form for a bucket path and reads
// its commit back.
func TestClosedCitationRoundTrips(t *testing.T) {
	written := ClosedCitation("plan/release/fixes/spec-sflow-export-rfc-defects.md", "2d509d3946")
	if want := "`spec-sflow-export-rfc-defects` (closed in 2d509d3946)"; written != want {
		t.Fatalf("ClosedCitation = %q, want %q", written, want)
	}
	commit, closed := ClosedCommit(written)
	if !closed {
		t.Fatalf("ClosedCommit(%q) did not read the form ClosedCitation wrote", written)
	}
	if commit != "2d509d3946" {
		t.Fatalf("ClosedCommit commit = %q, want 2d509d3946", commit)
	}
	if regexp.MustCompile(ReferenceExpression()).MatchString(written) {
		t.Fatalf("the closed citation %q matches the spec path expression", written)
	}
}

// TestClosedCommitRefusesAnyOtherSpelling is the malformed side: each text
// is close to the form and is not it.
func TestClosedCommitRefusesAnyOtherSpelling(t *testing.T) {
	for name, text := range map[string]string{
		"no backticks":              "spec-x (closed in 2d509d3946)",
		"the stem without spec-":    "`x` (closed in 2d509d3946)",
		"the file name with .md":    "`spec-x.md` (closed in 2d509d3946)",
		"a commit of nine digits":   "`spec-x` (closed in 2d509d394)",
		"an upper-case commit":      "`spec-x` (closed in 2D509D3946)",
		"a commit past forty":       "`spec-x` (closed in 2d509d39462d509d39462d509d39462d509d39462)",
		"another verb":              "`spec-x` (moved in 2d509d3946)",
		"no space before the (":     "`spec-x`(closed in 2d509d3946)",
		"text after the form":       "`spec-x` (closed in 2d509d3946) and more",
		"the commit in backticks":   "`spec-x` (closed in `2d509d3946`)",
		"a path in place of stem":   "`plan/release/fixes/spec-x.md` (closed in 2d509d3946)", // <!-- doc-links: ignore (synthetic path of this test fixture, which exists only in its temporary checkout) -->
		"empty":                     "",
		"the form with no commit":   "`spec-x` (closed in )",
		"a full stop after the )":   "`spec-x` (closed in 2d509d3946).",
		"a capital in the stem":     "`spec-X` (closed in 2d509d3946)",
		"a commit with a non-hex g": "`spec-x` (closed in 2d509d394g)",
	} {
		t.Run(name, func(t *testing.T) {
			if commit, closed := ClosedCommit(text); closed {
				t.Fatalf("ClosedCommit(%q) = %q, true; want no closed citation", text, commit)
			}
		})
	}
}
