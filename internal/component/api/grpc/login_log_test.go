// Design: docs/architecture/api/architecture.md -- gRPC API transport
// Related: server.go -- checkAuth

package grpc

import (
	"bytes"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"

	"github.com/ze-software/ze/internal/core/authlimit"
)

// TestLimitedGRPCLoginIsLogged keeps calling with a wrong credential past the
// limit.
//
// VALIDATES: the calls past the limit write one line, under the code, the
// surface and the offered username, and never the password.
// PREVENTS: a client locked out with nothing in the log.
func TestLimitedGRPCLoginIsLogged(t *testing.T) {
	var out bytes.Buffer
	previous := logger
	logger = slog.New(slog.NewTextHandler(&out, nil))
	t.Cleanup(func() { logger = previous })
	srv, err := NewGRPCServer(GRPCConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication("", func(string) (string, bool) { return "", false }, nil),
	}, testEngine(), nil)
	require.NoError(t, err)

	ctx := peer.NewContext(t.Context(), &peer.Peer{Addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 4000}})
	ctx = metadata.NewIncomingContext(ctx, metadata.Pairs("authorization", "Bearer alice:wrong-pass"))
	for range authlimit.DefaultMaxFailures + 3 {
		_, err := srv.checkAuth(ctx)
		assert.Error(t, err)
	}
	assert.Equal(t, 1, strings.Count(out.String(), "code="+authlimit.CodeLoginLimited+" surface=grpc username=alice"))
	assert.NotContains(t, out.String(), "wrong-pass")
}
