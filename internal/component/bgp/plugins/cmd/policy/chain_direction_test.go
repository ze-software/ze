// Design: docs/architecture/api/commands.md -- the values a command's modifier groups bind
// Related: handler.go -- handleShowPolicyChain, which reads the direction the model binds

package policy

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestShowPolicyChainDirectionReachesTheHandler proves the direction typed
// after `show policy chain` reaches its handler bound, on the model route with
// the shipped YANG loaded. The direction is the leaf of the command's choice
// modifier group, not a leaf of the command itself, so the command declares no
// argument definition: before the validator bound the group's words, the
// handler read no direction and answered both halves of the chain.
//
// VALIDATES: a choice group's word, typed in any case, is bound to its leaf
// (ValidatedArgs.Value) by the validator every model route calls
// (command.ValidateModelArgs), over the words the line reader kept
// (command.CanonicalLine); a second word of the group is refused with the line
// without it as the fix.
// PREVENTS: `show policy chain export` answering the import chain too, and
// `show policy chain import export` answering one of the two without saying so.
func TestShowPolicyChainDirectionReachesTheHandler(t *testing.T) {
	recordPolicyPaths(t)
	reactor := &policyMockReactor{
		peers: []plugin.PeerInfo{{
			PeerOwner:    11,
			Address:      netip.MustParseAddr("192.0.2.1"),
			Name:         "edge-1",
			PeerAS:       rpc.RemoteASOf(65001),
			ImportPolicy: &plugin.PolicyInfo{Filters: []string{"community:in-1"}, Final: "accept"},
			ExportPolicy: &plugin.PolicyInfo{Filters: []string{"community:out-1"}, Final: "deny"},
		}},
	}
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	ctx := &plugindispatch.CommandContext{Server: srv, Sender: plugin.OperatorSender()}
	commandWords := len(strings.Fields(cmdShowPolicyChain))

	for _, tc := range []struct{ line, direction, shown, omitted string }{
		{"show policy chain export", policyDirExport, "out-1", "in-1"},
		{"show policy chain import", policyDirImport, "in-1", "out-1"},
		{"show policy chain EXPORT", policyDirExport, "out-1", "in-1"},
	} {
		canonical, err := command.CanonicalLine(tc.line)
		require.NoError(t, err, "%q", tc.line)
		require.NotContains(t, canonical, "|", "%q: the direction must stay an argument, never a peer", tc.line)

		validated, err := command.ValidateModelArgs(cmdShowPolicyChain, strings.Fields(canonical)[commandWords:], nil)
		require.NoError(t, err, "%q", tc.line)
		direction, found := validated.Value(policyLeafDirection)
		require.True(t, found, "%q: the direction leaf must be bound", tc.line)
		assert.Equal(t, tc.direction, direction, "%q", tc.line)

		resp, err := handleShowPolicyChain(ctx, validated)
		require.NoError(t, err, "%q", tc.line)
		require.Equal(t, plugin.StatusDone, resp.Status, "%q", tc.line)
		raw, err := json.Marshal(resp.Data)
		require.NoError(t, err)
		assert.Contains(t, string(raw), tc.shown, "%q must show its own half", tc.line)
		assert.NotContains(t, string(raw), tc.omitted, "%q must omit the other half", tc.line)
	}

	// The model declares the direction once: a second word of the group is
	// refused, never read as one of the two.
	_, err = command.ValidateModelArgs(cmdShowPolicyChain, []string{policyDirImport, policyDirExport}, nil)
	require.Error(t, err, "two directions must be refused")
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "the refusal is not an operator error: %v", err)
	assert.Equal(t, `show policy chain direction: "export" is given a second time`, refusal.Problem())
	assert.Equal(t, `direction is given once on a line, and "import" already gave it`, refusal.Why())
	assert.Equal(t, "show policy chain import", refusal.Fix())
}
