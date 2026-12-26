package dispatch

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
)

// withModelChoiceGroup makes the model declare, for path, one `ze:modifier
// "choice"` group named group whose one leaf is leaf, and answer every other
// path as before: the way ze-policy-cmd.yang declares the direction group of
// show policy chain, whose enum words are typed bare. Not safe for parallel
// tests: the model source is process-wide.
func withModelChoiceGroup(t *testing.T, path, group string, leaf *command.ArgDef) {
	t.Helper()
	node := &command.Node{Children: map[string]*command.Node{
		group: {Name: group, Modifier: command.ModifierChoice, ArgDefs: []command.ArgDef{*leaf}},
	}}
	claims := command.ModifierClaimsOf(node)
	var replaced command.ModifierClaimSource
	replaced = command.ReplaceModifierClaimSourceForTest(func(asked string) (command.ModifierClaims, error) {
		if asked == path {
			return claims, nil
		}
		if replaced == nil {
			return command.ModifierClaims{}, nil
		}
		return replaced(asked)
	})
	t.Cleanup(func() { command.ReplaceModifierClaimSourceForTest(replaced) })
}

// TestDispatchBindsChoiceGroupLeafOfABuiltin dispatches a builtin whose only
// grammar is a choice group, as show policy chain is: no leaf of its own, and
// the direction group whose words import and export are typed bare.
//
// VALIDATES: the choice word typed after the command reaches the handler as
// the value of the group's leaf (ValidatedArgs.Value), because the builtin
// route validates through command.ValidateCommandArgs, which binds the
// command's modifier groups beside its own leaves; a choice given twice is
// refused before the handler runs.
// PREVENTS: a builtin route binding only the command's own leaves, so
// `show policy chain export` reaches its handler with no direction and shows
// both halves of the chain.
func TestDispatchBindsChoiceGroupLeafOfABuiltin(t *testing.T) {
	const path = "show policy chain"
	directionLeaf := commandtest.Must(command.NewEnumArg("direction", []string{"import", "export"}, command.ArgOptions{}))
	withModelChoiceGroup(t, path, "direction", &directionLeaf)

	d := NewDispatcher()
	calls := 0
	var direction string
	var directionFound bool
	if err := d.Register(path, func(_ *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
		calls++
		direction, directionFound = validated.Value("direction")
		return &plugin.Response{Status: plugin.StatusDone}, nil
	}, "Show the effective filter chain for peers."); err != nil {
		t.Fatal(err)
	}

	resp, err := d.Dispatch(&CommandContext{}, "show policy chain export")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	require.Equal(t, 1, calls, "the handler runs once")
	require.True(t, directionFound, "the choice word binds the group's leaf")
	assert.Equal(t, "export", direction)

	resp, err = d.Dispatch(&CommandContext{}, "show policy chain")
	require.NoError(t, err)
	assert.Equal(t, plugin.StatusDone, resp.Status)
	require.Equal(t, 2, calls)
	assert.False(t, directionFound, "no choice word typed binds no direction")

	resp, err = d.Dispatch(&CommandContext{}, "show policy chain import export")
	require.Error(t, err, "a choice group given twice is refused")
	if resp != nil {
		assert.Equal(t, plugin.StatusError, resp.Status)
	}
	assert.Equal(t, 2, calls, "the handler must not run on a refused line")
}
