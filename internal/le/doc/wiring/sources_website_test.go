// Design: docs/architecture/core-design.md -- which changed file needs which gate

package docwiring

import (
	"slices"
	"testing"
)

// VALIDATES: a changed website page that carries source links selects the check
// that judges them, in either format.
// PREVENTS: a broken link on a website page passing `./le doc wiring` because
// no gate was selected for it.
func TestAWebsitePageWithSourceLinksSelectsTheIndexCheck(t *testing.T) {
	root := pushedTree(t, map[string]string{
		"website/compare/a.md":          "# A\n<!-- source: internal/x/x.go -- X -->\n",
		"website/labs/a/index.html":     "<main>\n<!-- source: internal/x/x.go -- X -->\n</main>\n",
		"website/labs/index.html":       "<main></main>\n",
		"website/talks/linx/index.html": "<body>\n<!-- source: internal/x/x.go -- X -->\n</body>\n",
	})

	for rel, want := range map[string]bool{
		"website/compare/a.md":          true,
		"website/labs/a/index.html":     true,
		"website/labs/index.html":       false,
		"website/talks/linx/index.html": false,
	} {
		actions, err := selectedActions(root, "HEAD", []string{rel})
		if err != nil {
			t.Fatalf("selectedActions(%s): %v", rel, err)
		}
		if got := slices.Contains(actions, actionDocIndexCheck); got != want {
			t.Errorf("selectedActions(%s) = %v, index check selected = %v, want %v", rel, actions, got, want)
		}
	}
}
