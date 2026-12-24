// Design: docs/architecture/api/commands.md -- the instance form of a command
// Related: instance_line.go -- the grammar and the declarations
// Related: instance_completion.go -- completion after the instance

package command

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// errInstanceNamesRefused is the refusal of a session that cannot list the
// instances.
var errInstanceNamesRefused = errors.New("not permitted")

// VALIDATES: the instance leaves the line only when a word follows the name, the
// words of the form are read in any letters, and the chain is kept as typed.
// PREVENTS: `show network instance red`, a command of its own, read as an
// instance form with no command.
//
// MUTATION: compare with `<` in place of `<=` in SplitInstance, or answer false for
// a quoted head in mayNameInstance. Hand false to scanInvocation in BareLine: the
// chain is written twice, and `|limit` and `|count` are read as words of the
// command. Remove its quoteAt check: the unfinished quote is closed.
func TestBareLineTakesTheInstanceOut(t *testing.T) {
	for input, want := range map[string][2]string{
		"show network instance |limit name red":           {"show network instance |limit name red", ""},
		"show network instance red |count":                {"show network instance red |count", ""},
		"show network instance red rib | count":           {"show rib | count", "red"},
		"show network instance red rib|count":             {"show rib |count", "red"},
		"show network instance red rib | count | json":    {"show rib | count | json", "red"},
		`show network instance red rib "a|b" | match "c"`: {`show rib "a|b" | match "c"`, "red"},
		`show network instance red rib | match "c|d"`:     {`show rib | match "c|d"`, "red"},
		`show network instance red rib "a`:                {`show network instance red rib "a`, ""},
		"show network instance red rib":                   {"show rib", "red"},
		"show Network INSTANCE red rib rpf":               {"show rib rpf", "red"},
		"show  network   instance red rib | limit a b":    {"show rib | limit a b", "red"},
		`show "network" instance red rib`:                 {"show rib", "red"},
		"show network instance red":                       {"show network instance red", ""},
		"show network instance red | json":                {"show network instance red | json", ""},
		"show network":                                    {"show network", ""},
		"show rib":                                        {"show rib", ""},
		"show networks instance red rib":                  {"show networks instance red rib", ""},
	} {
		bare, instance := BareLine(input)
		assert.Equal(t, want, [2]string{bare, instance}, input)
	}
}

// VALIDATES: InstanceLine puts back what BareLine took out, with the chain, and
// keeps a value of more than one word one word.
// PREVENTS: a surface that judges the bare command and then runs it in place of
// the instance form.
//
// MUTATION: answer `bare` for every instance in InstanceLine, or read its words
// with ScanInvocation, which writes the chain twice.
func TestInstanceLineUndoesBareLine(t *testing.T) {
	for input, want := range map[string]string{
		`show network instance red rib "a|b" | match "c|d"`: `show network instance red rib "a|b" | match "c|d"`,
		"show Network INSTANCE red rib | limit a b":         "show network instance red rib | limit a b",
		`show network instance red rib name "a b"`:          `show network instance red rib name "a b"`,
		"show rib | count": "show rib | count",
	} {
		bare, instance := BareLine(input)
		line, err := InstanceLine(bare, instance)
		require.NoError(t, err, input)
		assert.Equal(t, want, line, input)
	}
}

