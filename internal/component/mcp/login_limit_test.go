// Design: docs/architecture/mcp/overview.md -- Authentication
// Related: streamable.go -- limitsLogin, writeLoginLimited, handlePOST

package mcp

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/authlimit"
)

const limitTestSecret = "right-secret"

// fromClient serves a request as if it came from remote.
func fromClient(next http.Handler, remote string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = remote
		next.ServeHTTP(w, r)
	})
}

// TestRefusedMCPSecretsAreLimited spends one client's budget in each secret mode.
//
// VALIDATES: past the budget a secret is answered 429 without being checked,
// while a request with no secret, another client and a loopback client are
// answered as before; accepted secrets and missing ones use up no budget.
// PREVENTS: unlimited guessing of an MCP secret.
func TestRefusedMCPSecretsAreLimited(t *testing.T) {
	for _, cfg := range []StreamableConfig{
		{AuthMode: AuthSecret, Secret: limitTestSecret},
		{AuthMode: AuthSecretList, SecretList: []SecretListEntry{{Name: "alice", Secret: limitTestSecret}}},
	} {
		t.Run(cfg.AuthMode.String(), func(t *testing.T) {
			ran := 0
			cfg.Dispatch = func(context.Context, plugin.CallerIdentity, string) (*plugin.Response, error) {
				ran++
				return plugin.NewResponse(plugin.StatusDone, plugin.Map{"result": "ok"}), nil
			}
			srv, err := NewStreamable(cfg)
			require.NoError(t, err)
			defer srv.Close()
			client := fromClient(srv, "192.0.2.10:4000")

			for range 2 * authlimit.DefaultMaxFailures {
				require.Equal(t, http.StatusOK, postMCPToolCall(t, client, limitTestSecret).Code)
				require.Equal(t, http.StatusUnauthorized, postMCPToolCall(t, client, "").Code)
			}
			for range authlimit.DefaultMaxFailures {
				require.Equal(t, http.StatusUnauthorized, postMCPToolCall(t, client, "wrong-secret").Code)
			}

			before := ran
			refused := postMCPToolCall(t, client, limitTestSecret)
			assert.Equal(t, http.StatusTooManyRequests, refused.Code)
			assert.NotEmpty(t, refused.Header().Get("Retry-After"))
			assert.Equal(t, "no-store", refused.Header().Get("Cache-Control"))
			assert.Contains(t, refused.Body.String(), "too many failed login attempts")
			assert.Equal(t, before, ran, "a limited call runs no tool")

			assert.Equal(t, http.StatusUnauthorized, postMCPToolCall(t, client, "").Code)
			assert.Equal(t, http.StatusOK, postMCPToolCall(t, fromClient(srv, "192.0.2.11:4000"), limitTestSecret).Code)

			local := fromClient(srv, "127.0.0.1:4000")
			for range 2 * authlimit.DefaultMaxFailures {
				require.Equal(t, http.StatusUnauthorized, postMCPToolCall(t, local, "wrong-secret").Code)
			}
			assert.Equal(t, http.StatusOK, postMCPToolCall(t, local, limitTestSecret).Code)
		})
	}
}
