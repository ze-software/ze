// Design: docs/architecture/iface/management.md -- VPP monitor look worker and announced-link record
// Related: monitor_look.go -- look worker, detailsIsUp, and connection-bound VPP reads
// Related: monitor.go -- SwInterfaceEvent subscription, withdrawal, recovery, and adoption

package ifacevpp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/pipe"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

type lookRecordedEvent struct {
	Namespace string
	Type      string
	Payload   string
}

type lookEventCollector struct {
	bus    *replayEventBus
	mu     sync.Mutex
	events []lookRecordedEvent
}

func newLookEventCollector(t *testing.T) *lookEventCollector {
	t.Helper()
	c := &lookEventCollector{bus: &replayEventBus{}}
	for _, evType := range []string{
		ifaceevents.EventCreated,
		ifaceevents.EventUp,
		ifaceevents.EventDown,
		ifaceevents.EventAddrAdded,
		ifaceevents.EventAddrRemoved,
		ifaceevents.EventInstanceAddrAdded,
		ifaceevents.EventInstanceAddrRemoved,
	} {
		kind := evType
		unsub := c.bus.Subscribe(ifaceevents.Namespace, kind, func(payload any) {
			s, ok := payload.(string)
			if !ok {
				data, _ := json.Marshal(payload)
				s = string(data)
			}
			c.mu.Lock()
			c.events = append(c.events, lookRecordedEvent{
				Namespace: ifaceevents.Namespace,
				Type:      kind,
				Payload:   s,
			})
			c.mu.Unlock()
		})
		t.Cleanup(unsub)
	}
	return c
}

func awaitSignal(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", label)
	}
}

func (c *lookEventCollector) snapshot() []lookRecordedEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.events)
}

func (c *lookEventCollector) count(kind string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, ev := range c.events {
		if ev.Type == kind {
			n++
		}
	}
	return n
}

func (c *lookEventCollector) waitForCount(t *testing.T, kind string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if c.count(kind) >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d %s events (got %d, all=%+v)", want, kind, c.count(kind), c.snapshot())
}

func (c *lookEventCollector) statePairs() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, ev := range c.events {
		if ev.Type != ifaceevents.EventUp && ev.Type != ifaceevents.EventDown {
			continue
		}
		var p stateEventPayload
		if err := json.Unmarshal([]byte(ev.Payload), &p); err != nil {
			continue
		}
		out = append(out, ev.Type+":"+p.Name)
	}
	return out
}

type lookTestChannel struct {
	mu                    sync.Mutex
	links                 map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails
	addrs                 map[interface_types.InterfaceIndex][]ip_types.AddressWithPrefix
	pipes                 []pipe.PipeDetails
	dumpCalls             int
	addrCalls             int
	pipeCalls             int
	nextCreate            interface_types.InterfaceIndex
	notif                 chan api.Message
	dadNotif              chan api.Message
	onSwDump              func(call int) error
	onSwDumpAfterSnapshot func(call int)
	onAddrDump            func(call int, idx interface_types.InterfaceIndex) error
}

var _ api.Channel = (*lookTestChannel)(nil)

func newLookTestChannel() *lookTestChannel {
	return &lookTestChannel{
		links:      make(map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails),
		addrs:      make(map[interface_types.InterfaceIndex][]ip_types.AddressWithPrefix),
		nextCreate: 10,
	}
}

func (c *lookTestChannel) setLink(d interfaces.SwInterfaceDetails) {
	c.mu.Lock()
	c.links[d.SwIfIndex] = d
	c.mu.Unlock()
}

func (c *lookTestChannel) deleteLink(idx interface_types.InterfaceIndex) {
	c.mu.Lock()
	delete(c.links, idx)
	c.mu.Unlock()
}

func (c *lookTestChannel) dumpCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dumpCalls
}

func (c *lookTestChannel) waitForDumps(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if c.dumpCount() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d SwInterfaceDump calls (got %d)", want, c.dumpCount())
}

func (c *lookTestChannel) pushLink(ev *interfaces.SwInterfaceEvent) {
	c.mu.Lock()
	ch := c.notif
	c.mu.Unlock()
	ch <- ev
}

func (c *lookTestChannel) SendRequest(msg api.Message) api.RequestCtx {
	return &lookTestReqCtx{ch: c, req: msg}
}

func (c *lookTestChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	switch req := msg.(type) {
	case *interfaces.SwInterfaceDump:
		c.mu.Lock()
		c.dumpCalls++
		call := c.dumpCalls
		hook := c.onSwDump
		afterHook := c.onSwDumpAfterSnapshot
		c.mu.Unlock()
		if hook != nil {
			if err := hook(call); err != nil {
				return &fakeVPPDump{err: err}
			}
		}
		c.mu.Lock()
		var rows []interfaces.SwInterfaceDetails
		idxs := make([]int, 0, len(c.links))
		for idx := range c.links {
			idxs = append(idxs, int(idx))
		}
		slices.Sort(idxs)
		for _, raw := range idxs {
			idx := interface_types.InterfaceIndex(raw)
			if req.SwIfIndex != allSwIfIndex && req.SwIfIndex != idx {
				continue
			}
			rows = append(rows, c.links[idx])
		}
		c.mu.Unlock()
		if afterHook != nil {
			afterHook(call)
		}
		return &fakeVPPDump{rows: rows}
	case *pipe.PipeDump:
		c.mu.Lock()
		c.pipeCalls++
		rows := slices.Clone(c.pipes)
		c.mu.Unlock()
		return &lookPipeMultiCtx{rows: rows}
	case *ip.IPAddressDump:
		c.mu.Lock()
		c.addrCalls++
		call := c.addrCalls
		hook := c.onAddrDump
		c.mu.Unlock()
		if hook != nil {
			if err := hook(call, req.SwIfIndex); err != nil {
				return &fakeVPPDump{err: err}
			}
		}
		c.mu.Lock()
		var rows []api.Message
		for _, p := range c.addrs[req.SwIfIndex] {
			if (p.Address.Af == ip_types.ADDRESS_IP6) == req.IsIPv6 {
				rows = append(rows, &ip.IPAddressDetails{SwIfIndex: req.SwIfIndex, Prefix: p})
			}
		}
		c.mu.Unlock()
		return &dadTestMultiCtx{rows: rows}
	default:
		return &emptyMultiCtx{}
	}
}

func (c *lookTestChannel) SubscribeNotification(notif chan api.Message, event api.Message) (api.SubscriptionCtx, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, isDAD := event.(*ip6_dad.IP6DadEvent); isDAD {
		c.dadNotif = notif
		return &monitorSub{}, nil
	}
	c.notif = notif
	return &lookTestSub{notif: notif}, nil
}

