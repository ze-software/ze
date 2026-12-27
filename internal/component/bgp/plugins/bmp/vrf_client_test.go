// Design: docs/architecture/bfd.md -- BMP sender VRF device following, waiting reports, and immediate reconnect wake
// Related: vrf_follow.go, sender.go, sender_config.go, register.go

package bmp

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/bmp/yang"
	"github.com/ze-software/ze/internal/component/config"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/network"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/vrffollow"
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

func serveBMPTestCollector(t *testing.T, handler func(net.Conn)) string {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)

	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			handler(conn)
		}
	})

	t.Cleanup(func() {
		_ = ln.Close()
		wg.Wait()
	})
	_, port, err := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, err)
	return port
}

// VALIDATES: the BGP YANG schema accepts network-instance under bgp bmp sender
// collector, and parseSenderConfig defaults omitted network-instance to "default"
// while extracting named network-instance values.
// PREVENTS: BMP collector network-instance configuration being dropped at YANG parse
// or JSON unmarshaling.
func TestBMPSenderConfigNetworkInstance(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	const lines = "" +
		"set bgp bmp sender collector c1 address 192.0.2.10\n" +
		"set bgp bmp sender collector c2 address 192.0.2.11\n" +
		"set bgp bmp sender collector c2 network-instance mgmt\n"

	tree, err := config.NewSetParser(schema).Parse(lines)
	require.NoError(t, err)

	raw, err := json.Marshal(tree.ToPluginMap())
	require.NoError(t, err)

	cfg, err := parseSenderConfig(string(raw))
	require.NoError(t, err)
	require.Len(t, cfg.Collectors, 2)
	assert.Equal(t, ni.DefaultName, cfg.Collectors["c1"].NetworkInstance)
	assert.Equal(t, "mgmt", cfg.Collectors["c2"].NetworkInstance)
}

