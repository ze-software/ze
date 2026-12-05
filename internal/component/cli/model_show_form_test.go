// Design: docs/architecture/config/syntax.md -- the short forms are a screen display only
// Related: editor_mask.go -- serializeView, the form each surface prints
// Related: model_render.go -- candidateConfigView, the change view under a path

package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/plugins/ospf/yang"
)

// TestShowPrintsShortFormsAndSavesBlocks drives `show` through the model on a
// candidate equal to the committed file.
//
// VALIDATES: the editor's `show` prints a one-entry grouped list on its
// container's line, `ospf redistribute connected`, while the same editor's
// saved text (WorkingContent) keeps the list in its group and ospf in its
// block.
// PREVENTS: the short form reaching the text a commit writes, and a `show`
// that prints the saved blocks (Thomas, voice-transcribed: "The collapse is to
// help the operator when you read the screen").
func TestShowPrintsShortFormsAndSavesBlocks(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "test.conf")
	committed := testValidBGPConfigWithPeer + "\nospf {\n\tredistribute {\n\t\tconnected\n\t}\n}\n"
	require.NoError(t, os.WriteFile(configPath, []byte(committed), 0o600))
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // test cleanup
	m, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	m.width, m.height = 100, 24

	shown, result := enterLineResult(t, m, "show")
	require.NoError(t, shown.err)
	view := result.configView
	require.NotNil(t, view, "a plain show answers a config view")
	require.Equal(t, view.originalContent, view.content,
		"the candidate is the committed config, so this is a plain show and not the change view")
	assert.Contains(t, view.content, "ospf redistribute connected\n", "the screen prints the short form")
	assert.NotContains(t, view.content, "redistribute {", "the screen opens no group for one entry")

	saved := ed.WorkingContent()
	assert.Contains(t, saved, "ospf {\n\tredistribute {\n\t\tconnected\n\t}\n}\n", "the saved text keeps every block")
	assert.NotContains(t, saved, "ospf redistribute connected", "the short form is never saved")
}

// TestChangeViewUnderAPathPrintsFullBlocks checks a `show` inside a context
// that holds a pending change.
//
// VALIDATES: under a path the view keeps the screen's short form as its
// content and carries the two texts in full blocks for the diff gutter, which
// prints the group, `redistribute {`, with its markers.
// PREVENTS: the line diff under a path marking the short form
// `redistribute connected`, which the change view never prints.
func TestChangeViewUnderAPathPrintsFullBlocks(t *testing.T) {
	m, _ := topTestModel(t)
	m = enterLine(t, m, "set ospf redistribute source connected")
	require.NoError(t, m.err)

	view := m.configViewAtPath([]string{"ospf"})
	require.NoError(t, view.renderError)
	assert.Equal(t, "redistribute connected\n", view.content, "the screen form of the context")
	require.NotNil(t, view.fullBlocks, "a view under a path with a change carries the full blocks")
	assert.Equal(t, "redistribute {\n\tconnected\n}\n", view.fullBlocks.content)
	assert.Empty(t, view.fullBlocks.original, "the committed config holds no ospf block")

	m.setViewportData(*view)
	assert.Contains(t, m.viewportContent, "redistribute {", "the change view prints the group")
	assert.NotContains(t, m.viewportContent, "redistribute connected", "the change view prints no short form")
}