func (c *lookTestChannel) SetReplyTimeout(time.Duration)          {}
func (c *lookTestChannel) CheckCompatiblity(...api.Message) error { return nil }
func (c *lookTestChannel) Close()                                 {}

type lookTestSub struct {
	notif chan api.Message
	once  sync.Once
}

func (s *lookTestSub) Unsubscribe() error {
	s.once.Do(func() { close(s.notif) })
	return nil
}

type lookTestReqCtx struct {
	ch  *lookTestChannel
	req api.Message
}

func (r *lookTestReqCtx) ReceiveReply(msg api.Message) error {
	r.ch.mu.Lock()
	defer r.ch.mu.Unlock()
	switch reply := msg.(type) {
	case *interfaces.CreateVlanSubifReply:
		if req, ok := r.req.(*interfaces.CreateVlanSubif); ok {
			idx := r.ch.nextCreate
			r.ch.nextCreate++
			reply.SwIfIndex = idx
			r.ch.links[idx] = interfaces.SwInterfaceDetails{
				SwIfIndex:      idx,
				SupSwIfIndex:   uint32(req.SwIfIndex),
				Type:           interface_types.IF_API_TYPE_SUB,
				InterfaceName:  fmt.Sprintf("subif.%d", req.VlanID),
				SubOuterVlanID: uint16(req.VlanID),
			}
		}
	case *interfaces.SwInterfaceSetFlagsReply:
		if req, ok := r.req.(*interfaces.SwInterfaceSetFlags); ok {
			if d, ok := r.ch.links[req.SwIfIndex]; ok {
				d.Flags = req.Flags
				r.ch.links[req.SwIfIndex] = d
			}
		}
	case *interfaces.SwInterfaceTagAddDelReply:
		if req, ok := r.req.(*interfaces.SwInterfaceTagAddDel); ok {
			if d, ok := r.ch.links[req.SwIfIndex]; ok {
				if req.IsAdd {
					d.Tag = req.Tag
				} else {
					d.Tag = ""
				}
				r.ch.links[req.SwIfIndex] = d
			}
		}
	case *interfaces.DeleteSubifReply:
		if req, ok := r.req.(*interfaces.DeleteSubif); ok {
			if _, exists := r.ch.links[req.SwIfIndex]; exists {
				delete(r.ch.links, req.SwIfIndex)
			} else {
				reply.Retval = int32(api.INVALID_SUB_SW_IF_INDEX)
			}
		}
	case *interfaces.DeleteLoopbackReply:
		if req, ok := r.req.(*interfaces.DeleteLoopback); ok {
			delete(r.ch.links, req.SwIfIndex)
		}
	}
	return nil
}

type lookPipeMultiCtx struct {
	rows []pipe.PipeDetails
	pos  int
}

func (c *lookPipeMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if c.pos >= len(c.rows) {
		return true, nil
	}
	out, ok := msg.(*pipe.PipeDetails)
	if !ok {
		return false, fmt.Errorf("unexpected pipe reply type %T", msg)
	}
	*out = c.rows[c.pos]
	c.pos++
	return false, nil
}

func newIsolatedLookBackend(t *testing.T, ch api.Channel) (*vppBackendImpl, *vppcomp.LinkHold) {
	t.Helper()
	hold := vppcomp.NewLinkHold()
	owner, err := hold.RegisterLinkRaiser(ifaceLinkOwnerName, raiseInterfaceLink)
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}
	t.Cleanup(func() { _ = hold.Close() })
	b := &vppBackendImpl{
		ch: ch,
		backendState: &backendState{
			names:     newNameMap(),
			hold:      hold,
			linkOwner: owner,
		},
	}
	b.chReady = true
	b.populate.Do(func() {})
	return b, hold
}

const upAndLinked = interface_types.IF_STATUS_API_FLAG_ADMIN_UP | interface_types.IF_STATUS_API_FLAG_LINK_UP

