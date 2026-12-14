// Design: docs/architecture/config/yang-config-design.md -- Service blocks in shared containers
// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: register_hub_source_access.go -- bus/hub children block registration
// Related: managed_apply.go -- ApplyManagedListeners and SetSourceAccess serialization

package server

import (
	"context"
	"crypto/tls"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// TestPluginHubChildrenBlockRegistered verifies that bus/hub registers the
// plugin-hub children block covering server, allow-from, and deny-from while
// leaving client intact when a startup refusal hits allow-from or deny-from.
//
// VALIDATES: AC-35 -- bus/hub children block drops server, allow-from, and deny-from together while keeping client.
// PREVENTS: Startup refusal on bus/hub/allow-from or deny-from dropping bus/hub/client or failing whole-daemon boot.
func TestPluginHubChildrenBlockRegistered(t *testing.T) {
	t.Parallel()

	path, svc, matched := config.MatchServiceBlock("bus/hub/allow-from")
	require.True(t, matched)
	assert.Equal(t, "bus/hub", path)
	assert.Equal(t, "plugin-hub", svc)

	path, svc, matched = config.MatchServiceBlock("bus/hub/deny-from")
	require.True(t, matched)
	assert.Equal(t, "bus/hub", path)
	assert.Equal(t, "plugin-hub", svc)

	assert.True(t, config.ServiceBlockRemoves("bus/hub/allow-from", "bus/hub/server"))
	assert.True(t, config.ServiceBlockRemoves("bus/hub/allow-from", "bus/hub/allow-from"))
	assert.True(t, config.ServiceBlockRemoves("bus/hub/allow-from", "bus/hub/deny-from"))
	assert.False(t, config.ServiceBlockRemoves("bus/hub/allow-from", "bus/hub/client"))
	assert.False(t, config.ServiceBlockRemoves("bus/hub/allow-from", "bus/hub/client[edge-1]"))
}

// TestManagedServerSetSourceAccessConcurrentWithApply verifies that
// ApplyManagedListeners and SetSourceAccess serialize under s.mu so newly
// bound listeners never start open or keep a stale policy, and that a nil
// policy fails closed consistently on existing and newly bound listeners.
//
// VALIDATES: B3 -- race-free SetSourceAccess/ApplyManagedListeners and fail-closed nil policy.
// PREVENTS: Newly bound managed listeners bypassing SetSourceAccess or opening on nil policy.
func TestManagedServerSetSourceAccessConcurrentWithApply(t *testing.T) {
	t.Parallel()

	allowLoopback, err := sourceaccess.Build("bus hub", []string{"127.0.0.1/32"}, nil, policygroup.Lookup{})
	require.NoError(t, err)
	refuseLoopback, err := sourceaccess.Build("bus hub", []string{"192.0.2.0/24"}, nil, policygroup.Lookup{})
	require.NoError(t, err)

	clients := map[string]string{"edge-1": "managed-secret-00000001"}
	srv, err := NewManagedServer(ManagedServerConfig{
		Authority:    newTestCA(t),
		Store:        storage.CreateMemory(),
		SourceAccess: allowLoopback,
		Listeners: []ManagedListener{{
			Block:   "block-a",
			Addr:    "127.0.0.1:0",
			Clients: clients,
		}},
		ReadConfig: func(string) ([]byte, error) {
			return []byte("system { host \"edge-1\"; }\n"), nil
		},
	})
	require.NoError(t, err)
	require.NoError(t, srv.Start(t.Context()))
	t.Cleanup(srv.Stop)

	dialTLS := func(addr string) error {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		d := &tls.Dialer{
			NetDialer: &net.Dialer{
				LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.1")},
				Timeout:   2 * time.Second,
			},
			Config: &tls.Config{
				InsecureSkipVerify: true, //nolint:gosec // test only
				MinVersion:         tls.VersionTLS13,
			},
		}
		conn, dialErr := d.DialContext(ctx, "tcp", addr)
		if conn != nil {
			conn.Close() //nolint:errcheck // test cleanup
		}
		return dialErr
	}

	// nil policy must fail closed on newly bound listeners too.
	srv.SetSourceAccess(nil)
	planNil, err := srv.PrepareManagedListeners([]ManagedListener{{
		Block:   "block-nil",
		Addr:    "127.0.0.1:0",
		Clients: clients,
	}}, "")
	require.NoError(t, err)
	srv.ApplyManagedListeners(planNil)
	addrs := srv.Addrs()
	require.Len(t, addrs, 1)
	require.Error(t, dialTLS(addrs[0].String()), "nil policy must fail closed on newly bound managed listener")

	// Drive SetSourceAccess concurrently with ApplyManagedListeners under -race.
	planA, err := srv.PrepareManagedListeners([]ManagedListener{{
		Block:   "block-a",
		Addr:    "127.0.0.1:0",
		Clients: clients,
	}}, "")
	require.NoError(t, err)
	planB, err := srv.PrepareManagedListeners([]ManagedListener{{
		Block:   "block-b",
		Addr:    "127.0.0.1:0",
		Clients: clients,
	}}, "")
	require.NoError(t, err)

	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 12 {
			if i%2 == 0 {
				srv.ApplyManagedListeners(planA)
			} else {
				srv.ApplyManagedListeners(planB)
			}
		}
	})
	wg.Go(func() {
		for i := range 24 {
			switch i % 3 {
			case 0:
				srv.SetSourceAccess(allowLoopback)
			case 1:
				srv.SetSourceAccess(refuseLoopback)
			default:
				srv.SetSourceAccess(nil)
			}
		}
	})
	wg.Wait()

	// Final policy must govern every active listener without any stale listener left behind.
	srv.SetSourceAccess(refuseLoopback)
	for _, addr := range srv.Addrs() {
		require.Error(t, dialTLS(addr.String()), "listener %s must refuse 127.0.0.1 after concurrent swaps", addr)
	}

	srv.SetSourceAccess(allowLoopback)
	activeAddrs := srv.Addrs()
	require.NotEmpty(t, activeAddrs)
	require.NoError(t, dialTLS(activeAddrs[0].String()), "listener %s must admit 127.0.0.1 after allowing loopback", activeAddrs[0])
}
