package grpc

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func mustBuildGRPCPolicy(t *testing.T, allow, deny []string) *sourceaccess.Policy {
	t.Helper()
	p, err := sourceaccess.Build("environment api-server grpc", allow, deny, policygroup.Lookup{})
	require.NoError(t, err)
	return p
}

func dialGRPCFrom(t *testing.T, localIP, target string) *grpc.ClientConn {
	t.Helper()
	d := &net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
		Timeout:   2 * time.Second,
	}
	conn, err := grpc.NewClient(
		target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithPerRPCCredentials(fixtureLogin{}),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp", addr)
		}),
	)
	require.NoError(t, err)
	return conn
}

// TestGRPCServer_SourceAccessEnforcedAndSwappedLive proves that gRPC closes
// refused sources at TCP accept before HTTP/2 framing, counts refusals, and
// swaps policies live via SetSourceAccess without rebinding or closing an
// established gRPC connection.
//
// VALIDATES: AC-11 (refused gRPC source closed before framing), AC-17 (live swap without rebind), AC-24 (refusal counter).
// PREVENTS: gRPC frames reaching a refused source or reload rebinding the gRPC listener.
func TestGRPCServer_SourceAccessEnforcedAndSwappedLive(t *testing.T) {
	prevMetrics := grpcMetricsPtr.Load()
	t.Cleanup(func() { grpcMetricsPtr.Store(prevMetrics) })
	reg := metrics.NewPrometheusRegistry()
	bindGRPCMetrics(reg)

	srv, err := NewGRPCServer(GRPCConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		SourceAccess:   mustBuildGRPCPolicy(t, []string{"127.0.0.1"}, nil),
		Authentication: testAuthentication(fixtureToken, nil, nil),
	}, testEngine(), nil)
	require.NoError(t, err)

	errCh, err := srv.Start(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() {
		srv.Stop()
		if serveErr := <-errCh; serveErr != nil {
			t.Errorf("gRPC server ended with an error: %v", serveErr)
		}
	})

	addr := srv.Address()

	// Admitted source establishes a gRPC connection and runs an RPC.
	cc1 := dialGRPCFrom(t, "127.0.0.1", addr)
	t.Cleanup(func() { _ = cc1.Close() })
	client1 := zepb.NewZeServiceClient(cc1)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, err = client1.ListCommands(ctx, &zepb.ListCommandsRequest{})
	require.NoError(t, err)

	// Refused source receives zero bytes (no HTTP/2 SETTINGS frame) before close.
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.2")}, Timeout: 2 * time.Second}
	raw, err := d.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	require.NoError(t, raw.SetReadDeadline(time.Now().Add(2*time.Second)))
	buf := make([]byte, 32)
	n, readErr := raw.Read(buf)
	require.Zero(t, n, "refused gRPC source must receive zero bytes before close")
	require.Error(t, readErr)
	_ = raw.Close()
	require.Equal(t, uint64(1), srv.accessCounts.NotAllowed())

	// Swap policy live without rebinding: deny 127.0.0.1, admit 127.0.0.2.
	srv.SetSourceAccess(mustBuildGRPCPolicy(t, nil, []string{"127.0.0.1"}))
	require.Equal(t, addr, srv.Address(), "SetSourceAccess must not rebind the listener")

	// Established gRPC connection from 127.0.0.1 stays open and serves RPCs.
	ctx2, cancel2 := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel2()
	_, err = client1.ListCommands(ctx2, &zepb.ListCommandsRequest{})
	require.NoError(t, err)

	// New TCP connection from 127.0.0.1 is now denied before framing.
	d1 := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1")}, Timeout: 2 * time.Second}
	raw1, err := d1.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	require.NoError(t, raw1.SetReadDeadline(time.Now().Add(2*time.Second)))
	n, readErr = raw1.Read(buf)
	require.Zero(t, n)
	require.Error(t, readErr)
	_ = raw1.Close()
	require.Equal(t, uint64(1), srv.accessCounts.Denied())

	// New connection from 127.0.0.2 is now admitted.
	cc2 := dialGRPCFrom(t, "127.0.0.2", addr)
	t.Cleanup(func() { _ = cc2.Close() })
	ctx3, cancel3 := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel3()
	_, err = zepb.NewZeServiceClient(cc2).ListCommands(ctx3, &zepb.ListCommandsRequest{})
	require.NoError(t, err)
}
