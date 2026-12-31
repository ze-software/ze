// Design: docs/architecture/api/commands.md -- completion walk passes path values through PathValueArg.
// Related: completer.go, invocation_match.go.

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: spec-fleet-9 WP12a: TreeCompleter passes values bound by the
// leaf's own name, by declared anchor, or as implicit selector, keeps typed
// values in HintRequest.TypedPath, respects ze:inherit "none", prioritizes
// child words, serves PathValueHints in place of child words, resolves Explain
// through path values, and reads argDefSource when nodes carry no definitions.
func TestCompletionThroughPathValue(t *testing.T) {
	nameDef := mustArgDef(NewStringArg("name", nil, nil, ArgOptions{Mandatory: true}))
	deviceDef := mustArgDef(NewStringArg("device-name", nil, nil, ArgOptions{Anchor: "device", Mandatory: true}))
	cmdDef := mustArgDef(NewStringArg("command", nil, nil, ArgOptions{Mandatory: true, Rest: true}))
	selectorDef := mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true}))

	withArgDefSource(t, func(path string) ([]ArgDef, error) {
		switch path {
		case "request fleet divergence name revert":
			return []ArgDef{nameDef}, nil
		case "request fleet command device run":
			return []ArgDef{deviceDef, cmdDef}, nil
		case "request fleet command device operate":
			return []ArgDef{deviceDef}, nil
		case "request peer reset":
			return []ArgDef{selectorDef}, nil
		default:
			return nil, nil
		}
	})

	t.Run("own name, anchor, implicit selector, and child-first priority", func(t *testing.T) {
		var lastReq HintRequest
		tree := &Node{Children: map[string]*Node{
			"request": {Children: map[string]*Node{
				"fleet": {Children: map[string]*Node{
					"divergence": {Children: map[string]*Node{
						"name": {Children: map[string]*Node{
							"revert": {WireMethod: "m:revert", ShortHelp: "Revert divergence", ArgDefs: []ArgDef{nameDef}},
							"list":   {WireMethod: "m:list", ShortHelp: "List all", Inherit: ArgInheritNone},
						}},
					}},
					"command": {Children: map[string]*Node{
						"device": {Children: map[string]*Node{
							"run": {
								WireMethod:  "m:run",
								ShortHelp:   "Run read command",
								Description: "Run one command on the device.",
								ArgDefs:     []ArgDef{deviceDef},
								ArgumentHints: func(req HintRequest) ([]Suggestion, error) {
									lastReq = req
									return []Suggestion{{Text: "show", Type: SuggestionValue}}, nil
								},
							},
							"operate": {WireMethod: "m:op", ArgDefs: []ArgDef{deviceDef}},
						}},
					}},
				}},
				"peer": {Children: map[string]*Node{
					"reset": {WireMethod: "m:reset", ArgDefs: []ArgDef{selectorDef}},
				}},
			}},
		}}
		completer := NewTreeCompleter(tree)

		// Leaf's own name (`name edge-01 `): offers `revert`, excludes ze:inherit "none" (`list`).
		got, err := completer.CompleteChecked("request fleet divergence name edge-01 ")
		require.NoError(t, err)
		assert.Equal(t, []string{"revert"}, suggestedTexts(got))

		// Anchored leaf (`device edge-01 `): offers children taking device-name.
		got, err = completer.CompleteChecked("request fleet command device edge-01 ")
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"operate", "run"}, suggestedTexts(got))

		// Quoted value with a space stays single word in TypedPath.
		got, err = completer.CompleteChecked(`request fleet command device "edge 01" run `)
		require.NoError(t, err)
		assert.Equal(t, []string{"show"}, suggestedTexts(got))
		assert.Equal(t, `request fleet command device "edge 01" run`, lastReq.TypedPath)

		// Word spelled like a child (`run`) is matched as that child, not a value.
		got, err = completer.CompleteChecked("request fleet command device run ")
		require.NoError(t, err)
		assert.Equal(t, []string{"device-name", "show"}, suggestedTexts(got))
		assert.Equal(t, "request fleet command device run", lastReq.TypedPath)

		// Implicit selector (`peer r1 `): offers `reset`.
		got, err = completer.CompleteChecked("request peer r1 ")
		require.NoError(t, err)
		assert.Equal(t, []string{"reset"}, suggestedTexts(got))

		// Rejected path (`request fleet divergence name edge-01 list `) offers nothing.
		got, err = completer.CompleteChecked("request fleet divergence name edge-01 list ")
		require.NoError(t, err)
		assert.Empty(t, got)

		// Explain resolves through a path value.
		desc, ok := completer.Explain("request fleet command device edge-01 run")
		assert.True(t, ok)
		assert.Equal(t, "Run one command on the device.", desc)
	})

	t.Run("definitionless nodes read argDefSource", func(t *testing.T) {
		tree := &Node{Children: map[string]*Node{
			"request": {Children: map[string]*Node{
				"fleet": {Children: map[string]*Node{
					"divergence": {Children: map[string]*Node{
						"name": {Children: map[string]*Node{
							"revert": {completionCommand: true},
						}},
					}},
				}},
			}},
		}}
		got, err := NewTreeCompleter(tree).CompleteChecked("request fleet divergence name edge-01 ")
		require.NoError(t, err)
		assert.Equal(t, []string{"revert"}, suggestedTexts(got))
	})

	t.Run("PathValueHints merges with child words until value typed", func(t *testing.T) {
		var pvReq HintRequest
		tree := &Node{Children: map[string]*Node{
			"request": {Children: map[string]*Node{
				"fleet": {Children: map[string]*Node{
					"command": {Children: map[string]*Node{
						"device": {
							PathValueHints: func(req HintRequest) ([]Suggestion, error) {
								pvReq = req
								return []Suggestion{
									{Text: "edge-01", Description: "Edge 1", Type: SuggestionValue},
									{Text: "edge-02", Description: "Edge 2", Type: SuggestionValue},
								}, nil
							},
							Children: map[string]*Node{
								"run": {WireMethod: "m:run", ArgDefs: []ArgDef{deviceDef}},
							},
						},
					}},
				}},
			}},
		}}
		completer := NewTreeCompleter(tree)
		got, err := completer.CompleteChecked("request fleet command device ")
		require.NoError(t, err)
		assert.Equal(t, []string{"edge-01", "edge-02", "run"}, suggestedTexts(got))

		got, err = completer.CompleteChecked("request fleet command device ed")
		require.NoError(t, err)
		assert.Equal(t, []string{"edge-01", "edge-02"}, suggestedTexts(got))
		assert.Equal(t, "request fleet command device", pvReq.TypedPath)
		assert.Equal(t, "ed", pvReq.Partial)

		// After value is typed, children (`run`) are offered rather than PathValueHints.
		got, err = completer.CompleteChecked("request fleet command device edge-01 ")
		require.NoError(t, err)
		assert.Equal(t, []string{"run"}, suggestedTexts(got))
	})

	t.Run("CommandLineAndOnRequest", func(t *testing.T) {
		pvCalls := 0
		argCalls := 0
		var lastArgReq HintRequest
		argSuggestions := []Suggestion{{Text: "eth0", Type: SuggestionValue}}
		tree := &Node{Children: map[string]*Node{
			"request": {Name: "request", Children: map[string]*Node{
				"fleet": {Name: "fleet", Children: map[string]*Node{
					"command": {Name: "command", Children: map[string]*Node{
						"device": {
							Name:              "device",
							CompleteOnRequest: true,
							PathValueHints: func(req HintRequest) ([]Suggestion, error) {
								pvCalls++
								return []Suggestion{
									{Text: "edge-01", Type: SuggestionValue},
									{Text: "edge 01", Type: SuggestionValue},
								}, nil
							},
							Children: map[string]*Node{
								"run": {
									WireMethod:          "m:run",
									ShortHelp:           "Run command",
									Description:         "Run a command on the target device.",
									ArgDefs:             []ArgDef{deviceDef, cmdDef},
									CompleteOnRequest:   true,
									ArgumentCommandLine: true,
									ArgumentHints: func(req HintRequest) ([]Suggestion, error) {
										argCalls++
										lastArgReq = req
										return argSuggestions, nil
									},
									Children: map[string]*Node{
										"static-leak": {Name: "static-leak"},
									},
								},
							},
						},
					}},
				}},
			}},
		}}
		completer := NewTreeCompleter(tree)

		// Typing on CompleteOnRequest nodes returns Pending with 0 producer calls.
		ans, err := completer.CompleteTypingAnswer("request fleet command device ed")
		require.NoError(t, err)
		assert.True(t, ans.Pending)
		assert.Empty(t, ans.Suggestions)
		assert.Equal(t, 0, pvCalls)

		// Quoted path value tail and InsertText on checked request.
		ans, err = completer.CompleteCheckedAnswer(`request fleet command device "edge `)
		require.NoError(t, err)
		assert.False(t, ans.Pending)
		assert.Equal(t, 1, pvCalls)
		assert.Equal(t, len(`"edge `), ans.TailBytes)
		require.Len(t, ans.Suggestions, 1)
		assert.Equal(t, `"edge 01"`, ans.Suggestions[0].InsertText)
		pvLine := `request fleet command device ` + ans.Suggestions[0].InsertText
		pvTokens, pvPipe, pvQuoteOpen, err := ScanInvocation(pvLine)
		require.NoError(t, err)
		assert.Equal(t, -1, pvPipe)
		assert.False(t, pvQuoteOpen)
		assert.Equal(t, []string{"request", "fleet", "command", "device", "edge 01"}, pvTokens)

		// Inner word & tail offsets: unquoted outer, quoted outer, inner quotes, inner pipes.
		for _, tc := range []struct {
			name             string
			input            string
			candidates       []string
			wantMatched      []string
			wantOuterPartial string
			wantTail         int
		}{
			{
				name:             "unquoted_outer",
				input:            "request fleet command device edge-01 run show int",
				candidates:       []string{"interface", "zzz"},
				wantMatched:      []string{"interface"},
				wantOuterPartial: "int",
				wantTail:         len("int"),
			},
			{
				name:             "quoted_outer",
				input:            `request fleet command device edge-01 run "show int`,
				candidates:       []string{"interface", "zzz"},
				wantMatched:      []string{"interface"},
				wantOuterPartial: "show int",
				wantTail:         len("int"),
			},
			{
				name:             "inner_quote",
				input:            `request fleet command device edge-01 run "show \"a`,
				candidates:       []string{"alpha", "zzz"},
				wantMatched:      []string{"alpha"},
				wantOuterPartial: `show "a`,
				wantTail:         len(`\"a`),
			},
			{
				name:             "inner_pipe_word",
				input:            `request fleet command device edge-01 run "show peer | gr`,
				candidates:       []string{"grep", "zzz"},
				wantMatched:      []string{"grep"},
				wantOuterPartial: "show peer | gr",
				wantTail:         len("gr"),
			},
			{
				name:             "inner_pipe_trailing_space",
				input:            `request fleet command device edge-01 run "show peer | `,
				candidates:       []string{"grep", "count"},
				wantMatched:      []string{"grep", "count"},
				wantOuterPartial: "show peer | ",
				wantTail:         0,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				argSuggestions = make([]Suggestion, len(tc.candidates))
				for i, c := range tc.candidates {
					argSuggestions[i] = Suggestion{Text: c, Type: SuggestionValue}
				}
				argCallsBefore := argCalls
				typing, tErr := completer.CompleteTypingAnswer(tc.input)
				require.NoError(t, tErr)
				assert.True(t, typing.Pending)
				assert.Equal(t, argCallsBefore, argCalls)

				checked, cErr := completer.CompleteCheckedAnswer(tc.input)
				require.NoError(t, cErr)
				assert.False(t, checked.Pending)
				assert.Equal(t, argCallsBefore+1, argCalls)
				assert.Equal(t, tc.wantOuterPartial, lastArgReq.Partial)
				assert.Equal(t, tc.wantTail, checked.TailBytes)
				assert.Equal(t, tc.wantMatched, suggestedTexts(checked.Suggestions))
			})
		}

		// All 5 CommandLineInsertText rows in unquoted and quoted outer columns.
		for _, row := range []struct {
			cand       string
			unquotedIn string
			quotedIn   string
		}{
			{cand: `eth0`, unquotedIn: `eth0`, quotedIn: `eth0`},
			{cand: `a b`, unquotedIn: `"\"a b\""`, quotedIn: `\"a b\"`},
			{cand: `a"b`, unquotedIn: `"\"a\\\"b\""`, quotedIn: `\"a\\\"b\"`},
			{cand: `a\b`, unquotedIn: `"\"a\\\\b\""`, quotedIn: `\"a\\\\b\"`},
			{cand: `a|b`, unquotedIn: `"\"a|b\""`, quotedIn: `\"a|b\"`},
		} {
			assert.Equal(t, row.unquotedIn, CommandLineInsertText(row.cand, false), "unquoted %q", row.cand)
			assert.Equal(t, row.quotedIn, CommandLineInsertText(row.cand, true), "quoted %q", row.cand)

			unquotedLine := "show interface " + CommandLineInsertText(row.cand, false)
			outerTokens, _, _, uErr := ScanInvocation(unquotedLine)
			require.NoError(t, uErr)
			innerTokens, _, _, iErr := ScanInvocation(outerTokens[len(outerTokens)-1])
			require.NoError(t, iErr)
			// Only one word sits inside the outer argument token.
			require.Len(t, innerTokens, 1)
			assert.Equal(t, row.cand, innerTokens[0], "unquoted grammar round-trip %q", row.cand)

			quotedLine := `"show interface ` + CommandLineInsertText(row.cand, true) + `"`
			qOuterTokens, _, _, qErr := ScanInvocation(quotedLine)
			require.NoError(t, qErr)
			require.Len(t, qOuterTokens, 1)
			qInnerTokens, _, _, qiErr := ScanInvocation(qOuterTokens[0])
			require.NoError(t, qiErr)
			require.Len(t, qInnerTokens, 3)
			assert.Equal(t, row.cand, qInnerTokens[2], "quoted grammar round-trip %q", row.cand)
		}

		// After-closing-quote no-op and static keyword leakage suppression.
		callsBeforeClosed := argCalls
		closedAns, err := completer.CompleteCheckedAnswer(`request fleet command device edge-01 run "show"`)
		require.NoError(t, err)
		assert.False(t, closedAns.Pending)
		assert.Empty(t, closedAns.Suggestions)
		assert.Equal(t, callsBeforeClosed, argCalls)

		argSuggestions = []Suggestion{{Text: "status", Type: SuggestionValue}}
		unquotedAns, err := completer.CompleteCheckedAnswer("request fleet command device edge-01 run s")
		require.NoError(t, err)
		assert.Equal(t, []string{"status"}, suggestedTexts(unquotedAns.Suggestions))

		// Explain returns none once an inner word is typed, and describes before inner text.
		desc, ok := completer.Explain("request fleet command device edge-01 run")
		assert.True(t, ok)
		assert.Contains(t, desc, "Run a command")
		desc, ok = completer.Explain("request fleet command device edge-01 run sh")
		assert.False(t, ok)
		assert.Empty(t, desc)

		// GhostTextFromAnswer: single-candidate prefix vs escaping suppression, and multi-candidate suppression.
		assert.Equal(t, "erfaces", GhostTextFromAnswer("show int", CompletionAnswer{
			TailBytes:   3,
			Suggestions: []Suggestion{{Text: "interfaces", InsertText: "interfaces"}},
		}))
		assert.Equal(t, "", GhostTextFromAnswer("show a", CompletionAnswer{
			TailBytes:   1,
			Suggestions: []Suggestion{{Text: "a b", InsertText: `"a b"`}},
		}))
		assert.Equal(t, "ow-", GhostTextFromAnswer("sh", CompletionAnswer{
			TailBytes: 2,
			Suggestions: []Suggestion{
				{Text: "show-bgp", InsertText: "show-bgp"},
				{Text: "show-interface", InsertText: "show-interface"},
			},
		}))
		assert.Equal(t, "", GhostTextFromAnswer("a", CompletionAnswer{
			TailBytes: 1,
			Suggestions: []Suggestion{
				{Text: "a b", InsertText: `"a b"`},
				{Text: "a c", InsertText: `"a c"`},
			},
		}))
	})
}