// VALIDATES: each formatter reads the declarations of the bare command, runs the
// chain once, and answers the line of the instance form for the caller to
// dispatch: the one of an exec request, of a stream and of a session.
// PREVENTS: the `| limit` a command declares refused, or a chain run twice, when
// the command is typed for an instance.
//
// MUTATION: hand false to scanInvocation in BareLine (the words after the pipe
// become words of the command), or answer `bare` in commandInInstanceOf (the line
// to dispatch loses the instance).
func TestFormattersReadTheInstanceForm(t *testing.T) {
	const (
		bare = "show testrib"
		red  = "show network instance red testrib"
		rows = `[{"name":"a"},{"name":"b"}]`
	)
	t.Cleanup(EmptyPipeFiltersForTest())
	RegisterPipeFilters([]string{bare}, PipeFilter{
		Name: pipeNameLimit, Argument: ArgText,
		Keys: []string{"name"}, KeyKinds: map[string]string{"name": ValueKindName},
	})

	for name, run := range map[string]func(string) (string, string, string){
		"exec": func(line string) (string, string, string) {
			dispatched, format, refusal := ProcessPipesDefaultFormatChecked(line+" | limit name a | count", "")
			require.Empty(t, refusal, line)
			return dispatched, format(rows), ""
		},
		"session": func(line string) (string, string, string) {
			dispatched, format, refusal := ProcessPipesDefaultFormatResult(line+" | limit name a | count", "json")
			require.Empty(t, refusal, line)
			answer, failure := format(rows)
			return dispatched, answer, failure
		},
		"stream": func(line string) (string, string, string) {
			dispatched, format, flags, refusal := ProcessRemoteStreamPipes(line+" | limit name a | match b", "json")
			require.Empty(t, refusal, line)
			assert.Equal(t, []PipeOperation{{Name: pipeNameLimit, Args: []string{"name", "a"}}}, flags.Declared, line)
			return dispatched, format(`{"name":"b"}`), ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			bareDispatched, bareAnswer, bareFailure := run(bare)
			dispatched, answer, failure := run(red)
			assert.Equal(t, bare, bareDispatched)
			assert.Equal(t, red, dispatched)
			assert.NotEmpty(t, bareAnswer)
			assert.Equal(t, bareAnswer, answer)
			assert.Empty(t, bareFailure)
			assert.Empty(t, failure)
		})
	}
}

// VALIDATES: spec-vrf-4a AC-14: the help of a line of the instance form is the
// help of its bare command, and a line with no command after the name keeps the
// help of `show network instance`.
// PREVENTS: a `?` that explains the instance container for every command typed in
// an instance.
//
// MUTATION: remove the SplitInstance call of TreeCompleter.Explain.
func TestExplainInstanceForm(t *testing.T) {
	completer := NewTreeCompleter(&Node{Children: map[string]*Node{
		"show": {Children: map[string]*Node{
			"testrib": {WireMethod: "t:rib", Description: "The test table."},
			"network": {Children: map[string]*Node{
				"instance": {WireMethod: "t:instance", Description: "The network instances."},
			}},
		}},
	}})
	for input, want := range map[string]string{
		"show testrib":                              "The test table.",
		"show network instance red testrib":         "The test table.",
		"show network instance red testrib | count": "The test table.",
		"show network instance":                     "The network instances.",
	} {
		help, found := completer.Explain(input)
		assert.True(t, found, input)
		assert.Equal(t, want, help, input)
	}
}

func suggestedTexts(suggestions []Suggestion) []string {
	texts := make([]string, 0, len(suggestions))
	for _, suggestion := range suggestions {
		texts = append(texts, suggestion.Text)
	}
	return texts
}

// VALIDATES: spec-vrf-4a AC-14: completion offers the words of the form and the
// names of the instances, and after the name only the commands that answer in an
// instance. The live values of an argument are asked for that instance.
// PREVENTS: a word offered after red that the dispatcher then refuses.
//
// MUTATION: append without the answersInInstanceUnder check in completeInInstance,
// remove the instanceCandidates call of CompleteChecked (`set` then has
// no form), or call ArgumentHints for an instance in completeWords.
func TestCompletionAfterInstance(t *testing.T) {
	t.Cleanup(EmptyInstanceCommandsForTest())
	// The tree has no `clear testgone`, so `clear` leads nowhere in an instance.
	RegisterInstanceCommand("show testrib", "show testrib rpf", "set testproto", "clear testgone")
	tree := &Node{Children: map[string]*Node{
		"set": {Children: map[string]*Node{"testproto": {WireMethod: "t:set"}}},
		"show": {Children: map[string]*Node{
			"network": {Children: map[string]*Node{"instance": {
				WireMethod: "t:instance",
				ArgumentHints: func([]string, string) ([]Suggestion, error) {
					return []Suggestion{{Text: "blue", Type: SuggestionValue}, {Text: "red", Type: SuggestionValue}}, nil
				},
			}}},
			"testrib": {WireMethod: "t:rib", Children: map[string]*Node{
				"rpf": {
					WireMethod: "t:rpf",
					ArgumentHints: func([]string, string) ([]Suggestion, error) {
						return []Suggestion{{Text: "of-default", Type: SuggestionValue}}, nil
					},
					InstanceArgumentHints: func(instance string, _ []string, _ string) ([]Suggestion, error) {
						return []Suggestion{{Text: "of-" + instance, Type: SuggestionValue}}, nil
					},
				},
				"nexthop": {WireMethod: "t:nexthop"},
			}},
			"version": {WireMethod: "t:version"},
		}},
		"clear": {Children: map[string]*Node{"version": {WireMethod: "t:clear"}}},
	}}
	completer := NewTreeCompleter(tree)
	for input, want := range map[string][]string{
		"show net":                               {"network"},
		"show network ":                          {"instance"},
		"show network instance ":                 {"blue", "red"},
		"show network instance r":                {"red"},
		"show network instance red ":             {"testrib"},
		"show network instance red v":            {},
		"show network instance red testrib ":     {"rpf"},
		"show network instance red testrib rpf ": {"of-red"},
		"clear net":                              {},
		"clear network instance ":                {},
		"set net":                                {"network"},
		"set network instance ":                  {"blue", "red"},
		"set network instance r":                 {"red"},
	} {
		suggestions, err := completer.CompleteChecked(input)
		require.NoError(t, err, input)
		assert.ElementsMatch(t, want, suggestedTexts(suggestions), input)
	}
}

