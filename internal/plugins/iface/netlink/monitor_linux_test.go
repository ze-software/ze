//go:build linux

package ifacenetlink

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/report"
)

// emittedEvent records a single (namespace, eventType, payload) tuple as
// seen by collectingEventBus.
type emittedEvent struct {
	Namespace string
	EventType string
	Payload   any
}

// collectingEventBus is a minimal ze.EventBus that records every emission.
// Subscribe is a no-op because the tests drive the monitor's handlers
// directly and inspect the recorded emissions instead of waiting for
// cross-component delivery.
type collectingEventBus struct {
	mu     sync.Mutex
	events []emittedEvent
}

func (b *collectingEventBus) Emit(namespace, eventType string, payload any) (int, error) {
	b.mu.Lock()
	b.events = append(b.events, emittedEvent{
		Namespace: namespace,
		EventType: eventType,
		Payload:   payload,
	})
	b.mu.Unlock()
	return 0, nil
}

func (b *collectingEventBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

func (b *collectingEventBus) snapshot() []emittedEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	cp := make([]emittedEvent, len(b.events))
	copy(cp, b.events)
	return cp
}

func newTestMonitor() (*monitor, *collectingEventBus) {
	bus := &collectingEventBus{}
	m := newMonitor(bus)
	m.use = testInstanceUse(false)
	return m, bus
}

func TestHandleLinkUpdate_Create(t *testing.T) {
	// The first update announces the link and reports its current down state.
	// A pre-existing interface can fail before the monitor sees any other update.
	m, bus := newTestMonitor()

	lu := netlink.LinkUpdate{
		Link: &netlink.Dummy{Name: "eth0", Index: 5, MTU: 1500, OperState: netlink.OperDown},
	}
	lu.Header = unix.NlMsghdr{Type: unix.RTM_NEWLINK}

	m.handleLinkUpdate(lu)

	events := bus.snapshot()
	if len(events) != 2 {
		t.Fatalf("expected created and down events, got %d", len(events))
	}
	if events[0].Namespace != "interface" {
		t.Errorf("namespace = %q, want %q", events[0].Namespace, "interface")
	}
	if events[0].EventType != ifaceevents.EventCreated {
		t.Errorf("event type = %q, want %q", events[0].EventType, ifaceevents.EventCreated)
	}
	if events[1].EventType != ifaceevents.EventDown {
		t.Errorf("first state event = %q, want %q", events[1].EventType, ifaceevents.EventDown)
	}
	raw, ok := events[1].Payload.(string)
	if !ok {
		t.Fatalf("down payload = %T, want string", events[1].Payload)
	}
	var state stateEventPayload
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatal(err)
	}
	if state.Name != "eth0" {
		t.Errorf("down event name = %q, want eth0", state.Name)
	}
	if state.Index != 5 {
		t.Errorf("down event index = %d, want 5", state.Index)
	}
}

func TestHandleLinkUpdate_StateChange(t *testing.T) {
	// Every RTM_NEWLINK reports current carrier state, while creation is
	// announced only once for a live index.
	m, bus := newTestMonitor()

	attrs := netlink.LinkAttrs{Name: "eth0", Index: 5, MTU: 1500, OperState: netlink.OperUp}
	lu := netlink.LinkUpdate{Link: &netlink.Dummy{LinkAttrs: attrs}}
	lu.Header = unix.NlMsghdr{Type: unix.RTM_NEWLINK}

	m.handleLinkUpdate(lu)
	events := bus.snapshot()
	if len(events) != 2 {
		t.Fatalf("expected created and up events, got %d", len(events))
	}
	if events[0].EventType != ifaceevents.EventCreated {
		t.Fatalf("first event type = %q, want %q", events[0].EventType, ifaceevents.EventCreated)
	}
	if events[1].EventType != ifaceevents.EventUp {
		t.Errorf("first state event = %q, want %q", events[1].EventType, ifaceevents.EventUp)
	}

	m.handleLinkUpdate(lu)
	events = bus.snapshot()
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	if events[2].EventType != ifaceevents.EventUp {
		t.Errorf("second state event = %q, want %q", events[2].EventType, ifaceevents.EventUp)
	}

	attrs.OperState = netlink.OperDown
	lu.Link = &netlink.Dummy{LinkAttrs: attrs}
	m.handleLinkUpdate(lu)
	events = bus.snapshot()
	if len(events) != 4 {
		t.Fatalf("expected 4 events, got %d", len(events))
	}
	if events[3].EventType != ifaceevents.EventDown {
		t.Errorf("third state event = %q, want %q", events[3].EventType, ifaceevents.EventDown)
	}
}

