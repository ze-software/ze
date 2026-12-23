// Design: docs/architecture/mcp/overview.md -- MCP serves nobody who did not log in
// Related: streamable_auth.go -- buildAuthForMode under test

package mcp

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: buildAuthForMode refuses the unspecified mode and builds no
// authenticator for it, even beside a secret it could have used.
// PREVENTS: a caller that skips the mode inference of NewStreamable getting an
// MCP server with no login.
//
// Method: a direct call, because NewStreamable replaces or refuses the
// unspecified mode before it calls buildAuthForMode. The last call is the
// control: the same configuration in secret mode does build an authenticator.
//
// MUTATION: return a nil error, or join AuthUnspecified to the AuthSecret case.
func TestBuildAuthForModeRefusesUnspecifiedMode(t *testing.T) {
	cfg := StreamableConfig{Secret: "a-secret"}

	refused, err := buildAuthForMode(AuthUnspecified, cfg)
	require.EqualError(t, err, "mcp: unsupported authentication mode")
	assert.Nil(t, refused.auth)

	built, err := buildAuthForMode(AuthSecret, cfg)
	require.NoError(t, err)
	assert.NotNil(t, built.auth)
}
