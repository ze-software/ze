// Design: docs/contributing/navigating-the-code.md -- the coverage an anchor naming a new file's own path gives it
// Related: docsread_paths.go -- resolveCodePathCoverage, formatDocsCoveredMessage

package hookruntime

import (
	"path/filepath"
	"strings"
	"testing"
)

// VALIDATES: writeDocsCovered on a Write that creates a shell script: a
// script a design page's <!-- source: --> anchor names by its exact path is
// covered before it exists, and a new script no anchor names is refused for
// having no covering page, not for a missing subsystem index that a tree
// outside every required subsystem (third_party/) never owes.
// PREVENTS: the Write of third_party/unkernel/install-toolchain.sh, anchored
// in docs/architecture/third_party/unkernel.md, refused as uncovered because
// docindex looked a path not on disk up by its ancestor directory alone; and
// that refusal blaming "no README.md or dedicated primary design doc" when the
// verdict owed none.
//
// MUTATION: (internal/le/doc/index/covering_pages.go, the `!exists` branch's
// governed-extension block that adds `own := directAnchorPages(root, rel,
// path.Dir(rel), anchored, false)` removed) refuses the anchored new script
// and turns the first case red.
// MUTATION: (docsread_paths.go, formatDocsCoveredMessage's
// `if docindex.SubsystemIndexValid(*cov)` restored to branching on
// `cov.SubsystemReadme == "" || cov.PrimaryDesignDoc == "" || len(cov.ReadmeProblems) > 0`)
// blames a missing README.md and turns the second case red.
func TestWriteDocsCoveredNewScriptExactAnchorCovers(t *testing.T) {
	const (
		sessionID   = "sess-docscovered-new-script-anchor"
		pageRel     = "docs/architecture/third_party/unkernel.md"
		existingRel = "third_party/unkernel/build.sh"
		anchoredRel = "third_party/unkernel/install-toolchain.sh"
		unnamedRel  = "third_party/unkernel/other.sh"
	)
	root := t.TempDir()
	writeFixtureFile(t, root, styleGuidePath, "# Ze Go Style\n")
	writeFixtureFile(t, root, "ai/doors/system.md", "# System door\n\n<!-- door-base: pkg cmd internal -->\n")
	writeFixtureFile(t, root, "ai/doors/README.md", "# Doors\n")
	writeFixtureFile(t, root, pageRel,
		"# Unkernel\n\n<!-- source: "+existingRel+", install-toolchain.sh -- toolchain installer -->\n")
	writeFixtureFile(t, root, existingRel, "#!/bin/sh\n")

	write := func(rel string) (int, string) {
		t.Helper()
		code, message, found := Probe("writeDocsCovered", Payload{
			SessionID: sessionID,
			ToolName:  toolWrite,
			ToolInput: map[string]any{
				toolInputFilePath: filepath.Join(root, filepath.FromSlash(rel)),
				"content":         "#!/bin/sh\nset -eu\n",
			},
		}, root)
		if !found {
			t.Fatal("writeDocsCovered check not registered")
		}
		return code, message
	}

	t.Run("new-script-named-by-an-anchor-covers", func(t *testing.T) {
		code, message := write(anchoredRel)
		if code != 0 {
			t.Fatalf("new script named by an anchor: code=%d, want 0 (message=%q)", code, message)
		}
	})

	t.Run("new-script-named-by-no-anchor-refused-for-no-covering-page", func(t *testing.T) {
		code, message := write(unnamedRel)
		if code == 0 {
			t.Fatalf("new script named by no anchor was allowed, want a refusal (message=%q)", message)
		}
		if !strings.Contains(message, unnamedRel+" has no covering design document under docs/architecture/") {
			t.Errorf("refusal does not name the missing covering page:\n%s", message)
		}
		if strings.Contains(message, "has no README.md or dedicated primary design doc") {
			t.Errorf("refusal blames a subsystem index third_party/ does not owe:\n%s", message)
		}
	})
}
