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

	"github.com/ze-software/ze/internal/core/authlimit"
)

// TestRefusedCredentialsAreLimited spends one client's budget with a wrong
// token, for a remote client and for a local one.
//
// VALIDATES: past the budget a remote client is refused before its token is
// checked, another client is not, and a loopback client never is.
// PREVENTS: unlimited token guessing, and one local process keeping the others
// out.
func TestRefusedCredentialsAreLimited(t *testing.T) {
	srv, err := NewGRPCServer(GRPCConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication("right", nil, nil),
	}, testEngine(), nil)
	require.NoError(t, err)

	call := func(ip, token string) error {
		ctx := peer.NewContext(context.Background(), &peer.Peer{Addr: &net.TCPAddr{IP: net.ParseIP(ip), Port: 4000}})
		_, err := srv.checkAuth(metadata.NewIncomingContext(ctx, metadata.Pairs("authorization", "Bearer "+token)))
		return err
	}
	for range authlimit.DefaultMaxFailures {
		assert.Equal(t, codes.Unauthenticated, status.Code(call("192.0.2.10", "wrong")))
		assert.Equal(t, codes.Unauthenticated, status.Code(call("127.0.0.1", "wrong")))
	}
	assert.Equal(t, codes.ResourceExhausted, status.Code(call("192.0.2.10", "right")))
	assert.NoError(t, call("192.0.2.11", "right"))
	assert.NoError(t, call("127.0.0.1", "right"))
}
