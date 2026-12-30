package citation

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// VALIDATES: symbol, test node-id, digest line-run, and brace references reduce to files.
// PREVENTS: live source citations being reported because their location suffix stayed attached.
func TestCitationGrammarPreservesFileTargets(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{
		"internal/x/owner_test.go",
		"internal/x/owner.go",
		"internal/x/first.go",
		"internal/x/second.go",
	} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		raw  string
		want string
	}{
		{raw: "internal/x/owner_test.go::TestCase", want: "internal/x/owner_test.go"},
		{raw: "internal/x/owner.go:Owner", want: "internal/x/owner.go"},
		{raw: "internal/x/owner.go,47,64,82-90", want: "internal/x/owner.go"},
		{raw: "internal/x/{first,second}.go", want: "internal/x/first.go,internal/x/second.go"},
	}
	for _, test := range tests {
		got := strings.Join(candidates(root, test.raw), ",")
		if got != test.want {
			t.Errorf("candidates(%q)=%q, want %q", test.raw, got, test.want)
		}
	}
}

// VALIDATES: Paths answers a backtick path, a backtick path with a symbol
// suffix and a markdown link target, and answers nothing for an anchor-only
// link, an external URL and a path written outside backticks.
// METHOD: one line per shape, each answer compared with the exact expected
// list, so a grammar that widened or narrowed goes red.
func TestPathsAnswersEachCitationShape(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		line string
		want []string
	}{
		{"see `internal/le/rfc/names_test.go` for the rule", []string{"internal/le/rfc/names_test.go"}},
		{"`internal/le/rfc/names.go::stemPrefix` mints it", []string{"internal/le/rfc/names.go"}},
		{"[the gates](docs/contributing/rfc-conformance-gates.md)", []string{"docs/contributing/rfc-conformance-gates.md"}},
		{"[here](#anchor) and [there](https://example.com/x)", []string{}},
		{"a plain internal/le/rfc/names_test.go mention", []string{}},
	}
	for _, test := range tests {
		if got := Paths(root, test.line); !slices.Equal(got, test.want) {
			t.Errorf("Paths(%q) = %v, want %v", test.line, got, test.want)
		}
	}
}

// VALIDATES: `etc/` and `etc/ze` are the config directory below an install
// prefix and cite nothing, while the tracked sample under deploy/etc and a path
// under a root the tree retired stay citations.
// PREVENTS: the link gate answering by machine: green where a ze has run in the
// checkout and left an untracked etc/ze, red in a clean checkout.
// METHOD: an empty root, so no answer can come from a directory on disk.
func TestPathsReadsEtcAsAHostDirectory(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		line string
		want []string
	}{
		{"its configs sit in an `etc/` of its own", []string{}},
		{"a relative `bin/ze` reads `etc/ze`", []string{}},
		{"the sample is `deploy/etc/ze/ze.conf`", []string{"deploy/etc/ze/ze.conf"}},
		{"it was `docker/compose.yaml`", []string{"docker/compose.yaml"}}, // <!-- doc-links: ignore (a path under a root the tree retired, which the grammar must still answer) -->
	}
	for _, test := range tests {
		if got := Paths(root, test.line); !slices.Equal(got, test.want) {
			t.Errorf("Paths(%q) = %v, want %v", test.line, got, test.want)
		}
	}
}

// VALIDATES: backticked spans inside Markdown reference-link labels ([`path`][ref])
// are skipped so upstream source comparison citations do not count as broken local paths.
// PREVENTS: research pages citing external repositories via reference links from
// failing doc check links.
func TestPathsSkipsMarkdownReferenceLinkLabels(t *testing.T) {
	root := t.TempDir()
	tests := []struct {
		line string
		want []string
	}{
		{"([`docs/index.md:23-27`][o1])", []string{}},
		{"([`internal/runner/nat.go:283-291`][t50])", []string{}},
		{"see `docs/guide/vpp.md` and [`docs/index.md:23-27`][o1]", []string{"docs/guide/vpp.md"}},
	}
	for _, test := range tests {
		if got := Paths(root, test.line); !slices.Equal(got, test.want) {
			t.Errorf("Paths(%q) = %v, want %v", test.line, got, test.want)
		}
	}
}
