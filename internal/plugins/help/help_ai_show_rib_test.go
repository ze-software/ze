// Design: docs/architecture/api/commands.md -- `| limit` is pre-processing (the 2026-12-12 row), no former spelling named (the 2026-12-13 row)
// Related: help_ai.go -- printRIBPipeline and the CLI examples this file reads back

package help_test

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/help"
)

// sentView matches the deleted `| sent` view, and not `| sent-received`.
var sentView = regexp.MustCompile(`\|\s*sent(?:[\s,|]|$)`)

// limitAfterView reports the first `| limit` stage of line typed after a stage
// that is not a `| limit`, or "" when every `| limit` comes first. Optional
// stages written in brackets count as typed.
func limitAfterView(line string) string {
	stages := strings.Split(strings.NewReplacer("[", " ", "]", " ").Replace(line), "|")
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

// TestHelpAINamesShowRib proves that the AI reference names BGP's table by its
// living spelling: `help ai`, the text an agent reads and the reference the
// MCP ze_reference tool returns alike, names show rib bgp, RPF lookup as
// show rib rpf, and BMP's routes as show rib bmp, never the deleted show bgp rib
// or `| sent`, and every line that runs show rib puts each `| limit` before
// every view, as the pipeline refuses otherwise.
//
// VALIDATES: AC-8 of spec-show-rib-4-bgp-commands, the help ai half.
// PREVENTS: an agent taught a deleted command, a deleted view, or a line the
// dispatcher refuses for its order (the 2026-12-12 row of
// docs/architecture/api/commands.md: `| limit` is pre-processing).
func TestHelpAINamesShowRib(t *testing.T) {
	var text bytes.Buffer
	require.Equal(t, 0, help.RenderAIHelp(&text, []string{"all"}))
	page := text.String()

	assert.NotContains(t, page, "show bgp rib", "help ai teaches no deleted show bgp rib")
	assert.Contains(t, page, "show rib bgp", "help ai names BGP's table as show rib bgp")
	assert.Contains(t, page, "show rib rpf", "help ai names RPF lookup as show rib rpf")
	assert.Contains(t, page, "show rib bmp", "help ai names BMP's routes as show rib bmp")
	for line := range strings.SplitSeq(page, "\n") {
		if sentView.MatchString(line) {
			t.Errorf("help ai names the deleted | sent view: %q", line)
		}
		if !strings.Contains(line, "show rib") {
			continue
		}
		if misplaced := limitAfterView(line); misplaced != "" {
			t.Errorf("help ai line puts %s: %q", misplaced, line)
		}
	}

	answer := help.AIHelpAnswer(nil)
	require.Equal(t, 0, answer.Code, answer.Diagnostic)
	reference, err := json.Marshal(answer.Payload)
	require.NoError(t, err)
	assert.NotContains(t, string(reference), "show bgp rib", "the MCP reference names no deleted show bgp rib")
	assert.False(t, sentView.Match(reference), "the MCP reference names no deleted | sent view")
}
