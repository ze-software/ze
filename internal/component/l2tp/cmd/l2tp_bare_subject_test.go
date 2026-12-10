// Design: docs/architecture/cli/output-and-pipes.md -- one subject per L2TP tunnel and session table
// Related: l2tp.go -- handleTunnel, handleSession, handleSummary

package cmd

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// VALIDATES: bare `show l2tp tunnel` and bare `show l2tp session` answer the
// whole table in its named envelope, the answer the retired plural paths gave.
// PREVENTS: the singular subject refusing without `| limit id`, leaving the
// table reachable only through a retired path.
func TestL2TPBareSingularSubjectListsTable(t *testing.T) {
	publishFake(t, &fakeService{})
	for _, tc := range []struct {
		key     string
		handler pluginserver.Handler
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

// VALIDATES: the retired `show l2tp tunnels` and `show l2tp sessions` reach
// `show l2tp` as a stray word and are refused naming the singular subject.
// PREVENTS: a retired plural path answering, or failing with no fix.
func TestL2TPRetiredPluralPathsAreRefused(t *testing.T) {
	publishFake(t, &fakeService{})
	for word, fix := range map[string]string{
		"tunnels":  "fix: " + cmdShowL2TPTunnel,
		"sessions": "fix: " + cmdShowL2TPSession,
	} {
		t.Run(word, func(t *testing.T) {
			resp, err := handleSummary(nil, commandtest.Args(word))
			require.NoError(t, err)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, "show l2tp "+word+" was retired")
			require.Contains(t, resp.Error, fix)
		})
	}
}

// VALIDATES: session qualifiers without `| limit id` are refused, since they
// select within one session ID.
func TestL2TPSessionQualifiersNeedLimitID(t *testing.T) {
	publishFake(t, &fakeService{})
	resp, err := handleSession(nil, commandtest.Args("tunnel-id", "17"))
	require.NoError(t, err)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "fix: "+fixShowL2TPSession)
}
