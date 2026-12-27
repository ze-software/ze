// Design: docs/architecture/bfd.md -- RPKI RTR VRF device following, waiting reports, and immediate reconnect wake
// Related: vrf_follow.go, rtr_session.go, rpki_config.go, register_cache_zone.go

package rpki

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type vrfTestLinkBus struct {
	mu       sync.Mutex
	handlers map[string][]func(any)
}

func newVRFTestLinkBus() *vrfTestLinkBus {
	return &vrfTestLinkBus{handlers: make(map[string][]func(any))}
}

func (b *vrfTestLinkBus) Emit(_, _ string, _ any) (int, error) { return 0, nil }

func (b *vrfTestLinkBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	if namespace != ifaceevents.Namespace {
		return func() {}
	}
	b.mu.Lock()
	b.handlers[eventType] = append(b.handlers[eventType], handler)
	b.mu.Unlock()
	return func() {}
}

func (b *vrfTestLinkBus) publishMgmt(eventType string) {
	b.mu.Lock()
	hs := append([]func(any){}, b.handlers[eventType]...)
	b.mu.Unlock()
	const payload = `{"name":"mgmt","unit":0,"type":"vrf"}`
	for _, h := range hs {
		h(payload)
	}
}

// VALIDATES: parseRPKIConfig normalizes omitted network-instance to "default" and
// extracts named network-instance values; validateRPKISections accepts named instances.
// PREVENTS: RTR cache-server network-instance configuration being dropped at parse or verify.
func TestRPKIConfigNetworkInstance(t *testing.T) {
	tree := config.NewTree()
	rpkiNode := tree.GetOrCreateContainer("bgp").GetOrCreateContainer("rpki")

	cs1 := config.NewTree()
	cs1.Set("source-address", "auto")
	cs1.Set("trusted-network", "true")
	rpkiNode.AddListEntry("cache-server", "192.0.2.10", cs1)

	cs2 := config.NewTree()
	cs2.Set("source-address", "192.0.2.1")
	cs2.Set("trusted-network", "true")
	cs2.Set("network-instance", "mgmt")
	rpkiNode.AddListEntry("cache-server", "192.0.2.11", cs2)

	rawBytes, err := json.Marshal(tree.ToPluginMap())
	require.NoError(t, err)
	raw := string(rawBytes)

	cfg, err := parseRPKIConfig(raw)
	require.NoError(t, err)
	require.Len(t, cfg.CacheServers, 2)

	byAddr := make(map[string]cacheServerConfig, len(cfg.CacheServers))
	for _, cs := range cfg.CacheServers {
		byAddr[cs.Address] = cs
	}
	assert.Equal(t, ni.DefaultName, byAddr["192.0.2.10"].NetworkInstance)
	assert.Equal(t, "mgmt", byAddr["192.0.2.11"].NetworkInstance)

	require.NoError(t, validateRPKISections([]sdk.ConfigSection{{Root: configRootBGP, Data: raw}}))
}

