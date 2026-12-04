// Design: docs/architecture/cli/color-system.md -- the mode rule above the prompt.

package cli

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestModeRuleSeparatesContentFromInput renders the whole editor screen in
// each mode.
//
// VALIDATES: the scrolling content carries no box, one full-width rule sits
// just above the two message lines and the prompt, it ends with the mode's
// name, and it wears the mode's prompt color.
// PREVENTS: box side walls ending up in text copied out of the terminal, and a
// rule that names or colors the wrong mode.
func TestModeRuleSeparatesContentFromInput(t *testing.T) {
	t.Parallel()
	const width, height = 60, 20
	tests := []struct {
		mode  EditorMode
		name  string
		style string
	}{
		{ModeOperational, "operational", promptOperationalStyle.Render("x")},
		{ModeConfig, "config", promptConfigStyle.Render("x")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := NewCommandModel(FilesystemAuthorityUnknown)
			updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
			resized, ok := updated.(Model)
			require.True(t, ok, "Update answered %T, not Model", updated)
			m = resized
			m.mode = tt.mode
			m.setViewportText("first content line\nsecond content line")

			raw := m.View().Content
			lines := strings.Split(ansi.Strip(raw), "\n")
			require.Len(t, lines, height)

			// Rule, two message lines, prompt.
			rule := lines[len(lines)-4]
			assert.True(t, strings.HasSuffix(rule, "─ "+tt.name), "rule %q does not end with the mode name", rule)
			assert.True(t, strings.HasPrefix(rule, "──"), "rule %q does not start with a dash", rule)
			assert.Equal(t, width, ansi.StringWidth(rule), "rule does not span the terminal")

			assert.Equal(t, "first content line", strings.TrimRight(lines[0], " "))
			for i, line := range lines[:len(lines)-4] {
				assert.NotContains(t, line, "│", "content line %d carries a box wall", i)
				assert.NotContains(t, line, "╭", "content line %d carries a box corner", i)
				assert.NotContains(t, line, "╰", "content line %d carries a box corner", i)
			}

			// The rule's color sequence is the mode's prompt color.
			colorPrefix, _, _ := strings.Cut(tt.style, "x")
			rawRule := strings.Split(raw, "\n")[height-4]
			assert.True(t, strings.HasPrefix(rawRule, colorPrefix), "rule %q is not in the mode color %q", rawRule, colorPrefix)
		})
	}
}

// TestViewportWrapsLongLine renders a one-line answer wider than the terminal,
// the shape `| raw` produces.
//
// VALIDATES: every character of the line reaches the screen, wrapped over
// several rows.
// PREVENTS: the line being clipped at the terminal edge, which leaves nothing
// whole to copy.
func TestViewportWrapsLongLine(t *testing.T) {
	t.Parallel()
	const width, height = 40, 20
	m := NewCommandModel(FilesystemAuthorityUnknown)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	resized, ok := updated.(Model)
	require.True(t, ok, "Update answered %T, not Model", updated)
	m = resized
	long := `{"status":"done","data":{"peer":"192.0.2.1","state":"established","uptime":"1h2m3s"}}`
	require.Greater(t, len(long), width)
	m.setViewportText(long)

	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	var shown strings.Builder
	for _, line := range lines[:len(lines)-4] {
		assert.LessOrEqual(t, ansi.StringWidth(line), width, "row %q is wider than the terminal", line)
		shown.WriteString(strings.TrimRight(line, " "))
	}
	assert.Equal(t, long, shown.String())

	// A wider terminal wraps the same text again at the new width.
	updated, _ = m.Update(tea.WindowSizeMsg{Width: width * 2, Height: height})
	resized, ok = updated.(Model)
	require.True(t, ok, "Update answered %T, not Model", updated)
	m = resized
	lines = strings.Split(ansi.Strip(m.View().Content), "\n")
	assert.Equal(t, long[:width*2], lines[0], "the first row does not fill the wider terminal")
}

// TestModeRuleIgnoresFailure proves the rule keeps the mode color after a
// failed command, while the prompt turns to the failure color.
//
// VALIDATES: modeRule reads the mode only.
// PREVENTS: a magenta rule ending in a mode name, which reads as a third mode.
func TestModeRuleIgnoresFailure(t *testing.T) {
	t.Parallel()
	m := NewCommandModel(FilesystemAuthorityUnknown)
	m.width = 40
	m.mode = ModeConfig
	m.err = assert.AnError
	want := promptConfigStyle.Render(strings.Repeat("─", 40-len("config")-1) + " config")
	assert.Equal(t, want, m.modeRule())
}