// VALIDATES: spec-vpp-link-follows-the-cable AC-1.
func TestInterfaceIsUpOnlyWithItsLink(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{
		SwIfIndex:     5,
		SupSwIfIndex:  5,
		InterfaceName: "uplink",
		Type:          interface_types.IF_API_TYPE_HARDWARE,
		Flags:         interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
	})
	ch.setLink(interfaces.SwInterfaceDetails{
		SwIfIndex:      6,
		SupSwIfIndex:   5,
		InterfaceName:  "uplink.100",
		Type:           interface_types.IF_API_TYPE_SUB,
		SubOuterVlanID: 100,
		Flags:          interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
	})
	ch.setLink(interfaces.SwInterfaceDetails{
		SwIfIndex:        7,
		SupSwIfIndex:     7,
		InterfaceName:    "lo0",
		InterfaceDevType: vppDevClassLoopback,
		Flags:            upAndLinked,
	})
	ch.setLink(interfaces.SwInterfaceDetails{
		SwIfIndex:     8,
		SupSwIfIndex:  8,
		InterfaceName: "nolinkadmin",
		Type:          interface_types.IF_API_TYPE_HARDWARE,
		Flags:         interface_types.IF_STATUS_API_FLAG_LINK_UP,
	})
	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("uplink", 5, "uplink")
	b.names.Add("uplink.100", 6, "uplink.100")
	b.names.Add("lo0", 7, "lo0")
	b.names.Add("nolinkadmin", 8, "nolinkadmin")

	list, err := b.ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces: %v", err)
	}
	byName := make(map[string]iface.InterfaceInfo, len(list))
	for _, info := range list {
		byName[info.Name] = info
	}
	if byName["uplink"].State != iface.LinkStateDown || byName["uplink"].AdminState != iface.AdminStateUp {
		t.Fatalf("uplink admin-only: got State=%q AdminState=%v, want down/up", byName["uplink"].State, byName["uplink"].AdminState)
	}
	if byName["uplink.100"].State != iface.LinkStateDown || byName["uplink.100"].AdminState != iface.AdminStateUp {
		t.Fatalf("uplink.100 admin-only: got State=%q AdminState=%v, want down/up", byName["uplink.100"].State, byName["uplink.100"].AdminState)
	}
	if byName["lo0"].State != iface.LinkStateUp || byName["lo0"].AdminState != iface.AdminStateUp {
		t.Fatalf("lo0 both flags: got State=%q AdminState=%v, want up/up", byName["lo0"].State, byName["lo0"].AdminState)
	}
	if byName["nolinkadmin"].State != iface.LinkStateDown || byName["nolinkadmin"].AdminState != iface.AdminStateDown {
		t.Fatalf("nolinkadmin link-only: got State=%q AdminState=%v, want down/down", byName["nolinkadmin"].State, byName["nolinkadmin"].AdminState)
	}

	gotIf, err := b.GetInterface("uplink")
	if err != nil || gotIf.State != iface.LinkStateDown || gotIf.AdminState != iface.AdminStateUp {
		t.Fatalf("GetInterface(uplink) without link = (%+v, %v), want down/up", gotIf, err)
	}
	gotLink, err := b.GetLink("uplink")
	if err != nil || gotLink.State != iface.LinkStateDown || gotLink.AdminState != iface.AdminStateUp {
		t.Fatalf("GetLink(uplink) without link = (%+v, %v), want down/up", gotLink, err)
	}

	ch.setLink(interfaces.SwInterfaceDetails{
		SwIfIndex:     5,
		SupSwIfIndex:  5,
		InterfaceName: "uplink",
		Type:          interface_types.IF_API_TYPE_HARDWARE,
		Flags:         upAndLinked,
	})
	gotIf, err = b.GetInterface("uplink")
	if err != nil || gotIf.State != iface.LinkStateUp || gotIf.AdminState != iface.AdminStateUp {
		t.Fatalf("GetInterface(uplink) with link = (%+v, %v), want up/up", gotIf, err)
	}
	gotLink, err = b.GetLink("uplink")
	if err != nil || gotLink.State != iface.LinkStateUp || gotLink.AdminState != iface.AdminStateUp {
		t.Fatalf("GetLink(uplink) with link = (%+v, %v), want up/up", gotLink, err)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-2, AC-3.
func TestLookAnnouncesEachChangeOnce(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 10, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 11, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 200, InterfaceName: "xe0.200", Flags: 0})

	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("uplink", 5, "xe0")
	b.names.Add("uplink.100", 10, "xe0.100")
	b.names.Add("uplink.200", 11, "xe0.200")
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)
	baseDumps := ch.dumpCount()

	// Cable out: uplink and uplink.100 keep ADMIN_UP but lose LINK_UP; VPP sends Flags=0 for uplink alone.
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 10, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})

	col.waitForCount(t, ifaceevents.EventDown, 2)
	ch.waitForDumps(t, baseDumps+1)

	// Repeat unchanged event: emits nothing extra.
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
	ch.waitForDumps(t, baseDumps+2)
	if got := col.statePairs(); !slices.Equal(got, []string{"down:uplink", "down:uplink.100"}) {
		t.Fatalf("after cable pull, got %v, want [down:uplink down:uplink.100]", got)
	}

	// Cable back: uplink and uplink.100 regain LINK_UP; VPP sends LINK_UP alone (without ADMIN_UP).
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 10, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: upAndLinked})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})

	col.waitForCount(t, ifaceevents.EventUp, 2)
	ch.waitForDumps(t, baseDumps+3)
	if got := col.statePairs(); !slices.Equal(got, []string{"down:uplink", "down:uplink.100", "up:uplink", "up:uplink.100"}) {
		t.Fatalf("after cable restore, got %v, want [down:uplink down:uplink.100 up:uplink up:uplink.100]", got)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-4.
func TestLookReadsOnceForEveryVLAN(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 1, SupSwIfIndex: 1, InterfaceName: "xe0", Flags: upAndLinked})
	for vid := 1; vid <= 50; vid++ {
		idx := interface_types.InterfaceIndex(100 + vid)
		ch.setLink(interfaces.SwInterfaceDetails{
			SwIfIndex:      idx,
			SupSwIfIndex:   1,
			Type:           interface_types.IF_API_TYPE_SUB,
			SubOuterVlanID: uint16(vid),
			InterfaceName:  fmt.Sprintf("xe0.%d", vid),
			Flags:          upAndLinked,
		})
	}
	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("uplink", 1, "xe0")
	for vid := 1; vid <= 50; vid++ {
		idx := uint32(100 + vid)
		b.names.Add(fmt.Sprintf("uplink.%d", vid), idx, fmt.Sprintf("xe0.%d", vid))
	}
	col := newLookEventCollector(t)
	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	ch.mu.Lock()
	ch.dumpCalls = 0
	ch.pipeCalls = 0
	ch.addrCalls = 0
	ch.links[1] = interfaces.SwInterfaceDetails{SwIfIndex: 1, SupSwIfIndex: 1, InterfaceName: "xe0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP}
	for vid := 1; vid <= 50; vid++ {
		idx := interface_types.InterfaceIndex(100 + vid)
		d := ch.links[idx]
		d.Flags = interface_types.IF_STATUS_API_FLAG_ADMIN_UP
		ch.links[idx] = d
	}
	ch.mu.Unlock()

	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 1, Flags: 0})
	col.waitForCount(t, ifaceevents.EventDown, 51)
	ch.mu.Lock()
	dumps, pipes, addrs := ch.dumpCalls, ch.pipeCalls, ch.addrCalls
	ch.mu.Unlock()
	if dumps != 1 || pipes != 0 || addrs != 0 {
		t.Fatalf("requests for 51 down transitions = (swDump=%d pipeDump=%d addrDump=%d), want (1, 0, 0)", dumps, pipes, addrs)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-5.
func TestBurstEndsInTheLastState(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("uplink", 5, "xe0")
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	inDump := make(chan struct{})
	releaseDump := make(chan struct{})
	var gated atomic.Bool
	ch.onSwDump = func(int) error {
		if gated.CompareAndSwap(true, false) {
			close(inDump)
			<-releaseDump
		}
		return nil
	}

	// Burst A: down then back up while look is held -> record stays up and nothing is emitted.
	base := ch.dumpCount()
	gated.Store(true)
	t.Cleanup(func() {
		select {
		case <-releaseDump:
		default:
			close(releaseDump)
		}
	})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
	awaitSignal(t, inDump, "first look dump in TestBurstEndsInTheLastState")
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	close(releaseDump)
	ch.waitForDumps(t, base+2)
	if len(col.statePairs()) != 0 {
		t.Fatalf("down-and-up burst emitted unexpected events: %v", col.statePairs())
	}

	// Real drop afterwards must emit ONE down (proving record was preserved).
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
	col.waitForCount(t, ifaceevents.EventDown, 1)

	// Burst B: up -> down arriving during a held look must end with down.
	inDump2 := make(chan struct{})
	releaseDump2 := make(chan struct{})
	var gated2 atomic.Bool
	t.Cleanup(func() {
		select {
		case <-releaseDump2:
		default:
			close(releaseDump2)
		}
	})
	ch.onSwDump = func(int) error {
		if gated2.CompareAndSwap(true, false) {
			close(inDump2)
			<-releaseDump2
		}
		return nil
	}
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	base2 := ch.dumpCount()
	gated2.Store(true)
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})
	awaitSignal(t, inDump2, "second look dump in TestBurstEndsInTheLastState")
	// Before the held look finishes, link goes back down.
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
	close(releaseDump2)
	ch.waitForDumps(t, base2+2)
	pairs := col.statePairs()
	if len(pairs) == 0 || pairs[len(pairs)-1] != "down:uplink" {
		t.Fatalf("burst ending down gave %v, want last event down:uplink", pairs)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-6.
func TestUnansweredLookAnnouncesNothing(t *testing.T) {
	var logs bytes.Buffer
	prevLog := logger
	captured := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn}))
	logger = func() *slog.Logger { return captured }
	t.Cleanup(func() { logger = prevLog })

	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	ch.addrs[5] = []ip_types.AddressWithPrefix{toAddressWithPrefix(netip.MustParsePrefix("192.0.2.5/24"))}
	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("uplink", 5, "xe0")
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	firstTimeoutEntered := make(chan struct{})
	releaseFirstTimeout := make(chan struct{})
	base := ch.dumpCount()
	var failStep atomic.Int32
	ch.onSwDump = func(int) error {
		switch failStep.Add(1) {
		case 1:
			close(firstTimeoutEntered)
			<-releaseFirstTimeout
			return iface.ErrBackendTimeout
		case 2:
			return iface.ErrBackendTimeout
		default:
			return nil
		}
	}

	// Cable drops; VPP leaves two looks unanswered, then answers on the third.
	t.Cleanup(func() {
		select {
		case <-releaseFirstTimeout:
		default:
			close(releaseFirstTimeout)
		}
	})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
	awaitSignal(t, firstTimeoutEntered, "first unanswered dump in TestUnansweredLookAnnouncesNothing")

	// While look is blocked on VPP, address replay still answers on the event goroutine.
	if _, err := col.bus.Emit(ifaceevents.Namespace, ifaceevents.EventAddressReplayRequest, nil); err != nil {
		t.Fatalf("replay emit: %v", err)
	}
	col.waitForCount(t, ifaceevents.EventAddrAdded, 1)
	if col.count(ifaceevents.EventDown) != 0 {
		t.Fatalf("emitted down while look was still failing: %v", col.snapshot())
	}

	close(releaseFirstTimeout)
	col.waitForCount(t, ifaceevents.EventDown, 1)
	ch.waitForDumps(t, base+3)
	if col.count(ifaceevents.EventDown) != 1 {
		t.Fatalf("down count = %d, want 1", col.count(ifaceevents.EventDown))
	}
	logOut := logs.String()
	if got := strings.Count(logOut, "code="+codeDoctorVPPMonitorEmit); got != 1 {
		t.Fatalf("warning count = %d, want 1 for two consecutive failures; logs=%s", got, logOut)
	}
	if !strings.Contains(logOut, "ze show doctor") {
		t.Fatalf("warning missing 'ze show doctor': %s", logOut)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-7.
func TestLookSkipsAnIndexThatWasReused(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 13, SupSwIfIndex: 13, InterfaceName: "xe1", Flags: 0})

	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("xe0", 5, "xe0")
	b.names.Add("xe0.100", 12, "xe0.100")
	b.names.Add("xe1", 13, "xe1")
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	// Start a look where index 12 is seen as up before deletion and xe1 just went up.
	inDump := make(chan struct{})
	releaseDump := make(chan struct{})
	var gated atomic.Bool
	ch.onSwDumpAfterSnapshot = func(int) {
		if gated.CompareAndSwap(true, false) {
			close(inDump)
			<-releaseDump
		}
	}
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: 0})
	base0 := ch.dumpCount()
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 12, Flags: 0})
	col.waitForCount(t, ifaceevents.EventDown, 1)
	ch.waitForDumps(t, base0+1)

	// Now set dump snapshot with index 12 = up (stale VLAN) and index 13 = up (xe1).
	// onSwDumpAfterSnapshot holds AFTER rows are snapshotted from c.links, so the
	// in-flight dump genuinely returns the stale index-12 up state from before DeleteInterface.
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 13, SupSwIfIndex: 13, InterfaceName: "xe1", Flags: upAndLinked})

	gated.Store(true)
	t.Cleanup(func() {
		select {
		case <-releaseDump:
		default:
			close(releaseDump)
		}
	})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 13, Flags: upAndLinked})
	awaitSignal(t, inDump, "snapshot dump in TestLookSkipsAnIndexThatWasReused")

	// While the dump snapshot is held, Ze deletes index 12 and VPP reuses index 12 for off xe0.200.
	if err := b.DeleteInterface("xe0.100"); err != nil {
		t.Fatalf("DeleteInterface(xe0.100): %v", err)
	}
	ch.mu.Lock()
	ch.nextCreate = 12
	ch.mu.Unlock()
	if err := b.CreateVLAN(iface.VLANSpec{Parent: "xe0", VLANID: 200}); err != nil {
		t.Fatalf("CreateVLAN(xe0, 200): %v", err)
	}
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 200, InterfaceName: "subif.200", Tag: vppcomp.InterfaceTag("xe0.200"), Flags: 0})
	close(releaseDump)

	// Other interface in the same look (xe1) MUST be announced up; index 12 / xe0.200 MUST NOT.
	col.waitForCount(t, ifaceevents.EventUp, 1)
	ch.waitForDumps(t, base0+2)
	if got := col.statePairs(); !slices.Equal(got, []string{"down:xe0.100", "up:xe1"}) {
		t.Fatalf("after reused-index look, got %v, want [down:xe0.100 up:xe1]", got)
	}

	// Turning xe0.200 on later MUST emit interface/up once with "xe0.200".
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 200, InterfaceName: "subif.200", Tag: vppcomp.InterfaceTag("xe0.200"), Flags: upAndLinked})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 12, Flags: upAndLinked})
	col.waitForCount(t, ifaceevents.EventUp, 2)
	ch.waitForDumps(t, base0+3)
	if got := col.statePairs(); !slices.Equal(got, []string{"down:xe0.100", "up:xe1", "up:xe0.200"}) {
		t.Fatalf("after xe0.200 on, got %v, want [down:xe0.100 up:xe1 up:xe0.200]", got)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-8.
func TestWaitingLinkIsAnnouncedByItsHold(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "eth0", Type: interface_types.IF_API_TYPE_HARDWARE, Flags: 0})
	b, hold := newIsolatedLookBackend(t, ch)
	b.names.Add("eth0", 5, "eth0")
	hold.SetDesiredHold(true)
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	if err := b.SetAdminUp("eth0"); err != nil {
		t.Fatalf("SetAdminUp: %v", err)
	}
	base := ch.dumpCount()
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
	ch.waitForDumps(t, base+1)
	if col.count(ifaceevents.EventDown) != 0 || col.count(ifaceevents.EventUp) != 0 {
		t.Fatalf("waiting link emitted unexpected events: %v", col.statePairs())
	}

	hold.NotifyRulesRefused()
	if got := col.statePairs(); !slices.Equal(got, []string{"down:eth0"}) {
		t.Fatalf("after refusal, got %v, want [down:eth0]", got)
	}

	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "eth0", Type: interface_types.IF_API_TYPE_HARDWARE, Flags: upAndLinked})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: upAndLinked})
	col.waitForCount(t, ifaceevents.EventUp, 1)
	ch.waitForDumps(t, base+2)
	if got := col.statePairs(); !slices.Equal(got, []string{"down:eth0", "up:eth0"}) {
		t.Fatalf("after raise with link, got %v, want [down:eth0 up:eth0]", got)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-9, AC-10, AC-25.
func TestPortWithoutACableIsSilent(t *testing.T) {
	t.Run("turn_on_without_cable_then_cable_in_and_out", func(t *testing.T) {
		ch := newLookTestChannel()
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "wan0", Flags: 0})
		b, _ := newIsolatedLookBackend(t, ch)
		b.names.Add("wan0", 5, "wan0")
		col := newLookEventCollector(t)

		if err := b.StartMonitor(col.bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		base := ch.dumpCount()
		// Ze turns wan0 on without a cable: ADMIN_UP alone, ListInterfaces says down, zero events.
		if err := b.SetAdminUp("wan0"); err != nil {
			t.Fatalf("SetAdminUp: %v", err)
		}
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
		ch.waitForDumps(t, base+1)

		got, err := b.GetInterface("wan0")
		if err != nil || got.State != iface.LinkStateDown {
			t.Fatalf("GetInterface(wan0) without cable = (%+v, %v), want State=down", got, err)
		}
		if len(col.statePairs()) != 0 {
			t.Fatalf("port turned on without cable emitted %v, want empty", col.statePairs())
		}

		// Cable plugged in -> up; cable pulled -> down.
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "wan0", Flags: upAndLinked})
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})
		col.waitForCount(t, ifaceevents.EventUp, 1)

		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "wan0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
		col.waitForCount(t, ifaceevents.EventDown, 1)
		if pairs := col.statePairs(); !slices.Equal(pairs, []string{"up:wan0", "down:wan0"}) {
			t.Fatalf("got %v, want [up:wan0 down:wan0]", pairs)
		}
	})

	t.Run("restart_and_late_port_without_cable_stays_silent_until_cable", func(t *testing.T) {
		ch := newLookTestChannel()
		b, _ := newIsolatedLookBackend(t, ch)
		t.Cleanup(func() { _ = b.Close() })
		col := newLookEventCollector(t)

		if err := b.StartMonitor(col.bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}

		// Configured port appears late through pollAbsentPorts without a cable (ADMIN_UP only).
		b.SetPortBindingState(nil, []iface.AbsentPortSpec{{Name: "uplink", OSName: "GigabitEthernet0/8/0"}})
		ch.setLink(interfaces.SwInterfaceDetails{
			SwIfIndex:     11,
			SupSwIfIndex:  11,
			InterfaceName: "GigabitEthernet0/8/0",
			Flags:         interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
		})
		b.pollAbsentPorts()
		col.waitForCount(t, ifaceevents.EventCreated, 1)
		b.names.Add("uplink", 11, "GigabitEthernet0/8/0")

		base := ch.dumpCount()
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 11, Flags: 0})
		ch.waitForDumps(t, base+1)
		if pairs := col.statePairs(); len(pairs) != 0 {
			t.Fatalf("late port without cable emitted %v, want empty", pairs)
		}

		// Cable plugged in -> up; pulled -> down.
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 11, SupSwIfIndex: 11, InterfaceName: "GigabitEthernet0/8/0", Flags: upAndLinked})
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 11, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})
		col.waitForCount(t, ifaceevents.EventUp, 1)

		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 11, SupSwIfIndex: 11, InterfaceName: "GigabitEthernet0/8/0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 11, Flags: 0})
		col.waitForCount(t, ifaceevents.EventDown, 1)
		if pairs := col.statePairs(); !slices.Equal(pairs, []string{"up:uplink", "down:uplink"}) {
			t.Fatalf("late port lifecycle got %v, want [up:uplink down:uplink]", pairs)
		}
	})
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-11.
func TestWithdrawnKeepsLinksDownUntilRecovered(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 6, SupSwIfIndex: 6, InterfaceName: "xe1", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("xe0", 5, "xe0")
	b.names.Add("xe1", 6, "xe1")
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	if _, err := col.bus.Emit(vppevents.Namespace, vppevents.EventWithdrawn, ""); err != nil {
		t.Fatal(err)
	}
	col.waitForCount(t, ifaceevents.EventDown, 2)

	// VPP events arrive during withdrawal while both have working links -> zero ups before recovered!
	base := ch.dumpCount()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 6, SupSwIfIndex: 6, InterfaceName: "xe1", Flags: upAndLinked})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: upAndLinked})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 6, Flags: upAndLinked})
	ch.waitForDumps(t, base+1)
	if col.count(ifaceevents.EventUp) != 0 {
		t.Fatalf("emitted up while VPP withdrawn: %v", col.statePairs())
	}

	// Set xe1 to admin-up only before recovery: only xe0 has a link, so only xe0 comes up.
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 6, SupSwIfIndex: 6, InterfaceName: "xe1", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	if _, err := col.bus.Emit(vppevents.Namespace, vppevents.EventRecovered, ""); err != nil {
		t.Fatal(err)
	}
	col.waitForCount(t, ifaceevents.EventUp, 1)
	if pairs := col.statePairs(); !slices.Equal(pairs[len(pairs)-1:], []string{"up:xe0"}) {
		t.Fatalf("after recovered, got %v, want final [up:xe0]", pairs)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-12.
func TestAdoptionAnnouncesWhatChanged(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 6, SupSwIfIndex: 6, InterfaceName: "xe1", Flags: upAndLinked})
	newCh := newLookTestChannel()
	newCh.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	newCh.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 6, SupSwIfIndex: 6, InterfaceName: "xe1", Flags: upAndLinked})

	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("uplink", 5, "xe0")
	b.names.Add("lan0", 6, "xe1")
	renewed := make(chan struct{})
	b.adoptChannelFn = func() (api.Channel, error) {
		close(renewed)
		return newCh, nil
	}
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	// Switch backend reads to newCh on adoption while uplink lost LINK_UP and lan0 stayed up.
	base := ch.dumpCount()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	if _, err := col.bus.Emit(vppevents.Namespace, vppevents.EventAdopted, ""); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, renewed, "adoptChannelFn in TestAdoptionAnnouncesWhatChanged")
	col.waitForCount(t, ifaceevents.EventDown, 1)
	ch.waitForDumps(t, base+1)
	if pairs := col.statePairs(); !slices.Equal(pairs, []string{"down:uplink"}) {
		t.Fatalf("adoption diffs = %v, want [down:uplink] only", pairs)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-17.
func TestNewMonitorIsSilentWhileWithdrawn(t *testing.T) {
	t.Run("queued_withdrawal_still_publishes_down_on_stop", func(t *testing.T) {
		ch := newLookTestChannel()
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
		b, _ := newIsolatedLookBackend(t, ch)
		b.names.Add("uplink", 5, "xe0")
		col := newLookEventCollector(t)

		if err := b.StartMonitor(col.bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}

		inDump := make(chan struct{})
		releaseDump := make(chan struct{})
		var gated atomic.Bool
		ch.onSwDump = func(int) error {
			if gated.CompareAndSwap(true, false) {
				close(inDump)
				<-releaseDump
				return iface.ErrBackendTimeout
			}
			return nil
		}
		gated.Store(true)
		t.Cleanup(func() {
			select {
			case <-releaseDump:
			default:
				close(releaseDump)
			}
		})
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
		awaitSignal(t, inDump, "inDump in TestNewMonitorIsSilentWhileWithdrawn")

		// Withdrawal arrives while the old monitor waits on VPP, and StopMonitor replaces it.
		if _, err := col.bus.Emit(vppevents.Namespace, vppevents.EventWithdrawn, ""); err != nil {
			t.Fatal(err)
		}
		b.monMu.Lock()
		stopped := b.mon.stopped
		b.monMu.Unlock()
		stopDone := make(chan struct{})
		go func() {
			b.StopMonitor()
			close(stopDone)
		}()
		awaitSignal(t, stopped, "monitor stopped in TestNewMonitorIsSilentWhileWithdrawn")
		close(releaseDump)

		select {
		case <-stopDone:
		case <-time.After(2 * time.Second):
			t.Fatal("StopMonitor did not finish")
		}
		if pairs := col.statePairs(); !slices.Equal(pairs, []string{"down:uplink"}) {
			t.Fatalf("pending withdrawal on stopped monitor = %v, want [down:uplink]", pairs)
		}
	})

	t.Run("new_monitor_stays_silent_while_withdrawn_even_with_waited_links_and_refusal", func(t *testing.T) {
		var withdrawn atomic.Bool
		withdrawn.Store(true)
		prevWithdrawn := vppIsWithdrawn
		vppIsWithdrawn = withdrawn.Load
		t.Cleanup(func() { vppIsWithdrawn = prevWithdrawn })

		ch := newLookTestChannel()
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Type: interface_types.IF_API_TYPE_HARDWARE, Flags: upAndLinked})
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 6, SupSwIfIndex: 6, InterfaceName: "xe1", Type: interface_types.IF_API_TYPE_HARDWARE, Flags: 0})
		ch.addrs[5] = []ip_types.AddressWithPrefix{toAddressWithPrefix(netip.MustParsePrefix("192.0.2.5/24"))}

		b, hold := newIsolatedLookBackend(t, ch)
		b.names.Add("eth0", 5, "xe0")
		b.names.Add("eth1", 6, "xe1")
		hold.SetDesiredHold(true)
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: "eth0", Owner: b.linkOwnerID()})
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 6, Name: "eth1", Owner: b.linkOwnerID()})
		b.recordWaitedIfMonitorStopped(5, "eth0")

		col := newLookEventCollector(t)
		if err := b.StartMonitor(col.bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		// Waited links on StartMonitor stay silent while withdrawn.
		if len(col.snapshot()) != 0 {
			t.Fatalf("StartMonitor during withdrawal emitted %+v, want empty", col.snapshot())
		}

		// Link events and firewall refusal during withdrawal stay completely silent.
		base := ch.dumpCount()
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: upAndLinked})
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 6, Flags: upAndLinked})
		ch.waitForDumps(t, base+1)
		hold.NotifyRulesRefused()
		if len(col.snapshot()) != 0 {
			t.Fatalf("events/refusal during withdrawal emitted %+v, want empty", col.snapshot())
		}

		// Withdrawal ends and EventRecovered fires -> up for cabled eth0 and addresses.
		withdrawn.Store(false)
		if _, err := col.bus.Emit(vppevents.Namespace, vppevents.EventRecovered, ""); err != nil {
			t.Fatal(err)
		}
		col.waitForCount(t, ifaceevents.EventUp, 1)
		col.waitForCount(t, ifaceevents.EventAddrAdded, 1)
		if pairs := col.statePairs(); !slices.Equal(pairs, []string{"up:eth0"}) {
			t.Fatalf("after recovered, got %v, want [up:eth0]", pairs)
		}
	})
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-19.
func TestLookNeverReadsAnotherConnection(t *testing.T) {
	vpp := &fakeVPP{connected: true, generation: 1, links: map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{
		5: {SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked},
	}}
	// Use a lookTestChannel wrapped in channelSet to track generation and reject old reads on reconnect.
	inner := newLookTestChannel()
	inner.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	var gen atomic.Uint64
	gen.Store(1)

	inDump := make(chan struct{})
	releaseDump := make(chan struct{})
	gen2Checked := make(chan struct{})
	var gen2Once sync.Once
	var gen2Dumps atomic.Int32
	var armGate atomic.Bool

	set := newChannelSet(inner, func() (api.Channel, error) {
		g := gen.Load()
		return &genBoundChannel{
			inner: inner,
			gen:   g,
			onSwDump: func() error {
				if g == 2 {
					gen2Dumps.Add(1)
					return nil
				}
				if armGate.CompareAndSwap(true, false) {
					close(inDump)
					<-releaseDump
					return core.ErrReplyTimeout
				}
				return nil
			},
		}, nil
	})
	set.generation = func() (uint64, error) {
		g := gen.Load()
		if g == 2 {
			gen2Once.Do(func() { close(gen2Checked) })
		}
		return g, nil
	}

	b1, _ := newIsolatedLookBackend(t, set)
	b1.names.Add("uplink", 5, "xe0")
	col := newLookEventCollector(t)

	if err := b1.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	armGate.Store(true)
	t.Cleanup(b1.StopMonitor)

	// Trigger a look on generation 1, then swap connection to generation 2 while gen 1 dump waits.
	t.Cleanup(func() {
		select {
		case <-releaseDump:
		default:
			close(releaseDump)
		}
	})
	inner.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
	awaitSignal(t, inDump, "gen 1 dump in TestLookNeverReadsAnotherConnection")
	gen.Store(2)
	inner.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: 0})
	close(releaseDump)

	// Wait for the old monitor retry to observe generation 2 via allowConn, then join StopMonitor before checking.
	awaitSignal(t, gen2Checked, "old monitor checks generation 2")
	b1.StopMonitor()
	if gen2Dumps.Load() != 0 {
		t.Fatalf("old monitor sent %d dumps on generation 2 (must never read another connection)", gen2Dumps.Load())
	}
	if pairs := col.statePairs(); len(pairs) != 0 {
		t.Fatalf("old monitor emitted %v on generation switch, want none", pairs)
	}
	_ = vpp

	// New backend & monitor on generation 2 starts with uplink off, then cable comes up -> single EventUp.
	inner2 := newLookTestChannel()
	inner2.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	b2, _ := newIsolatedLookBackend(t, inner2)
	b2.names.Add("uplink", 5, "xe0")
	if err := b2.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor b2: %v", err)
	}
	t.Cleanup(b2.StopMonitor)
	inner2.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	inner2.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})
	col.waitForCount(t, ifaceevents.EventUp, 1)
	if pairs := col.statePairs(); !slices.Equal(pairs, []string{"up:uplink"}) {
		t.Fatalf("new monitor emitted %v, want [up:uplink]", pairs)
	}
}

