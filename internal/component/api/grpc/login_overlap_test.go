// Design: docs/architecture/api/architecture.md -- gRPC API transport
// Related: server.go -- checkAuth

package grpc

import (
	"context"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/core/authlimit/authlimittest"
)

// TestOverlappingCredentialsAreLimited makes more calls at once than the budget
// against a check that blocks.
//
// VALIDATES: no more credentials are checked than the budget holds.
// PREVENTS: a client that makes many calls at once checking one credential on
// each.
func TestOverlappingCredentialsAreLimited(t *testing.T) {
	gate := authlimittest.NewGate(t)
	srv, err := NewGRPCServer(GRPCConfig{
		ListenAddrs: []string{"127.0.0.1:0"},
		Authentication: testAuthentication("", func(string) (string, bool) {
			gate.Check()
			return "", false
		}, nil),
	}, testEngine(), nil)
	require.NoError(t, err)

	ctx := peer.NewContext(context.Background(), &peer.Peer{Addr: &net.TCPAddr{IP: net.ParseIP("192.0.2.10"), Port: 4000}})
	ctx = metadata.NewIncomingContext(ctx, metadata.Pairs("authorization", "Bearer alice:wrong"))
	authlimittest.Overlap(t, gate, func() bool {
		_, err := srv.checkAuth(ctx)
		assert.Error(t, err)
		return status.Code(err) == codes.ResourceExhausted
	})
}
