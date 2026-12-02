// Design: docs/architecture/web-interface.md -- browser CLI input shortcuts
// VALIDATES: both browser CLI inputs (#cli-input and #terminal-input) wire
// Ctrl+U through the shared deleteBeforeCursor helper in assets/cli.js.
// PREVENTS: fixing only one browser command input and leaving the sibling
// without Ctrl+U line clearing.

package web

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBrowserCLIWiresCtrlUOnBothInputs verifies that assets/cli.js defines one
// deleteBeforeCursor helper and invokes it on Ctrl+U in both init() (#cli-input)
// and initTerminal() (#terminal-input).
//
// VALIDATES: both browser command inputs share the same Ctrl+U handler.
// PREVENTS: Ctrl+U missing from either the CLI bar or the /cli terminal.
func TestBrowserCLIWiresCtrlUOnBothInputs(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("assets", "cli.js"))
	require.NoError(t, err)
	script := string(raw)

	helper := jsBlock(script, "function deleteBeforeCursor(input)")
	require.NotEmpty(t, helper, "assets/cli.js must define deleteBeforeCursor(input)")
	assert.Contains(t, helper, "setSelectionRange(0, 0)")

	barInit := jsBlock(script, "function init()")
	require.NotEmpty(t, barInit)
	assert.Contains(t, barInit, "deleteBeforeCursor(input)")
	assert.Contains(t, barInit, "e.key.toLowerCase() === 'u'")

	termInit := jsBlock(script, "function initTerminal()")
	require.NotEmpty(t, termInit)
	assert.Contains(t, termInit, "deleteBeforeCursor(input)")
	assert.Contains(t, termInit, "e.key.toLowerCase() === 'u'")
}
