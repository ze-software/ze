// Related: server.go -- NewGRPCServer, which sets the limit

package grpc

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
)

// VALIDATES: both gRPC services refuse a call with no login while its message has
// not arrived.
// PREVENTS: a stranger holding a goroutine and a buffer for each call it opens.
func TestAStrangerIsRefusedBeforeItsMessage(t *testing.T) {
	srv, err := NewGRPCServer(GRPCConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication("secret", nil, nil),
	}, testEngine(), nil)
	require.NoError(t, err)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	serveBackground(srv.srv, listener)
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })

	for _, desc := range []grpc.ServiceDesc{zepb.ZeService_ServiceDesc, zepb.ZeConfigService_ServiceDesc} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		// A client stream over a unary method sends the headers and no message.
		stream, err := conn.NewStream(ctx, &grpc.StreamDesc{ClientStreams: true},
			"/"+desc.ServiceName+"/"+desc.Methods[0].MethodName)
		require.NoError(t, err)
		err = stream.RecvMsg(&zepb.CommandResponse{})
		require.Equal(t, codes.Unauthenticated, status.Code(err), "%s: %v", desc.ServiceName, err)
		cancel()
	}
}

// TestCallMetadataIsBounded sends one call with 4 KiB of extra metadata, then
// one with 32 KiB. Both carry the right token.
//
// VALIDATES: a call has room for a long credential, and more than the limit is
// refused.
// PREVENTS: a client that has not logged in sending 16 MB of metadata a call.
func TestCallMetadataIsBounded(t *testing.T) {
	ze, _ := startTestServer(t, "secret")
	execute := func(octets int) error {
		ctx := metadata.AppendToOutgoingContext(t.Context(),
			"authorization", "Bearer secret", "x-extra", strings.Repeat("a", octets))
		_, err := ze.Execute(ctx, &zepb.CommandRequest{Command: "bgp summary"})
		return err
	}
	require.NoError(t, execute(4<<10))
	require.Error(t, execute(32<<10))
}
