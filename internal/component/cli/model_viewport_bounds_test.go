// Design: docs/architecture/config/yang-config-design.md -- config editor
// Design: docs/architecture/cli/color-system.md -- the mode rule above the prompt

package cli

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestShiftUpFromEndKeepsBottomSectionProtected proves that scrolling to the
// end of a tab-indented configuration and pressing Shift+Up keeps the bottom
// command zone protected and keeps the visible configuration row count fixed.
//
// VALIDATES: viewport scroll height matches the rendered height above the mode
// rule, tabs are accounted for when wrapping, and the bottom zone (mode rule,
// message lines, prompt) stays on the last four rows at every scroll offset.
// PREVENTS: over-scrolling past the end of the file and tab-wrapped lines
// expanding the viewport over the command prompt when scrolling up with
// Shift+Up.
func TestShiftUpFromEndKeepsBottomSectionProtected(t *testing.T) {
	t.Parallel()
	const width, height = 60, 20
	const wantViewportRows = height - 4

	m := NewCommandModel(FilesystemAuthorityUnknown)
	t.Cleanup(func() { assert.NoError(t, m.Close()) })
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m, ok := updated.(Model)
	require.True(t, ok, "Update answered %T, not Model", updated)
	m.mode = ModeConfig

	// Build a tab-indented configuration whose lines stay under 60 raw bytes
	// but exceed 60 columns once tabs expand to 4 spaces in lipgloss.
	var cfg strings.Builder
	for i := 1; i <= 40; i++ {
		if i > 1 {
			cfg.WriteByte('\n')
		}
		fmt.Fprintf(&cfg, "\t\t\tdescription \"peer-line-%02d-with-long-indented-value-here\"", i)
	}
	m.setViewportText(cfg.String())

	assertBottomProtected := func(step string, mod Model) []string {
		t.Helper()
		view := mod.View()
		lines := strings.Split(ansi.Strip(view.Content), "\n")
		require.Len(t, lines, height, "%s: rendered height must match terminal height", step)
		rule := lines[height-4]
		assert.True(t, strings.HasSuffix(rule, "─ config"), "%s: mode rule missing at row %d, got %q", step, height-4, rule)
		prompt := lines[height-1]
		assert.Contains(t, prompt, "ze# ", "%s: prompt missing at bottom row, got %q", step, prompt)
		if view.Cursor != nil {
			assert.Equal(t, height-1, view.Cursor.Y, "%s: cursor must stay on prompt row", step)
		}
		return lines
	}

	// Scroll down past the end of the configuration.
	for range 120 {
		next, _ := m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
		m, ok = next.(Model)
		require.True(t, ok)
	}

	assert.Equal(t, wantViewportRows, m.viewport.Height(), "viewport scroll height must match rendered viewport height")
	bottomLines := assertBottomProtected("at end", m)
	// At the end of a long configuration, the viewport stays full right down to
	// the mode rule rather than over-scrolling into blank padding rows.
	nonEmptyAtEnd := 0
	for _, row := range bottomLines[:wantViewportRows] {
		if strings.TrimSpace(row) != "" {
			nonEmptyAtEnd++
		}
	}
	assert.Equal(t, wantViewportRows, nonEmptyAtEnd, "at end of file all viewport rows should carry config lines")

	// Walk back up with Shift+Up: visible config row count stays fixed and the
	// command zone remains protected on every frame.
	for step := 1; step <= 20; step++ {
		next, _ := m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift})
		m, ok = next.(Model)
		require.True(t, ok)
		lines := assertBottomProtected(fmt.Sprintf("Shift+Up %d", step), m)
		nonEmpty := 0
		for _, row := range lines[:wantViewportRows] {
			if strings.TrimSpace(row) != "" {
				nonEmpty++
			}
		}
		assert.Equal(t, wantViewportRows, nonEmpty, "Shift+Up %d: visible config rows must not grow or shrink", step)
	}
}

