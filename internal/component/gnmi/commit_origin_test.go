// Design: docs/architecture/api/architecture.md -- gNMI commit origin metadata plumbing tests
// Related: set.go -- gnmiCommitFlags and Server.Set

package gnmi

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"

	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// TestSurfaceCommitOriginPlumbing verifies gNMI Set parses ze-commit-confirmed
// and ze-commit-force strictly as "true" or "1" and ignores spoofed IP headers.
//
// VALIDATES: AC-9 -- gNMI Set plumbs Confirmed/Force with socket-only RemoteAddr.
// PREVENTS: loose boolean parsing or client-header IP spoofing in gNMI Set.
func TestSurfaceCommitOriginPlumbing(t *testing.T) {
	cases := []struct {
		name          string
		md            metadata.MD
		wantConfirmed bool
		wantForce     bool
	}{
		{
			name:          "true values",
			md:            metadata.Pairs("ze-commit-confirmed", "true", "ze-commit-force", "1", "x-forwarded-for", "203.0.113.99"),
			wantConfirmed: true,
			wantForce:     true,
		},
		{
			name:          "non-strict values stay false",
			md:            metadata.Pairs("ze-commit-confirmed", "yes", "ze-commit-force", "TRUE"),
			wantConfirmed: false,
			wantForce:     false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got sourceaccess.CommitOrigin
			sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return &gnmiLockoutEditor{}, nil })
			sessions.SetCommitOriginHook(func(origin sourceaccess.CommitOrigin) error {
				got = origin
				return nil
			})
			srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, sessions, nil, nil)
			ctx := metadata.NewIncomingContext(
				peer.NewContext(testWriteCallerContext(t.Context()), &peer.Peer{
					Addr:      &net.TCPAddr{IP: net.IPv4(198, 51, 100, 7), Port: 50000},
					LocalAddr: &net.TCPAddr{IP: net.IPv4(10, 255, 0, 1), Port: 9339},
				}),
				tc.md,
			)
			_, err := srv.Set(ctx, gnmiDummySetRequest())
			require.NoError(t, err)
			assert.Equal(t, sourceaccess.SurfaceGNMI, got.Surface)
			assert.Equal(t, netip.MustParseAddr("198.51.100.7"), got.RemoteAddr)
			assert.Equal(t, tc.wantConfirmed, got.Confirmed)
			assert.Equal(t, tc.wantForce, got.Force)
		})
	}
}