func TestHiddenChildDoesNotBindAsPathValue(t *testing.T) {
	selectorDef := mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true}))
	tree := &Node{Children: map[string]*Node{
		"request": {Children: map[string]*Node{
			"bgp": {Children: map[string]*Node{
				"rib": {Children: map[string]*Node{
					"retain-routes":  {WireMethod: "ze-bgp:rib-retain-routes", ShortHelp: "Retain peer routes", ArgDefs: []ArgDef{selectorDef}},
					"release-routes": {WireMethod: "ze-bgp:rib-release-routes", ShortHelp: "Release peer routes", ArgDefs: []ArgDef{selectorDef}},
					"source": {
						Name:   "source",
						Hidden: true,
						Children: map[string]*Node{
							"retain-routes":  {WireMethod: "ze-bgp:rib-source-retain-routes", Hidden: true},
							"release-routes": {WireMethod: "ze-bgp:rib-source-release-routes", Hidden: true},
						},
					},
				}},
			}},
		}},
	}}
	completer := NewTreeCompleter(tree)

	got, err := completer.CompleteChecked("request bgp rib source ")
	require.NoError(t, err)
	assert.Empty(t, got, "concealed child word must not bind as a path value for visible siblings")

	desc, ok := completer.Explain("request bgp rib source retain-routes")
	assert.False(t, ok)
	assert.Empty(t, desc)

	control, err := completer.CompleteChecked("request bgp rib peer-1 ")
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"release-routes", "retain-routes"}, suggestedTexts(control))
}
