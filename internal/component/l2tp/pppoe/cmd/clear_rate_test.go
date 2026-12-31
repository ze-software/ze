// Design: docs/architecture/l2tp/bng-5-pppoe.md -- PPPoE clear session and rate command model tests
// Related: clear.go -- handleClearSessionID, handleClearSessionUser, handleClearSessionAddress
// Related: rate.go -- handleRate

package cmd

import (
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/clear/yang"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	_ "github.com/ze-software/ze/internal/component/l2tp/pppoe/cmd/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func TestPPPoEClearAndRateCommandTree(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	require.NoError(t, err)
	tree := configyang.BuildCommandTree(schema)

	for _, tc := range []struct {
		path []string
		wire string
	}{
		{path: []string{"clear", "pppoe", "session", "id"}, wire: wirePPPoEClearID},
		{path: []string{"clear", "pppoe", "session", "user"}, wire: wirePPPoEClearUser},
		{path: []string{"clear", "pppoe", "session", "address"}, wire: wirePPPoEClearAddress},
		{path: []string{"request", "pppoe", "rate"}, wire: wirePPPoERate},
	} {
		node := command.FindNode(tree, tc.path)
		require.NotNil(t, node, "missing command node %v", tc.path)
		require.Equal(t, tc.wire, node.WireMethod)
	}

	// Verify YANG model rejects SID 0 on clear pppoe session id.
	_, err = command.ValidateModelArgs("clear pppoe session id", []string{"0"}, nil)
	require.Error(t, err)

	// Verify valid clear & rate arguments bind cleanly.
	validatedID, err := command.ValidateModelArgs("clear pppoe session id", []string{"7", "interface", "eth0", "cause", "6", "reason", "maint"}, nil)
	require.NoError(t, err)
	sid, ok := validatedID.Value("session-id")
	require.True(t, ok)
	require.Equal(t, "7", sid)
	ifaceName, ok := validatedID.Keyed("interface")
	require.True(t, ok)
	require.Equal(t, "eth0", ifaceName)

	validatedRate, err := command.ValidateModelArgs(cmdRequestPPPoERate, []string{"source", "127.0.0.1", "transaction", `{"operation":"prepare"}`}, nil)
	require.NoError(t, err)
	sourceIP, ok := validatedRate.Keyed(leafPPPoESource)
	require.True(t, ok)
	require.Equal(t, "127.0.0.1", sourceIP)
	txJSON, ok := validatedRate.Keyed(leafPPPoETransaction)
	require.True(t, ok)
	require.Equal(t, `{"operation":"prepare"}`, txJSON)
}

func TestPPPoEClearAndRateHandlersValidateInputs(t *testing.T) {
	pppoe.PublishService(pppoe.NewSubsystem(pppoe.Parameters{}))
	t.Cleanup(func() { pppoe.PublishService(nil) })

	clearIDArgs, err := command.ValidateModelArgs("clear pppoe session id", []string{"7"}, nil)
	require.NoError(t, err)
	clearBadCause, err := command.ValidateModelArgs("clear pppoe session id", []string{"7", "cause", "0"}, nil)
	require.NoError(t, err)
	clearUserArgs, err := command.ValidateModelArgs("clear pppoe session user", []string{"alice"}, nil)
	require.NoError(t, err)
	clearAddrArgs, err := command.ValidateModelArgs("clear pppoe session address", []string{"not-an-ip"}, nil)
	require.NoError(t, err)

	rateMissingTx := commandtest.Args()
	rateWithSource, err := command.ValidateModelArgs(cmdRequestPPPoERate, []string{"source", "127.0.0.1", "transaction", "{bad-json"}, nil)
	require.NoError(t, err)
	rateWithSourceWildcard, err := command.ValidateModelArgs(cmdRequestPPPoERate, []string{"source", "198.19.40.5", "transaction", "{bad-json"}, nil)
	require.NoError(t, err)
	rateNoSource, err := command.ValidateModelArgs(cmdRequestPPPoERate, []string{"transaction", `{"operation":"prepare"}`}, nil)
	require.NoError(t, err)

	require.Equal(t, "192.0.2.9", resolvedRatePeer(&plugindispatch.CommandContext{Peer: "192.0.2.9"}, rateWithSourceWildcard))
	require.Equal(t, "198.19.40.5", resolvedRatePeer(&plugindispatch.CommandContext{}, rateWithSourceWildcard))
	require.Equal(t, "", resolvedRatePeer(&plugindispatch.CommandContext{}, rateNoSource))

	for _, tc := range []struct {
		name string
		call func() (*plugin.Response, error)
		want string
	}{
		{
			name: "clear id not found",
			call: func() (*plugin.Response, error) {
				return handleClearSessionID(nil, clearIDArgs)
			},
			want: "no active session with sid=7",
		},
		{
			name: "clear id bad cause",
			call: func() (*plugin.Response, error) {
				return handleClearSessionID(nil, clearBadCause)
			},
			want: "invalid clear cause",
		},
		{
			name: "clear user not found",
			call: func() (*plugin.Response, error) {
				return handleClearSessionUser(nil, clearUserArgs)
			},
			want: "no active session for user",
		},
		{
			name: "clear address bad ip",
			call: func() (*plugin.Response, error) {
				return handleClearSessionAddress(nil, clearAddrArgs)
			},
			want: "invalid session address",
		},
		{
			name: "rate missing transaction",
			call: func() (*plugin.Response, error) {
				return handleRate(nil, rateMissingTx)
			},
			want: "given no transaction",
		},
		{
			name: "rate source leaf populates peer before json parse",
			call: func() (*plugin.Response, error) {
				return handleRate(nil, rateWithSource)
			},
			want: "invalid character",
		},
		{
			name: "rate wildcard PeerSelector uses source leaf",
			call: func() (*plugin.Response, error) {
				return handleRate(&plugindispatch.CommandContext{}, rateWithSourceWildcard)
			},
			want: "invalid character",
		},
		{
			name: "rate wildcard PeerSelector without source has no peer",
			call: func() (*plugin.Response, error) {
				return handleRate(&plugindispatch.CommandContext{}, rateNoSource)
			},
			want: "no authenticated source peer",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.call()
			require.NoError(t, err)
			require.NotNil(t, resp)
			require.Equal(t, plugin.StatusError, resp.Status)
			require.Contains(t, resp.Error, tc.want)
		})
	}
}
