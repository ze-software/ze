// Design: docs/architecture/l2tp/bng-5-pppoe.md -- PPPoE display pipe narrowing tests
// Related: pppoe.go -- PPPoE show command registration and handlers

package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/show/yang"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	_ "github.com/ze-software/ze/internal/component/l2tp/pppoe/cmd/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestPPPoEClassKDisplayCommandsLimitByKey proves `show pppoe session` narrows by
// `| limit id <id>`, declares only `id` on its pipe filter, typed by the
// pppoe-session-id kind, without leaking onto sibling commands. The bare
// listing is TestPPPoEBareSessionListsTable; the dispatcher's judgment of the
// words and values typed is pppoe_dispatch_test.go.
//
// VALIDATES: Class K node #11 (`show pppoe session | limit id <id>`).
// PREVENTS: pipe filter leakage onto sibling PPPoE commands, or a missing or
// untyped `limit` key registration.
func TestPPPoEClassKDisplayCommandsLimitByKey(t *testing.T) {
	filters := command.PipeFiltersForCommand(cmdShowPPPoESession)
	require.Len(t, filters, 1)
	require.Equal(t, pipeOpLimit, filters[0].Name)
	require.Equal(t, command.ArgText, filters[0].Argument)
	require.Equal(t, []string{limitKeyID}, filters[0].Keys)
	require.Equal(t, map[string]string{limitKeyID: valueKindSessionID}, filters[0].KeyKinds)

	rootFilters := command.PipeFiltersForCommand(cmdShowPPPoE)
	require.Len(t, rootFilters, 1)
	require.Equal(t, pipeOpStatistics, rootFilters[0].Name)
	require.Equal(t, command.ArgNone, rootFilters[0].Argument)

	for _, sibling := range []string{
		cmdShowPPPoEInterfaces,
	} {
		require.Empty(t, command.PipeFiltersForCommand(sibling), "unexpected pipe filter on %s", sibling)
	}

	t.Run("YANG command tree removes retired id, sessions and statistics containers", func(t *testing.T) {
		schema, err := configyang.DefaultLoader()
		require.NoError(t, err)
		tree := configyang.BuildCommandTree(schema)
		node := command.FindNode(tree, []string{"show", "pppoe", "session"})
		require.NotNil(t, node)
		require.Equal(t, "ze-l2tp:pppoe-session", node.WireMethod)
		require.Empty(t, node.ArgDefs)
		require.Nil(t, command.FindNode(tree, []string{"show", "pppoe", "session", "id"}))
		require.Nil(t, command.FindNode(tree, []string{"show", "pppoe", "sessions"}))
		require.Nil(t, command.FindNode(tree, []string{"show", "pppoe", "statistics"}))
	})

	sub := pppoe.NewSubsystem(pppoe.Parameters{})
	pppoe.PublishService(sub)
	t.Cleanup(func() { pppoe.PublishService(nil) })

	// The retired `show pppoe session id 42`, a reserved zero and a malformed
	// ID are judged by the dispatcher before handleSession runs:
	// pppoe_dispatch_test.go.
	t.Run("limit id reaches lookup and reports unknown sid", func(t *testing.T) {
		validated := commandtest.Args().WithPipeOperations([]command.PipeOperation{
			{Name: pipeOpLimit, Args: []string{limitKeyID, "42"}},
		})
		resp, err := handleSession(nil, validated)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusError, resp.Status)
		require.Contains(t, resp.Error, "no session with sid=42")
		require.True(t, strings.HasSuffix(resp.Error, "\nfix: "+cmdShowPPPoESession),
			"the unknown-sid fix names the bare session listing: %q", resp.Error)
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

	t.Run("show pppoe statistics pipe and named list envelopes", func(t *testing.T) {
		// `show pppoe statistics` runs the view as `show pppoe | statistics`
		// (TestPPPoEDispatcherRewritesShorthand), so the handler sees the pipe.
		statsArgs := commandtest.Args().WithPipeOperations([]command.PipeOperation{{Name: pipeOpStatistics}})
		statsResp, err := handleSummary(nil, statsArgs)
		require.NoError(t, err)
		require.Equal(t, plugin.StatusDone, statsResp.Status)
		statsRaw, err := json.Marshal(statsResp.Data)
		require.NoError(t, err)
		var stats map[string]any
		require.NoError(t, json.Unmarshal(statsRaw, &stats))
		require.Contains(t, stats, "sessions-active")
		require.Contains(t, stats, "interfaces")

		for _, tc := range []struct {
			key     string
			handler plugindispatch.Handler
		}{
			{key: "sessions", handler: handleSession},
			{key: "interfaces", handler: handleInterfaces},
		} {
			resp, callErr := tc.handler(nil, commandtest.Args())
			require.NoError(t, callErr)
			require.Equal(t, plugin.StatusDone, resp.Status)
			raw, marshalErr := json.Marshal(resp.Data)
			require.NoError(t, marshalErr)
			var env map[string]any
			require.NoError(t, json.Unmarshal(raw, &env))
			require.Contains(t, env, tc.key)
			_, isArray := env[tc.key].([]any)
			require.True(t, isArray, "%s envelope value must be a JSON array", tc.key)
		}
	})
}

// TestHandleSessionUnreadableIDIsOperatorError verifies an ID the dispatcher's
// pppoe-session-id check passed but parseSessionID refuses (a Ze defect)
// still reaches the operator with a why and a working fix.
//
// VALIDATES: the error is an *opererr.Error naming the value and the kind, and
// its fix is the bare `show pppoe session`, which never reaches the ID parser.
// PREVENTS: a plain fmt.Errorf that names the internal check and no fix.
func TestHandleSessionUnreadableIDIsOperatorError(t *testing.T) {
	sub := pppoe.NewSubsystem(pppoe.Parameters{})
	pppoe.PublishService(sub)
	t.Cleanup(func() { pppoe.PublishService(nil) })

	resp, err := handleSession(nil, commandtest.Args().WithPipeOperations([]command.PipeOperation{
		{Name: pipeOpLimit, Args: []string{limitKeyID, "abc"}},
	}))
	require.Nil(t, resp)
	require.Error(t, err)
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal, "the refusal is an operator error")
	require.Contains(t, refusal.Problem(), `"abc"`)
	require.Contains(t, refusal.Why(), valueKindSessionID)
	require.Equal(t, cmdShowPPPoESession, refusal.Fix())
}
