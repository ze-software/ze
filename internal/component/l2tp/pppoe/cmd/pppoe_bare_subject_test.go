// Design: docs/architecture/cli/output-and-pipes.md -- one subject for the PPPoE session table
// Related: pppoe.go -- handleSession, listSessions, handleSummary

package cmd

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	"github.com/ze-software/ze/internal/component/plugin"
)

// publishIdleSubsystem publishes a PPPoE subsystem holding no session and
// withdraws it when the test ends.
func publishIdleSubsystem(t *testing.T) {
	t.Helper()
	pppoe.PublishService(pppoe.NewSubsystem(pppoe.Parameters{}))
	t.Cleanup(func() { pppoe.PublishService(nil) })
}

// VALIDATES: bare `show pppoe session` answers the whole session table in its
// named sessions envelope, the answer the retired `show pppoe sessions` gave.
// PREVENTS: the singular subject refusing without `| limit id`, leaving the
// table reachable only through a retired path.
func TestPPPoEBareSessionListsTable(t *testing.T) {
	publishIdleSubsystem(t)
	resp, err := handleSession(nil, commandtest.Args())
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status)
	raw, err := json.Marshal(resp.Data)
	require.NoError(t, err)
	var env map[string]any
	require.NoError(t, json.Unmarshal(raw, &env))
	require.Len(t, env, 1, "the bare answer is the sessions envelope alone: %s", raw)
	rows, isArray := env["sessions"].([]any)
	require.True(t, isArray, "sessions envelope value must be a JSON array: %s", raw)
	require.Empty(t, rows)
}

// VALIDATES: ze-pppoe-api publishes one session RPC whose session-id input is
// optional, the call handleSession answers bare and narrowed alike, and no
// sessions RPC.
// PREVENTS: API help and catalogues marking the ID REQUIRED for a call that
// lists without it, or the retired plural RPC staying published.
func TestPPPoESessionRPCTakesOptionalID(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	require.NoError(t, err)
	rpcs := make(map[string]configyang.RPCMeta)
	for _, rpc := range configyang.ExtractRPCs(schema, "ze-pppoe-api") {
		rpcs[rpc.Name] = rpc
	}
	require.NotContains(t, rpcs, retiredWordSessions)
	session, declared := rpcs["session"]
	require.True(t, declared, "ze-pppoe-api declares rpc session")
	require.Len(t, session.Input, 1)
	require.Equal(t, "session-id", session.Input[0].Name)
	require.False(t, session.Input[0].Mandatory, "bare show pppoe session lists every session")
}

// VALIDATES: the retired `show pppoe sessions` reaches `show pppoe` as a stray
// word and is refused naming the singular subject.
// PREVENTS: the retired plural path answering, or failing with no fix.
func TestPPPoERetiredSessionsPathIsRefused(t *testing.T) {
	publishIdleSubsystem(t)
	resp, err := handleSummary(nil, commandtest.Args(retiredWordSessions))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "show pppoe sessions was retired")
	require.True(t, strings.HasSuffix(resp.Error, "\nfix: "+cmdShowPPPoESession),
		"the fix names the singular subject alone: %q", resp.Error)
}
