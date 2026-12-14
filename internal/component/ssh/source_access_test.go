package ssh

import (
	"bufio"
	"context"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

func mustBuildSSHPolicy(t *testing.T, allow, deny []string) *sourceaccess.Policy {
	t.Helper()
	p, err := sourceaccess.Build("environment ssh", allow, deny, policygroup.Lookup{})
	require.NoError(t, err)
	return p
}

func dialSSHFrom(t *testing.T, localIP, target string) net.Conn {
	t.Helper()
	d := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: net.ParseIP(localIP)},
		Timeout:   2 * time.Second,
	}
	conn, err := d.DialContext(t.Context(), "tcp", target)
	require.NoError(t, err)
	return conn
}

// TestServer_SourceAccessEnforcedAndSwappedLive proves that SSH closes refused
// sources at TCP accept before sending the SSH banner, counts refusals into
// ze_ssh_source_refused_total, and swaps policies atomically via
// SetSourceAccess without rebinding or dropping established connections.
//
// VALIDATES: AC-11 (refused SSH source closed before banner), AC-17 (live swap without rebind), AC-24 (refusal counter).
// PREVENTS: SSH banner leaking to refused sources or policy reload rebinding the listener.
func TestServer_SourceAccessEnforcedAndSwappedLive(t *testing.T) {
	prevMetrics := sshMetricsPtr.Load()
	t.Cleanup(func() { sshMetricsPtr.Store(prevMetrics) })
	reg := metrics.NewPrometheusRegistry()
	bindSSHMetrics(reg)

	srv, err := NewServer(Config{
		Listen:       "127.0.0.1:0",
		HostKeyPath:  filepath.Join(t.TempDir(), "host_key"),
		SourceAccess: mustBuildSSHPolicy(t, []string{"127.0.0.1"}, nil),
	})
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context(), nil, nil))
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Stop(ctx)
	})

	addr := srv.Address()

	// Admitted source receives the SSH identification banner; keep this
	// connection open across the policy swap.
	kept := dialSSHFrom(t, "127.0.0.1", addr)
	t.Cleanup(func() { _ = kept.Close() })
	require.NoError(t, kept.SetReadDeadline(time.Now().Add(2*time.Second)))
	banner, err := bufio.NewReader(kept).ReadString('\n')
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(banner, "SSH-2.0-"), "admitted source must receive SSH banner, got %q", banner)

	// Refused source (not in allow-from) is closed before any banner byte.
	refused := dialSSHFrom(t, "127.0.0.2", addr)
	defer func() { _ = refused.Close() }()
	require.NoError(t, refused.SetReadDeadline(time.Now().Add(2*time.Second)))
	buf := make([]byte, 32)
	n, readErr := refused.Read(buf)
	require.Zero(t, n, "refused source must receive zero bytes before close")
	require.Error(t, readErr)

	require.Equal(t, uint64(1), srv.accessCounts.NotAllowed())
	require.Equal(t, uint64(0), srv.accessCounts.Denied())

	// Swap policy live without rebinding: deny 127.0.0.1, admit 127.0.0.2.
	srv.SetSourceAccess(mustBuildSSHPolicy(t, nil, []string{"127.0.0.1"}))
	require.Equal(t, addr, srv.Address(), "SetSourceAccess must not rebind the listener")

	// New connection from 127.0.0.2 is now admitted and receives the banner.
	nowAllowed := dialSSHFrom(t, "127.0.0.2", addr)
	defer func() { _ = nowAllowed.Close() }()
	require.NoError(t, nowAllowed.SetReadDeadline(time.Now().Add(2*time.Second)))
	banner2, err := bufio.NewReader(nowAllowed).ReadString('\n')
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(banner2, "SSH-2.0-"), "127.0.0.2 must receive SSH banner after swap, got %q", banner2)

	// New connection from 127.0.0.1 is now denied before any banner byte.
	nowDenied := dialSSHFrom(t, "127.0.0.1", addr)
	defer func() { _ = nowDenied.Close() }()
	require.NoError(t, nowDenied.SetReadDeadline(time.Now().Add(2*time.Second)))
	n, readErr = nowDenied.Read(buf)
	require.Zero(t, n, "denied source must receive zero bytes before close")
	require.Error(t, readErr)
	require.Equal(t, uint64(1), srv.accessCounts.Denied())

	// Established connection from 127.0.0.1 was not dropped by SetSourceAccess:
	// writing a client version string does not immediately fail with EOF.
	require.NoError(t, kept.SetWriteDeadline(time.Now().Add(2*time.Second)))
	_, err = io.WriteString(kept, "SSH-2.0-testclient\r\n")
	require.NoError(t, err)

	// Nil policy restores unrestricted admission.
	srv.SetSourceAccess(nil)
	openConn := dialSSHFrom(t, "127.0.0.1", addr)
	defer func() { _ = openConn.Close() }()
	require.NoError(t, openConn.SetReadDeadline(time.Now().Add(2*time.Second)))
	banner3, err := bufio.NewReader(openConn).ReadString('\n')
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(banner3, "SSH-2.0-"))
}
