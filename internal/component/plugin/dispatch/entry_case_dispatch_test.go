// Design: docs/architecture/api/commands.md -- the line the dispatcher authorizes
// Related: command.go -- Dispatch, which matches a command's words whatever their case

package dispatch

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	plugin "github.com/ze-software/ze/internal/component/plugin"
)

// TestDenyEntryHoldsForEveryCaseTheDispatcherRuns asks whether a deny entry
// stops every spelling of a command's words that the dispatcher runs.
//
// Method: the real dispatcher and the real profile store. Each line is first
// dispatched under a profile that allows everything, which proves the dispatcher
// runs it, then under a prefix entry and under a regex entry on the command.
//
// VALIDATES: both entries refuse each line and the handler never runs.
// PREVENTS: `REQUEST peer 192.0.2.9 disable` passing the regex entry, and a line
// with a long s in `disable` passing the prefix entry.
// MUTATION: compile the pattern without (?i) in authz.compileEntryRegexp; the
// upper-case lines pass the regex entry.
func TestDenyEntryHoldsForEveryCaseTheDispatcherRuns(t *testing.T) {
	const operator = "scoped"
	dispatch := func(t *testing.T, line string, entries ...authz.Entry) (int, error) {
		t.Helper()
		ran := 0
		d := NewDispatcher()
		require.NoError(t, d.RegisterWithOptions("request peer disable", func(_ *CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
			ran++
			return &plugin.Response{Status: plugin.StatusDone}, nil
		}, "Act on one peer", RegisterOptions{RequiresSelector: true, ArgDefs: []command.ArgDef{
			commandtest.Must(command.NewStringArg(SelectorLeaf, nil, nil, command.ArgOptions{Mandatory: true, Anchor: "peer"})),
		}}))
		store := authz.NewStore()
		store.AddProfile(authz.Profile{Name: operator, Edit: authz.Section{Default: authz.Allow, Entries: entries}})
		store.AssignProfiles(operator, []string{operator})
		d.SetAuthorizer(authz.StoreAuthorizer{Store: store})
		_, err := d.Dispatch(&CommandContext{Username: operator}, line)
		return ran, err
	}
	for _, line := range []string{
		"request peer 192.0.2.9 disable",
		"REQUEST peer 192.0.2.9 disable",
		"request PEER 192.0.2.9 DISABLE",
		"request peer 192.0.2.9 di\u017fable",
	} {
		t.Run(line, func(t *testing.T) {
			ran, err := dispatch(t, line)
			require.NoError(t, err)
			require.Equal(t, 1, ran, "the dispatcher must run the line")

			for _, entry := range []authz.Entry{
				{Number: 10, Action: authz.Deny, Match: "request peer 192.0.2.9 disable"},
				{Number: 10, Action: authz.Deny, Match: "^request peer .+ disable( |$)", Regex: true},
			} {
				ran, err = dispatch(t, line, entry)
				require.ErrorIs(t, err, ErrUnauthorized, entry.Match)
				assert.Zero(t, ran, entry.Match)
			}
		})
	}
}
