// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard

package gnmi

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/peer"

	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- the commit of a gNMI Set carries the address
// of this router that the RPC reached.
// PREVENTS: a gNMI Set that moves that address and cuts the client off.
// MUTATION: drop WithLocalAddr from Set.
func TestGNMISetOriginCarriesLocalAddr(t *testing.T) {
	var got sourceaccess.CommitOrigin
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "test-local-addr",
		Judge: func(origin sourceaccess.CommitOrigin, _, _ map[string]any) error { got = origin; return nil },
	}))
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return &gnmiLockoutEditor{}, nil })
	srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, sessions, nil, nil)
	ctx := peer.NewContext(testWriteCallerContext(t.Context()), &peer.Peer{
		Addr:      &net.TCPAddr{IP: net.IPv4(198, 51, 100, 7), Port: 50000},
		LocalAddr: &net.TCPAddr{IP: net.IPv4(10, 255, 0, 1), Port: 9339},
	})
	_, err := srv.Set(ctx, gnmiDummySetRequest())
	require.NoError(t, err)
	assert.Equal(t, netip.MustParseAddr("198.51.100.7"), got.RemoteAddr)
	assert.Equal(t, netip.MustParseAddr("10.255.0.1"), got.LocalAddr)
}
