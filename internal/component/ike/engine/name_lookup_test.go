// Design: docs/architecture/ike/ipsec-7-ikev2-engine.md -- IKE name lookups route through Ze's shared LookupHost
// Related: respond_names.go -- lookupNameFn
// Related: cycle_addr.go -- resolveRemoteFn
// Related: sa.go -- SA.remoteUDPAddr
// Related: certurl.go -- certURLClient
// Related: postauth_revocation.go -- ocspClient

package engine

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/network"
)

// TestIKENameLookupsUseSharedLookup verifies AC-3: respond_names lookupNameFn,
// cycle_addr resolveRemoteFn, SA.remoteUDPAddr, and certURLClient route
// hostnames exclusively through network.LookupHost and never fall back to Go's
// resolver.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-3, Section 3.
// PREVENTS: IPsec peers or certificate URLs resolving through /etc/resolv.conf.
func TestIKENameLookupsUseSharedLookup(t *testing.T) {
	restoreEmpty := network.RegisterDNSClient(nil)
	t.Cleanup(restoreEmpty)

	_, err := lookupNameFn(t.Context(), "peer.example.invalid")
	require.Error(t, err)

	_, err = resolveRemoteFn("peer.example.invalid")
	require.Error(t, err)

	// SA.remoteUDPAddr accepts numeric addresses only; a hostname with no
	// cycleRemote must return nil rather than querying any resolver.
	saHostOnly := &SA{PeerCfg: ipsec.SiteToSitePeer{RemoteAddress: "peer.example.test"}}
	assert.Nil(t, saHostOnly.remoteUDPAddr())

	saWithCycle := &SA{
		PeerCfg:     ipsec.SiteToSitePeer{RemoteAddress: "peer.example.test"},
		cycleRemote: net.IPv4(192, 0, 2, 50),
	}
	gotCycle := saWithCycle.remoteUDPAddr()
	require.NotNil(t, gotCycle)
	assert.Equal(t, "192.0.2.50", gotCycle.IP.String())

	saLiteral := &SA{PeerCfg: ipsec.SiteToSitePeer{RemoteAddress: "198.51.100.7"}}
	gotLiteral := saLiteral.remoteUDPAddr()
	require.NotNil(t, gotLiteral)
	assert.Equal(t, "198.51.100.7", gotLiteral.IP.String())

	// With a registered DNS client, both lookupNameFn and resolveRemoteFn
	// receive IPv4 answers from Ze's shared lookup.
	restoreDNS := network.RegisterDNSClient(network.DNSClientFunc(func(_ context.Context, name string, qtype uint16) ([]string, uint32, string, error) {
		if name == "peer.example.test" && qtype == network.DNSTypeA {
			return []string{"192.0.2.77"}, 60, "NOERROR", nil
		}
		if name == "cert.example.test" && qtype == network.DNSTypeA {
			return []string{"127.0.0.1"}, 60, "NOERROR", nil
		}
		return nil, 0, "NOERROR", nil
	}))
	t.Cleanup(restoreDNS)

	addrs, err := lookupNameFn(t.Context(), "peer.example.test")
	require.NoError(t, err)
	require.Equal(t, []netip.Addr{netip.MustParseAddr("192.0.2.77")}, addrs)

	remote, err := resolveRemoteFn("peer.example.test")
	require.NoError(t, err)
	assert.Equal(t, "192.0.2.77", remote.IP.String())

	// certURLClient resolves hostnames through LookupHost and still enforces
	// certURLDenied on the resolved numeric IP via WithDialCheckAddr.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
	require.NoError(t, err)

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://cert.example.test:"+port+"/cert", http.NoBody)
	require.NoError(t, err)
	resp, err := certURLClient(nil).Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.ErrorIs(t, err, errCertURLBlocked)

	reqAllow, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://cert.example.test:"+port+"/cert", http.NoBody)
	require.NoError(t, err)
	respAllow, err := certURLClient(curlLoopbackAllow()).Do(reqAllow)
	require.NoError(t, err)
	require.NoError(t, respAllow.Body.Close())
	assert.Equal(t, http.StatusOK, respAllow.StatusCode)
}