func TestHandleLinkUpdate_Delete(t *testing.T) {
	// VALIDATES: RTM_DELLINK emits (interface, down) and clears tracking.
	// PREVENTS: Stale index tracking after interface removal.
	m, bus := newTestMonitor()

	attrs := netlink.LinkAttrs{Name: "eth0", Index: 5, MTU: 1500}
	lu := netlink.LinkUpdate{Link: &netlink.Dummy{LinkAttrs: attrs}}

	lu.Header = unix.NlMsghdr{Type: unix.RTM_NEWLINK}
	m.handleLinkUpdate(lu)

	lu.Header = unix.NlMsghdr{Type: unix.RTM_DELLINK}
	m.handleLinkUpdate(lu)
	events := bus.snapshot()
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	if events[2].EventType != ifaceevents.EventDown {
		t.Errorf("delete event type = %q, want %q (down)", events[2].EventType, ifaceevents.EventDown)
	}

	lu.Header = unix.NlMsghdr{Type: unix.RTM_NEWLINK}
	m.handleLinkUpdate(lu)
	events = bus.snapshot()
	if len(events) != 5 {
		t.Fatalf("expected 5 events, got %d", len(events))
	}
	if events[3].EventType != ifaceevents.EventCreated {
		t.Errorf("re-create event type = %q, want %q", events[3].EventType, ifaceevents.EventCreated)
	}
}

func TestAddrUpdateToEventType(t *testing.T) {
	// VALIDATES: Address update direction maps to correct event type.
	// PREVENTS: Addr added/removed events swapped.
	tests := []struct {
		name  string
		isNew bool
		want  string
	}{
		{"addr added", true, ifaceevents.EventAddrAdded},
		{"addr removed", false, ifaceevents.EventAddrRemoved},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := addrUpdateToEventType(tt.isNew)
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveVLANUnit(t *testing.T) {
	// VALIDATES: VLAN subinterface events resolve to parent name + unit.
	// PREVENTS: VLAN events emitted without unit context.
	tests := []struct {
		name       string
		ifaceName  string
		wantParent string
		wantUnit   int
		wantVLAN   bool
	}{
		{"plain interface", "eth0", "eth0", 0, false},
		{"vlan subinterface", "eth0.100", "eth0", 100, true},
		{"vlan with dots in parent", "br0.50", "br0", 50, true},
		{"no dot suffix", "lo", "lo", 0, false},
		{"dot but not numeric", "eth0.abc", "eth0.abc", 0, false},
		{"leading dot", ".100", ".100", 0, false},
		{"empty string", "", "", 0, false},
		{"negative vlan", "eth0.-1", "eth0.-1", 0, false},
		{"vlan zero", "eth0.0", "eth0", 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent, unit, isVLAN := resolveVLANUnit(tt.ifaceName)
			if parent != tt.wantParent {
				t.Errorf("parent = %q, want %q", parent, tt.wantParent)
			}
			if unit != tt.wantUnit {
				t.Errorf("unit = %d, want %d", unit, tt.wantUnit)
			}
			if isVLAN != tt.wantVLAN {
				t.Errorf("isVLAN = %v, want %v", isVLAN, tt.wantVLAN)
			}
		})
	}
}

func TestIsLinkUp(t *testing.T) {
	// VALIDATES: Link up detection handles OperUp, OperUnknown+IFF_UP, and down.
	// PREVENTS: Virtual interfaces (loopback, dummy) incorrectly treated as down.
	tests := []struct {
		name     string
		oper     netlink.LinkOperState
		rawFlags uint32
		wantUp   bool
	}{
		{"oper up", netlink.OperUp, 0, true},
		{"oper down", netlink.OperDown, 0, false},
		{"oper unknown with IFF_UP", netlink.OperUnknown, unix.IFF_UP, true},
		{"oper unknown without IFF_UP", netlink.OperUnknown, 0, false},
		{"oper dormant", netlink.OperDormant, unix.IFF_UP, false},
		{"oper testing", netlink.OperTesting, unix.IFF_UP, false},
		{"oper lower layer down", netlink.OperLowerLayerDown, unix.IFF_UP, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			attrs := &netlink.LinkAttrs{OperState: tt.oper, RawFlags: tt.rawFlags}
			got := isLinkUp(attrs)
			if got != tt.wantUp {
				t.Errorf("isLinkUp(%v, flags=%x) = %v, want %v",
					tt.oper, tt.rawFlags, got, tt.wantUp)
			}
		})
	}
}

