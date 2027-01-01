// Design: docs/architecture/cli/command-completion.md -- interactive Tab completion
package cli

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

// VALIDATES: a config line completes as if no `run` line had been completed before it.
// PREVENTS: the length of a device name completed on a `run` line cutting letters off
// every config line completed after it.
//
// MUTATION: drop the reset of completionTail from updateCompletionsWith: the config
// line loses the letters before the word Tab completes.
func TestConfigLineAfterDeviceCompletion(t *testing.T) {
	tree := &command.Node{Children: map[string]*command.Node{
		"request": {Name: "request", Children: map[string]*command.Node{
			"device": {
				Name:              "device",
				CompleteOnRequest: true,
				PathValueHints: func(command.HintRequest) ([]command.Suggestion, error) {
					return []command.Suggestion{
						{Text: "edge-01", Type: command.SuggestionValue},
						{Text: "edge-02", Type: command.SuggestionValue},
					}, nil
				},
				Children: map[string]*command.Node{"run": {Name: "run"}},
			},
		}},
	}}
	press := func(m Model, key tea.Key) Model {
		next, _ := m.Update(tea.KeyPressMsg(key))
		model, ok := next.(Model)
		require.True(t, ok)
		return model
	}
	complete := func(m Model, line string) Model {
		m.SetInput(line)
		m.UpdateCompletions()
		return press(m, tea.Key{Code: tea.KeyTab})
	}

	fresh := newTestModel(t)
	fresh.SetCommandCompleter(NewCommandCompleter(tree))
	fresh.SetMode(ModeConfig)
	want := complete(*fresh, "set bgp router-i").InputValue()
	require.Contains(t, want, "set bgp router-id", "the config line does not complete, so the test shows nothing")

	used := newTestModel(t)
	used.SetCommandCompleter(NewCommandCompleter(tree))
	used.SetMode(ModeConfig)
	m := complete(*used, "run request device ed")
	require.Equal(t, "run request device edge-0", m.InputValue(), "the device name did not complete")
	require.Equal(t, want, complete(m, "set bgp router-i").InputValue())
}
