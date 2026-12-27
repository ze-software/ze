// Design: docs/architecture/api/architecture.md -- gNMI multi-listener, VRF, and show gnmi
// Design: docs/architecture/bfd.md -- Listener follows VRF device of its network instance

package gnmi

import (
	"context"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/peer"

	gpb "github.com/openconfig/gnmi/proto/gnmi"

	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

type fakeGNMIListener struct {
	addr   net.Addr
	closed chan struct{}
	once   sync.Once
}

func newFakeGNMIListener(addr string) *fakeGNMIListener {
	tcpAddr, err := net.ResolveTCPAddr("tcp", addr)
	if err != nil {
		tcpAddr = &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 9339}
	}
	return &fakeGNMIListener{
		addr:   tcpAddr,
		closed: make(chan struct{}),
	}
}

func (l *fakeGNMIListener) Accept() (net.Conn, error) {
	<-l.closed
	return nil, net.ErrClosed
}

func (l *fakeGNMIListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *fakeGNMIListener) Addr() net.Addr { return l.addr }

func writeTestGNMITLS(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	dir := t.TempDir()
	certPEM, keyPEM, err := selfcert.GenerateWebCertWithAddr("127.0.0.1:0")
	require.NoError(t, err)
	certFile = filepath.Join(dir, "gnmi.pem")
	keyFile = filepath.Join(dir, "gnmi.key")
	require.NoError(t, os.WriteFile(certFile, certPEM, 0o600))
	require.NoError(t, os.WriteFile(keyFile, keyPEM, 0o600))
	return certFile, keyFile
}

