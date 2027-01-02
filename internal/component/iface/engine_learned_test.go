// Design: docs/architecture/iface/management.md -- when the engine looks at a learned default route again
// Related: register.go -- runEngine, whose callbacks and link worker these tests drive
// Related: inertness_test.go -- the start and the stop of the engine
// Related: instance_route_test.go -- tableKernel, and the functions that runEngine calls

package iface

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	engineWait           = 10 * time.Second
	enginePoll           = 5 * time.Millisecond
	engineCompleteMethod = "ze-plugin-callback:config-complete"
	engineVerifyMethod   = "ze-plugin-callback:config-verify"
	engineApplyMethod    = "ze-plugin-callback:config-operation-apply"
	engineCard           = "dum0"
	engineGateway        = "192.0.2.1"
)

// engineKernel is a tableKernel that the workers of an engine use together. It has one card
// and no VRF device.
type engineKernel struct {
	*tableKernel
	mu    sync.Mutex
	links []InterfaceInfo
}

func newEngineKernel(t *testing.T) *engineKernel {
	t.Helper()
	vrfnet.MarkInUse()
	card := fakeIface{name: engineCard, linkType: "dummy", index: 4, state: LinkStateUp}
	k := &engineKernel{tableKernel: &tableKernel{instanceKernel: newInstanceKernel(t, card), routes: map[uint32][]routeCall{}}}
	links, err := k.fakeBackend.ListInterfaces()
	require.NoError(t, err)
	k.links = links
	return k
}

func (k *engineKernel) ListInterfaces() ([]InterfaceInfo, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.links), nil
}

func (k *engineKernel) ListInstanceDevices() ([]InstanceDevice, error) { return nil, nil }

func (k *engineKernel) AddRoute(device, destination, gateway string, metric int, proto rtproto.Proto) error {
	return k.AddRouteInTable(device, destination, gateway, metric, proto, mainRouteTable)
}

func (k *engineKernel) RemoveRoute(device, destination, gateway string, metric int, proto rtproto.Proto) error {
	return k.RemoveRouteInTable(device, destination, gateway, metric, proto, mainRouteTable)
}

func (k *engineKernel) ListRoutes(device, destination string) ([]RouteInfo, error) {
	return k.ListRoutesInTable(device, destination, mainRouteTable)
}

func (k *engineKernel) AddRouteInTable(device, destination, gateway string, metric int, proto rtproto.Proto, table uint32) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.tableKernel.AddRouteInTable(device, destination, gateway, metric, proto, table)
}

func (k *engineKernel) RemoveRouteInTable(device, destination, gateway string, metric int, proto rtproto.Proto, table uint32) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.tableKernel.RemoveRouteInTable(device, destination, gateway, metric, proto, table)
}

func (k *engineKernel) ListRoutesInTable(device, destination string, table uint32) ([]RouteInfo, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.tableKernel.ListRoutesInTable(device, destination, table)
}

func (k *engineKernel) AddAddress(device, cidr string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.tableKernel.AddAddress(device, cidr)
}

// ReplaceAddressWithLifetime writes the address where ListInterfaces reads it.
func (k *engineKernel) ReplaceAddressWithLifetime(device, cidr string, _, _ int) error {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.links = slices.Clone(k.links)
	for i := range k.links {
		if k.links[i].Name == device {
			k.links[i].Addresses = append(slices.Clone(k.links[i].Addresses), AddrInfo{Address: prefix.Addr().String(), PrefixLength: prefix.Bits()})
			return nil
		}
	}
	return errDeviceGone
}

func (k *engineKernel) hasAddress(device, cidr string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Contains(k.addrs[device], cidr)
}

// setMain makes these routes the whole of the main table.
func (k *engineKernel) setMain(routes ...routeCall) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.routes[mainRouteTable] = routes
}

func (k *engineKernel) mainIs(want ...routeCall) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Equal(k.routes[mainRouteTable], want)
}

func (k *engineKernel) wantMain(when string, want ...routeCall) {
	k.t.Helper()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.wantRoutes(when, mainRouteTable, want...)
}