// VALIDATES: RegisterSourceAddress on bgp/bmp/sender/collector[*] validates
// collector source-address against each collector's configured network-instance.
// PREVENTS: a VRF-scoped BMP collector being refused for using an IP in its own
// VRF or silently accepted when using an IP from another VRF.
func TestBMPInterfaceUseNetworkInstanceScoping(t *testing.T) {
	registry, err := ni.NewRegistry([]ni.Instance{{Name: "mgmt", TableID: 1001, Interfaces: []string{"eth0"}}})
	require.NoError(t, err)

	cases := []struct {
		name            string
		networkInstance string
		sourceAddress   string
		refused         bool
	}{
		{name: "mgmt source ip in mgmt", networkInstance: "mgmt", sourceAddress: "192.0.2.1", refused: false},
		{name: "default source ip in mgmt", networkInstance: "mgmt", sourceAddress: "192.0.2.2", refused: true},
		{name: "auto source in mgmt", networkInstance: "mgmt", sourceAddress: "auto", refused: false},
		{name: "mgmt source ip in default", networkInstance: "default", sourceAddress: "192.0.2.1", refused: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(`{
				"bgp": {"bmp": {"sender": {"collector": {"noc": {
					"address": "192.0.2.10",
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

// VALIDATES: Changing a collector's network-instance bounces only that collector's
// session (sending Termination on the old connection and dialing with the new
// Device), while leaving unchanged collectors connected.
// PREVENTS: a VRF change silently staying on the old VRF or disrupting unrelated
// collector sessions.
func TestBMPSenderReloadNetworkInstanceBouncesOnlyChangedCollector(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	c1Conns := make(chan string, 4)
	c1Terms := make(chan struct{}, 2)
	c1Done := make(chan struct{})
	defer close(c1Done)

	port1 := serveBMPTestCollector(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		msg, err := readBMPFromPipe(conn)
		if err != nil {
			return
		}
		if _, ok := msg.(*Initiation); !ok {
			return
		}
		c1Conns <- "init"
		next, err := readBMPFromPipe(conn)
		if err == nil {
			if _, ok := next.(*Termination); ok {
				c1Terms <- struct{}{}
			}
		}
		select {
		case <-c1Done:
		default:
		}
	})

	var c2Conns atomic.Int32
	var c2Terms atomic.Int32
	c2Ready := make(chan struct{}, 2)
	c2Close := make(chan struct{})
	t.Cleanup(func() { close(c2Close) })

	port2 := serveBMPTestCollector(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		msg, err := readBMPFromPipe(conn)
		if err != nil {
			return
		}
		if _, ok := msg.(*Initiation); !ok {
			return
		}
		c2Conns.Add(1)
		c2Ready <- struct{}{}
		for {
			_ = conn.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
			next, readErr := readBMPFromPipe(conn)
			if readErr == nil {
				if _, ok := next.(*Termination); ok {
					c2Terms.Add(1)
					return
				}
				continue
			}
			select {
			case <-c2Close:
				return
			default:
			}
			var ne net.Error
			if errors.As(readErr, &ne) && ne.Timeout() {
				continue
			}
			return
		}
	})

	var devicesMu sync.Mutex
	var devices []string

	bp := &bmpPlugin{
		state:  newBMPState(),
		stopCh: make(chan struct{}),
		links:  func() (map[string]int, error) { return map[string]int{"mgmt": 7}, nil },
		vrfDialFn: func(ctx context.Context, d *network.RealDialer, addr string) (net.Conn, error) {
			devicesMu.Lock()
			devices = append(devices, d.Device)
			devicesMu.Unlock()
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
	}
	t.Cleanup(bp.stopSenders)

	cfg1 := &senderConfig{
		RouteMonitoringPolicy: policyAll,
		StatisticsTimeout:     statisticsTimeoutOff,
		Collectors: map[string]collectorConfig{
			"c1": {Address: "127.0.0.1", Port: port1, SourceAddress: "auto", NetworkInstance: ni.DefaultName},
			"c2": {Address: "127.0.0.1", Port: port2, SourceAddress: "auto", NetworkInstance: ni.DefaultName},
		},
	}
	bp.applySenderConfig(&senderConfig{}, cfg1)

	select {
	case <-c1Conns:
	case <-time.After(2 * time.Second):
		t.Fatal("c1 did not send initial Initiation")
	}
	select {
	case <-c2Ready:
	case <-time.After(2 * time.Second):
		t.Fatal("c2 did not send initial Initiation")
	}

	cfg2 := &senderConfig{
		RouteMonitoringPolicy: policyAll,
		StatisticsTimeout:     statisticsTimeoutOff,
		Collectors: map[string]collectorConfig{
			"c1": {Address: "127.0.0.1", Port: port1, SourceAddress: "auto", NetworkInstance: "mgmt"},
			"c2": {Address: "127.0.0.1", Port: port2, SourceAddress: "auto", NetworkInstance: ni.DefaultName},
		},
	}
	bp.applySenderConfig(cfg1, cfg2)

	select {
	case <-c1Terms:
	case <-time.After(2 * time.Second):
		t.Fatal("c1 old session did not send Termination on network-instance change")
	}
	select {
	case <-c1Conns:
	case <-time.After(2 * time.Second):
		t.Fatal("c1 new session did not send Initiation after network-instance change")
	}

	require.Eventually(t, func() bool {
		devicesMu.Lock()
		defer devicesMu.Unlock()
		return slices.Contains(devices, "mgmt")
	}, 2*time.Second, 10*time.Millisecond)

	assert.Equal(t, int32(1), c2Conns.Load(), "unchanged collector c2 must not reconnect")
	assert.Zero(t, c2Terms.Load(), "unchanged collector c2 must not receive Termination")
}

// VALIDATES: senderSession.run sets dialer.Device and refuses an absent VRF device
// without falling back to the default instance, while connecting on default.
// PREVENTS: BMP collector traffic for an absent VRF escaping over the default router.
func TestBMPAbsentVRFDeviceRefusesWithoutDefaultFallback(t *testing.T) {
	var hits atomic.Int32
	gotInit := make(chan struct{}, 2)

	port := serveBMPTestCollector(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		hits.Add(1)
		msg, err := readBMPFromPipe(conn)
		if err != nil {
			return
		}
		if _, ok := msg.(*Initiation); ok {
			gotInit <- struct{}{}
		}
	})

	absent := newSenderSession("absent", collectorConfig{
		Address:         "127.0.0.1",
		Port:            port,
		SourceAddress:   "auto",
		NetworkInstance: "vrf-absent",
	})
	absent.retryWait = 20 * time.Millisecond

	var wg sync.WaitGroup
	wg.Go(absent.run)
	time.Sleep(100 * time.Millisecond)
	absent.stop()
	wg.Wait()
	assert.Zero(t, hits.Load(), "absent VRF device must never fall back to default instance")

	def := newSenderSession("default", collectorConfig{
		Address:         "127.0.0.1",
		Port:            port,
		SourceAddress:   "auto",
		NetworkInstance: ni.DefaultName,
	})
	def.retryWait = 20 * time.Millisecond
	wg.Go(def.run)

	select {
	case <-gotInit:
	case <-time.After(2 * time.Second):
		t.Fatal("default-instance BMP sender did not send Initiation")
	}
	def.stop()
	wg.Wait()
	assert.Equal(t, int32(1), hits.Load())
}

// VALIDATES: When a BMP collector uses a non-default network-instance, vrffollow
// raises CodeListenerInstanceDevice with MissingDeviceFix while absent, wakes the
// sender immediately on VRF arrival (clearing the warning), closes an active session
// immediately on VRF disappearance, and reconnects immediately when recreated.
// PREVENTS: stale BMP TCP sessions on deleted VRFs, slow recovery over the 30s
// reconnect timer, or missing operator waiting warnings.
func TestBMPVRFFollowTeardownImmediateWakeAndWaitingReport(t *testing.T) {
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

	var holdFirst atomic.Bool
	holdFirst.Store(true)
	firstConnected := make(chan struct{}, 2)
	connClosed := make(chan struct{}, 2)
	reconnected := make(chan struct{}, 2)

	port := serveBMPTestCollector(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		msg, err := readBMPFromPipe(conn)
		if err != nil {
			return
		}
		if _, ok := msg.(*Initiation); !ok {
			return
		}
		if holdFirst.Swap(false) {
			firstConnected <- struct{}{}
			buf := make([]byte, 64)
			for {
				if _, readErr := conn.Read(buf); readErr != nil {
					connClosed <- struct{}{}
					return
				}
			}
		}
		reconnected <- struct{}{}
	})

	type dialAttempt struct {
		device string
	}
	dials := make(chan dialAttempt, 8)

	bp := &bmpPlugin{
		state:  newBMPState(),
		stopCh: make(chan struct{}),
		links:  readLinks,
		vrfDialFn: func(ctx context.Context, d *network.RealDialer, addr string) (net.Conn, error) {
			dials <- dialAttempt{device: d.Device}
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
	}
	t.Cleanup(bp.stopSenders)

	cfg := &senderConfig{
		RouteMonitoringPolicy: policyAll,
		StatisticsTimeout:     statisticsTimeoutOff,
		Collectors: map[string]collectorConfig{
			"c1": {Address: "127.0.0.1", Port: port, SourceAddress: "auto", NetworkInstance: "mgmt"},
		},
	}

	// 1. Start while mgmt is absent: CodeListenerInstanceDevice raised, no dial attempted.
	bp.applySenderConfig(&senderConfig{}, cfg)
	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice &&
				warn.NetworkInstance == "mgmt" &&
				warn.Source == bmpPluginName &&
				warn.Fix == ni.MissingDeviceFix() {
				return true
			}
		}
		return false
	}, 2*time.Second, 10*time.Millisecond)
	assert.Empty(t, dials, "absent VRF device must prevent dial attempts")

	// 2. Device mgmt created: waiting warning clears and sender dials immediately
	// with Device="mgmt".
	setLinks(map[string]int{"mgmt": 7})
	bus.publishMgmt(ifaceevents.EventCreated)

	select {
	case attempt := <-dials:
		assert.Equal(t, "mgmt", attempt.device)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate BMP dial wake on VRF creation")
	}

	select {
	case <-firstConnected:
	case <-time.After(2 * time.Second):
		t.Fatal("BMP sender did not deliver Initiation after VRF creation")
	}

	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice && warn.NetworkInstance == "mgmt" {
				return false
			}
		}
		return true
	}, 2*time.Second, 10*time.Millisecond)

	// 3. Device mgmt disappears while session is open: active connection closes
	// immediately and CodeListenerInstanceDevice is re-raised.
	setLinks(map[string]int{})
	bus.publishMgmt(ifaceevents.EventDown)

	select {
	case <-connClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("active BMP connection was not closed immediately on VRF disappearance")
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

	// 4. Device mgmt recreated with new index: waiting warning clears and sender
	// reconnects immediately without waiting reconnectMin (30s).
	setLinks(map[string]int{"mgmt": 11})
	bus.publishMgmt(ifaceevents.EventCreated)

	select {
	case attempt := <-dials:
		assert.Equal(t, "mgmt", attempt.device)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate BMP reconnect wake on VRF recreation")
	}

	select {
	case <-reconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("BMP sender did not deliver Initiation after VRF recreation")
	}

	require.Eventually(t, func() bool {
		for _, warn := range report.Warnings() {
			if warn.Code == vrffollow.CodeListenerInstanceDevice && warn.NetworkInstance == "mgmt" {
				return false
			}
		}
		return true
	}, 2*time.Second, 10*time.Millisecond)

	// 5. Stopping senders clears any standing waiting warnings.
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

	bp.stopSenders()
	for _, warn := range report.Warnings() {
		assert.NotEqual(t, vrffollow.CodeListenerInstanceDevice, warn.Code)
	}
}

// VALIDATES: When a VRF device exists before its member interface/address
// arrives so an initial BMP dial fails and enters reconnectMin (30s) backoff,
// ifaceevents.EventInstanceAddrAdded wakes the backing-off sender immediately,
// while an already-connected sender is left undisturbed.
// PREVENTS: BMP remaining disconnected for 30s after VRF recreation.
func TestBMPInstanceAddrAddedWakesBackingOffVRFSender(t *testing.T) {
	origBus := getEventBus()
	bus := newVRFTestLinkBus()
	setEventBus(bus)
	t.Cleanup(func() { setEventBus(origBus) })

	connected := make(chan struct{}, 2)
	port := serveBMPTestCollector(t, func(conn net.Conn) {
		defer func() { _ = conn.Close() }()
		msg, err := readBMPFromPipe(conn)
		if err != nil {
			return
		}
		if _, ok := msg.(*Initiation); !ok {
			return
		}
		connected <- struct{}{}
		buf := make([]byte, 64)
		for {
			if _, readErr := conn.Read(buf); readErr != nil {
				return
			}
		}
	})

	var (
		failFirst atomic.Bool
		dials     = make(chan string, 8)
	)
	failFirst.Store(true)

	bp := &bmpPlugin{
		state:  newBMPState(),
		stopCh: make(chan struct{}),
		links: func() (map[string]int, error) {
			return map[string]int{"mgmt": 7}, nil
		},
		vrfDialFn: func(ctx context.Context, d *network.RealDialer, addr string) (net.Conn, error) {
			dials <- d.Device
			if failFirst.Swap(false) {
				return nil, errors.New("connect: network is unreachable")
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
	}
	t.Cleanup(bp.stopSenders)

	cfg := &senderConfig{
		RouteMonitoringPolicy: policyAll,
		StatisticsTimeout:     statisticsTimeoutOff,
		Collectors: map[string]collectorConfig{
			"c1": {Address: "127.0.0.1", Port: port, SourceAddress: "auto", NetworkInstance: "mgmt"},
		},
	}
	bp.applySenderConfig(&senderConfig{}, cfg)

	// 1. Initial dial runs against empty VRF, fails, and records a down reason in backoff.
	select {
	case dev := <-dials:
		assert.Equal(t, "mgmt", dev)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for initial BMP dial attempt")
	}
	require.Eventually(t, func() bool {
		bp.mu.RLock()
		defer bp.mu.RUnlock()
		return len(bp.senders) == 1 && bp.senders[0].downReason() != ""
	}, 2*time.Second, 10*time.Millisecond)

	// 2. EventInstanceAddrAdded wakes the backing-off sender immediately.
	bus.publishMgmt(ifaceevents.EventInstanceAddrAdded)
	select {
	case dev := <-dials:
		assert.Equal(t, "mgmt", dev)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for BMP dial wake on EventInstanceAddrAdded")
	}
	select {
	case <-connected:
	case <-time.After(2 * time.Second):
		t.Fatal("BMP sender did not connect after EventInstanceAddrAdded wake")
	}

	// 3. A subsequent EventInstanceAddrAdded does not disturb an already-connected sender.
	bus.publishMgmt(ifaceevents.EventInstanceAddrAdded)
	select {
	case extra := <-dials:
		t.Fatalf("unexpected extra BMP dial %q for connected sender", extra)
	case <-time.After(150 * time.Millisecond):
	}
}