func TestAddrFamily(t *testing.T) {
	// VALIDATES: Address family detection returns correct string.
	// PREVENTS: Wrong family in event payload.
	tests := []struct {
		name   string
		addr   string
		want   string
		wantOK bool
	}{
		{"ipv4", "10.0.0.1/24", "ipv4", true},
		{"ipv6", "fd00::1/64", "ipv6", true},
		{"ipv4 host", "192.168.1.1/32", "ipv4", true},
		{"ipv6 loopback", "::1/128", "ipv6", true},
		{"invalid", "not-an-ip", "", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := addrFamily(tt.addr)
			if ok != tt.wantOK {
				t.Errorf("addrFamily(%q) ok = %v, want %v", tt.addr, ok, tt.wantOK)
			}
			if got != tt.want {
				t.Errorf("addrFamily(%q) = %q, want %q", tt.addr, got, tt.want)
			}
		})
	}
}

func TestHandleLinkUpdate_NilAttrs(t *testing.T) {
	// VALIDATES: handleLinkUpdate handles nil attrs without panic.
	// PREVENTS: Nil dereference on malformed netlink events.
	m, bus := newTestMonitor()

	lu := netlink.LinkUpdate{Link: &nilAttrsLink{}}
	lu.Header = unix.NlMsghdr{Type: unix.RTM_NEWLINK}

	m.handleLinkUpdate(lu)
	if len(bus.snapshot()) != 0 {
		t.Errorf("expected 0 events for nil attrs, got %d", len(bus.snapshot()))
	}
}

type nilAttrsLink struct{}

func (n *nilAttrsLink) Attrs() *netlink.LinkAttrs { return nil }
func (n *nilAttrsLink) Type() string              { return "nil" }

func TestEmitCreatedPayload(t *testing.T) {
	// VALIDATES: Created event payload has correct JSON structure.
	// PREVENTS: Malformed JSON emitted on the EventBus.
	m, bus := newTestMonitor()

	attrs := netlink.LinkAttrs{Name: "eth0", Index: 5, MTU: 9000}
	lu := netlink.LinkUpdate{Link: &netlink.Dummy{LinkAttrs: attrs}}
	lu.Header = unix.NlMsghdr{Type: unix.RTM_NEWLINK}

	m.handleLinkUpdate(lu)

	events := bus.snapshot()
	if len(events) != 2 {
		t.Fatalf("expected created and down events, got %d", len(events))
	}

	raw, ok := events[0].Payload.(string)
	if !ok {
		t.Fatalf("expected string payload, got %T", events[0].Payload)
	}
	var payload linkEventPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if payload.Name != "eth0" {
		t.Errorf("name = %q, want %q", payload.Name, "eth0")
	}
	if payload.Index != 5 {
		t.Errorf("index = %d, want %d", payload.Index, 5)
	}
	if payload.MTU != 9000 {
		t.Errorf("mtu = %d, want %d", payload.MTU, 9000)
	}
}

var _ = nl.FAMILY_ALL

type toggleMonitorEmitBus struct {
	mu  sync.Mutex
	err error
}

func (b *toggleMonitorEmitBus) Emit(_, _ string, _ any) (int, error) {
	b.mu.Lock()
	err := b.err
	b.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return 1, nil
}