// replaceCard puts another card with the same name in the kernel. The routes of the old one
// are gone, and the main table holds these.
func (k *engineKernel) replaceCard(index int, routes ...routeCall) {
	k.mu.Lock()
	defer k.mu.Unlock()
	for i := range k.links {
		k.links[i].Index = index
	}
	k.routes[mainRouteTable] = routes
}

// engineBus counts the sysctl writes that take the IPv6 default route from the kernel.
// onFirst runs during the first one.
type engineBus struct {
	*recordingEventBus
	onFirst func()

	countMu sync.Mutex
	writes  int
}

func (b *engineBus) Emit(namespace, eventType string, payload any) (int, error) {
	text, _ := payload.(string)
	if namespace == sysctlevents.Namespace && eventType == sysctlevents.EventDefault &&
		strings.Contains(text, engineCard+".ra_defrtr_metric") && strings.Contains(text, `"value":"4278198271"`) {
		b.countMu.Lock()
		b.writes++
		first := b.writes == 1
		b.countMu.Unlock()
		if first && b.onFirst != nil {
			b.onFirst()
		}
	}
	return b.recordingEventBus.Emit(namespace, eventType, payload)
}

func (b *engineBus) suppressions() int {
	b.countMu.Lock()
	defer b.countMu.Unlock()
	return b.writes
}

// startEngine runs runEngine over k and bus until the end of the test, with one interface
// that has a route-priority, accept-ra and DHCP, and the further kinds of interface. It answers the
// bridge that takes the callbacks.
func startEngine(t *testing.T, k *engineKernel, bus *engineBus, further ...string) *rpc.DirectBridge {
	t.Helper()
	backend := "test-iface-learned-" + strconv.FormatUint(inertnessIfaceBackendSeq.Add(1), 10)
	require.NoError(t, RegisterBackend(backend, func() (Backend, error) { return k, nil }))
	return startEngineWith(t, bus, `{"interface":{"backend":"`+backend+`","dummy":{"`+engineCard+`":{"unit":{"0":{
			"route-priority":"`+strconv.Itoa(learnedPriority)+`","ipv4":{"dhcp":{"enabled":"true"}},"ipv6":{"accept-ra":"2"}}}}}`+strings.Join(append([]string{""}, further...), ",")+`}}`)
}

// startEngineWith is startEngine with a config of the caller, whose backend is registered.
func startEngineWith(t *testing.T, bus *engineBus, config string) *rpc.DirectBridge {
	t.Helper()
	return startEngineOn(t, bus, rpc.ConfigSection{Root: configRootInterface, Data: config})
}

