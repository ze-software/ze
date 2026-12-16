// Design: docs/contributing/navigating-the-code.md -- the coverage a new test file's own // Design: header gives it
// Related: docsread_paths.go -- resolveCodePathCoverage, newTestFileCoverage

package hookruntime

import (
	"path/filepath"
	"testing"
)

// VALIDATES: writeDocsCovered on a Write that creates a _test.go file in a
// package holding only tests: the proposed // Design: header covers the new
// file, a new file with no header stays refused, and a Write over an existing
// uncovered test file is refused whatever header it proposes.
// PREVENTS: every new test file of a test-only package (internal/le/site/
// browsertest) refused with "no covering design document" because docindex
// gives a file not yet on disk only its package's production pages, of which
// that package has none; and the fix loosening coverage for an existing file.
//
// MUTATION: (docsread_paths.go, `return newTestFileCoverage(ctx, checkout.root, rel, cov)`
// restored to `return cov, nil`) refuses the new file with a header and turns
// the first case red.
// MUTATION: (docsread_paths.go, the `if statErr == nil { return cov, nil }`
// guard of newTestFileCoverage removed) lets the proposed header cover the
// existing test file and turns the last case red.
func TestWriteDocsCoveredNewTestFileOwnHeaderCovers(t *testing.T) {
	const (
		sessionID    = "sess-docscovered-new-test-file"
		primaryRel   = "docs/architecture/le-tooling.md"
		pageRel      = "website/AI.md"
		packageDir   = "internal/le/onlytests"
		existingRel  = packageDir + "/existing_test.go"
		uncoveredRel = packageDir + "/uncovered_test.go"
		newRel       = packageDir + "/fresh_test.go"
	)
	root := t.TempDir()
	writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n")
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	writeFixtureFile(t, root, primaryRel, "# Development Tooling (le)\n\nPrimary design doc.\n")
	writeFixtureFile(t, root, pageRel, "# AI\n\nThe page a browser test cites.\n")
	writeFixtureFile(t, root, "internal/le/README.md",
		"# le (`internal/le`)\n\nOwns development tooling.\n\n"+
			"## Primary design document (read first)\n\n- `"+primaryRel+"`\n\n"+
			"## What to read before editing\n\n| Document | Why |\n|---|---|\n| `"+primaryRel+"` | Tooling design |\n\n"+
			"## Packages here\n\n- `"+packageDir+"` -- a package holding only tests\n")
	// The package holds only test files: one covered by its own header, one
	// with no header, and no production file to lend either a page.
	writeFixtureFile(t, root, existingRel, "// Design: "+pageRel+" -- the existing test\n\npackage onlytests\n")
	writeFixtureFile(t, root, uncoveredRel, "package onlytests\n")

	write := func(rel, content string) (int, string) {
		t.Helper()
		code, message, found := Probe("writeDocsCovered", Payload{
			SessionID: sessionID,
			ToolName:  toolWrite,
			ToolInput: map[string]any{
				toolInputFilePath: filepath.Join(root, filepath.FromSlash(rel)),
				"content":         content,
			},
		}, root)
		if !found {
			t.Fatal("writeDocsCovered check not registered")
		}
		return code, message
	}

	t.Run("new-file-own-header-covers", func(t *testing.T) {
		code, message := write(newRel, "// Design: "+pageRel+" -- the new test\n\npackage onlytests\n")
		if code != 0 {
			t.Fatalf("new test file with its own // Design: header: code=%d, want 0 (message=%q)", code, message)
		}
	})

	t.Run("new-file-without-header-stays-refused", func(t *testing.T) {
		code, message := write(newRel, "package onlytests\n")
		if code == 0 {
			t.Fatalf("new test file with no // Design: header was allowed, want a refusal (message=%q)", message)
		}
	})

	t.Run("existing-file-keeps-on-disk-coverage", func(t *testing.T) {
		code, message := write(uncoveredRel, "// Design: "+pageRel+" -- a header the file never had\n\npackage onlytests\n")
		if code == 0 {
			t.Fatalf("existing uncovered test file covered by a proposed header, want a refusal (message=%q)", message)
		}
	})
}