// TestViewportWithLoginWarningsProtectsCommandZone proves that login warnings
// (including warnings carrying embedded newlines) shrink the scrolling
// viewport instead of pushing the prompt off screen or shifting the cursor.
//
// VALIDATES: mode rule, single-row login warnings, message lines, prompt and
// cursor row all remain within the terminal height when the viewport is full.
// PREVENTS: View truncating the prompt or desyncing the cursor row when login
// warnings are present.
func TestViewportWithLoginWarningsProtectsCommandZone(t *testing.T) {
	t.Parallel()
	const width, height = 60, 20

	m := NewCommandModel(FilesystemAuthorityUnknown)
	t.Cleanup(func() { assert.NoError(t, m.Close()) })
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m, ok := updated.(Model)
	require.True(t, ok, "Update answered %T, not Model", updated)
	m.mode = ModeConfig

	m.SetLoginWarnings([]LoginWarning{
		{Message: "TLS certificate\nexpires in 7 days", Command: "ze show pki\ncertificates"},
	})
	m.setViewportText(strings.Repeat("config line\n", 40))

	// Scroll to the end and back up with Shift+Up.
	for range 60 {
		next, _ := m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
		m, ok = next.(Model)
		require.True(t, ok)
	}
	for range 5 {
		next, _ := m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift})
		m, ok = next.(Model)
		require.True(t, ok)

		view := m.View()
		lines := strings.Split(ansi.Strip(view.Content), "\n")
		require.Len(t, lines, height)
		assert.True(t, strings.HasSuffix(lines[height-6], "─ config"), "mode rule at row %d, got %q", height-6, lines[height-6])
		assert.Contains(t, lines[height-5], "TLS certificate expires in 7 days")
		assert.Contains(t, lines[height-4], "ze show pki certificates")
		assert.Contains(t, lines[height-1], "ze# ", "prompt must remain on the bottom row")
		if view.Cursor != nil {
			assert.Equal(t, height-1, view.Cursor.Y, "cursor must stay on prompt row")
		}
	}
}

// TestViewportResizeClampsScrollToProtectedHeight proves that growing the
// terminal while scrolled to the bottom clamps YOffset so the viewport fills
// down to the mode rule without blank rows or drift.
//
// VALIDATES: WindowSizeMsg updates viewport height to the rendered height and
// clamps YOffset to the new bottom.
// PREVENTS: YOffset staying past the new bottom after a terminal resize.
func TestViewportResizeClampsScrollToProtectedHeight(t *testing.T) {
	t.Parallel()
	m := NewCommandModel(FilesystemAuthorityUnknown)
	t.Cleanup(func() { assert.NoError(t, m.Close()) })
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m, ok := updated.(Model)
	require.True(t, ok)
	m.mode = ModeConfig

	var lines []string
	for i := 1; i <= 50; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	m.setViewportText(strings.Join(lines, "\n"))

	for range 60 {
		next, _ := m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
		m, ok = next.(Model)
		require.True(t, ok)
	}

	// Grow terminal from 20 to 30 rows: viewport grows from 16 to 26 rows.
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m, ok = updated.(Model)
	require.True(t, ok)

	assert.Equal(t, 26, m.viewport.Height())
	assert.Equal(t, 50-26, m.viewport.YOffset(), "YOffset must clamp to new maxYOffset after resize")

	rendered := strings.Split(ansi.Strip(m.View().Content), "\n")
	require.Len(t, rendered, 30)
	assert.Equal(t, "line 50", strings.TrimSpace(rendered[25]), "last config line sits directly above mode rule")
	assert.True(t, strings.HasSuffix(rendered[26], "─ config"))
	assert.Contains(t, rendered[29], "ze# ")
}

// TestViewportNormalizesCarriageReturnsBeforeWrap proves that CRLF line
// endings and bare CR bytes on width-exact lines neither insert phantom blank
// lines nor cause lipgloss to re-wrap past viewport height.
//
// VALIDATES: wrapForViewport strips bare CR and normalizes CRLF before
// Hardwrap measures line width.
// PREVENTS: width-exact CRLF or bare-CR lines adding extra rows in lipgloss
// that clip content or shift scrolling.
func TestViewportNormalizesCarriageReturnsBeforeWrap(t *testing.T) {
	t.Parallel()
	const width, height = 20, 12

	m := NewCommandModel(FilesystemAuthorityUnknown)
	t.Cleanup(func() { assert.NoError(t, m.Close()) })
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m, ok := updated.(Model)
	require.True(t, ok)
	m.mode = ModeConfig

	exact := strings.Repeat("a", width)
	m.setViewportText(exact + "\r\n" + exact + "\r" + "\nlast-row")

	rendered := strings.Split(ansi.Strip(m.View().Content), "\n")
	require.Len(t, rendered, height)
	assert.Equal(t, exact, rendered[0])
	assert.Equal(t, exact, rendered[1])
	assert.Equal(t, "last-row", strings.TrimSpace(rendered[2]))
	assert.True(t, strings.HasSuffix(rendered[height-4], "─ config"))
	assert.Contains(t, rendered[height-1], "ze# ")
}
