// Design: docs/architecture/config/yang-config-design.md -- per-server TACACS+ network-instance dialer binding and VRF failover
// Related: client.go, config.go, register_interface_use.go

package tacacs

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: ExtractConfig normalizes an omitted network-instance leaf to
// "default" and extracts a named network-instance verbatim.
// PREVENTS: TACACS+ server network-instance configuration being dropped.
func TestTACACSConfigNetworkInstance(t *testing.T) {
	tree := config.NewTree()
	tac := tree.GetOrCreateContainer("system").GetOrCreateContainer("authentication").GetOrCreateContainer("tacacs")

	srvDefault := config.NewTree()
	srvDefault.Set("key", "secret1")
	srvDefault.Set("source-address", "auto")
	tac.AddListEntry("server", "192.0.2.10", srvDefault)

	srvMgmt := config.NewTree()
	srvMgmt.Set("key", "secret2")
	srvMgmt.Set("source-address", "192.0.2.1")
	srvMgmt.Set("network-instance", "mgmt")
	tac.AddListEntry("server", "192.0.2.11", srvMgmt)

	cfg := ExtractConfig(tree)
	require.Len(t, cfg.Servers, 2)
	assert.Equal(t, ni.DefaultName, cfg.Servers[0].NetworkInstance)
	assert.Equal(t, "mgmt", cfg.Servers[1].NetworkInstance)
}

// VALIDATES: RegisterSourceAddress with SupportsNetworkInstance scopes TACACS+
// server source-address validation into default vs named network instances.
// PREVENTS: a TACACS+ server in mgmt being refused for using an IP on mgmt, or
// silently allowed to use a default-instance IP.
func TestTACACSInterfaceUseNetworkInstanceScoping(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	cases := []struct {
		name            string
		networkInstance string
		sourceAddress   string
		refused         bool
	}{
		{name: "mgmt server uses mgmt address", networkInstance: "mgmt", sourceAddress: "192.0.2.1", refused: false},
		{name: "mgmt server uses default address", networkInstance: "mgmt", sourceAddress: "192.0.2.2", refused: true},
		{name: "mgmt server uses auto", networkInstance: "mgmt", sourceAddress: "auto", refused: false},
		{name: "default server uses mgmt address", networkInstance: "default", sourceAddress: "192.0.2.1", refused: true},
		{name: "default server uses default address", networkInstance: "default", sourceAddress: "192.0.2.2", refused: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"system": {"authentication": {"tacacs": {"server": {"192.0.2.10": {
					"key": "secret",
					"source-address": "`+tc.sourceAddress+`",
					"network-instance": "`+tc.networkInstance+`"
				}}}}},
				"interface": {"ethernet": {
					"eth0": {"unit": {"0": {"ipv4": {"address": "192.0.2.1/24"}}}},
					"eth1": {"unit": {"0": {"ipv4": {"address": "192.0.2.2/24"}}}}
				}}}`), &root))

			err := ni.ValidateInterfaceUses(registry, root, []string{"ethernet"})
			if !tc.refused {
				require.NoError(t, err)
				return
			}
			_, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want operator refusal, got %v", err)
		})
	}
}

// VALIDATES: dialContext propagates network.NormalizeDevice(srv.NetworkInstance)
// onto RealDialer.Device for every TCP dial attempt.
// PREVENTS: TACACS+ connections ignoring server NetworkInstance when dialing.
func TestTACACSDialerDevicePropagation(t *testing.T) {
	origDial := dialTacacsContext
	t.Cleanup(func() { dialTacacsContext = origDial })

	var (
		mu      sync.Mutex
		devices []string
	)
	dialTacacsContext = func(ctx context.Context, dialer *network.RealDialer, nw, address string) (net.Conn, error) {
		mu.Lock()
		devices = append(devices, dialer.Device)
		mu.Unlock()
		return (&net.Dialer{}).DialContext(ctx, nw, address)
	}

	key := []byte("shared-secret")
	srv := newTestServer(t, key, func(_ PacketHeader, _ []byte) []byte {
		return []byte{AuthenStatusPass, 0, 0, 0, 0, 0}
	})
	t.Cleanup(srv.close)

	client := NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{{Address: srv.addr(), Key: key, SourceAddress: "auto"}},
		Timeout: time.Second,
	})
	defer client.Close()

	for _, instance := range []string{"", "default", "mgmt"} {
		conn, err := client.dialContext(t.Context(), TacacsServer{
			Address:         srv.addr(),
			Key:             key,
			SourceAddress:   "auto",
			NetworkInstance: instance,
		})
		require.NoError(t, err)
		require.NoError(t, conn.Close())
	}

	mu.Lock()
	assert.Equal(t, []string{"", "", "mgmt"}, devices)
	mu.Unlock()
}

// VALIDATES: When server 1 names a non-default network-instance whose VRF device
// is absent, dialing server 1 fails without falling back to the default instance
// and failover succeeds on server 2.
// PREVENTS: a missing VRF device silently dialing TACACS+ in the default
// instance or blocking failover to reachable servers.
func TestTACACSAbsentVRFDeviceFailsOverWithoutDefaultFallback(t *testing.T) {
	key := []byte("shared-secret")

	// Listener 1 runs in the default instance; if Ze ever fell back to default
	// for server 1's absent VRF, it would accept a connection here.
	var srv1Accepted atomic.Int32
	srv1Ln := listenTCP(t)
	srv1Done := make(chan struct{})
	go func() {
		defer close(srv1Done)
		for {
			conn, err := srv1Ln.Accept()
			if err != nil {
				return
			}
			srv1Accepted.Add(1)
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() {
		closeIgnore(srv1Ln)
		<-srv1Done
	})

	srv2 := newTestServer(t, key, func(_ PacketHeader, _ []byte) []byte {
		return []byte{AuthenStatusPass, 0, 0, 0, 0, 0}
	})
	t.Cleanup(srv2.close)

	client := NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{
			{
				Address:         srv1Ln.Addr().String(),
				Key:             key,
				SourceAddress:   "auto",
				NetworkInstance: "vrf-absent",
			},
			{
				Address:         srv2.addr(),
				Key:             key,
				SourceAddress:   "auto",
				NetworkInstance: "default",
			},
		},
		Timeout: 300 * time.Millisecond,
	})
	defer client.Close()

	reply, err := client.Authenticate("alice", "pw", "ssh", "192.0.2.50")
	require.NoError(t, err)
	require.NotNil(t, reply)
	assert.Equal(t, uint8(AuthenStatusPass), reply.Status)
	assert.Zero(t, srv1Accepted.Load(), "server 1 in absent VRF must never fall back to default instance")

	// When only the absent-VRF server is present, Authenticate fails without touching default.
	onlyAbsent := NewTacacsClient(TacacsClientConfig{
		Servers: []TacacsServer{
			{
				Address:         srv1Ln.Addr().String(),
				Key:             key,
				SourceAddress:   "auto",
				NetworkInstance: "vrf-absent",
			},
		},
		Timeout: 300 * time.Millisecond,
	})
	defer onlyAbsent.Close()

	_, err = onlyAbsent.Authenticate("alice", "pw", "ssh", "192.0.2.50")
	require.Error(t, err)
	assert.Zero(t, srv1Accepted.Load(), "absent VRF must never fall back to default instance")
}
