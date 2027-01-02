// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard

package grpc

import (
	"context"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- a gRPC config commit, and the caller that a
// gRPC command runs as, carry the address of this router that the RPC reached.
// PREVENTS: a gRPC commit that moves that address and cuts the client off.
// MUTATION: drop WithLocalAddr from CommitSession (commit); drop the LocalAddr assignment
// from checkAuth (caller).
func TestGRPCCommitOriginCarriesLocalAddr(t *testing.T) {
	var got sourceaccess.CommitOrigin
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "test-local-addr",
		Judge: func(origin sourceaccess.CommitOrigin, _, _ map[string]any) error { got = origin; return nil },
	}))
	remote := &net.TCPAddr{IP: net.IPv4(198, 51, 100, 7), Port: 50000}
	local := &net.TCPAddr{IP: net.IPv4(10, 255, 0, 1), Port: 443}

	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return &grpcLockoutEditor{}, nil })
	svc := &zeConfigServiceImpl{sessions: sessions}
	ctx := metadata.NewIncomingContext(
		peer.NewContext(grpcCommitContext(t.Context(), remote.String()), &peer.Peer{Addr: remote, LocalAddr: local}),
		metadata.Pairs("x-forwarded-user", "mallory"),
	)
	entered, err := svc.EnterSession(ctx, &zepb.Empty{})
	require.NoError(t, err)
	_, err = svc.CommitSession(ctx, &zepb.CommitRequest{SessionId: entered.GetSessionId()})
	require.NoError(t, err)
	assert.Equal(t, "admin", got.Account)
	assert.Equal(t, netip.MustParseAddr("198.51.100.7"), got.RemoteAddr)
	assert.Equal(t, netip.MustParseAddr("10.255.0.1"), got.LocalAddr)

	sharedCtx := peer.NewContext(context.WithValue(t.Context(), callerKey, api.CallerIdentity{
		Username: aaa.ReservedSharedAPIUsername, Surface: audit.GRPC, RemoteAddr: remote.String(),
	}), &peer.Peer{Addr: remote, LocalAddr: local})
	sharedEntered, err := svc.EnterSession(sharedCtx, &zepb.Empty{})
	require.NoError(t, err)
	_, err = svc.CommitSession(sharedCtx, &zepb.CommitRequest{SessionId: sharedEntered.GetSessionId()})
	require.NoError(t, err)
	assert.Empty(t, got.Account)

	srv, err := NewGRPCServer(GRPCConfig{
		ListenAddrs: []string{"127.0.0.1:0"}, Authentication: testAuthentication("right", nil, nil),
	}, testEngine(), nil)
	require.NoError(t, err)
	login := peer.NewContext(t.Context(), &peer.Peer{Addr: remote, LocalAddr: local})
	caller, err := srv.checkAuth(metadata.NewIncomingContext(login, metadata.Pairs("authorization", "Bearer right")))
	require.NoError(t, err)
	assert.Equal(t, local.String(), caller.LocalAddr)
}