// VALIDATES: the names of the instances come from the query of the session alone:
// a tree with no query offers none, and a refused query is an error with no name.
// PREVENTS: the names this process knows offered to a user who has no right to
// list the instances.
//
// MUTATION: in instanceNames, answer NetworkInstances in place of the query, or
// drop the error of ArgumentHints.
func TestInstanceNamesComeFromTheSessionQuery(t *testing.T) {
	t.Cleanup(EmptyInstanceCommandsForTest())
	t.Cleanup(ReplaceNetworkInstancesForTest(func() []NetworkInstance {
		return []NetworkInstance{{Name: "red", TableID: 1001}}
	}))
	RegisterInstanceCommand("set testproto")
	list := &Node{WireMethod: "t:instance"}
	completer := NewTreeCompleter(&Node{Children: map[string]*Node{
		"set":  {Children: map[string]*Node{"testproto": {WireMethod: "t:set"}}},
		"show": {Children: map[string]*Node{"network": {Children: map[string]*Node{"instance": list}}}},
	}})
	for _, line := range []string{"show network instance ", "set network instance "} {
		list.ArgumentHints = nil
		suggestions, err := completer.CompleteChecked(line)
		require.NoError(t, err, line)
		assert.Empty(t, suggestions, line)

		list.ArgumentHints = func([]string, string) ([]Suggestion, error) { return nil, errInstanceNamesRefused }
		suggestions, err = completer.CompleteChecked(line)
		require.ErrorIs(t, err, errInstanceNamesRefused, line)
		assert.Empty(t, suggestions, line)
	}
}

// VALIDATES: `| limit protocol` offers, on a line of the instance form, only the
// protocols whose provider answers in an instance, and each one on the bare line.
// PREVENTS: a protocol offered by Tab that Enter then refuses.
//
// MUTATION: answer `operations` in place of the stageInInstance call in
// CompleteChecked.
func TestLimitProtocolAfterInstanceOffersWhatAnswers(t *testing.T) {
	setUpMergedProviders(t)
	t.Cleanup(EmptyInstanceCommandsForTest())
	RegisterInstanceCommand(testProviderCommand, "show ospf rib")
	completer := NewTreeCompleter(&Node{Children: map[string]*Node{"show": {Children: map[string]*Node{"rib": {WireMethod: "t:rib"}}}}})

	var provided []string
	for _, protocol := range testProviderProtocols {
		if !providerOutsideInstance(testProviderCommand, protocol) {
			provided = append(provided, protocol)
		}
	}
	require.Contains(t, provided, "ospf")
	require.NotContains(t, provided, "bgp")
	require.NotContains(t, provided, "bmp")
	assert.Equal(t, testProviderProtocols, providerTabTexts(t, completer, "show rib | limit protocol "))
	assert.Equal(t, provided, providerTabTexts(t, completer, "show network instance red rib | limit protocol "))
	assert.Equal(t, providerTabTexts(t, completer, "show rib | limit "),
		providerTabTexts(t, completer, "show network instance red rib | limit "))
}
