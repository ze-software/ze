package gnmi

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	gpb "github.com/openconfig/gnmi/proto/gnmi"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func mustBuildGNMIPolicy(t *testing.T, allow, deny []string) *sourceaccess.Policy {
	t.Helper()
	p, err := sourceaccess.Build("environment gnmi", allow, deny, policygroup.Lookup{})
	require.NoError(t, err)
	return p
}

func dialGNMIFrom(t *testing.T, localIP, target string) *grpc.ClientConn {
	t.Helper()
	d := &net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
		Timeout:   2 * time.Second,
	}
	conn, err := grpc.NewClient(
		target,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, addr string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp", addr)
		}),
	)
	require.NoError(t, err)
	return conn
}

// TestServer_SourceAccessEnforcedAndSwappedLive proves that gNMI closes
// refused sources at TCP accept before framing/auth/rate-limiting, counts
// refusals into ze_gnmi_source_refused_total, and swaps policies live via
// SetSourceAccess without rebinding or dropping established connections.
//
// VALIDATES: AC-11 (refused gNMI source closed before framing/auth), AC-17 (live swap without rebind), AC-24 (refusal counter).
// PREVENTS: gNMI RPCs or rate-limiting running for a refused source or reload rebinding the listener.
func TestServer_SourceAccessEnforcedAndSwappedLive(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	srv := NewServer(Config{
		ListenAddr:   "127.0.0.1:0",
		AuthMode:     zeconfig.GNMIAuthModeSecret,
		Secret:       testLoginSecret,
		SourceAccess: mustBuildGNMIPolicy(t, []string{"127.0.0.1"}, nil),
	}, treeFunc(zeconfig.NewTree()), nil, nil, nil)
	srv.SetMetricsRegistry(reg)
	startTestServer(t, srv)
	t.Cleanup(srv.Stop)

	addr := srv.Address()

	// Admitted source completes Capabilities RPC and keeps the connection open.
	cc1 := dialGNMIFrom(t, "127.0.0.1", addr)
	t.Cleanup(func() { _ = cc1.Close() })
	client1 := gpb.NewGNMIClient(cc1)
	ctx, cancel := context.WithTimeout(testLoginContext(t), 2*time.Second)
	defer cancel()
	_, err := client1.Capabilities(ctx, &gpb.CapabilityRequest{})
	require.NoError(t, err)

	// Refused source receives zero bytes before close.
	d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.2")}, Timeout: 2 * time.Second}
	raw, err := d.DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	require.NoError(t, raw.SetReadDeadline(time.Now().Add(2*time.Second)))
	buf := make([]byte, 32)
	n, readErr := raw.Read(buf)
	require.Zero(t, n, "refused gNMI source must receive zero bytes before close")
	require.Error(t, readErr)
	_ = raw.Close()
	require.Equal(t, uint64(1), srv.accessCounts.NotAllowed())

	// Swap policy live without rebinding: deny 127.0.0.1, admit 127.0.0.2.
	srv.SetSourceAccess(mustBuildGNMIPolicy(t, nil, []string{"127.0.0.1"}))
	require.Equal(t, addr, srv.Address(), "SetSourceAccess must not rebind the listener")

	// Established connection from 127.0.0.1 stays open and answers Capabilities.
	ctx2, cancel2 := context.WithTimeout(testLoginContext(t), 2*time.Second)
	defer cancel2()
	_, err = client1.Capabilities(ctx2, &gpb.CapabilityRequest{})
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
	cc2 := dialGNMIFrom(t, "127.0.0.2", addr)
	t.Cleanup(func() { _ = cc2.Close() })
	ctx3, cancel3 := context.WithTimeout(testLoginContext(t), 2*time.Second)
	defer cancel3()
	_, err = gpb.NewGNMIClient(cc2).Capabilities(ctx3, &gpb.CapabilityRequest{})
	require.NoError(t, err)
}
