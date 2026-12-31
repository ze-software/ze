// Design: docs/architecture/web-interface.md -- browser completion carries before/insert for command-line and path-value candidates and refuses overlong inputs
// Related: cli.go -- HandleCLICompleteWithSource
// Related: assets/cli.js -- completionSpan, filterCachedItems, doComplete, doTermComplete

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: spec-fleet-9 WP12c -- /cli/complete emits paired before/insert
// spans for command-line arguments and path values across quoted, unquoted,
// and `top run` forms; omits them for ordinary candidates; refuses inputs
// exceeding 1,024 bytes without calling any completer; and keeps one shared
// replacement helper across bar and terminal JS code.
func TestCLICompleteCommandLineArgument(t *testing.T) {
	mgr, schema, _, _ := setupCLITerminalYANGTest(t)

	deviceDef, err := command.NewStringArg("name", nil, nil, command.ArgOptions{Anchor: "device", Mandatory: true})
	require.NoError(t, err)
	cmdDef, err := command.NewStringArg("command", nil, nil, command.ArgOptions{Mandatory: true, Rest: true})
	require.NoError(t, err)

	var pvCandidates []command.Suggestion
	var argCandidates []command.Suggestion
	var completerCalls int

	tree := &command.Node{Children: map[string]*command.Node{
		"request": {Name: "request", Children: map[string]*command.Node{
			"fleet": {Name: "fleet", Children: map[string]*command.Node{
				"command": {Name: "command", Children: map[string]*command.Node{
					"device": {
						Name:              "device",
						CompleteOnRequest: true,
						PathValueHints: func(req command.HintRequest) ([]command.Suggestion, error) {
							completerCalls++
							return pvCandidates, nil
						},
						Children: map[string]*command.Node{
							"run": {
								Name:                "run",
								ShortHelp:           "Run command",
								ArgDefs:             []command.ArgDef{deviceDef, cmdDef},
								CompleteOnRequest:   true,
								ArgumentCommandLine: true,
								ArgumentHints: func(req command.HintRequest) ([]command.Suggestion, error) {
									completerCalls++
									return argCandidates, nil
								},
							},
						},
					},
				}},
			}},
		}},
		"show": {Name: "show", Children: map[string]*command.Node{
			"version": {Name: "version", ShortHelp: "Show version"},
		}},
	}}

	handler := HandleCLICompleteWithCommandCompleter(newCompleter(t), cli.NewCommandCompleter(tree), mgr, schema)

	type rawItem struct {
		Text        string  `json:"text"`
		Description string  `json:"description"`
		Type        string  `json:"type"`
		Before      *string `json:"before"`
		Insert      *string `json:"insert"`
	}

	completeQuery := func(input, mode string) []rawItem {
		t.Helper()
		query := url.Values{"input": {input}, "mode": {mode}}
		w := httptest.NewRecorder()
		handler(w, authedRequest(t, http.MethodGet, "/cli/complete?"+query.Encode(), nil))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var items []rawItem
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
		return items
	}

	t.Run("paired_before_and_insert_for_command_line_and_path_value_only", func(t *testing.T) {
		pvCandidates = []command.Suggestion{{Text: "edge-01", Type: command.SuggestionValue}}
		pvItems := completeQuery("request fleet command device ed", terminalModeOperational)
		require.Len(t, pvItems, 1)
		require.NotNil(t, pvItems[0].Before)
		require.NotNil(t, pvItems[0].Insert)
		assert.Equal(t, "request fleet command device ", *pvItems[0].Before)
		assert.Equal(t, "edge-01", *pvItems[0].Insert)
		assert.Equal(t, "request fleet command device edge-01 ", *pvItems[0].Before+*pvItems[0].Insert+" ")

		argCandidates = []command.Suggestion{{Text: "peer", Type: command.SuggestionValue}}
		quotedItems := completeQuery(`request fleet command device edge-01 run "show bgp pe`, terminalModeOperational)
		require.Len(t, quotedItems, 1)
		require.NotNil(t, quotedItems[0].Before)
		require.NotNil(t, quotedItems[0].Insert)
		assert.Equal(t, `request fleet command device edge-01 run "show bgp `, *quotedItems[0].Before)
		assert.Equal(t, "peer", *quotedItems[0].Insert)

		unquotedItems := completeQuery("request fleet command device edge-01 run show bgp pe", terminalModeOperational)
		require.Len(t, unquotedItems, 1)
		require.NotNil(t, unquotedItems[0].Before)
		require.NotNil(t, unquotedItems[0].Insert)
		assert.Equal(t, "request fleet command device edge-01 run show bgp ", *unquotedItems[0].Before)
		assert.Equal(t, "peer", *unquotedItems[0].Insert)

		topRunItems := completeQuery(`top run request fleet command device edge-01 run "show bgp pe`, terminalModeConfig)
		require.Len(t, topRunItems, 1)
		require.NotNil(t, topRunItems[0].Before)
		require.NotNil(t, topRunItems[0].Insert)
		assert.Equal(t, `top run request fleet command device edge-01 run "show bgp `, *topRunItems[0].Before)
		assert.Equal(t, "peer", *topRunItems[0].Insert)

		// Ordinary operational and config items omit both before and insert.
		ordItems := completeQuery("show ver", terminalModeOperational)
		require.Len(t, ordItems, 1)
		assert.Equal(t, "version", ordItems[0].Text)
		assert.Nil(t, ordItems[0].Before)
		assert.Nil(t, ordItems[0].Insert)
	})

	t.Run("escaping_rows_produce_exact_lines_quoted_and_unquoted", func(t *testing.T) {
		for _, row := range []struct {
			cand       string
			partial    string
			unquotedIn string
			quotedIn   string
		}{
			{cand: `a b`, partial: `a`, unquotedIn: `"\"a b\""`, quotedIn: `\"a b\"`},
			{cand: `a"b`, partial: `a`, unquotedIn: `"\"a\\\"b\""`, quotedIn: `\"a\\\"b\"`},
			{cand: `a\b`, partial: `a`, unquotedIn: `"\"a\\\\b\""`, quotedIn: `\"a\\\\b\"`},
			{cand: `a|b`, partial: `a`, unquotedIn: `"\"a|b\""`, quotedIn: `\"a|b\"`},
		} {
			argCandidates = []command.Suggestion{{Text: row.cand, Type: command.SuggestionValue}}

			unqBase := "request fleet command device edge-01 run show interface "
			unqItems := completeQuery(unqBase+row.partial, terminalModeOperational)
			require.Len(t, unqItems, 1)
			require.NotNil(t, unqItems[0].Before)
			require.NotNil(t, unqItems[0].Insert)
			assert.Equal(t, unqBase+row.unquotedIn+" ", *unqItems[0].Before+*unqItems[0].Insert+" ")

			qBase := `request fleet command device edge-01 run "show interface `
			qItems := completeQuery(qBase+row.partial, terminalModeOperational)
			require.Len(t, qItems, 1)
			require.NotNil(t, qItems[0].Before)
			require.NotNil(t, qItems[0].Insert)
			assert.Equal(t, qBase+row.quotedIn+" ", *qItems[0].Before+*qItems[0].Insert+" ")
		}
	})

	t.Run("over_1024_bytes_refused_without_calling_completer", func(t *testing.T) {
		longInput := "request fleet command device edge-01 run " + strings.Repeat("x", maxAutocompleteInput)
		require.Greater(t, len(longInput), maxAutocompleteInput)

		for _, explain := range []string{"", "true"} {
			callsBefore := completerCalls
			query := url.Values{"input": {longInput}, "mode": {terminalModeOperational}}
			if explain != "" {
				query.Set("explain", explain)
			}
			w := httptest.NewRecorder()
			handler(w, authedRequest(t, http.MethodGet, "/cli/complete?"+query.Encode(), nil))
			assert.Equal(t, http.StatusBadRequest, w.Code)
			assert.Equal(t, callsBefore, completerCalls, "overlong input must not invoke completer (explain=%q)", explain)
			assert.Contains(t, w.Body.String(), "1,024")
			assert.Contains(t, w.Body.String(), "without completing")
		}
	})

	t.Run("cli_js_uses_one_completion_span_helper_everywhere", func(t *testing.T) {
		raw, err := os.ReadFile(filepath.Join("assets", "cli.js"))
		require.NoError(t, err)
		script := string(raw)

		helper := jsBlock(script, "function completionSpan(item, fallbackPrefix)")
		require.NotEmpty(t, helper, "assets/cli.js must define completionSpan(item, fallbackPrefix)")
		assert.Contains(t, helper, "item.before")
		assert.Contains(t, helper, "item.insert")

		filterHelper := jsBlock(script, "function filterCachedItems(items, value, fallbackPrefix)")
		require.NotEmpty(t, filterHelper)
		assert.Contains(t, filterHelper, "completionSpan(")
		assert.Contains(t, filterHelper, "span.before")
		assert.Contains(t, filterHelper, "span.insert")

		doComplete := jsBlock(script, "function doComplete(input, box, val)")
		require.NotEmpty(t, doComplete)
		assert.Contains(t, doComplete, "completionSpan(")

		doTermComplete := jsBlock(script, "function doTermComplete(inp, box, val, question)")
		require.NotEmpty(t, doTermComplete)
		assert.Contains(t, doTermComplete, "completionSpan(")

		showCompletions := jsBlock(script, "function showCompletions(input, box, items, prefix, onPick)")
		require.NotEmpty(t, showCompletions)
		assert.Contains(t, showCompletions, "completionSpan(")

		filterCached := jsBlock(script, "function filterCached(input, box)")
		require.NotEmpty(t, filterCached)
		assert.Contains(t, filterCached, "filterCachedItems(")

		filterTermCached := jsBlock(script, "function filterTermCached(inp, box)")
		require.NotEmpty(t, filterTermCached)
		assert.Contains(t, filterTermCached, "filterCachedItems(")

		termInit := jsBlock(script, "function initTerminal()")
		require.NotEmpty(t, termInit)
		assert.Contains(t, termInit, "completionSpan(chosen, termCachedPrefix)")
		assert.Contains(t, termInit, "revealTermExplanation(span.before + span.insert)")
	})
}