type genBoundChannel struct {
	inner    *lookTestChannel
	gen      uint64
	onSwDump func() error
}

func (c *genBoundChannel) SendRequest(msg api.Message) api.RequestCtx {
	return c.inner.SendRequest(msg)
}

func (c *genBoundChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if _, ok := msg.(*interfaces.SwInterfaceDump); ok && c.onSwDump != nil {
		if err := c.onSwDump(); err != nil {
			return &fakeVPPDump{err: err}
		}
	}
	return c.inner.SendMultiRequest(msg)
}

func (c *genBoundChannel) SubscribeNotification(ch chan api.Message, ev api.Message) (api.SubscriptionCtx, error) {
	return c.inner.SubscribeNotification(ch, ev)
}

func (c *genBoundChannel) SetReplyTimeout(time.Duration)          {}
func (c *genBoundChannel) CheckCompatiblity(...api.Message) error { return nil }
func (c *genBoundChannel) Close()                                 {}

// VALIDATES: spec-vpp-link-follows-the-cable AC-21.
func TestLateRaiseIsAnnounced(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "eth0", Flags: 0})
	b, hold := newIsolatedLookBackend(t, ch)
	b.names.Add("eth0", 5, "eth0")
	hold.SetDesiredHold(true)
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	if err := b.SetAdminUp("eth0"); err != nil {
		t.Fatalf("SetAdminUp: %v", err)
	}

	// Simulate Ze's raise arriving late (timeout), yet VPP actually applied ADMIN_UP|LINK_UP and sent an event.
	vppSilent := &fakeVPP{connected: true, generation: 1}
	vppSilent.setFailure(silence(everyMessage))
	connSilent := vppcomp.NewConnector("/tmp/vpp-late-raise.sock")
	withRaiseConnectors(t, func(*vppcomp.Connector) vppConnector { return vppSilent })

	hold.MarkFiltered(hold.TakeTicket(), []uint32{5}, false)
	_ = hold.ReleaseWaiting(connSilent, true)
	// Link still counts as waiting in LinkHold, yet VPP already raised it and carried a link:
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "eth0", Flags: upAndLinked})
	base := ch.dumpCount()
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})
	col.waitForCount(t, ifaceevents.EventUp, 1)
	ch.waitForDumps(t, base+1)

	// Next try finds port already on -> no second EventUp.
	vppLive := &fakeVPP{connected: true, generation: 1}
	withRaiseConnectors(t, func(*vppcomp.Connector) vppConnector { return vppLive })
	_ = hold.ReleaseWaiting(connSilent, true)
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: interface_types.IF_STATUS_API_FLAG_LINK_UP})
	ch.waitForDumps(t, base+2)
	if pairs := col.statePairs(); !slices.Equal(pairs, []string{"up:eth0"}) {
		t.Fatalf("late raise emitted %v, want single [up:eth0]", pairs)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-22.
func TestWaitingLinkThatWasUpIsAnnouncedDownOnce(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "eth0", Flags: upAndLinked})
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 6, SupSwIfIndex: 6, InterfaceName: "eth1", Flags: upAndLinked})
	b, hold := newIsolatedLookBackend(t, ch)
	b.names.Add("eth0", 5, "eth0")
	b.names.Add("eth1", 6, "eth1")
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	// Both ports were already announced up, and now wait again for firewall rules.
	hold.SetDesiredHold(true)
	if err := b.SetAdminUp("eth0"); err != nil {
		t.Fatal(err)
	}
	if err := b.SetAdminUp("eth1"); err != nil {
		t.Fatal(err)
	}

	// eth0 loses link while eth1 stays up in VPP.
	base := ch.dumpCount()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "eth0", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: 0})
	col.waitForCount(t, ifaceevents.EventDown, 1)
	ch.waitForDumps(t, base+1)
	if pairs := col.statePairs(); !slices.Equal(pairs, []string{"down:eth0"}) {
		t.Fatalf("first link loss = %v, want [down:eth0]", pairs)
	}

	// Refusal brings no down for either: eth0 is already down, eth1 is still up in VPP.
	hold.NotifyRulesRefused()
	if pairs := col.statePairs(); !slices.Equal(pairs, []string{"down:eth0"}) {
		t.Fatalf("after refusal = %v, want [down:eth0] unchanged", pairs)
	}

	// Later eth1's link goes -> one down for eth1.
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 6, SupSwIfIndex: 6, InterfaceName: "eth1", Flags: interface_types.IF_STATUS_API_FLAG_ADMIN_UP})
	ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 6, Flags: 0})
	col.waitForCount(t, ifaceevents.EventDown, 2)
	ch.waitForDumps(t, base+2)
	if pairs := col.statePairs(); !slices.Equal(pairs, []string{"down:eth0", "down:eth1"}) {
		t.Fatalf("after second link loss = %v, want [down:eth0 down:eth1]", pairs)
	}
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-23.
func TestLookLeavesAMissingIndexToItsDeletion(t *testing.T) {
	t.Run("external_delete_missing_from_look_before_event", func(t *testing.T) {
		ch := newLookTestChannel()
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: upAndLinked})
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 13, SupSwIfIndex: 13, InterfaceName: "xe1", Flags: 0})
		ch.addrs[12] = []ip_types.AddressWithPrefix{toAddressWithPrefix(netip.MustParsePrefix("192.0.2.12/24"))}

		b, _ := newIsolatedLookBackend(t, ch)
		b.names.Add("xe0", 5, "xe0")
		b.names.Add("xe0.100", 12, "xe0.100")
		b.names.Add("xe1", 13, "xe1")
		col := newLookEventCollector(t)

		if err := b.StartMonitor(col.bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		// External delete: dump no longer contains index 12 before Deleted event arrives, while xe1 comes up.
		base := ch.dumpCount()
		ch.deleteLink(12)
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 13, SupSwIfIndex: 13, InterfaceName: "xe1", Flags: upAndLinked})
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 13, Flags: upAndLinked})
		col.waitForCount(t, ifaceevents.EventUp, 1)
		ch.waitForDumps(t, base+1)

		// Missing index 12 must NOT be announced down by the look before its Deleted event arrives.
		if pairs := col.statePairs(); !slices.Equal(pairs, []string{"up:xe1"}) {
			t.Fatalf("look with missing index 12 = %v, want [up:xe1] only", pairs)
		}

		// Deleted event arrives -> addr-removed BEFORE down for xe0.100.
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 12, Deleted: true})
		col.waitForCount(t, ifaceevents.EventDown, 1)
		evts := col.snapshot()
		var seq []string
		for _, e := range evts {
			if e.Type == ifaceevents.EventAddrRemoved || e.Type == ifaceevents.EventDown {
				seq = append(seq, e.Type)
			}
		}
		if !slices.Equal(seq, []string{ifaceevents.EventAddrRemoved, ifaceevents.EventDown}) {
			t.Fatalf("external deletion sequence = %v, want [addr-removed down]", seq)
		}
	})

	t.Run("ze_delete_emits_addresses_and_no_down_even_if_look_misses_index", func(t *testing.T) {
		ch := newLookTestChannel()
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: upAndLinked})
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 13, SupSwIfIndex: 13, InterfaceName: "xe1", Flags: 0})
		ch.addrs[12] = []ip_types.AddressWithPrefix{toAddressWithPrefix(netip.MustParsePrefix("192.0.2.12/24"))}

		b, _ := newIsolatedLookBackend(t, ch)
		b.names.Add("xe0", 5, "xe0")
		b.names.Add("xe0.100", 12, "xe0.100")
		b.names.Add("xe1", 13, "xe1")
		col := newLookEventCollector(t)

		if err := b.StartMonitor(col.bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		// Delete xe0.100 in VPP first and let a look see it missing while xe1 turns up;
		// then DeleteInterface finishes clearing its records and delayed Deleted event arrives.
		base := ch.dumpCount()
		ch.deleteLink(12)
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 13, SupSwIfIndex: 13, InterfaceName: "xe1", Flags: upAndLinked})
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 13, Flags: upAndLinked})
		col.waitForCount(t, ifaceevents.EventUp, 1)
		ch.waitForDumps(t, base+1)
		// Restore index 12 briefly in ch so DeleteSubif succeeds inside DeleteInterface, as if VPP delete ran concurrently.
		ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 12, SupSwIfIndex: 5, Type: interface_types.IF_API_TYPE_SUB, SubOuterVlanID: 100, InterfaceName: "xe0.100", Flags: upAndLinked})
		if err := b.DeleteInterface("xe0.100"); err != nil {
			t.Fatalf("DeleteInterface(xe0.100): %v", err)
		}
		baseAfterDelete := ch.dumpCount()
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 12, Deleted: true})
		// Trigger another look to make sure no delayed down fires for index 12.
		ch.pushLink(&interfaces.SwInterfaceEvent{SwIfIndex: 5, Flags: upAndLinked})
		ch.waitForDumps(t, baseAfterDelete+1)

		if col.count(ifaceevents.EventAddrRemoved) != 1 {
			t.Fatalf("addr-removed count = %d, want 1", col.count(ifaceevents.EventAddrRemoved))
		}
		if col.count(ifaceevents.EventDown) != 0 {
			t.Fatalf("ze delete emitted unexpected down events: %v", col.snapshot())
		}
	})
}

