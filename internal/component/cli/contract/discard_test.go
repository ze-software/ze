// Design: docs/guide/config-editor.md -- the forms of discard, and the force that confirms one
// Related: discard.go -- ParseDiscard

package contract

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseDiscard parses each form, with and without force, and the forms that
// lack a word or have one too many.
//
// VALIDATES: AC-44, AC-47: each form is what it says, Words writes it back, and a
// refusal names what to type. Force after a path is part of the path.
// PREVENTS: a mistyped discard that drops everything.
func TestParseDiscard(t *testing.T) {
	for line, want := range map[string]DiscardRequest{
		"all":                         {},
		"interface dummy moved":       {Path: []string{"interface", "dummy", "moved"}},
		"interface dummy force":       {Path: []string{"interface", "dummy", "force"}},
		"session marie@ssh%2026":      {Session: "marie@ssh%2026"},
		"saved all":                   {Saved: true},
		"force all":                   {Force: true},
		"force interface dummy moved": {Path: []string{"interface", "dummy", "moved"}, Force: true},
		"force session marie@ssh%1":   {Session: "marie@ssh%1", Force: true},
		"force saved all":             {Saved: true, Force: true},
	} {
		t.Run(line, func(t *testing.T) {
			request, err := ParseDiscard(strings.Fields(line))
			require.NoError(t, err)
			assert.Equal(t, want, request)
			assert.Equal(t, strings.Fields(line), request.Words())
			confirmed, err := ParseDiscard(request.Forced().Words())
			require.NoError(t, err)
			assert.Equal(t, request.Forced(), confirmed)
		})
	}

	for line, want := range map[string][]string{
		"":                {"discard needs a target", "discard all", "discard <path>", "\nfix: discard all"},
		"force":           {"discard force needs what to discard", "\nfix: discard force all"},
		"all bgp":         {"discard all takes no further word", "\nfix: discard all"},
		"force all bgp":   {"discard force all takes no further word", "\nfix: discard force all"},
		"saved":           {"discard saved takes only the word all", "\nfix: discard saved all"},
		"saved all bgp":   {"discard saved takes only the word all"},
		"session":         {"usage: discard session <session-id>", "\nfix: show sessions"},
		"session one two": {"usage: discard session <session-id>"},
	} {
		t.Run("refuses "+line, func(t *testing.T) {
			_, err := ParseDiscard(strings.Fields(line))
			require.Error(t, err)
			for _, text := range want {
				assert.Contains(t, err.Error(), text)
			}
		})
	}
	_, err := ParseDiscard([]string{"session", ""})
	require.Error(t, err, "an empty id is no discard of everything")
}
