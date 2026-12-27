// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: service_mcp.go -- MCP listener wrapping and live SetSourceAccess swap

//go:build ze_mcp

package hub

import (
	"bytes"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zemcp "github.com/ze-software/ze/internal/component/mcp"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: the MCP listener enforces source access at TCP accept before HTTP
// parsing or TLS handshake, counts refusals, and swaps policies atomically via
// SetSourceAccess without rebinding or closing established HTTP connections.
// PREVENTS: refused clients reaching HTTP/TLS parsing on MCP, or a live policy
// reload rebinding sockets or breaking active keep-alive sessions.

func mcpDiscoverRequest(t *testing.T, url string) *http.Request {
	t.Helper()
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"` + zemcp.ProtocolVersion + `","io.modelcontextprotocol/clientCapabilities":{}}}}`)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("MCP-Protocol-Version", zemcp.ProtocolVersion)
	req.Header.Set("Mcp-Method", "server/discover")
	req.Header.Set("Authorization", "Bearer "+testMCPSecret)
	return req
}

func TestMCPSourceAccessRefusesBeforeHTTPAndSwapsLiveWithoutRebinding(t *testing.T) {
	denyLoopback, err := sourceaccess.Build("environment mcp", nil, []string{"127.0.0.1/32"}, policygroup.Lookup{})
	require.NoError(t, err)
	allowLoopback, err := sourceaccess.Build("environment mcp", []string{"127.0.0.1/32"}, nil, policygroup.Lookup{})
	require.NoError(t, err)

	var dispatchCalls atomic.Int32
	handle := startMCPServer(
		[]string{"127.0.0.1:0"},
		func(_ context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
			dispatchCalls.Add(1)
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"ok":true}`)), nil
		},
		func() ([]zemcp.CommandInfo, error) { return nil, nil },
		zemcp.StreamableConfig{Secret: testMCPSecret},
		"", "",
		mcpStartExtras{sourceAccess: denyLoopback},
	)
	require.NotNil(t, handle)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = handle.Shutdown(ctx)
	})

	initialAddrs := handle.Addresses()
	require.Len(t, initialAddrs, 1)
	addr := initialAddrs[0]

	// Refused connection must be closed before any HTTP bytes are sent back.
	rawConn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(t.Context(), "tcp", addr)
	require.NoError(t, err)
	_ = rawConn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = rawConn.Write([]byte("POST /mcp HTTP/1.1\r\nHost: localhost\r\nContent-Length: 0\r\n\r\n"))
	buf := make([]byte, 64)
	n, readErr := rawConn.Read(buf)
	_ = rawConn.Close()
	assert.Zero(t, n, "refused MCP source must receive zero HTTP bytes")
	assert.Error(t, readErr, "refused MCP source must be closed at TCP accept")
	assert.Zero(t, dispatchCalls.Load())
	assert.Eventually(t, func() bool {
		return handle.accessCounts.Denied() >= 1
	}, 2*time.Second, 10*time.Millisecond)

	// Swap policy live without rebinding.
	handle.SetSourceAccess(allowLoopback)
	assert.Equal(t, initialAddrs, handle.Addresses(), "SetSourceAccess must not rebind listeners")

	keepAliveTransport := &http.Transport{MaxIdleConnsPerHost: 1}
	t.Cleanup(keepAliveTransport.CloseIdleConnections)
	client := &http.Client{Transport: keepAliveTransport, Timeout: 3 * time.Second}

	resp, err := client.Do(mcpDiscoverRequest(t, "http://"+addr+zemcp.Endpoint))
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	// Swap back to deny while the keep-alive connection stays open.
	handle.SetSourceAccess(denyLoopback)
	assert.Equal(t, initialAddrs, handle.Addresses(), "second SetSourceAccess must not rebind listeners")

	// Established keep-alive connection keeps working.
	resp2, err := client.Do(mcpDiscoverRequest(t, "http://"+addr+zemcp.Endpoint))
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp2.Body)
	_ = resp2.Body.Close()
	assert.Equal(t, http.StatusOK, resp2.StatusCode)

	// New connection is refused immediately.
	freshClient := &http.Client{
		Transport: &http.Transport{DisableKeepAlives: true},
		Timeout:   2 * time.Second,
	}
	freshResp, freshErr := freshClient.Do(mcpDiscoverRequest(t, "http://"+addr+zemcp.Endpoint))
	if freshResp != nil {
		_ = freshResp.Body.Close()
	}
	assert.Error(t, freshErr, "new TCP connection from refused source must fail after live swap")
}

func TestMCPSourceAccessRefusesBeforeTLSHandshake(t *testing.T) {
	certFile, keyFile := writeMCPTLSPair(t, t.TempDir())
	_, tlsErr := loadMCPTLSConfig(certFile, keyFile)
	require.NoError(t, tlsErr)

	denyLoopback, err := sourceaccess.Build("environment mcp", []string{"192.0.2.0/24"}, nil, policygroup.Lookup{})
	require.NoError(t, err)
	allowLoopback, err := sourceaccess.Build("environment mcp", []string{"127.0.0.1/32"}, nil, policygroup.Lookup{})
	require.NoError(t, err)

	handle := startMCPServer(
		[]string{"127.0.0.1:0"},
		func(_ context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
			return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"ok":true}`)), nil
		},
		func() ([]zemcp.CommandInfo, error) { return nil, nil },
		zemcp.StreamableConfig{Secret: testMCPSecret},
		certFile, keyFile,
		mcpStartExtras{sourceAccess: denyLoopback},
	)
	require.NotNil(t, handle)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = handle.Shutdown(ctx)
	})

	addr := handle.Addresses()[0]

	// TLS handshake from refused source must fail before server presents a certificate.
	var sawPeerCert atomic.Bool
	tlsDialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 2 * time.Second},
		Config: &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec // self-signed test certificate
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) > 0 {
					sawPeerCert.Store(true)
				}
				return nil
			},
		},
	}
	conn, dialErr := tlsDialer.DialContext(context.Background(), "tcp", addr)
	if conn != nil {
		_ = conn.Close()
	}
	assert.Error(t, dialErr, "refused source must not complete TLS handshake")
	assert.False(t, sawPeerCert.Load(), "refused source must be closed before TLS ServerHello/Certificate")

	// Swap live and verify HTTPS now succeeds on the same bound socket.
	handle.SetSourceAccess(allowLoopback)
	httpsClient := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // self-signed test certificate
		},
		Timeout: 3 * time.Second,
	}
	resp, err := httpsClient.Do(mcpDiscoverRequest(t, "https://"+addr+zemcp.Endpoint))
	require.NoError(t, err)
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
}
