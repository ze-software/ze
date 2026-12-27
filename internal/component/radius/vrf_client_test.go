// Design: docs/architecture/config/yang-config-design.md -- per-server RADIUS network-instance socket binding and VRF failover
// Related: client.go, config.go, register_interface_use.go

package radius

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

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: ExtractConfig normalizes an omitted network-instance leaf to
// "default" and extracts a named network-instance verbatim.
// PREVENTS: server network-instance configuration being dropped or left empty.
func TestRADIUSConfigNetworkInstance(t *testing.T) {
	inner := config.NewTree()

	srvDefault := config.NewTree()
	srvDefault.Set("key", "secret1")
	srvDefault.Set("source-address", "auto")
	inner.AddListEntry("server", "192.0.2.10", srvDefault)

	srvMgmt := config.NewTree()
	srvMgmt.Set("key", "secret2")
	srvMgmt.Set("source-address", "192.0.2.1")
	srvMgmt.Set("network-instance", "mgmt")
	inner.AddListEntry("server", "192.0.2.11", srvMgmt)

	cfg, err := ExtractConfig(radiusTree(inner))
	require.NoError(t, err)
	require.Len(t, cfg.Servers, 2)
	assert.Equal(t, ni.DefaultName, cfg.Servers[0].NetworkInstance)
	assert.Equal(t, "mgmt", cfg.Servers[1].NetworkInstance)
}

