// Design: docs/guide/vpp.md -- VPP monitor lifecycle events and late-port discovery
// Related: monitor.go -- vpp/withdrawn, vpp/recovered, vpp/adopted subscriptions
// Related: ifacevpp.go -- late-port polling and appearance notification

package ifacevpp

import (
	"encoding/json"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

// VALIDATES: D-8, AC-19 -- vpp/withdrawn emits addr-removed (and
// instance-addr-removed for VRF interfaces) before down for every known
// interface without clearing b.names.
func TestWithdrawnPublishesAddrRemovedThenDown(t *testing.T) {
	ch := &replayChannel{dump: &dumpChannel{
		details: []interfaces.SwInterfaceDetails{
			{SwIfIndex: 7, InterfaceName: "xe0.100", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP},
			{SwIfIndex: 8, InterfaceName: "xe1", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP},
		},
		addresses: map[interface_types.InterfaceIndex][]ip_types.AddressWithPrefix{
			7: {toAddressWithPrefix(netip.MustParsePrefix("192.0.2.7/24"))},
			8: {toAddressWithPrefix(netip.MustParsePrefix("198.51.100.8/24"))},
		},
	}}
	b := &vppBackendImpl{
		ch: ch,
		backendState: &backendState{
			names:    newNameMap(),
			ifTables: map[uint32]uint32{8: 1001},
		},
	}
	b.names.Add("xe0.100", 7, "xe0.100")
	b.names.Add("xe1", 8, "xe1")

	bus := &replayEventBus{}
	var mu sync.Mutex
	var events []string
	record := func(kind string) {
		mu.Lock()
		events = append(events, kind)
		mu.Unlock()
	}
	doneDown := make(chan struct{})
	bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventAddrRemoved, func(_ any) { record(ifaceevents.EventAddrRemoved) })
	bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventInstanceAddrRemoved, func(_ any) { record(ifaceevents.EventInstanceAddrRemoved) })
	bus.Subscribe(ifaceevents.Namespace, ifaceevents.EventDown, func(_ any) {
		record(ifaceevents.EventDown)
		mu.Lock()
		count := 0
		for _, e := range events {
			if e == ifaceevents.EventDown {
				count++
			}
		}
		mu.Unlock()
		if count == 2 {
			select {
			case <-doneDown:
			default:
				close(doneDown)
			}
		}
	})

	if err := b.StartMonitor(bus); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.StopMonitor)

	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventWithdrawn, `{"reason":"recovery-deadline","restarts":1}`); err != nil {
		t.Fatal(err)
	}
	select {
	case <-doneDown:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for withdrawal down events")
	}

	mu.Lock()
	got := slices.Clone(events)
	mu.Unlock()
	if len(got) != 4 {
		t.Fatalf("withdrawn event sequence = %v, want 4 events", got)
	}
	if got[0] != ifaceevents.EventAddrRemoved || got[1] != ifaceevents.EventInstanceAddrRemoved ||
		got[2] != ifaceevents.EventDown || got[3] != ifaceevents.EventDown {
		t.Fatalf("withdrawn order = %v, want [addr-removed instance-addr-removed down down]", got)
	}
	if _, ok := b.names.lookupIndex("xe0.100"); !ok {
		t.Error("withdrawal cleared b.names for xe0.100")
	}
	if _, ok := b.names.lookupIndex("xe1"); !ok {
		t.Error("withdrawal cleared b.names for xe1")
	}
}

// VALIDATES: D-8, C-8 -- vpp/reconnected outside a withdrawal never emits down
// or addr-removed on the interface monitor; only VPP up transitions follow.
func TestReconnectedPublishesNoDown(t *testing.T) {
	ch := newReplayChannel()
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.names.Add("xe0.100", 7, "xe0.100")

	bus := &replayEventBus{}
	downs, stopDown := replaySubscription(bus, ifaceevents.EventDown)
	defer stopDown()
	removed, stopRem := replaySubscription(bus, ifaceevents.EventAddrRemoved)
	defer stopRem()
	instRemoved, stopInstRem := replaySubscription(bus, ifaceevents.EventInstanceAddrRemoved)
	defer stopInstRem()
	ups, stopUp := replaySubscription(bus, ifaceevents.EventUp)
	defer stopUp()

	if err := b.StartMonitor(bus); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.StopMonitor)

	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, ""); err != nil {
		t.Fatal(err)
	}
	const upAndLinked = interface_types.IF_STATUS_API_FLAG_ADMIN_UP | interface_types.IF_STATUS_API_FLAG_LINK_UP
	ch.addressMu.Lock()
	ch.dump.details[0].Flags = upAndLinked
	ch.addressMu.Unlock()
	ch.push(&interfaces.SwInterfaceEvent{
		SwIfIndex: 7,
		Flags:     upAndLinked,
	})

	payload := awaitReplayString(t, ups)
	var up stateEventPayload
	if err := json.Unmarshal([]byte(payload), &up); err != nil {
		t.Fatal(err)
	}
	if up.Name != "xe0.100" || up.Index != 7 {
		t.Fatalf("unexpected up payload: %+v", up)
	}
	select {
	case ev := <-downs:
		t.Fatalf("reconnected emitted unexpected down: %v", ev)
	case ev := <-removed:
		t.Fatalf("reconnected emitted unexpected addr-removed: %v", ev)
	case ev := <-instRemoved:
		t.Fatalf("reconnected emitted unexpected instance-addr-removed: %v", ev)
	case <-time.After(50 * time.Millisecond):
	}
}

