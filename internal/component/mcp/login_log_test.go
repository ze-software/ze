// Design: docs/architecture/mcp/overview.md -- Authentication
// Related: streamable.go -- authenticateLimited, handlePOST

package mcp

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/authlimit"
)

// TestLimitedMCPSecretIsLogged keeps sending wrong secrets past the limit.
//
// VALIDATES: the requests past the limit write one line, under the code and the
// surface.
// PREVENTS: a client locked out with nothing in the log.
func TestLimitedMCPSecretIsLogged(t *testing.T) {
	var out bytes.Buffer
	previous := authLogger
	authLogger = slog.New(slog.NewTextHandler(&out, nil))
	t.Cleanup(func() { authLogger = previous })
	srv, err := NewStreamable(StreamableConfig{AuthMode: AuthSecret, Secret: limitTestSecret})
	require.NoError(t, err)
	defer srv.Close()
	client := fromClient(srv, "192.0.2.10:4000")
	for range authlimit.DefaultMaxFailures + 3 {
		postMCPToolCall(t, client, "wrong-secret")
	}
	assert.Equal(t, 1, strings.Count(out.String(), "code="+authlimit.CodeLoginLimited+" surface=mcp"))
}