// VALIDATES: RegisterSourceAddress with SupportsNetworkInstance scopes RADIUS
// server source-address validation into default vs named network instances.
// PREVENTS: a RADIUS server in mgmt being refused for using an IP on mgmt, or
// silently allowed to use a default-instance IP.
func TestRADIUSInterfaceUseNetworkInstanceScoping(t *testing.T) {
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
				"system": {"authentication": {"radius": {"server": {"192.0.2.10": {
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

// VALIDATES: Client opens distinct UDP sockets keyed by (networkInstance,
// sourceAddress) for (vrfA, ip) vs (vrfB, ip), while sharing a single socket
// across "" and "default".
// PREVENTS: servers in different VRFs sharing one socket bound to the wrong VRF.
func TestRADIUSSocketKeyedByInstanceAndSource(t *testing.T) {
	origListen := listenUDPInDevice
	t.Cleanup(func() { listenUDPInDevice = origListen })

	var (
		mu     sync.Mutex
		opened []string
	)
	listenUDPInDevice = func(nw string, src network.SourceAddress, device string) (*net.UDPConn, error) {
		mu.Lock()
		opened = append(opened, nw+":"+device+":"+src.String())
		mu.Unlock()
		return net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	}

	src, err := network.ParseSourceAddress("127.0.0.1")
	require.NoError(t, err)

	client, err := NewClient(ClientConfig{
		Servers: []Server{
			{Address: "192.0.2.1:1812", SharedKey: []byte("k1"), SourceAddress: src, NetworkInstance: "vrfA"},
			{Address: "192.0.2.2:1812", SharedKey: []byte("k2"), SourceAddress: src, NetworkInstance: "vrfB"},
			{Address: "192.0.2.3:1812", SharedKey: []byte("k3"), SourceAddress: src, NetworkInstance: "vrfA"},
			{Address: "192.0.2.4:1812", SharedKey: []byte("k4"), SourceAddress: src, NetworkInstance: "default"},
			{Address: "192.0.2.5:1812", SharedKey: []byte("k5"), SourceAddress: src, NetworkInstance: ""},
		},
		Timeout: 200 * time.Millisecond,
		Retries: 1,
	})
	require.NoError(t, err)
	defer closeSilent(client)

	client.mu.Lock()
	sockCount := len(client.sockets)
	sockA := client.sockets[socketKey{instance: "vrfA", source: src}]
	sockB := client.sockets[socketKey{instance: "vrfB", source: src}]
	sockDefault := client.sockets[socketKey{instance: "", source: src}]
	client.mu.Unlock()

	assert.Equal(t, 3, sockCount, "expected one socket each for vrfA, vrfB, and default")
	require.NotNil(t, sockA)
	require.NotNil(t, sockB)
	require.NotNil(t, sockDefault)
	assert.NotSame(t, sockA, sockB)
	assert.NotSame(t, sockA, sockDefault)
	assert.NotSame(t, sockB, sockDefault)

	mu.Lock()
	assert.Len(t, opened, 3)
	assert.Contains(t, opened, "udp4:vrfA:127.0.0.1")
	assert.Contains(t, opened, "udp4:vrfB:127.0.0.1")
	assert.Contains(t, opened, "udp4::127.0.0.1")
	mu.Unlock()
}

// VALIDATES: When server 1 names a non-default network-instance whose VRF device
// is absent, opening/sending to server 1 fails without falling back to the
// default instance, marks server 1 as not answering, and fails over to server 2.
// PREVENTS: a missing VRF device silently sending RADIUS packets in the default
// instance or breaking failover to healthy servers.
func TestRADIUSAbsentVRFDeviceFailsOverWithoutDefaultFallback(t *testing.T) {
	secret := []byte("testing123")

	// Listener 1 runs in the default instance; if Ze ever fell back to default
	// for server 1's missing VRF, this listener would count a packet.
	pc1, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	defer closeSilent(pc1)
	var srv1Hits atomic.Int32
	srv1Done := make(chan struct{})
	go func() {
		defer close(srv1Done)
		buf := make([]byte, MaxPacketLen)
		for {
			_, _, readErr := pc1.ReadFromUDP(buf)
			if readErr != nil {
				return
			}
			srv1Hits.Add(1)
		}
	}()
	t.Cleanup(func() {
		_ = pc1.Close()
		<-srv1Done
	})

	srv2 := newReplyServer(t, secret, CodeAccessAccept, []Attr{{Type: AttrFilterID, Value: []byte("admin")}})
	defer srv2.close()

	client, err := NewClient(ClientConfig{
		Servers: []Server{
			{
				Address:         pc1.LocalAddr().String(),
				SharedKey:       secret,
				SourceAddress:   network.SourceAddressAuto(),
				NetworkInstance: "vrf-absent",
			},
			{
				Address:         srv2.addr,
				SharedKey:       secret,
				SourceAddress:   network.SourceAddressAuto(),
				NetworkInstance: "default",
			},
		},
		Timeout:       200 * time.Millisecond,
		Retries:       1,
		Purpose:       aaa.PurposeLogin,
		NASIdentifier: "nas-test",
	})
	require.NoError(t, err)
	defer closeSilent(client)

	auth, err := RandomAuthenticator()
	require.NoError(t, err)
	pkt := &Packet{
		Code:          CodeAccessRequest,
		Authenticator: auth,
		Attrs: []Attr{
			{Type: AttrUserName, Value: AttrString("alice")},
			{Type: AttrUserPassword, Value: []byte("pw")},
		},
	}

	resp, answeredBy, err := client.sendLogin(context.Background(), pkt, aaa.AnyServer, "")
	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Equal(t, uint8(CodeAccessAccept), resp.Code)
	assert.Equal(t, srv2.addr, answeredBy)
	assert.Zero(t, srv1Hits.Load(), "server 1 in absent VRF must never fall back to default instance")

	// When only the absent-VRF server is configured, Exchange fails without touching default.
	auth2, err := RandomAuthenticator()
	require.NoError(t, err)
	_, err = client.Exchange(context.Background(), &Packet{
		Code:          CodeAccessRequest,
		Identifier:    client.NextID(),
		Authenticator: auth2,
	}, Server{
		Address:         pc1.LocalAddr().String(),
		SharedKey:       secret,
		SourceAddress:   network.SourceAddressAuto(),
		NetworkInstance: "vrf-absent",
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, errServerSilent)
	assert.Zero(t, srv1Hits.Load(), "Exchange with absent VRF must never fall back to default instance")
}

// VALIDATES: Client tracks the kernel interface index on VRF-bound UDP sockets,
// evicts the stale socket and returns vrfBindError without falling back to the
// default instance while the VRF is absent, and opens a fresh VRF-bound socket
// once the VRF device is recreated with a new ifindex.
// PREVENTS: RADIUS authentication remaining wedged on a destroyed kernel
// SO_BINDTODEVICE socket after VRF delete and recreate until daemon restart.
func TestVRFClientRebindsSocketWhenDeviceIndexChanges(t *testing.T) {
	origListen := listenUDPInDevice
	origDevIdx := deviceIndexInVRF
	t.Cleanup(func() {
		listenUDPInDevice = origListen
		deviceIndexInVRF = origDevIdx
	})

	var (
		mu       sync.Mutex
		devIdx   = 11
		devErr   error
		openDevs []string
	)
	deviceIndexInVRF = func(device string) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		if devErr != nil {
			return 0, devErr
		}
		return devIdx, nil
	}
	listenUDPInDevice = func(nw string, src network.SourceAddress, device string) (*net.UDPConn, error) {
		mu.Lock()
		openDevs = append(openDevs, device)
		mu.Unlock()
		return net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	}

	secret := []byte("testing123")
	srv := newReplyServer(t, secret, CodeAccessAccept, []Attr{{Type: AttrFilterID, Value: []byte("admin")}})
	defer srv.close()

	vrfSrv := Server{
		Address:         srv.addr,
		SharedKey:       secret,
		SourceAddress:   network.SourceAddressAuto(),
		NetworkInstance: "mgmt",
	}
	client, err := NewClient(ClientConfig{
		Servers:       []Server{vrfSrv},
		Timeout:       200 * time.Millisecond,
		Retries:       1,
		Purpose:       aaa.PurposeLogin,
		NASIdentifier: "nas-test",
	})
	require.NoError(t, err)
	defer closeSilent(client)

	sendOne := func() (*Packet, error) {
		auth, err := RandomAuthenticator()
		require.NoError(t, err)
		return client.Exchange(context.Background(), &Packet{
			Code:          CodeAccessRequest,
			Identifier:    client.NextID(),
			Authenticator: auth,
			Attrs: []Attr{
				{Type: AttrUserName, Value: AttrString("raduser")},
				{Type: AttrUserPassword, Value: []byte("radpass")},
			},
		}, vrfSrv)
	}

	// Phase 1: VRF exists at ifindex 11 -> initial cached socket works.
	resp, err := sendOne()
	require.NoError(t, err)
	assert.Equal(t, uint8(CodeAccessAccept), resp.Code)

	key := socketKey{instance: "mgmt", source: network.SourceAddressAuto()}
	client.mu.Lock()
	sock1 := client.sockets[key]
	client.mu.Unlock()
	require.NotNil(t, sock1)
	assert.True(t, sock1.hasIfindex)
	assert.Equal(t, 11, sock1.ifindex)

	// Phase 2: VRF disappears -> cached socket is evicted and Exchange returns vrfBindError.
	mu.Lock()
	devErr = errors.New("ENODEV: no such VRF")
	mu.Unlock()
	_, err = sendOne()
	require.Error(t, err)
	assert.ErrorIs(t, err, errServerSilent)
	var bindErr vrfBindError
	assert.ErrorAs(t, err, &bindErr)

	client.mu.Lock()
	_, stillCached := client.sockets[key]
	client.mu.Unlock()
	assert.False(t, stillCached, "stale VRF socket must be evicted while VRF is absent")

	// Phase 3: VRF is recreated with new ifindex 12 -> fresh socket opens and succeeds.
	mu.Lock()
	devErr = nil
	devIdx = 12
	mu.Unlock()
	resp, err = sendOne()
	require.NoError(t, err)
	assert.Equal(t, uint8(CodeAccessAccept), resp.Code)

	client.mu.Lock()
	sock2 := client.sockets[key]
	client.mu.Unlock()
	require.NotNil(t, sock2)
	assert.NotSame(t, sock1, sock2)
	assert.Equal(t, 12, sock2.ifindex)

	mu.Lock()
	assert.Equal(t, []string{"mgmt", "mgmt"}, openDevs)
	mu.Unlock()
}
