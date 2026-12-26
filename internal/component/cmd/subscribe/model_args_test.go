// Design: docs/architecture/api/commands.md -- the subscription grammar is the leaves ze-cli-subscribe-cmd declares
// Related: subscribe.go -- the handlers that read those leaves

package subscribe

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/cmd/subscribe/yang" // Registers ze-cli-subscribe-cmd.
	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// The two commands whose leaves the handlers read.
const (
	cmdSubscribe   = "request subscribe"
	cmdUnsubscribe = "request unsubscribe"
)

// subscriptionHandler is the shape of handleSubscribe and handleUnsubscribe.
type subscriptionHandler func(*plugindispatch.CommandContext, command.ValidatedArgs) (*plugin.Response, error)

// boundArgs binds words to the leaves of the command at path, as every route
// does before it calls the handler. The test fails when the model refuses them.
func boundArgs(t *testing.T, path string, words ...string) command.ValidatedArgs {
	t.Helper()
	validated, err := command.ValidateModelArgs(path, words, nil)
	require.NoError(t, err, "the model refused %s %q", path, words)
	return validated
}

// assertSubscriptionRefused proves words never subscribe: the model refuses
// them when modelRefuses is set, and otherwise the model accepts them and the
// handler answers an error.
func assertSubscriptionRefused(t *testing.T, path string, handler subscriptionHandler, words []string, modelRefuses bool) {
	t.Helper()
	validated, err := command.ValidateModelArgs(path, words, nil)
	if modelRefuses {
		require.Error(t, err, "the model must refuse %s %q before the handler runs", path, words)
		return
	}
	require.NoError(t, err, "the model must accept %s %q for the handler to judge", path, words)

	proc := process.NewProcess(plugin.PluginConfig{Name: "test"})
	ctx := newTestContext(proc)
	resp, err := handler(ctx, validated)
	require.Error(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, plugin.StatusError, resp.Status)
	assert.Equal(t, 0, testSubscriptions(ctx).Count(proc), "a refused line adds no subscription")
}

// TestSubscribeRefusesAStrayWord proves a word past the declared grammar is
// refused rather than dropped, on both commands.
//
// VALIDATES: `bgp event update sent` holds one bare word too many, so it is
// refused whichever of the dispatcher's leftover judgment and the handler
// meets it first, and nothing is subscribed.
// PREVENTS: the stray word being ignored, so a subscription for both
// directions answers a request the operator typed for one.
func TestSubscribeRefusesAStrayWord(t *testing.T) {
	for _, tc := range []struct {
		path    string
		handler subscriptionHandler
	}{
		{cmdSubscribe, handleSubscribe},
		{cmdUnsubscribe, handleUnsubscribe},
	} {
		t.Run(tc.path, func(t *testing.T) {
			words := []string{"bgp", "event", "update", "sent"}
			validated, err := command.ValidateModelArgs(tc.path, words, nil)
			if err != nil {
				assert.Contains(t, err.Error(), "sent", "the dispatcher's refusal names the stray word")
				return
			}
			proc := process.NewProcess(plugin.PluginConfig{Name: "test"})
			ctx := newTestContext(proc)
			resp, err := tc.handler(ctx, validated)
			require.Error(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, plugin.StatusError, resp.Status)
			assert.Contains(t, resp.Error, `"sent"`, "the refusal names the stray word")
			assert.Equal(t, 0, testSubscriptions(ctx).Count(proc))
		})
	}
}
