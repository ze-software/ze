// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard

package sourceaccess

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- an origin carries the address of this
// router that its session reached, unmapped and with its zone, beside the far end.
// PREVENTS: an address that is lost, or a malformed one taken for a real one.
// MUTATION: return o without the assignment in WithLocalAddr.
func TestCommitOriginCarriesLocalAddr(t *testing.T) {
	origin := RemoteCommitOrigin(SurfaceSSH, "alice", "198.51.100.7:50000", false, true)
	require.False(t, origin.LocalAddr.IsValid())
	for raw, want := range map[string]netip.Addr{
		"10.255.0.1:22":          netip.MustParseAddr("10.255.0.1"),
		"[::ffff:10.255.0.1]:22": netip.MustParseAddr("10.255.0.1"),
		"[fe80::1%eth0]:22":      netip.MustParseAddr("fe80::1%eth0"),
		"":                       {},
		"pipe":                   {},
	} {
		carried := origin.WithLocalAddr(raw)
		assert.Equal(t, want, carried.LocalAddr, "local address of %q", raw)
		assert.Equal(t, origin.RemoteAddr, carried.RemoteAddr)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- the address comes from the connection of
// an HTTP request, and a context that no HTTP server made has none.
// PREVENTS: a web, REST or MCP commit that is judged by the route alone.
// MUTATION: read http.ServerContextKey in HTTPLocalAddr.
func TestHTTPLocalAddrReadsTheConnection(t *testing.T) {
	assert.Empty(t, HTTPLocalAddr(t.Context()))

	got := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got <- HTTPLocalAddr(r.Context())
	}))
	defer server.Close()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, http.NoBody)
	require.NoError(t, err)
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	assert.Equal(t, server.Listener.Addr().String(), <-got)
}
