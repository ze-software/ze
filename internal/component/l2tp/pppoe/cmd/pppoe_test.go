// Design: docs/architecture/l2tp/bng-5-pppoe.md -- PPPoE display pipe narrowing tests
// Related: pppoe.go -- PPPoE show command registration and handlers

package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	_ "github.com/ze-software/ze/internal/component/l2tp/pppoe/cmd/yang"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestClassKDisplayCommandsLimitByKey proves `show pppoe session` narrows by
// `| limit id <id>`, declares only `id` on its pipe filter without leaking onto
// sibling commands, and refuses bare, invalid, or retired path-selector calls.
//
// VALIDATES: Class K node #11 (`show pppoe session | limit id <id>`).
// PREVENTS: pipe filter leakage onto sibling PPPoE commands, missing `limit`
// key registration, or silent acceptance of retired `show pppoe session id <id>`.
func TestClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowPPPoESession)
	require.Len(t, filters, 1)
	require.Equal(t, pipeOpLimit, filters[0].Name)
	require.Equal(t, command.ArgText, filters[0].Argument)
	require.Equal(t, []string{limitKeyID}, filters[0].Keys)

	for _, sibling := range []string{
		"show pppoe",
		"show pppoe sessions",
		"show pppoe statistics",
		"show pppoe interfaces",
	} {
		require.Empty(t, command.PipeFiltersForCommand(sibling), "unexpected pipe filter on %s", sibling)
	}

	t.Run("YANG command tree removes retired id container", func(t *testing.T) {
		schema, err := configyang.DefaultLoader()
		require.NoError(t, err)
		tree := configyang.BuildCommandTree(schema)
		node := command.FindNode(tree, []string{"show", "pppoe", "session"})
		require.NotNil(t, node)
		require.Equal(t, "ze-l2tp:pppoe-session", node.WireMethod)
		require.Empty(t, node.ArgDefs)
		require.Nil(t, command.FindNode(tree, []string{"show", "pppoe", "session", "id"}))
	})

	sub := pppoe.NewSubsystem(pppoe.Parameters{})
	pppoe.PublishService(sub)
	t.Cleanup(func() { pppoe.PublishService(nil) })

	t.Run("bare call refuses naming limit id fix", func(t *testing.T) {
		resp, err := handleSession(nil, commandtest.Args())
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "fix: "+fixShowPPPoESession)
	})

	t.Run("retired positional path selector is refused", func(t *testing.T) {
		resp, err := handleSession(nil, commandtest.Args("id", "42"))
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "fix: "+fixShowPPPoESession)
	})

	t.Run("limit id reaches lookup and reports unknown sid", func(t *testing.T) {
		validated := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, "42"}},
		})
		resp, err := handleSession(nil, validated)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "no session with sid=42")
		require.Contains(t, resp.Error, "fix: show pppoe sessions")
	})

	t.Run("reserved zero and malformed IDs refuse with operator error", func(t *testing.T) {
		for _, bad := range []string{"0", "abc", "70000"} {
			validated := commandtest.Args().WithPipeOperations([]command.PipeOperation{
				{Name: pipeOpLimit, Args: []string{limitKeyID, bad}},
			})
			resp, err := handleSession(nil, validated)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, "fix: "+fixShowPPPoESession)
		}
	})

	t.Run("multiple limit id values are refused", func(t *testing.T) {
		validated := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, "1"}},
			{Name: pipeOpLimit, Args: []string{limitKeyID, "2"}},
		})
		resp, err := handleSession(nil, validated)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "multiple session IDs")
	})
}
