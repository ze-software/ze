//go:build linux

package network_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: Spec TDD plan (TestGuardedProgramNeverOpensResolvConf) and R-4 --
// inside a private Linux mount and network namespace with a live decoy DNS
// server placed in /etc/resolv.conf (first proven alive with a canary query),
// RealDialer, http.DefaultClient, CloneDefaultHTTPTransport, and
// NewHTTPTransport all reach the registered server and send zero packets to the
// decoy, while net.DefaultResolver refuses with network.LookupHost.
// PREVENTS: Any guarded network path silently consulting /etc/resolv.conf or
// contacting a host-configured DNS server on Linux.
func TestGuardedProgramNeverOpensResolvConf(t *testing.T) {
	if !userns.Enter(t) {
		return
	}

	const decoyIP = "127.0.0.2"
	decoyConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(decoyIP), Port: 53})
	require.NoError(t, err)
	t.Cleanup(func() { _ = decoyConn.Close() })

	var decoyHits atomic.Int64
	go serveDecoyDNS(decoyConn, &decoyHits)

	decoyFile := filepath.Join(t.TempDir(), "resolv.conf")
	decoyContent := "nameserver " + decoyIP + "\noptions timeout:1 attempts:1\n"
	require.NoError(t, os.WriteFile(decoyFile, []byte(decoyContent), 0o600))
	mountDecoyResolvConf(t, decoyFile)

	gotResolv, err := os.ReadFile("/etc/resolv.conf")
	require.NoError(t, err)
	require.Equal(t, decoyContent, string(gotResolv), "decoy /etc/resolv.conf must be active")

	// R-4 canary: prove the decoy actually receives Go resolver queries before
	// installing EnforceNoResolvConf, then reset its counter.
	canaryResolver := &net.Resolver{PreferGo: true}
	canaryCtx, canaryCancel := context.WithTimeout(t.Context(), 2*time.Second)
	_, _ = canaryResolver.LookupHost(canaryCtx, "canary.example.invalid")
	canaryCancel()
	require.Positive(t, decoyHits.Load(), "R-4 canary failed: decoy DNS server received no query")
	decoyHits.Store(0)

	// Install the guard and register Ze's DNS client.
	t.Cleanup(network.SetHostsFilePath(filepath.Join(t.TempDir(), "no-hosts")))
	t.Cleanup(network.EnforceNoResolvConf())
	t.Cleanup(network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == "service.example.invalid" && qtype == network.DNSTypeA {
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		}
		return nil, 0, "NOERROR", nil
	})))

	ln, err := network.Listen(t.Context(), "tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	srv := &http.Server{
		ReadHeaderTimeout: 2 * time.Second,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "ze-ok")
		}),
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	_, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)

	// 1. RealDialer connects to 127.0.0.1 via registered DNSClient.
	d := &network.RealDialer{Timeout: 2 * time.Second}
	conn, err := d.DialContext(t.Context(), "tcp", net.JoinHostPort("service.example.invalid", port))
	require.NoError(t, err)
	assert.Equal(t, ln.Addr().String(), conn.RemoteAddr().String())
	_ = conn.Close()

	url := "http://" + net.JoinHostPort("service.example.invalid", port) + "/"

	// 2. http.DefaultClient reaches the registered server.
	assertHTTPGetOK(t, http.DefaultClient, url, "ze-ok")

	// 3. Cloned transport reaches the registered server.
	assertHTTPGetOK(t, &http.Client{Transport: network.CloneDefaultHTTPTransport()}, url, "ze-ok")

	// 4. NewHTTPTransport reaches the registered server.
	tr, err := network.NewHTTPTransport(network.WithDialSource(network.SourceAddressAuto()))
	require.NoError(t, err)
	assertHTTPGetOK(t, &http.Client{Transport: tr}, url, "ze-ok")

	// 5. Unconverted net.DefaultResolver call refuses naming network.LookupHost.
	_, err = net.DefaultResolver.LookupHost(t.Context(), "unconverted.example.invalid")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network.LookupHost")

	assert.Zero(t, decoyHits.Load(), "decoy /etc/resolv.conf server must receive zero packets")
}

func assertHTTPGetOK(t *testing.T, client *http.Client, url, wantBody string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	require.NoError(t, err)
	resp, err := client.Do(req)
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	assert.Equal(t, wantBody, string(body))
}

func mountDecoyResolvConf(t *testing.T, decoyFile string) {
	t.Helper()
	const target = "/etc/resolv.conf"
	if err := syscall.Mount(decoyFile, target, "", syscall.MS_BIND, ""); err == nil {
		return
	}
	// If /etc/resolv.conf is a dangling symlink into a shadowed mount (such as
	// /run/systemd/resolve/stub-resolv.conf), materialize the target file inside
	// our private mount namespace and bind-mount onto it.
	linkTarget, linkErr := os.Readlink(target)
	if linkErr == nil {
		if !filepath.IsAbs(linkTarget) {
			linkTarget = filepath.Join(filepath.Dir(target), linkTarget)
		}
		if strings.HasPrefix(filepath.Clean(linkTarget), "/run/") {
			require.NoError(t, os.MkdirAll(filepath.Dir(linkTarget), 0o755))
			require.NoError(t, os.WriteFile(linkTarget, nil, 0o600))
			require.NoError(t, syscall.Mount(decoyFile, target, "", syscall.MS_BIND, ""))
			return
		}
	}
	t.Fatalf("bind-mount decoy over %s failed (linkErr=%v)", target, linkErr)
}

func serveDecoyDNS(conn *net.UDPConn, hits *atomic.Int64) {
	buf := make([]byte, 1500)
	for {
		n, addr, err := conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		hits.Add(1)
		resp := buildNXDomainReply(buf[:n])
		if len(resp) > 0 {
			_, _ = conn.WriteToUDP(resp, addr)
		}
	}
}

func buildNXDomainReply(req []byte) []byte {
	if len(req) < 12 {
		return nil
	}
	qEnd := 12
	for qEnd < len(req) {
		labelLen := int(req[qEnd])
		qEnd++
		if labelLen == 0 {
			break
		}
		if qEnd+labelLen > len(req) {
			return nil
		}
		qEnd += labelLen
	}
	if qEnd+4 > len(req) {
		return nil
	}
	qEnd += 4

	resp := make([]byte, qEnd)
	copy(resp, req[:qEnd])
	resp[2] = 0x81 // QR=1, RD=1
	resp[3] = 0x83 // RA=1, RCODE=3 (NXDOMAIN)
	resp[4] = 0
	resp[5] = 1
	for i := 6; i < 12; i++ {
		resp[i] = 0
	}
	return resp
}