// VALIDATES: D-8, AC-21 -- vpp/recovered re-reads VPP interfaces and addresses
// and emits up (for admin-up interfaces) and addr-added / instance-addr-added.
func TestRecoveredReplaysUpAndAddresses(t *testing.T) {
	const upAndLinked = interface_types.IF_STATUS_API_FLAG_ADMIN_UP | interface_types.IF_STATUS_API_FLAG_LINK_UP
	ch := &replayChannel{dump: &dumpChannel{
		details: []interfaces.SwInterfaceDetails{
			{SwIfIndex: 7, InterfaceName: "xe0", Flags: upAndLinked},
			{SwIfIndex: 8, InterfaceName: "xe1", Flags: 0},
		},
		addresses: map[interface_types.InterfaceIndex][]ip_types.AddressWithPrefix{
			7: {toAddressWithPrefix(netip.MustParsePrefix("192.0.2.7/24"))},
		},
	}}
	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	b.names.Add("xe0", 7, "xe0")
	b.names.Add("xe1", 8, "xe1")

	bus := &replayEventBus{}
	ups, stopUp := replaySubscription(bus, ifaceevents.EventUp)
	defer stopUp()
	adds, stopAdd := replaySubscription(bus, ifaceevents.EventAddrAdded)
	defer stopAdd()

	if err := b.StartMonitor(bus); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.StopMonitor)

	// Drain replay of any initial state; add a second interface up + addr
	// to prove recovered re-reads live VPP state rather than stale cache.
	ch.addressMu.Lock()
	ch.dump.details[1].Flags = upAndLinked
	ch.dump.addresses[8] = []ip_types.AddressWithPrefix{toAddressWithPrefix(netip.MustParsePrefix("203.0.113.8/24"))}
	ch.addressMu.Unlock()

	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventRecovered, ""); err != nil {
		t.Fatal(err)
	}

	var gotUps []string
	for range 2 {
		raw := awaitReplayString(t, ups)
		var ev stateEventPayload
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			t.Fatal(err)
		}
		gotUps = append(gotUps, ev.Name)
	}
	slices.Sort(gotUps)
	if !slices.Equal(gotUps, []string{"xe0", "xe1"}) {
		t.Fatalf("recovered ups = %v, want [xe0 xe1]", gotUps)
	}

	var gotAddrs []string
	for range 2 {
		raw := awaitReplayString(t, adds)
		var ev addrEventPayload
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			t.Fatal(err)
		}
		gotAddrs = append(gotAddrs, ev.Address)
	}
	slices.Sort(gotAddrs)
	if !slices.Equal(gotAddrs, []string{"192.0.2.7", "203.0.113.8"}) {
		t.Fatalf("recovered addresses = %v, want [192.0.2.7 203.0.113.8]", gotAddrs)
	}
}

