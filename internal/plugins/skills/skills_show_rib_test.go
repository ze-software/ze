// Design: docs/architecture/api/commands.md — `| limit` is pre-processing (the 2026-12-12 row), no former spelling named (the 2026-12-13 row)
// Related: main.go — skillFS, the embedded skill bundles this file reads

package skills

import (
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// skillSentView matches the deleted `| sent` view, and not `| sent-received`.
var skillSentView = regexp.MustCompile(`\|\s*sent(?:[\s,|]|$)`)

// skillLimitAfterView reports the first `| limit` stage of a command typed
// after a stage that is not a `| limit`, or "" when every `| limit` comes
// first. A Markdown table cell escapes its pipes, so `\|` reads as `|`.
func skillLimitAfterView(command string) string {
	stages := strings.Split(strings.ReplaceAll(command, `\|`, "|"), "|")
	viewSeen := ""
	for _, stage := range stages[1:] {
		words := strings.Fields(stage)
		if len(words) == 0 {
			continue
		}
		if words[0] != "limit" {
			if viewSeen == "" {
				viewSeen = words[0]
			}
			continue
		}
		if viewSeen != "" {
			return "| " + strings.Join(words, " ") + " after | " + viewSeen
		}
	}
	return ""
}

// skillCodeSpan matches one inline code span of a skill bundle, the form each
// bundle writes a command in.
var skillCodeSpan = regexp.MustCompile("`([^`]+)`")

// TestSkillsNameShowRib proves that every bundled skill names BGP's table by
// its living spelling: no bundle names the deleted show bgp rib or `| sent`,
// the bundles that route BGP route questions name show rib bgp, and every
// command a bundle writes on show rib puts each `| limit` before every view.
//
// VALIDATES: AC-8 of spec-show-rib-4-bgp-commands, the `show skill <name>`
// half: the text each bundle answers is the embedded document read here.
// PREVENTS: an agent following a skill into a deleted command, a deleted
// view, or a line the dispatcher refuses for its order.
func TestSkillsNameShowRib(t *testing.T) {
	entries, err := fs.ReadDir(skillFS, "data")
	require.NoError(t, err)
	require.NotEmpty(t, entries, "control: the bundles are embedded")

	namingBGPRoutes := map[string]bool{"ze-diagnostics.md": false, "ze-full.md": false}
	for _, entry := range entries {
		raw, err := fs.ReadFile(skillFS, path.Join("data", entry.Name()))
		require.NoError(t, err, entry.Name())
		doc := string(raw)
		assert.NotContains(t, doc, "show bgp rib", "%s names the deleted show bgp rib", entry.Name())
		if _, routes := namingBGPRoutes[entry.Name()]; routes {
			namingBGPRoutes[entry.Name()] = strings.Contains(doc, "show rib bgp")
		}
		for _, span := range skillCodeSpan.FindAllStringSubmatch(doc, -1) {
			command := span[1]
			if skillSentView.MatchString(command) {
				t.Errorf("%s names the deleted | sent view: %q", entry.Name(), command)
			}
			if !strings.Contains(command, "show rib") {
				continue
			}
			if misplaced := skillLimitAfterView(command); misplaced != "" {
				t.Errorf("%s writes %s: %q", entry.Name(), misplaced, command)
			}
		}
	}
	for name, names := range namingBGPRoutes {
		assert.True(t, names, "%s routes BGP route questions, so it names show rib bgp", name)
	}
}