// VALIDATES: RegisterSourceAddress and register_cache_zone both scope RPKI
// cache-server source-address and link-local zone validation to each entry's
// configured network-instance.
// PREVENTS: a VRF-scoped cache server being refused for using an address/zone in
// its own VRF or silently accepted when using an address/zone in another VRF.
func TestRPKIInterfaceUseNetworkInstanceScoping(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	cases := []struct {
		name            string
		networkInstance string
		cacheAddress    string
		sourceAddress   string
		refused         bool
	}{
		{name: "mgmt source ip in mgmt", networkInstance: "mgmt", cacheAddress: "192.0.2.10", sourceAddress: "192.0.2.1", refused: false},
		{name: "default source ip in mgmt", networkInstance: "mgmt", cacheAddress: "192.0.2.10", sourceAddress: "192.0.2.2", refused: true},
		{name: "auto source in mgmt", networkInstance: "mgmt", cacheAddress: "192.0.2.10", sourceAddress: "auto", refused: false},
		{name: "mgmt source ip in default", networkInstance: "default", cacheAddress: "192.0.2.10", sourceAddress: "192.0.2.1", refused: true},
		{name: "mgmt link-local zone in mgmt", networkInstance: "mgmt", cacheAddress: "fe80::1%eth0", sourceAddress: "auto", refused: false},
		{name: "default link-local zone in mgmt", networkInstance: "mgmt", cacheAddress: "fe80::1%eth1", sourceAddress: "auto", refused: true},
		{name: "mgmt link-local zone in default", networkInstance: "default", cacheAddress: "fe80::1%eth0", sourceAddress: "auto", refused: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"bgp": {"rpki": {"cache-server": {"`+tc.cacheAddress+`": {
					"source-address": "`+tc.sourceAddress+`",
					"trusted-network": "true",
					"network-instance": "`+tc.networkInstance+`"
				}}}},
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

// VALIDATES: sameRTRTransport treats a cache-server network-instance change as a
// transport change (while normalizing "" and "default"), and replaceConfig
// replaces the running RTR session generation when network-instance changes.
// PREVENTS: a reload moving an RPKI cache server to another VRF silently keeping
// the old session on the previous VRF.
func TestRPKISameRTRTransportNetworkInstance(t *testing.T) {
	port, _ := serveRTR(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		response, end := cacheResponsePDU(), endOfDataPDU()
		_, _ = conn.Write(append(response, end...))
	})

	a := &rpkiConfig{CacheServers: []cacheServerConfig{{
		Address: "127.0.0.1", Port: port, Preference: 100, SourceAddress: "auto", TrustedNetwork: true, NetworkInstance: "",
	}}}
	b := &rpkiConfig{CacheServers: []cacheServerConfig{{
		Address: "127.0.0.1", Port: port, Preference: 100, SourceAddress: "auto", TrustedNetwork: true, NetworkInstance: ni.DefaultName,
	}}}
	c := &rpkiConfig{CacheServers: []cacheServerConfig{{
		Address: "127.0.0.1", Port: port, Preference: 100, SourceAddress: "auto", TrustedNetwork: true, NetworkInstance: "mgmt",
	}}}

	assert.True(t, sameRTRTransport(a, b))
	assert.False(t, sameRTRTransport(b, c))

	rp := newStatePlugin(t)
	rp.links = func() (map[string]int, error) { return map[string]int{"mgmt": 7}, nil }
	var devicesMu sync.Mutex
	var devices []string
	rp.vrfDialFn = func(ctx context.Context, d *network.RealDialer, addr string) (net.Conn, error) {
		devicesMu.Lock()
		devices = append(devices, d.Device)
		devicesMu.Unlock()
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}

	rp.startSessions(b)
	require.Eventually(t, func() bool {
		devicesMu.Lock()
		defer devicesMu.Unlock()
		return len(devices) >= 1
	}, 2*time.Second, 10*time.Millisecond)

	require.NoError(t, rp.replaceConfig(b, c))
	require.Eventually(t, func() bool {
		devicesMu.Lock()
		defer devicesMu.Unlock()
		return slices.Contains(devices, "mgmt")
	}, 2*time.Second, 10*time.Millisecond)
}

// VALIDATES: RTRSession.connectAndSync sets dialer.Device and refuses an absent
// VRF device without falling back to the default instance, while succeeding for
// the default instance.
// PREVENTS: RTR connections for a missing VRF silently escaping over the default router.
func TestRPKIAbsentVRFDeviceRefusesWithoutDefaultFallback(t *testing.T) {
	var hits atomic.Int32
	port, _ := serveRTR(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		hits.Add(1)
		query := make([]byte, pduResetQueryLen)
		if _, err := io.ReadFull(conn, query); err != nil {
			return
		}
		response, end := cacheResponsePDU(), endOfDataPDU()
		_, _ = conn.Write(append(response, end...))
	})

	roas, aspas := newROACache(), newASPACache()
	absentSess := newTestRTRSession(t, "127.0.0.1", port, 100, "auto", roas, aspas, make(chan struct{}))
	absentSess.networkInstance = "vrf-absent"
	require.Error(t, absentSess.syncOnce())
	assert.Zero(t, hits.Load(), "absent VRF device must never fall back to default instance")

	defaultSess := newTestRTRSession(t, "127.0.0.1", port, 100, "auto", roas, aspas, make(chan struct{}))
	defaultSess.networkInstance = ni.DefaultName
	require.NoError(t, defaultSess.syncOnce())
	assert.Equal(t, int32(1), hits.Load())
}

// VALIDATES: When an RTR cache server uses a non-default network-instance,
// vrffollow raises CodeListenerInstanceDevice with MissingDeviceFix while the VRF
// device is absent, wakes cacheGroup immediately on VRF arrival (clearing the
// warning without waiting the 600s retry interval), tears down an active RTR
// connection immediately on VRF disappearance, and reconnects immediately when
// the VRF device is recreated.
// PREVENTS: stale RTR connections on deleted VRF devices, slow recovery over the
// 600s retry timer, or missing operator waiting warnings.
func TestRPKIVRFFollowTeardownImmediateWakeAndWaitingReport(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	bus := newVRFTestLinkBus()
	prevBus := getEventBus()
	setEventBus(bus)
	t.Cleanup(func() { setEventBus(prevBus) })

	var (
		linksMu sync.Mutex
		links   = map[string]int{}
	)
	setLinks := func(next map[string]int) {
		linksMu.Lock()
		links = next
		linksMu.Unlock()
	}
	readLinks := func() (map[string]int, error) {
		linksMu.Lock()
		defer linksMu.Unlock()
		out := make(map[string]int, len(links))
		maps.Copy(out, links)
		return out, nil
	}

	var (
		holdOpenOnFirstSync atomic.Bool
		connClosed          = make(chan struct{}, 4)
		syncCompleted       = make(chan struct{}, 4)
	)
	holdOpenOnFirstSync.Store(true)

	portNum, _ := serveRTR(t, func(conn net.Conn) {
		query := make([]byte, pduResetQueryLen)
		if _, readErr := io.ReadFull(conn, query); readErr != nil {
			return
		}
		if holdOpenOnFirstSync.Swap(false) {
			// Send Cache Response so readLoop blocks on io.ReadFull until torn down.
			if _, writeErr := conn.Write(cacheResponsePDU()); writeErr != nil {
				return
			}
			buf := make([]byte, 16)
			_, _ = conn.Read(buf)
			connClosed <- struct{}{}
			return
		}
		response, end := cacheResponsePDU(), endOfDataPDU()
		_, _ = conn.Write(append(response, end...))
		syncCompleted <- struct{}{}
	})

	type dialAttempt struct {
		device string
	}
	dials := make(chan dialAttempt, 8)

	rp := newStatePlugin(t)
	rp.links = readLinks
	rp.vrfDialFn = func(ctx context.Context, d *network.RealDialer, addr string) (net.Conn, error) {
		dials <- dialAttempt{device: d.Device}
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}

	cfg := &rpkiConfig{CacheServers: []cacheServerConfig{{
		Address:         "127.0.0.1",
		Port:            portNum,
		Preference:      100,
		SourceAddress:   "auto",
		NetworkInstance: "mgmt",
		TrustedNetwork:  true,
	}}}

	// 1. Start while mgmt is absent: CodeListenerInstanceDevice raised, no dial attempted.
	rp.startSessions(cfg)
	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice &&
				warn.NetworkInstance == "mgmt" &&
				warn.Source == rpkiPluginName &&
				warn.Fix == ni.MissingDeviceFix() {
				return true
			}
		}
		return false
	}, 2*time.Second, 10*time.Millisecond)
	assert.Empty(t, dials, "absent VRF device must prevent dial attempts")

	// 2. Device mgmt is created: waiting warning clears and cacheGroup wakes
	// immediately (without waiting 600s retry interval), dialing with Device="mgmt".
	setLinks(map[string]int{"mgmt": 7})
	bus.publishMgmt(ifaceevents.EventCreated)

	select {
	case attempt := <-dials:
		assert.Equal(t, "mgmt", attempt.device)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate RTR dial wake on VRF creation")
	}

	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice && warn.NetworkInstance == "mgmt" {
				return false
			}
		}
		return true
	}, 2*time.Second, 10*time.Millisecond)

	// Wait until session reaches readLoop on the held-open connection.
	require.Eventually(t, func() bool {
		snaps := rp.snapshots()
		return len(snaps) == 1 && snaps[0].State == sessionEstablish
	}, 2*time.Second, 10*time.Millisecond)

	// 3. Device mgmt disappears while readLoop is blocked: active socket closes
	// immediately and CodeListenerInstanceDevice is re-raised.
	setLinks(map[string]int{})
	bus.publishMgmt(ifaceevents.EventDown)

	select {
	case <-connClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("active RTR connection was not closed immediately on VRF disappearance")
	}

	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice &&
				warn.NetworkInstance == "mgmt" &&
				warn.Fix == ni.MissingDeviceFix() {
				return true
			}
		}
		return false
	}, 2*time.Second, 10*time.Millisecond)

	// 4. Device mgmt is recreated with a new index: waiting warning clears and
	// cacheGroup wakes immediately without waiting 600s retry interval.
	setLinks(map[string]int{"mgmt": 11})
	bus.publishMgmt(ifaceevents.EventCreated)

	select {
	case attempt := <-dials:
		assert.Equal(t, "mgmt", attempt.device)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate RTR reconnect wake on VRF recreation")
	}

	select {
	case <-syncCompleted:
	case <-time.After(2 * time.Second):
		t.Fatal("RTR session did not complete sync after VRF recreation")
	}

	// 5. Stopping sessions clears any standing waiting warnings.
	setLinks(map[string]int{})
	bus.publishMgmt(ifaceevents.EventDown)
	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice && warn.NetworkInstance == "mgmt" {
				return true
			}
		}
		return false
	}, 2*time.Second, 10*time.Millisecond)

	rp.stopSessions()
	for _, warn := range report.Warnings() {
		assert.NotEqual(t, vrffollow.CodeListenerInstanceDevice, warn.Code)
	}
}

