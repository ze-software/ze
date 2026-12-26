// Design: docs/architecture/cli/output-and-pipes.md -- one subject per L2TP tunnel and session table
// Related: l2tp.go -- handleTunnel, handleSession, handleSummary

package cmd

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// VALIDATES: bare `show l2tp tunnel` and bare `show l2tp session` answer the
// whole table in its named envelope, the answer the former plural paths gave.
// PREVENTS: the singular subject refusing without `| limit id`, leaving the
// table reachable through no command.
func TestL2TPBareSingularSubjectListsTable(t *testing.T) {
	publishFake(t, &fakeService{})
	for _, tc := range []struct {
		key     string
		handler plugindispatch.Handler
	}{
		{key: "tunnels", handler: handleTunnel},
		{key: "sessions", handler: handleSession},
	} {
		t.Run(tc.key, func(t *testing.T) {
			resp, err := tc.handler(nil, commandtest.Args())
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status)
			var env map[string]any
			require.NoError(t, json.Unmarshal([]byte(responseString(t, resp)), &env))
			_, isArray := env[tc.key].([]any)
			require.True(t, isArray, "%s envelope value must be a JSON array", tc.key)
		})
	}
}

// The former `show l2tp tunnels` and `show l2tp sessions` are words `show
// l2tp` does not take, refused by the dispatcher before handleSummary runs:
// TestL2TPDispatcherRefusesFormerSpellings in l2tp_dispatch_test.go.

// VALIDATES: session qualifiers without `| limit id` are refused, since they
// select within one session ID.
func TestL2TPSessionQualifiersNeedLimitID(t *testing.T) {
	publishFake(t, &fakeService{})
	resp, err := handleSession(nil, commandtest.Args("tunnel-id", "17"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "fix: "+fixShowL2TPSession)
}
