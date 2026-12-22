// Design: docs/architecture/mcp/overview.md -- Authentication
// Related: streamable.go -- authenticateLimited

package mcp

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/authlimit/authlimittest"
)

// gatedSecrets refuses every secret once its gate opens.
type gatedSecrets struct{ gate *authlimittest.Gate }

func (g gatedSecrets) Authenticate(*http.Request) (Identity, *authError) {
	g.gate.Check()
	return Identity{}, &authError{Status: http.StatusUnauthorized, Scheme: authSchemeBearer, Realm: mcpRealm}
}

// TestOverlappingMCPSecretsAreLimited sends more secrets at once than the budget
// to a check that blocks.
//
// VALIDATES: no more secrets are checked than the budget holds.
// PREVENTS: a client that sends many requests at once checking one secret on
// each.
func TestOverlappingMCPSecretsAreLimited(t *testing.T) {
	srv, err := NewStreamable(StreamableConfig{AuthMode: AuthSecret, Secret: limitTestSecret})
	require.NoError(t, err)
	defer srv.Close()
	gate := authlimittest.NewGate(t)
	srv.auth = gatedSecrets{gate}
	client := fromClient(srv, "192.0.2.10:4000")
	authlimittest.Overlap(t, gate, func() bool {
		return postMCPToolCall(t, client, "wrong-secret").Code == http.StatusTooManyRequests
	})
}

// TestRunningToolsHoldNoSlot runs more tools inside one another than the budget
// holds.
//
// VALIDATES: an accepted secret gives its slot back before its tool runs.
// PREVENTS: a few slow tools locking their own client out.
func TestRunningToolsHoldNoSlot(t *testing.T) {
	var client http.Handler
	running := 0
	srv, err := NewStreamable(StreamableConfig{
		AuthMode: AuthSecret,
		Secret:   limitTestSecret,
		Dispatch: func(context.Context, plugin.CallerIdentity, string) (*plugin.Response, error) {
			running++
			if running < 2*authlimit.DefaultMaxFailures {
				assert.Equal(t, http.StatusOK, postMCPToolCall(t, client, limitTestSecret).Code)
			}
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"result": "ok"}), nil
		},
	})
	require.NoError(t, err)
	defer srv.Close()
	client = fromClient(srv, "192.0.2.10:4000")
	assert.Equal(t, http.StatusOK, postMCPToolCall(t, client, limitTestSecret).Code)
	assert.Equal(t, 2*authlimit.DefaultMaxFailures, running)
}
