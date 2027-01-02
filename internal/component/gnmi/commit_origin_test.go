// Design: docs/architecture/api/architecture.md -- gNMI commit origin metadata plumbing tests
// Related: set.go -- gnmiCommitFlags and Server.Set

package gnmi

import (
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// TestSurfaceCommitOriginPlumbing verifies gNMI Set refuses ze-commit-confirmed=true
// (no rollback window), parses ze-commit-force strictly as "true" or "1", and
// ignores spoofed IP headers.
//
// VALIDATES: AC-9 -- gNMI Set refuses confirmed=true and plumbs Force with socket-only RemoteAddr.
// PREVENTS: bypassing lockout guards via ze-commit-confirmed without rollback, loose boolean parsing, or header IP spoofing.
func TestSurfaceCommitOriginPlumbing(t *testing.T) {
	cases := []struct {
		name      string
		md        metadata.MD
		wantErr   bool
		wantForce bool
	}{
		{
			name:    "confirmed rejected",
			md:      metadata.Pairs("ze-commit-confirmed", "true", "ze-commit-force", "1", "x-forwarded-for", "203.0.113.99"),
			wantErr: true,
		},
		{
			name:      "force true",
			md:        metadata.Pairs("ze-commit-force", "1", "x-forwarded-for", "203.0.113.99"),
			wantForce: true,
		},
		{
			name:      "non-strict values stay false",
			md:        metadata.Pairs("ze-commit-confirmed", "yes", "ze-commit-force", "TRUE"),
			wantForce: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var called bool
			var got sourceaccess.CommitOrigin
			sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return &gnmiLockoutEditor{}, nil })
			sessions.SetCommitOriginHook(func(origin sourceaccess.CommitOrigin) error {
				called = true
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
			if tc.wantErr {
				require.Error(t, err)
				assert.Equal(t, codes.InvalidArgument, status.Code(err))
				assert.Contains(t, err.Error(), "confirmed commit is not supported over gNMI")
				assert.False(t, called, "refused confirmed commit must not invoke commit hook")
				return
			}
			require.NoError(t, err)
			assert.True(t, called)
			assert.Equal(t, sourceaccess.SurfaceGNMI, got.Surface)
			assert.Empty(t, got.Account, "secret mode must carry empty Account")
			assert.Equal(t, netip.MustParseAddr("198.51.100.7"), got.RemoteAddr)
			assert.False(t, got.Confirmed)
			assert.False(t, got.SupportsConfirm)
			assert.Equal(t, tc.wantForce, got.Force)
		})
	}

	t.Run("user mode carries authenticated account and ignores headers", func(t *testing.T) {
		var got sourceaccess.CommitOrigin
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return &gnmiLockoutEditor{}, nil })
		sessions.SetCommitOriginHook(func(origin sourceaccess.CommitOrigin) error {
			got = origin
			return nil
		})
		srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeUser}, nil, sessions, nil, nil)
		callerCtx := withCallerContext(t.Context(), callerContext{
			Caller: plugin.CallerIdentity{Username: "alice", Surface: audit.GNMI},
		})
		ctx := metadata.NewIncomingContext(
			peer.NewContext(callerCtx, &peer.Peer{
				Addr:      &net.TCPAddr{IP: net.IPv4(198, 51, 100, 7), Port: 50000},
				LocalAddr: &net.TCPAddr{IP: net.IPv4(10, 255, 0, 1), Port: 9339},
			}),
			metadata.Pairs("x-forwarded-user", "mallory", "username", "mallory"),
		)
		_, err := srv.Set(ctx, gnmiDummySetRequest())
		require.NoError(t, err)
		assert.Equal(t, "alice", got.Account)
		assert.NotEqual(t, aaa.ReservedSharedAPIUsername, got.Account)
	})
}
