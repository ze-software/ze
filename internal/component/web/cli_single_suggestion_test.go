// Design: docs/architecture/web-interface.md -- browser completion carries suggestion metadata for single-candidate display
// Related: cli.go -- HandleCLICompleteWithSource
// Related: assets/cli.js -- isCommentedSuggestion, doComplete, doTermComplete

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: spec-no-built-in-servers AC-18 -- /cli/complete marks commented
// suggestions with "suggested": true while command words and config keywords
// leave it false so browser inputs know which single candidates must be shown
// with their comment before applying.
// PREVENTS: browser completion silently applying a single server suggestion
// without showing its comment, or delaying command-word completion.
func TestCLICompleteMarksCommentedSuggestions(t *testing.T) {
	mgr, schema, _, _ := setupCLITerminalYANGTest(t)
	handler := HandleCLICompleteWithCommandCompleter(newCompleter(t), &fakeCommandCompleter{}, mgr, schema)

	type jsonItem struct {
		Text        string `json:"text"`
		Description string `json:"description"`
		Type        string `json:"type"`
		Suggested   bool   `json:"suggested"`
	}

	complete := func(input string) []jsonItem {
		t.Helper()
		query := url.Values{"input": {input}, "mode": {terminalModeConfig}}
		w := httptest.NewRecorder()
		handler(w, authedRequest(t, http.MethodGet, "/cli/complete?"+query.Encode(), nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var items []jsonItem
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
		return items
	}

	// Single commented list-key suggestion carries suggested=true and its comment.
	dnsItems := complete("set system name-server 8.8.8")
	require.Len(t, dnsItems, 1)
	assert.Equal(t, "8.8.8.8", dnsItems[0].Text)
	assert.Equal(t, "Google. No filtering, except rare legal or security blocks", dnsItems[0].Description)
	assert.True(t, dnsItems[0].Suggested)

	// Single commented leaf suggestion carries suggested=true and its comment.
	pdbItems := complete("set system peeringdb url ")
	require.Len(t, pdbItems, 1)
	assert.Equal(t, "https://www.peeringdb.com", pdbItems[0].Text)
	assert.Equal(t, "PeeringDB. Free and public", pdbItems[0].Description)
	assert.True(t, pdbItems[0].Suggested)

	// Command words leave suggested=false so single commands complete at once.
	cmdItems := complete("sh")
	require.Len(t, cmdItems, 1)
	assert.Equal(t, "show", cmdItems[0].Text)
	assert.False(t, cmdItems[0].Suggested)
}

// VALIDATES: spec-no-built-in-servers AC-18 -- both browser CLI inputs
// (#cli-input in init() and #terminal-input in initTerminal()) show a single
// commented suggestion before applying and apply a single shown dropdown item
// on the next Tab.
// PREVENTS: fixing only one browser input and leaving the sibling auto-applying
// single commented suggestions.
func TestBrowserCLIShowsSingleCommentedSuggestionBeforeApply(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("assets", "cli.js"))
	require.NoError(t, err)
	script := string(raw)

	helper := jsBlock(script, "function isCommentedSuggestion(item)")
	require.NotEmpty(t, helper, "assets/cli.js must define isCommentedSuggestion(item)")
	assert.Contains(t, helper, "item.suggested")
	assert.Contains(t, helper, "item.description")

	doComplete := jsBlock(script, "function doComplete(input, box, val)")
	require.NotEmpty(t, doComplete)
	assert.Contains(t, doComplete, "!isCommentedSuggestion(items[0])")

	doTermComplete := jsBlock(script, "function doTermComplete(inp, box, val, question)")
	require.NotEmpty(t, doTermComplete)
	assert.Contains(t, doTermComplete, "!isCommentedSuggestion(items[0])")

	barInit := jsBlock(script, "function init()")
	require.NotEmpty(t, barInit)
	assert.Contains(t, barInit, "options.length === 1")
	assert.Contains(t, barInit, "options[0].click()")

	termInit := jsBlock(script, "function initTerminal()")
	require.NotEmpty(t, termInit)
	assert.Contains(t, termInit, "options.length === 1")
	assert.Contains(t, termInit, "options[0].click()")
}
