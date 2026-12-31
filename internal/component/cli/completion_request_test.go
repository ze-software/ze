package cli

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

func TestModelCompletionOnRequest(t *testing.T) {
	var queries int
	var ordinaryQueries int
	var nextSuggestions []command.Suggestion
	var nextErr error

	deviceDef, err := command.NewStringArg("name", nil, nil, command.ArgOptions{Anchor: "device", Mandatory: true})
	require.NoError(t, err)
	cmdDef, err := command.NewStringArg("command", nil, nil, command.ArgOptions{Mandatory: true, Rest: true})
	require.NoError(t, err)
	tree := &command.Node{Children: map[string]*command.Node{
		"request": {Name: "request", Children: map[string]*command.Node{
			"fleet": {Name: "fleet", Children: map[string]*command.Node{
				"command": {Name: "command", Children: map[string]*command.Node{
					"device": {
						Name:              "device",
						CompleteOnRequest: true,
						PathValueHints: func(req command.HintRequest) ([]command.Suggestion, error) {
							queries++
							if nextErr != nil {
								return nil, nextErr
							}
							return nextSuggestions, nil
						},
						Children: map[string]*command.Node{
							"run": {
								Name:                "run",
								ShortHelp:           "Run command",
								Description:         "Run a command on a fleet device.",
								ArgDefs:             []command.ArgDef{deviceDef, cmdDef},
								CompleteOnRequest:   true,
								ArgumentCommandLine: true,
								ArgumentHints: func(req command.HintRequest) ([]command.Suggestion, error) {
									queries++
									if nextErr != nil {
										return nil, nextErr
									}
									return nextSuggestions, nil
								},
							},
						},
					},
				}},
			}},
		}},
		"show": {Name: "show", Children: map[string]*command.Node{
			"counters": {
				Name:      "counters",
				ShortHelp: "Show interface counters",
				ArgumentHints: func(req command.HintRequest) ([]command.Suggestion, error) {
					ordinaryQueries++
					return []command.Suggestion{{Text: "eth0", Type: command.SuggestionValue}}, nil
				},
			},
		}},
	}}

	newOnRequestModel := func(input string) Model {
		m := newTestModel(t)
		m.SetCommandCompleter(NewCommandCompleter(tree))
		m.SetMode(ModeOperational)
		m.statusMessage = ""
		m.SetInput(input)
		m.UpdateCompletions()
		return *m
	}
	asModel := func(t *testing.T, next tea.Model) Model {
		t.Helper()
		m, ok := next.(Model)
		require.True(t, ok)
		return m
	}

	t.Run("forty_typed_letters_do_not_query_and_tab_asks_once", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			prefix string
		}{
			{name: "quoted", prefix: `request fleet command device edge-01 run "`},
			{name: "unquoted", prefix: `request fleet command device edge-01 run `},
		} {
			t.Run(tc.name, func(t *testing.T) {
				queries = 0
				nextErr = nil
				typed40 := strings.Repeat("a", 40)
				nextSuggestions = []command.Suggestion{
					{Text: typed40 + "-1", Type: command.SuggestionValue},
					{Text: typed40 + "-2", Type: command.SuggestionValue},
				}

				m := newOnRequestModel(tc.prefix)
				for range 40 {
					updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'a', Text: "a"}))
					m = asModel(t, updated)
				}
				assert.Equal(t, tc.prefix+typed40, m.InputValue())
				assert.Equal(t, 0, queries)
				assert.Empty(t, m.Completions())
				assert.Empty(t, m.GhostText())
				assert.Empty(t, m.StatusMessage())

				// First Tab asks once and opens the completion dropdown (common prefix already typed).
				next, _ := m.handleTab()
				m = asModel(t, next)
				assert.Equal(t, 1, queries)
				require.Len(t, m.Completions(), 2)

				// Tab in the already-open dropdown cycles without sending another query.
				next, _ = m.handleTab()
				m = asModel(t, next)
				assert.Equal(t, 1, queries)
				assert.Len(t, m.Completions(), 2)

				// '?' on a selected candidate in the open list sends no remote query.
				updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: '?', Text: "?"}))
				_ = asModel(t, updated)
				assert.Equal(t, 1, queries)
			})
		}
	})

	t.Run("all_five_insert_rows_in_quoted_and_unquoted_forms", func(t *testing.T) {
		for _, row := range []struct {
			cand       string
			partial    string
			unquotedIn string
			quotedIn   string
		}{
			{cand: `eth0`, partial: `eth`, unquotedIn: `eth0`, quotedIn: `eth0`},
			{cand: `a b`, partial: `a`, unquotedIn: `"\"a b\""`, quotedIn: `\"a b\"`},
			{cand: `a"b`, partial: `a`, unquotedIn: `"\"a\\\"b\""`, quotedIn: `\"a\\\"b\"`},
			{cand: `a\b`, partial: `a`, unquotedIn: `"\"a\\\\b\""`, quotedIn: `\"a\\\\b\"`},
			{cand: `a|b`, partial: `a`, unquotedIn: `"\"a|b\""`, quotedIn: `\"a|b\"`},
		} {
			for _, quoted := range []bool{false, true} {
				queries = 0
				nextErr = nil
				nextSuggestions = []command.Suggestion{{Text: row.cand, Type: command.SuggestionValue}}

				base := "request fleet command device edge-01 run show interface "
				wantInsert := row.unquotedIn
				if quoted {
					base = `request fleet command device edge-01 run "show interface `
					wantInsert = row.quotedIn
				}
				m := newOnRequestModel(base + row.partial)
				assert.Equal(t, 0, queries)

				next, _ := m.handleTab()
				m = asModel(t, next)
				assert.Equal(t, 1, queries)
				assert.Equal(t, base+wantInsert+" ", m.InputValue())
			}
		}
	})

	t.Run("common_prefix_filters_retained_candidates_in_place", func(t *testing.T) {
		queries = 0
		nextErr = nil
		nextSuggestions = []command.Suggestion{
			{Text: "show-bgp", Type: command.SuggestionValue},
			{Text: "show-interface", Type: command.SuggestionValue},
			{Text: "shutdown", Type: command.SuggestionValue},
		}

		m := newOnRequestModel(`request fleet command device edge-01 run "s`)
		assert.Equal(t, 0, queries)

		next, _ := m.handleTab()
		m = asModel(t, next)
		assert.Equal(t, 1, queries)
		assert.Equal(t, `request fleet command device edge-01 run "sh`, m.InputValue())
		require.Len(t, m.Completions(), 3)
	})

	t.Run("escaped_candidates_open_list_instead_of_partial_prefix", func(t *testing.T) {
		queries = 0
		nextErr = nil
		nextSuggestions = []command.Suggestion{
			{Text: "a b", Type: command.SuggestionValue},
			{Text: "a|b", Type: command.SuggestionValue},
		}

		m := newOnRequestModel("request fleet command device edge-01 run a")
		next, _ := m.handleTab()
		m = asModel(t, next)
		assert.Equal(t, 1, queries)
		assert.Equal(t, "request fleet command device edge-01 run a", m.InputValue())
		require.Len(t, m.Completions(), 2)
		assert.Equal(t, `"\"a b\""`, m.Completions()[0].InsertText)
		assert.Equal(t, `"\"a|b\""`, m.Completions()[1].InsertText)
	})

	t.Run("single_candidate_keeps_open_outer_quote_open_and_waits_for_next_tab", func(t *testing.T) {
		queries = 0
		nextErr = nil
		nextSuggestions = []command.Suggestion{
			{Text: "show", Type: command.SuggestionValue},
		}

		m := newOnRequestModel(`request fleet command device edge-01 run "sh`)
		next, _ := m.handleTab()
		m = asModel(t, next)
		assert.Equal(t, 1, queries)
		assert.Equal(t, `request fleet command device edge-01 run "show `, m.InputValue())
		assert.Empty(t, m.Completions())

		// Next Tab after the inserted candidate asks once for what follows.
		nextSuggestions = []command.Suggestion{
			{Text: "bgp", Type: command.SuggestionValue},
			{Text: "system", Type: command.SuggestionValue},
		}
		next, _ = m.handleTab()
		m = asModel(t, next)
		assert.Equal(t, 2, queries)
		require.Len(t, m.Completions(), 2)
	})

	t.Run("tab_error_stays_on_one_row_skips_explain_and_clears_on_next_key", func(t *testing.T) {
		queries = 0
		nextErr = errors.New("relay offline\ncheck connection")
		nextSuggestions = nil

		m := newOnRequestModel("request fleet command device edge-01 run ")
		next, _ := m.handleTab()
		m = asModel(t, next)
		assert.Equal(t, 1, queries)
		assert.NotEmpty(t, m.StatusMessage())
		assert.NotContains(t, m.StatusMessage(), "\n")
		assert.NotContains(t, m.StatusMessage(), "Run a command on a fleet device.")

		updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'x', Text: "x"}))
		m = asModel(t, updated)
		assert.Empty(t, m.StatusMessage())
	})

	t.Run("question_mark_behavior_and_explain_suppression", func(t *testing.T) {
		queries = 0
		nextErr = nil
		nextSuggestions = nil

		// Inside an open quote, '?' is typed literally instead of opening help.
		m := newOnRequestModel(`request fleet command device edge-01 run "show`)
		updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: '?', Text: "?"}))
		m = asModel(t, updated)
		assert.Equal(t, `request fleet command device edge-01 run "show?`, m.InputValue())
		assert.Equal(t, 0, queries)

		// Outside quotes before any inner word, '?' reveals the command's help.
		mOutside := newOnRequestModel("request fleet command device edge-01 run ")
		updated, _ = mOutside.Update(tea.KeyPressMsg(tea.Key{Code: '?', Text: "?"}))
		mOutside = asModel(t, updated)
		assert.Contains(t, mOutside.explanation, "Run a command on a fleet device.")

		// Explain returns none once an inner word has started.
		completer := NewCommandCompleter(tree)
		_, ok := completer.Explain("request fleet command device edge-01 run")
		assert.True(t, ok)
		desc, ok := completer.Explain("request fleet command device edge-01 run sh")
		assert.False(t, ok)
		assert.Empty(t, desc)
	})

	t.Run("ordinary_command_still_queries_while_typing", func(t *testing.T) {
		ordinaryQueries = 0
		m := newOnRequestModel("show counters ")
		assert.Equal(t, 1, ordinaryQueries)
		require.Len(t, m.Completions(), 1)
		assert.Equal(t, "eth0", m.Completions()[0].Text)
	})
}