// startEngineOn is startEngineWith with the section that the start gives the plugin.
func startEngineOn(t *testing.T, bus *engineBus, section rpc.ConfigSection) *rpc.DirectBridge {
	t.Helper()
	isolateEngine(t, bus)

	ctx, cancel := context.WithTimeout(t.Context(), engineWait)
	defer cancel()
	clientConn, hostConn := net.Pipe()
	mux := rpc.NewMuxConn(rpc.NewConn(hostConn, hostConn))
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchRPC(func(context.Context, string, json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{}`), nil
	})
	exit := make(chan int, 1)
	go func() { exit <- runEngine(rpc.NewBridgedConn(clientConn, bridge)) }()
	t.Cleanup(func() {
		bridge.CloseCallbacks()
		_ = mux.Close()        //nolint:errcheck // the engine stops when its connection ends
		_ = hostConn.Close()   //nolint:errcheck // the engine stops when its connection ends
		_ = clientConn.Close() //nolint:errcheck // the engine stops when its connection ends
		if code := <-exit; code != 0 {
			t.Errorf("the engine stopped with code %d, want 0", code)
		}
	})

	request := func(method string) *rpc.Request {
		t.Helper()
		select {
		case req := <-mux.Requests():
			require.NotNil(t, req, "the connection closed before %s", method)
			require.Equal(t, method, req.Method)
			return req
		case <-ctx.Done():
			t.Fatalf("no %s: %v", method, ctx.Err())
			return nil
		}
	}
	require.NoError(t, mux.SendResult(ctx, request(rpc.MethodDeclareRegistration).ID, &rpc.DeclareRegistrationOutput{
		ProtocolVersion: rpc.ProtocolVersion, PluginName: componentNameInterface,
	}))
	_, err := mux.CallRPC(ctx, inertnessConfigureMethod, &rpc.ConfigureInput{Sections: []rpc.ConfigSection{section}})
	require.NoError(t, err)
	require.NoError(t, mux.SendOK(ctx, request(inertnessDeclareCapMethod).ID))
	_, err = mux.CallRPC(ctx, inertnessShareRegMethod, &rpc.ShareRegistryInput{})
	require.NoError(t, err)
	require.NoError(t, mux.SendOK(ctx, request(inertnessReadyMethod).ID))
	_, err = bridge.SendCallback(ctx, rpc.MethodRuntimeReady, nil)
	require.NoError(t, err)
	return bridge
}

// engineAnswer is the error in the answer of a callback. The SDK puts the error of a handler
// in the status of the answer, and the call itself succeeds.
func engineAnswer(answer json.RawMessage, err error) error {
	if err != nil {
		return err
	}
	var output struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(answer, &output); err != nil {
		return err
	}
	if output.Status != rpc.StatusOK {
		return errors.New("status " + output.Status + ": " + output.Error)
	}
	return nil
}

// isolateEngine gives an engine its own process state, and puts that of before back.
func isolateEngine(t *testing.T, bus *engineBus) {
	t.Helper()
	tracker, clients, learned := globalTracker.Swap(nil), globalPPPoEClients.Swap(nil), raLearned.Swap(nil)
	running, events := runningConfig.Load(), GetEventBus()
	addressOwnerMu.Lock()
	addressTrigger := addressOwnerTrigger
	addressOwnerMu.Unlock()
	deviceOwnerMu.Lock()
	deviceTrigger := deviceOwnerTrigger
	deviceOwnerMu.Unlock()
	globalResolver.mu.Lock()
	bound, unsub := globalResolver.bound, globalResolver.unsub
	globalResolver.bound, globalResolver.unsub = true, nil
	globalResolver.mu.Unlock()
	SetEventBus(bus)
	t.Cleanup(func() {
		globalTracker.Store(tracker)
		globalPPPoEClients.Store(clients)
		raLearned.Store(learned)
		setResolverConfig(running)
		SetEventBus(events)
		setAddressOwnerReconcileTrigger(addressTrigger)
		setDeviceOwnerReconcileTrigger(deviceTrigger)
		globalResolver.mu.Lock()
		globalResolver.bound, globalResolver.unsub = bound, unsub
		globalResolver.mu.Unlock()
		_ = CloseBackend() //nolint:errcheck // best-effort test cleanup
	})
}

// TestReloadEndRefreshesLearnedRoutes takes the learned routes away, as the kernel does for a
// card that joins an instance and leaves it again in a reload that is undone. The callback at
// the end of the reload writes them again, and asks each PPPoE session to look at its device.
//
// VALIDATES: spec-vrf-3 step 5 -- OnConfigComplete of runEngine does all three.
// PREVENTS: an uplink with an address and no default route after a reload that was undone.
// MUTATION: remove the call of refreshRouterRoutes, refreshDHCPRoutes or recheckPPPoEClients
// from OnConfigComplete, and it is red.
func TestReloadEndRefreshesLearnedRoutes(t *testing.T) {
	newDHCPClientRecorder(t)
	k := newEngineKernel(t)
	bus := &engineBus{recordingEventBus: newRecordingEventBus()}
	bridge := startEngine(t, k, bus)

	router := learnedRoute(engineCard, learnedPriority)
	_, err := bus.Emit(ifaceevents.Namespace, ifaceevents.EventRouterDiscovered, routerEvent(t, engineCard))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return k.mainIs(router) }, engineWait, enginePoll, "no route for the router")

	const owner = "test-reload-end"
	require.NoError(t, RegisterLeasedAddresses(engineCard, owner, []string{"192.0.2.10/24"}))
	t.Cleanup(func() { require.NoError(t, RegisterLeasedAddresses(engineCard, owner, nil)) })
	lease, err := json.Marshal(DHCPPayload{Name: engineCard, Unit: "0", Address: "192.0.2.10", PrefixLength: 24, Router: engineGateway})
	require.NoError(t, err)
	_, err = bus.Emit(ifaceevents.Namespace, ifaceevents.EventDHCPAcquired, string(lease))
	require.NoError(t, err)

	session := &PPPoEClient{recheck: make(chan struct{}, 1)}
	set := globalPPPoEClients.Load()
	require.NotNil(t, set)
	set.mu.Lock()
	set.active["test"] = session
	set.mu.Unlock()
	t.Cleanup(func() { // The engine stops after this, and the session has no worker to stop.
		set.mu.Lock()
		defer set.mu.Unlock()
		delete(set.active, "test")
	})

	k.setMain()
	end, err := json.Marshal(rpc.ConfigCompleteInput{
		TransactionID: "undone", Accepted: false, DeadlineMS: time.Now().Add(engineWait).UnixMilli(),
	})
	require.NoError(t, err)
	require.NoError(t, engineAnswer(bridge.SendCallback(t.Context(), engineCompleteMethod, end)))

	k.wantMain("after the reload", router, routeCall{engineCard, defaultRouteV4, engineGateway, learnedPriority, rtproto.Iface})
	select {
	case <-session.recheck:
	default:
		t.Fatal("the PPPoE session was not asked to look at its device")
	}
}

// TestResyncSuppressesReturnedCard replaces the card twice: during the first suppression, so
// before the first resync, and when a router is known.
//
// VALIDATES: spec-vrf-3 step 5 -- the link worker of runEngine finds a card that came back.
// PREVENTS: the default route of the kernel beside that of Ze.
// MUTATION: remove the call of suppressReturned from the link worker, and it is red. Call
// suppressRAForConfig in OnConfigure in place of suppressForConfig, and the first is red.
func TestResyncSuppressesReturnedCard(t *testing.T) {
	newDHCPClientRecorder(t)
	k := newEngineKernel(t)
	bus := &engineBus{recordingEventBus: newRecordingEventBus()}
	bus.onFirst = func() { k.replaceCard(40) }
	startEngine(t, k, bus)
	require.Eventually(t, func() bool { return bus.suppressions() == 2 }, engineWait, enginePoll,
		"the card that arrived before the first resync keeps its kernel route")

	router := learnedRoute(engineCard, learnedPriority)
	_, err := bus.Emit(ifaceevents.Namespace, ifaceevents.EventRouterDiscovered, routerEvent(t, engineCard))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return k.mainIs(router) }, engineWait, enginePoll, "no route for the router")

	k.replaceCard(41, routeCall{engineCard, defaultRouteV6, learnedRouter, 1024, protocolKernel})
	require.Eventually(t, func() bool { return bus.suppressions() == 3 && k.mainIs(router) }, engineWait, enginePoll,
		"the card that came back keeps its kernel route")
}

// TestLeaseEndsBeforeItsCardMoves puts the card with the DHCP client in an instance, in a commit
// that fails at place-interfaces: the kernel keeps its socket values.
//
// VALIDATES: spec-vrf-3 step 5 -- the client stops at place-interfaces, before the configure
// operation, and starts again at the end of the reload that was undone.
// PREVENTS: a lease that goes to the instance with its card, and an uplink with no client after
// a commit that failed.
// MUTATION: remove the call of releaseDeparted from the arm of operationPlaceInterfaces, and the
// client runs. Remove clientsReleased from OnConfigComplete, and none starts again.
func TestLeaseEndsBeforeItsCardMoves(t *testing.T) {
	recorder := newDHCPClientRecorder(t)
	k := newEngineKernel(t)
	bridge := startEngine(t, k, &engineBus{recordingEventBus: newRecordingEventBus()})
	client := recorder.clients[engineCard+"/0"]
	require.NotNil(t, client)

	send := func(method string, input any) error {
		t.Helper()
		data, err := json.Marshal(input)
		require.NoError(t, err)
		return engineAnswer(bridge.SendCallback(t.Context(), method, data))
	}
	require.NoError(t, send(engineVerifyMethod, rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"` + runningConfig.Load().Backend + `","dummy":{"` + engineCard + `":{}}}}`},
		{Root: "network", Data: `{"network":{"instance":{"red":{"table":"1001","interface":["` + engineCard + `"]}}}}`},
	}}))
	deadline := time.Now().Add(engineWait).UnixMilli()
	require.Error(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{
		TransactionID: "moves", Operation: ifacePlaceOperation(), DeadlineMS: deadline,
	}))
	require.True(t, client.stopped)
	require.Len(t, recorder.created, 1)

	require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: "moves", Accepted: false, DeadlineMS: deadline}))
	require.Len(t, recorder.created, 2)
	require.False(t, recorder.clients[engineCard+"/0"].stopped)
}