// VALIDATES: When a VRF device exists before its member interface/address
// arrives so an initial RTR dial fails and enters RetryInterval (600s),
// ifaceevents.EventInstanceAddrAdded wakes the backing-off VRF session
// immediately without waiting 600s, and leaves an already-synced holder untouched.
// PREVENTS: RPKI remaining disconnected for 10 minutes after VRF recreation.
func TestRPKIInstanceAddrAddedWakesFailedVRFSession(t *testing.T) {
	origBus := getEventBus()
	bus := newVRFTestLinkBus()
	setEventBus(bus)
	t.Cleanup(func() { setEventBus(origBus) })

	syncCompleted := make(chan struct{}, 4)
	portNum, _ := serveRTR(t, func(conn net.Conn) {
		query := make([]byte, pduResetQueryLen)
		if _, readErr := io.ReadFull(conn, query); readErr != nil {
			return
		}
		response, end := cacheResponsePDU(), endOfDataPDU()
		_, _ = conn.Write(append(response, end...))
		syncCompleted <- struct{}{}
	})

	var (
		failFirst atomic.Bool
		dials     = make(chan string, 8)
	)
	failFirst.Store(true)

	rp := newStatePlugin(t)
	rp.links = func() (map[string]int, error) {
		return map[string]int{"mgmt": 7}, nil
	}
	rp.vrfDialFn = func(ctx context.Context, d *network.RealDialer, addr string) (net.Conn, error) {
		dials <- d.Device
		if failFirst.Swap(false) {
			return nil, errors.New("connect: network is unreachable")
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	t.Cleanup(rp.stopSessions)

	cfg := &rpkiConfig{CacheServers: []cacheServerConfig{{
		Address:         "127.0.0.1",
		Port:            portNum,
		Preference:      100,
		SourceAddress:   "auto",
		NetworkInstance: "mgmt",
		TrustedNetwork:  true,
	}}}

	rp.startSessions(cfg)

	// 1. Initial dial runs against empty VRF, fails, and puts session in RetryInterval.
	select {
	case dev := <-dials:
		assert.Equal(t, "mgmt", dev)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial RTR dial attempt")
	}
	require.Eventually(t, func() bool {
		snaps := rp.snapshots()
		return len(snaps) == 1 && !snaps[0].NextRetry.IsZero() && !snaps[0].Synced
	}, 2*time.Second, 10*time.Millisecond)

	// 2. EventInstanceAddrAdded wakes the backing-off session immediately.
	bus.publishMgmt(ifaceevents.EventInstanceAddrAdded)
	select {
	case dev := <-dials:
		assert.Equal(t, "mgmt", dev)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for RTR dial wake on EventInstanceAddrAdded")
	}
	select {
	case <-syncCompleted:
	case <-time.After(2 * time.Second):
		t.Fatal("RTR session did not complete sync after EventInstanceAddrAdded wake")
	}
	require.Eventually(t, func() bool {
		snaps := rp.snapshots()
		return len(snaps) == 1 && snaps[0].Synced
	}, 2*time.Second, 10*time.Millisecond)

	// 3. A subsequent EventInstanceAddrAdded must not re-poll an already-synced holder.
	bus.publishMgmt(ifaceevents.EventInstanceAddrAdded)
	select {
	case extra := <-dials:
		t.Fatalf("unexpected extra RTR dial %q for already-synced holder", extra)
	case <-time.After(150 * time.Millisecond):
	}
}