// VALIDATES: spec-vrf-management-listeners AC-2, AC-6, AC-7, AC-22, AC-24 --
// gNMI opens EVERY configured server entry (not only the first), supports the
// exact same ip:port in default and mgmt simultaneously, migrates listeners
// live via Reconfigure (add, move, close all with empty slice, reopen on the
// same server, and absent-device refusal vs vrffollow.WithWait waiting state),
// and reports every listener in `show gnmi` with name, address,
// network-instance, and listening/waiting state.
// PREVENTS: gNMI silently ignoring extra server entries, colliding default and
// mgmt map keys on the same ip:port, or leaving closed listeners open.
// MUTATION: Bind only cfg.Listeners[0] in Server.Serve, or drop
// network-instance from the listener map key; both multi-listener and
// same-address-across-instances assertions fail.
func TestGNMIOpensEveryEntry(t *testing.T) {
	t.Run("real_tcp_multi_entry_and_reconfigure_close_reopen", func(t *testing.T) {
		ep1, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:0")
		require.NoError(t, err)
		ep2, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:0")
		require.NoError(t, err)

		tree := zeconfig.NewTree()
		gnmiBlock := tree.GetOrCreateContainer("environment").GetOrCreateContainer("gnmi")
		gnmiBlock.Set("enabled", "true")
		srvA := zeconfig.NewTree()
		srvA.Set("ip", "127.0.0.1")
		srvA.Set("port", "0")
		gnmiBlock.AddListEntry("server", "primary", srvA)

		srv := NewServer(Config{
			Listeners: []vrfnet.Endpoint{ep1, ep2},
			AuthMode:  zeconfig.GNMIAuthModeSecret,
			Secret:    testLoginSecret,
		}, treeFunc(tree), nil, nil, NewChangeNotifier())
		startTestServer(t, srv)
		t.Cleanup(srv.Stop)

		bound := srv.Addresses()
		require.Len(t, bound, 2, "gNMI must bind every configured listener entry")
		assert.NotEqual(t, bound[0].Address(), bound[1].Address())

		// Both bound listeners answer Capabilities RPCs.
		ctx := testLoginContext(t)
		for _, ep := range bound {
			resp, rpcErr := dialTestServer(t, ep.Address()).Capabilities(ctx, &gpb.CapabilityRequest{})
			require.NoError(t, rpcErr, "listener %s must serve gNMI", ep)
			assert.NotEmpty(t, resp.GetGNMIVersion())
		}

		// Reconfigure to close every listener (AC-24), keeping the server alive.
		require.NoError(t, srv.Reconfigure(t.Context(), nil))
		assert.Empty(t, srv.Addresses())
		stClosed := srv.Status()
		assert.False(t, stClosed.Enabled)
		assert.Empty(t, stClosed.Listeners)

		// Reopen on a fresh loopback port via Reconfigure.
		ep3, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "127.0.0.1:0")
		require.NoError(t, err)
		require.NoError(t, srv.Reconfigure(t.Context(), []vrfnet.Endpoint{ep3}))
		reopened := srv.Addresses()
		require.Len(t, reopened, 1)
		resp, err := dialTestServer(t, reopened[0].Address()).Capabilities(ctx, &gpb.CapabilityRequest{})
		require.NoError(t, err)
		assert.NotEmpty(t, resp.GetGNMIVersion())
		stOpen := srv.Status()
		assert.True(t, stOpen.Enabled)
		require.Len(t, stOpen.Listeners, 1)
		assert.Equal(t, reopened[0].Address(), stOpen.Listeners[0].Address)
		assert.Equal(t, networkinstance.DefaultName, stOpen.Listeners[0].NetworkInstance)
		assert.Equal(t, listenerStateListening, stOpen.Listeners[0].State)
	})

	t.Run("same_address_in_default_and_mgmt_and_show_gnmi_rows", func(t *testing.T) {
		certFile, keyFile := writeTestGNMITLS(t)
		mgmtScope, err := networkinstance.NamedScope("mgmt")
		require.NoError(t, err)
		defaultEp, err := vrfnet.NewEndpoint(networkinstance.DefaultScope(), "192.0.2.1:9339")
		require.NoError(t, err)
		mgmtEp, err := vrfnet.NewEndpoint(mgmtScope, "192.0.2.1:9339")
		require.NoError(t, err)

		var linksMu sync.Mutex
		links := map[string]int{"mgmt": 7}
		follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
			Clock: clock.RealClock{},
			Links: func() (map[string]int, error) {
				linksMu.Lock()
				defer linksMu.Unlock()
				return maps.Clone(links), nil
			},
			Looked: func(error) {},
			Unread: func(error) {},
		})
		stopFollower := follower.Start()
		t.Cleanup(stopFollower)

		tree := zeconfig.NewTree()
		gnmiBlock := tree.GetOrCreateContainer("environment").GetOrCreateContainer("gnmi")
		gnmiBlock.Set("enabled", "true")
		mainEntry := zeconfig.NewTree()
		mainEntry.Set("ip", "192.0.2.1")
		mainEntry.Set("port", "9339")
		gnmiBlock.AddListEntry("server", "main", mainEntry)
		mgmtEntry := zeconfig.NewTree()
		mgmtEntry.Set("ip", "192.0.2.1")
		mgmtEntry.Set("port", "9339")
		mgmtEntry.Set("network-instance", "mgmt")
		gnmiBlock.AddListEntry("server", "mgmt", mgmtEntry)

		var openMu sync.Mutex
		var openedDevices []string
		srv := NewServer(Config{
			Listeners: []vrfnet.Endpoint{defaultEp, mgmtEp},
			Follower:  follower,
			AuthMode:  zeconfig.GNMIAuthModeSecret,
			Secret:    testLoginSecret,
			CertFile:  certFile,
			KeyFile:   keyFile,
		}, treeFunc(tree), nil, nil, NewChangeNotifier())
		srv.openSocket = func(_ context.Context, device, _, addr string) (net.Listener, error) {
			openMu.Lock()
			openedDevices = append(openedDevices, device)
			openMu.Unlock()
			return newFakeGNMIListener(addr), nil
		}

		serveErrCh := make(chan error, 1)
		go func() { serveErrCh <- srv.Serve(vrffollow.WithWait(t.Context())) }()
		deadline := time.After(2 * time.Second)
		for len(srv.Addresses()) < 2 {
			select {
			case <-deadline:
				t.Fatal("gNMI server did not bind both endpoints in time")
			case err := <-serveErrCh:
				t.Fatalf("Serve returned early: %v", err)
			case <-time.After(5 * time.Millisecond):
			}
		}
		t.Cleanup(srv.Stop)

		assert.Equal(t, []vrfnet.Endpoint{defaultEp, mgmtEp}, srv.Addresses())
		st := srv.Status()
		assert.True(t, st.Enabled)
		require.Len(t, st.Listeners, 2)
		assert.Equal(t, ListenerStatus{
			Name:            "main",
			Address:         "192.0.2.1:9339",
			NetworkInstance: "default",
			State:           listenerStateListening,
		}, st.Listeners[0])
		assert.Equal(t, ListenerStatus{
			Name:            "mgmt",
			Address:         "192.0.2.1:9339",
			NetworkInstance: "mgmt",
			State:           listenerStateListening,
		}, st.Listeners[1])

		// Commit-mode Reconfigure refuses a new named-instance listener whose VRF device is absent.
		linksMu.Lock()
		delete(links, "mgmt")
		linksMu.Unlock()
		mgmtEp2, err := vrfnet.NewEndpoint(mgmtScope, "192.0.2.2:9339")
		require.NoError(t, err)
		err = srv.Reconfigure(t.Context(), []vrfnet.Endpoint{defaultEp, mgmtEp2})
		require.ErrorIs(t, err, vrffollow.ErrNoDevice)
		assert.Equal(t, []vrfnet.Endpoint{defaultEp, mgmtEp}, srv.Addresses(), "failed Reconfigure must keep prior listeners")

		// Waiting-mode Reconfigure (rollback / start) accepts absent device and reports waiting state in show gnmi.
		require.NoError(t, srv.Reconfigure(vrffollow.WithWait(t.Context()), []vrfnet.Endpoint{defaultEp, mgmtEp2}))
		stWaiting := srv.Status()
		require.Len(t, stWaiting.Listeners, 2)
		assert.Equal(t, listenerStateListening, stWaiting.Listeners[0].State)
		assert.Equal(t, listenerStateWaiting, stWaiting.Listeners[1].State)
		assert.Equal(t, "mgmt", stWaiting.Listeners[1].NetworkInstance)

		openMu.Lock()
		defer openMu.Unlock()
		assert.Contains(t, openedDevices, "")
		assert.Contains(t, openedDevices, "mgmt")
	})
}