// VALIDATES: D-7, V-6 -- vpp/adopted opens a new GoVPP channel, re-subscribes
// SwInterfaceEvent, and re-issues WantInterfaceEvents{EnableDisable: 1}.
func TestAdoptedRenewsInterfaceEvents(t *testing.T) {
	oldCh := &replayChannel{dump: &dumpChannel{}}
	newCh := &replayChannel{dump: &dumpChannel{}}
	renewed := make(chan struct{}, 1)

	b := &vppBackendImpl{
		ch: oldCh,
		backendState: &backendState{
			names: newNameMap(),
			adoptChannelFn: func() (api.Channel, error) {
				select {
				case renewed <- struct{}{}:
				default:
				}
				return newCh, nil
			},
		},
	}
	b.names.Add("xe0", 5, "xe0")

	bus := &replayEventBus{}
	ups, stopUp := replaySubscription(bus, ifaceevents.EventUp)
	defer stopUp()

	if err := b.StartMonitor(bus); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.StopMonitor)

	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-renewed:
	case <-time.After(time.Second):
		t.Fatal("vpp/adopted did not open a new monitor channel")
	}

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		newCh.mu.Lock()
		hasSub := len(newCh.wantOffs) > 0 && newCh.wantOffs[len(newCh.wantOffs)-1] && newCh.notif != nil
		newCh.mu.Unlock()
		if hasSub {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	newCh.mu.Lock()
	if len(newCh.wantOffs) == 0 || !newCh.wantOffs[len(newCh.wantOffs)-1] {
		newCh.mu.Unlock()
		t.Fatalf("new channel did not receive WantInterfaceEvents(enable=1): %v", newCh.wantOffs)
	}
	newCh.mu.Unlock()

	const upAndLinked = interface_types.IF_STATUS_API_FLAG_ADMIN_UP | interface_types.IF_STATUS_API_FLAG_LINK_UP
	oldCh.addressMu.Lock()
	oldCh.dump.details = []interfaces.SwInterfaceDetails{{SwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked}}
	oldCh.addressMu.Unlock()
	newCh.addressMu.Lock()
	newCh.dump.details = []interfaces.SwInterfaceDetails{{SwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked}}
	newCh.addressMu.Unlock()

	newCh.push(&interfaces.SwInterfaceEvent{
		SwIfIndex: 5,
		Flags:     upAndLinked,
	})
	raw := awaitReplayString(t, ups)
	var up stateEventPayload
	if err := json.Unmarshal([]byte(raw), &up); err != nil {
		t.Fatal(err)
	}
	if up.Name != "xe0" || up.Index != 5 {
		t.Fatalf("unexpected up event after renewal: %+v", up)
	}
}

// VALIDATES: D-12, AC-40 -- when a configured port is absent, the backend polls
// until the port appears, emits interface/created, records the appeared port for
// apply, and stops polling once no absent port remains.
func TestLatePortIsAppliedWhenItAppears(t *testing.T) {
	origInterval := latePortPollInterval
	latePortPollInterval = 15 * time.Millisecond
	t.Cleanup(func() { latePortPollInterval = origInterval })

	ch := &replayChannel{dump: &dumpChannel{}}
	b := &vppBackendImpl{
		ch: ch,
		backendState: &backendState{
			names: newNameMap(),
		},
	}
	b.chReady = true
	t.Cleanup(func() { _ = b.Close() })

	bus := &replayEventBus{}
	created, stopCreated := replaySubscription(bus, ifaceevents.EventCreated)
	defer stopCreated()
	if err := b.StartMonitor(bus); err != nil {
		t.Fatal(err)
	}

	b.SetPortBindingState(nil, []iface.AbsentPortSpec{{Name: "ge0", OSName: "GigabitEthernet0/8/0"}})

	// Let a poll cycle pass while still absent: no created event yet.
	// sleep(no-signal): absent port poll emits no event while the port does not exist in VPP.
	time.Sleep(40 * time.Millisecond)
	select {
	case ev := <-created:
		t.Fatalf("unexpected created before port existed: %v", ev)
	default:
	}

	// Simulate VPP creating the physical port later.
	ch.addressMu.Lock()
	ch.dump.details = append(ch.dump.details, interfaces.SwInterfaceDetails{
		SwIfIndex:     11,
		InterfaceName: "GigabitEthernet0/8/0",
	})
	ch.addressMu.Unlock()

	raw := awaitReplayString(t, created)
	var ev linkEventPayload
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		t.Fatal(err)
	}
	if ev.Name != "ge0" || ev.Index != 11 {
		t.Fatalf("unexpected created payload for late port: %+v", ev)
	}
	if !b.TakeAppearedPort("ge0") {
		t.Fatal("TakeAppearedPort(ge0) = false, want true once port appeared")
	}
	if b.TakeAppearedPort("ge0") {
		t.Fatal("TakeAppearedPort(ge0) returned true twice")
	}
	b.lateMu.Lock()
	remaining := len(b.absentPorts)
	b.lateMu.Unlock()
	if remaining != 0 {
		t.Fatalf("absentPorts still has %d entries after appearance", remaining)
	}
}

func awaitReplayString(t *testing.T, values <-chan any) string {
	t.Helper()
	v := awaitReplayValue(t, values)
	s, ok := v.(string)
	if !ok {
		t.Fatalf("expected string payload, got %T (%v)", v, v)
	}
	return s
}
