// Design: docs/architecture/cli/output-and-pipes.md -- interactive CLI forwards terminal width to pipe rendering.
package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const widthTestPeersPayload = `{"peers":[` +
	`{"address":"192.0.2.10","asn":65001,"description":"upstream-transit-west","peer":"edge1","prefixes":1200,"state":"established"},` +
	`{"address":"192.0.2.20","asn":65002,"description":"upstream-transit-east","peer":"edge2","prefixes":3400,"state":"established"}` +
	`]}`

// TestModelPassesTerminalWidthToPipeRenderer proves the interactive Bubble Tea
// model forwards its tracked terminal width (m.width from tea.WindowSizeMsg)
// into operational pipe rendering on both filesystem authorities, leaving
// width == 0 unbounded horizontal (C-1(a)), auto-transposing at medium widths,
// stacking vertically at narrow widths, and keeping | json invariant.
//
// VALIDATES: AC-6 interactive CLI terminal width plumbing.
// PREVENTS: executeOperationalCommand dropping m.width and forcing wide
// horizontal output on narrow interactive terminals.
func TestModelPassesTerminalWidthToPipeRenderer(t *testing.T) {
	t.Parallel()

	for _, authority := range []FilesystemAuthority{FilesystemAuthorityUnknown, FilesystemAuthorityOperatorLocal} {
		name := "remote-authority"
		if authority == FilesystemAuthorityOperatorLocal {
			name = "local-authority"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			m := NewCommandModel(authority)
			m.SetCommandExecutor(func(string) (CommandOutput, error) {
				return CommandOutput{Text: widthTestPeersPayload}, nil
			})

			runLine := func(model Model, line string) string {
				t.Helper()
				raw := model.executeOperationalCommand(line)()
				msg, ok := raw.(commandResultMsg)
				require.True(t, ok, "expected commandResultMsg, got %T", raw)
				require.NoError(t, msg.err)
				return msg.result.output
			}

			// Width 0 (before first WindowSizeMsg): unbounded horizontal per C-1(a).
			unbounded := runLine(m, "show bgp peer | text")
			firstLine, _, _ := strings.Cut(unbounded, "\n")
			assert.Contains(t, firstLine, "address")
			assert.Contains(t, firstLine, "description")
			assert.Contains(t, firstLine, "state")

			// Wide terminal (120 cols): horizontal columns fit.
			updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			wideModel, ok := updated.(Model)
			require.True(t, ok)
			wideOut := runLine(wideModel, "show bgp peer | text")
			assert.Equal(t, unbounded, wideOut, "wide terminal keeps horizontal columns")

			// Medium terminal (62 cols): horizontal (70) overflows, transposed (57) fits.
			updated, _ = wideModel.Update(tea.WindowSizeMsg{Width: 62, Height: 40})
			mediumModel, ok := updated.(Model)
			require.True(t, ok)
			transposedOut := runLine(mediumModel, "show bgp peer | text")
			transposedFirst, _, _ := strings.Cut(transposedOut, "\n")
			assert.Contains(t, transposedFirst, "address")
			assert.Contains(t, transposedFirst, "192.0.2.10")
			assert.Contains(t, transposedFirst, "192.0.2.20")
			assert.NotEqual(t, wideOut, transposedOut)

			// Narrow terminal (40 cols): both horizontal and transposed overflow -> stacked vertical.
			updated, _ = mediumModel.Update(tea.WindowSizeMsg{Width: 40, Height: 40})
			narrowModel, ok := updated.(Model)
			require.True(t, ok)
			verticalOut := runLine(narrowModel, "show bgp peer | text")
			blocks := strings.Split(strings.TrimSpace(verticalOut), "\n\n")
			require.Len(t, blocks, 2, "expected two stacked vertical blocks, got:\n%s", verticalOut)
			assert.Contains(t, blocks[0], "192.0.2.10")
			assert.NotContains(t, blocks[0], "192.0.2.20")
			assert.Contains(t, blocks[1], "192.0.2.20")

			// Explicit | wide overrides narrow terminal width.
			forcedWide := runLine(narrowModel, "show bgp peer | wide | text")
			assert.Equal(t, wideOut, forcedWide)

			// Structured | json is byte-identical across widths.
			wideJSON := runLine(wideModel, "show bgp peer | json")
			narrowJSON := runLine(narrowModel, "show bgp peer | json")
			assert.Equal(t, wideJSON, narrowJSON)
		})
	}
}