// VALIDATES: spec-vrf-management-listeners AC-15 -- gNMI Set attaches the
// accepting listener's network instance (from vrfnet.TagAddrInstance on
// peer.LocalAddr) to sourceaccess.CommitOrigin.NetworkInstance.
// PREVENTS: a gNMI session in mgmt being judged against default-instance
// listeners during CheckCommitLockout.
// MUTATION: drop WithNetworkInstance(peerNetworkInstance(ctx)) from Set.
func TestGNMISetOriginCarriesNetworkInstance(t *testing.T) {
	var got sourceaccess.CommitOrigin
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "test-gnmi-network-instance",
		Judge: func(origin sourceaccess.CommitOrigin, _, _ map[string]any) error { got = origin; return nil },
	}))
	mgmtScope, err := networkinstance.NamedScope("mgmt")
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return &gnmiLockoutEditor{}, nil })
	srv := NewServer(Config{AuthMode: zeconfig.GNMIAuthModeSecret, Secret: "test-secret"}, nil, sessions, nil, nil)
	ctx := peer.NewContext(testWriteCallerContext(t.Context()), &peer.Peer{
		Addr:      &net.TCPAddr{IP: net.IPv4(198, 51, 100, 7), Port: 50000},
		LocalAddr: vrfnet.TagAddrInstance(&net.TCPAddr{IP: net.IPv4(10, 255, 0, 1), Port: 9339}, mgmtScope),
	})
	_, err = srv.Set(ctx, gnmiDummySetRequest())
	require.NoError(t, err)
	assert.Equal(t, netip.MustParseAddr("198.51.100.7"), got.RemoteAddr)
	assert.Equal(t, netip.MustParseAddr("10.255.0.1"), got.LocalAddr)
	assert.Equal(t, "mgmt", got.NetworkInstance)
}