func (b *toggleMonitorEmitBus) Subscribe(_, _ string, _ func(any)) func() {
	return func() {}
}

// TestMonitorEmitReportsFailuresRateLimitedAndResetsOnRecovery verifies that
// monitor.emit logs one WARN carrying what, why, fix, and
// codeDoctorIfaceNetlinkMonitorEmit and raises once on internal/core/report for
// both marshal and emit failures, suppresses consecutive duplicates, and resets
// the latch after a successful emit.
//
// VALIDATES: AC-4 -- netlink monitor emit and marshal failure reporting.
// PREVENTS: silently dropping netlink notifications for interface changes at Debug or flooding logs
// during a link flap burst.
func TestMonitorEmitReportsFailuresRateLimitedAndResetsOnRecovery(t *testing.T) {
	if diagnostic.Lookup(codeDoctorIfaceNetlinkMonitorEmit) == nil {
		t.Fatalf("doctor metadata for %s must be registered", codeDoctorIfaceNetlinkMonitorEmit)
	}
	if !slices.Contains(diagnostic.EventCodes(), codeDoctorIfaceNetlinkMonitorEmit) {
		t.Fatalf("event code %s must be registered", codeDoctorIfaceNetlinkMonitorEmit)
	}

	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	var logs bytes.Buffer
	prevLogger := logger
	captured := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	logger = func() *slog.Logger { return captured }
	t.Cleanup(func() { logger = prevLogger })

	emitErr := errors.New("event bus unavailable")
	bus := &toggleMonitorEmitBus{err: emitErr}
	m := newMonitor(bus)

	// Emit failure: warned once, consecutive duplicate suppressed.
	m.emit(ifaceevents.EventUp, stateEventPayload{Name: "eth0", Index: 1})
	m.emit(ifaceevents.EventUp, stateEventPayload{Name: "eth0", Index: 1})

	if got := strings.Count(logs.String(), "code="+codeDoctorIfaceNetlinkMonitorEmit); got != 1 {
		t.Fatalf("emit failure WARN count = %d, want 1:\n%s", got, logs.String())
	}
	if !strings.Contains(logs.String(), "ze show doctor") {
		t.Fatalf("WARN missing operator fix:\n%s", logs.String())
	}

	var emitIssues int
	for _, issue := range report.Errors(0) {
		if issue.Code == codeDoctorIfaceNetlinkMonitorEmit && issue.Subject == ifaceevents.EventUp+":emit" {
			emitIssues++
		}
	}
	if emitIssues != 1 {
		t.Fatalf("report-bus emit issues = %d, want 1", emitIssues)
	}

	// Marshal failure: warned once, consecutive duplicate suppressed.
	m.emit(ifaceevents.EventDown, make(chan int))
	m.emit(ifaceevents.EventDown, make(chan int))
	if got := strings.Count(logs.String(), "code="+codeDoctorIfaceNetlinkMonitorEmit); got != 2 {
		t.Fatalf("after marshal failure WARN count = %d, want 2:\n%s", got, logs.String())
	}

	var marshalIssues int
	for _, issue := range report.Errors(0) {
		if issue.Code == codeDoctorIfaceNetlinkMonitorEmit && issue.Subject == ifaceevents.EventDown+":marshal" {
			marshalIssues++
		}
	}
	if marshalIssues != 1 {
		t.Fatalf("report-bus marshal issues = %d, want 1", marshalIssues)
	}

	// Successful emit clears the latch so a later failure warns again.
	bus.mu.Lock()
	bus.err = nil
	bus.mu.Unlock()
	m.emit(ifaceevents.EventUp, stateEventPayload{Name: "eth0", Index: 1})

	bus.mu.Lock()
	bus.err = emitErr
	bus.mu.Unlock()
	m.emit(ifaceevents.EventUp, stateEventPayload{Name: "eth0", Index: 1})
	if got := strings.Count(logs.String(), "code="+codeDoctorIfaceNetlinkMonitorEmit); got != 3 {
		t.Fatalf("after recovery WARN count = %d, want 3:\n%s", got, logs.String())
	}
}
