// Design: docs/architecture/mcp/overview.md -- MCP serves nobody who did not log in
// Related: streamable.go -- NewStreamable, requireCredential

package mcp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: NewStreamable builds no server when its mode has no secret to check:
// no mode and no secret, secret mode with an empty secret, and a secret list that
// is empty or holds only empty secrets. The fix names each way to give one and
// the restart. The last cases are the control: one secret builds a server.
// PREVENTS: a server that answers and can log nobody in.
func TestNewStreamableRefusesAModeWithNoSecret(t *testing.T) {
	for name, cfg := range map[string]StreamableConfig{
		"no mode":                 {},
		"secret, empty":           {AuthMode: AuthSecret},
		"secret-list, no entry":   {AuthMode: AuthSecretList},
		"secret-list, no secrets": {AuthMode: AuthSecretList, SecretList: []SecretListEntry{{Name: "alice"}, {Name: "bob"}}},
	} {
		t.Run(name, func(t *testing.T) {
			server, err := NewStreamable(cfg)
			require.Error(t, err)
			assert.Nil(t, server)
			for _, words := range []string{"no credential to check", "--mcp-secret", "ZE_MCP_SECRET", "then restart ze: "} {
				assert.Contains(t, err.Error(), words)
			}
		})
	}

	for name, cfg := range map[string]StreamableConfig{
		"secret":      {AuthMode: AuthSecret, Secret: "a-secret"},
		"secret-list": {AuthMode: AuthSecretList, SecretList: []SecretListEntry{{Name: "alice"}, {Name: "bob", Secret: "b-secret"}}},
	} {
		t.Run(name, func(t *testing.T) {
			server, err := NewStreamable(cfg)
			require.NoError(t, err)
			server.Close()
		})
	}
}
