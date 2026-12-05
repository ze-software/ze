// Design: docs/architecture/config/syntax.md -- the change view prints full blocks over the screen's short forms
// Related: diff_tree.go -- renderDiffLines maps the change view's rows onto the working text
// Related: line_fold.go -- unfolding reads the rows that open a short line

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRootChangeViewKeepsTheHintOfAFoldedStatement drives the root change view
// through the model, with the texts the editor hands it, for each short form
// the screen prints.
//
// VALIDATES: a validation issue on a line the screen folds (`next hop
// 10.104.1.254`, the key-only `hop 192.0.2.2`, `ospf redistribute connected`)
// shows its hint once in the root change view, on the full-block row of the
// statement that line ends on (`hop 10.104.1.254 {`, `hop 192.0.2.2 {`,
// `connected`), and the change view prints no short form.
// PREVENTS: the hint lost, or put on another row, because the change view
// prints full blocks while the validator numbers the screen's text
// (Editor.ContentAtPath) and the editor hands the mapper that text
// (Model.candidateConfigView).
func TestRootChangeViewKeepsTheHintOfAFoldedStatement(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "test.conf")
	committed := testValidBGPConfigWithPeer + `
static {
  table default {
    route 0.0.0.0/0 {
      next { }
    }
    route 10.0.0.0/8 {
      next { }
    }
  }
}
`
	require.NoError(t, os.WriteFile(configPath, []byte(committed), 0o600))
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // test cleanup
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	m.width, m.height = 100, 40

	for _, line := range []string{
		"set static table default route 0.0.0.0/0 next hop address 10.104.1.254",
		"set static table default route 10.0.0.0/8 next hop address 192.0.2.1",
		"set static table default route 10.0.0.0/8 next hop address 192.0.2.2",
		"set ospf redistribute source connected",
	} {
		_, setErr := m.dispatchCommand(line)
		require.NoError(t, setErr, "setup line %q", line)
	}
	// The masked comparison view of a read-only session is the change view.
	m.SetConfigAuthorizer(func(string) bool { return false }, "")
	m.showHints = true
	m.editor.setDiffGutter(true)
	validated := splitDiffLines(m.editor.ContentAtPath(nil))

	for _, tc := range []struct {
		name  string
		short string // the line the screen prints, which the validator numbers
		row   string // the change view's row the hint belongs on
	}{
		{"a container holding one key-only entry", "next hop 10.104.1.254", "hop 10.104.1.254 {"},
		{"a key-only entry beside another", "hop 192.0.2.2", "hop 192.0.2.2 {"},
		{"a one-entry group on its container's line", "ospf redistribute connected", "connected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line := 0
			for i, text := range validated {
				if strings.TrimSpace(text) == tc.short {
					line = i + 1
				}
			}
			require.NotZero(t, line, "the validated text prints no line %q:\n%s", tc.short, strings.Join(validated, "\n"))

			const hint = "check this statement"
			m.validationErrors = []ConfigValidationError{{Line: line, Message: hint}}
			m.setViewportData(*m.configViewAtPath(nil))

			shown := strings.Split(m.viewportContent, "\n")
			hinted := 0
			for _, row := range shown {
				statement := strings.TrimSpace(strings.TrimLeft(row, "+-~* "))
				assert.NotEqual(t, tc.short, statement, "the change view prints the short form")
				if !strings.Contains(row, hint) {
					continue
				}
				hinted++
				assert.Contains(t, row, tc.row, "the hint sits on another row")
			}
			assert.Equal(t, 1, hinted, "the hint shows once:\n%s", m.viewportContent)
		})
	}
}

// TestViewUnderAPathPlacesNoHintOnAnotherRow checks a view inside a context
// while a validation issue is pending.
//
// VALIDATES: the view under `bgp` carries an empty line map and shows no
// hint: its rows are numbered from the context, validation lines from the
// root, and nothing positions one against the other yet.
// PREVENTS: the hint of the root's second line drawn on the second row of the
// context, which is another statement (a nil line map reads the two
// numberings as one).
func TestViewUnderAPathPlacesNoHintOnAnotherRow(t *testing.T) {
	m, _ := topTestModel(t)
	const hint = "check this statement"
	m.validationErrors = []ConfigValidationError{{Line: 2, Message: hint}}
	m.showHints = true

	view := m.configViewAtPath([]string{"bgp"})
	require.NoError(t, view.renderError)
	require.GreaterOrEqual(t, len(splitDiffLines(view.content)), 2, "the context prints a second row:\n%s", view.content)
	assert.NotNil(t, view.lineMapping, "a view under a path names its rows as unplaced")
	assert.Empty(t, view.lineMapping)

	m.setViewportData(*view)
	assert.NotContains(t, m.viewportContent, hint)
}