// TestSessionEndsBeforeItsDeviceMoves puts the PPPoE client in an instance, in a commit that
// fails at place-interfaces.
//
// VALIDATES: spec-vrf-3 step 5 -- the session ends at place-interfaces, before the configure
// operation, and a new client starts at the end of the reload that was undone.
// PREVENTS: a session whose device and address go to another instance, and an uplink with no
// client after a commit that failed.
// MUTATION: remove stopMovedPPPoEClients from releaseDeparted, and the client runs. Remove
// reconcilePPPoEClients from startReleased, and none starts again.
func TestSessionEndsBeforeItsDeviceMoves(t *testing.T) {
	newDHCPClientRecorder(t)
	previous := pppoeDialerVar
	SetPPPoEDialer(&timingDialer{})
	t.Cleanup(func() { pppoeDialerVar = previous }) // It runs after the engine stopped.
	const client = `"pppoe-client":{"wan0":{"source-interface":"eth9","authentication":{"username":"user","password":"pass"}}}`
	const card = `"ethernet":{"eth9":{}}`
	bridge := startEngine(t, newEngineKernel(t), &engineBus{recordingEventBus: newRecordingEventBus()}, card, client)
	session := func() *PPPoEClient {
		set := globalPPPoEClients.Load()
		require.NotNil(t, set)
		return snapshotPPPoEClients(set.active, set.mu)["wan0"]
	}
	first := session()
	require.NotNil(t, first)

	send := func(method string, input any) error {
		t.Helper()
		data, err := json.Marshal(input)
		require.NoError(t, err)
		return engineAnswer(bridge.SendCallback(t.Context(), method, data))
	}
	require.NoError(t, send(engineVerifyMethod, rpc.ConfigVerifyInput{Sections: []rpc.ConfigSection{
		{Root: configRootInterface, Data: `{"interface":{"backend":"` + runningConfig.Load().Backend + `","dummy":{"` + engineCard + `":{}},` + card + `,` + client + `}}`},
		{Root: "network", Data: `{"network":{"instance":{"red":{"table":"1001","interface":["wan0"]}}}}`},
	}}))
	deadline := time.Now().Add(engineWait).UnixMilli()
	require.Error(t, send(engineApplyMethod, rpc.ConfigOperationApplyInput{
		TransactionID: "moves", Operation: ifacePlaceOperation(), DeadlineMS: deadline,
	}))
	require.True(t, first.stopped())
	require.Nil(t, session())

	require.NoError(t, send(engineCompleteMethod, rpc.ConfigCompleteInput{TransactionID: "moves", Accepted: false, DeadlineMS: deadline}))
	second := session()
	require.NotNil(t, second)
	require.NotSame(t, first, second)
	require.False(t, second.stopped())
}
