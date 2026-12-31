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
	selectorDef := mustArgDef(NewStringArg("selector", nil, nil, ArgOptions{Mandatory: true}))

	withArgDefSource(t, func(path string) ([]ArgDef, error) {
		switch path {
		case "request fleet divergence name revert":
			return []ArgDef{nameDef}, nil
		case "request fleet command device run":
			return []ArgDef{deviceDef}, nil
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

	t.Run("PathValueHints replaces child words until value typed", func(t *testing.T) {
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
		got, err := completer.CompleteChecked("request fleet command device ed")
		require.NoError(t, err)
		assert.Equal(t, []string{"edge-01", "edge-02"}, suggestedTexts(got))
		assert.Equal(t, "request fleet command device", pvReq.TypedPath)
		assert.Equal(t, "ed", pvReq.Partial)

		// After value is typed, children (`run`) are offered rather than PathValueHints.
		got, err = completer.CompleteChecked("request fleet command device edge-01 ")
		require.NoError(t, err)
		assert.Equal(t, []string{"run"}, suggestedTexts(got))
	})
}