// VALIDATES: spec-vpp-link-follows-the-cable AC-24.
func TestRecoveryIsReadUntilAnswered(t *testing.T) {
	ch := newLookTestChannel()
	ch.setLink(interfaces.SwInterfaceDetails{SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: "xe0", Flags: upAndLinked})
	ch.addrs[5] = []ip_types.AddressWithPrefix{toAddressWithPrefix(netip.MustParsePrefix("192.0.2.5/24"))}
	b, _ := newIsolatedLookBackend(t, ch)
	b.names.Add("uplink", 5, "xe0")
	col := newLookEventCollector(t)

	if err := b.StartMonitor(col.bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	var addrAttempts atomic.Int32
	ch.onAddrDump = func(_ int, idx interface_types.InterfaceIndex) error {
		if idx == 5 && addrAttempts.Add(1) == 1 {
			return iface.ErrBackendTimeout
		}
		return nil
	}

	if _, err := col.bus.Emit(vppevents.Namespace, vppevents.EventWithdrawn, ""); err != nil {
		t.Fatal(err)
	}
	col.waitForCount(t, ifaceevents.EventDown, 1)

	if _, err := col.bus.Emit(vppevents.Namespace, vppevents.EventRecovered, ""); err != nil {
		t.Fatal(err)
	}
	col.waitForCount(t, ifaceevents.EventUp, 1)
	col.waitForCount(t, ifaceevents.EventAddrAdded, 1)
	if addrAttempts.Load() < 2 {
		t.Fatalf("addrAttempts = %d, want >= 2 (timeout retried)", addrAttempts.Load())
	}
}
