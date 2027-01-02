// Design: docs/research/vpp-deployment-reference.md -- VPP interface backend link-hold integration tests
// Related: link_hold.go -- link raiser, hold checks, open-commit hooks, and release
// Related: monitor.go -- monitor silence while waiting and terminal-down publication

package ifacevpp

import (
	"encoding/json"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/adapter"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/bond"
	"go.fd.io/govpp/binapi/gre"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ipip"
	"go.fd.io/govpp/binapi/vlib"
	"go.fd.io/govpp/binapi/vxlan"
	"go.fd.io/govpp/binapi/wireguard"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

const (
	lhTestEth0   = "eth0"
	lhTestEth1   = "eth1"
	lhTestVLAN   = "eth0.100"
	lhTestSrcIP  = "192.0.2.1"
	lhTestDstIP  = "192.0.2.2"
	lhTestSubKey = "lo-test"
)

// linkHoldTestChannel is a stateful api.Channel fake covering every VPP
// interface create/delete/flag/MTU message exercised by link-hold tests.
type linkHoldTestChannel struct {
	mu             sync.Mutex
	links          map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails
	nextCreateIdx  interface_types.InterfaceIndex
	requests       []api.Message
	setFlagsCalls  []interfaces.SwInterfaceSetFlags
	hwMTUErr       error
	notif          chan api.Message
	wantHistory    []bool
	deleteSubCalls int
}

var _ api.Channel = (*linkHoldTestChannel)(nil)

func newLinkHoldTestChannel() *linkHoldTestChannel {
	return &linkHoldTestChannel{
		links: map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{
			5: {
				SwIfIndex:     5,
				SupSwIfIndex:  5,
				InterfaceName: lhTestEth0,
				Type:          interface_types.IF_API_TYPE_HARDWARE,
				LinkMtu:       1500,
			},
			6: {
				SwIfIndex:     6,
				SupSwIfIndex:  6,
				InterfaceName: lhTestEth1,
				Type:          interface_types.IF_API_TYPE_HARDWARE,
				LinkMtu:       1500,
			},
		},
		nextCreateIdx: 10,
	}
}

func (c *linkHoldTestChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.mu.Lock()
	c.requests = append(c.requests, msg)
	if w, ok := msg.(*interfaces.WantInterfaceEvents); ok {
		c.wantHistory = append(c.wantHistory, w.EnableDisable != 0)
	}
	c.mu.Unlock()
	return &linkHoldTestReqCtx{ch: c, req: msg}
}

func (c *linkHoldTestChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	c.mu.Lock()
	c.requests = append(c.requests, msg)
	if dump, ok := msg.(*interfaces.SwInterfaceDump); ok {
		var rows []interfaces.SwInterfaceDetails
		for idx := range c.links {
			if dump.SwIfIndex == ^interface_types.InterfaceIndex(0) || idx == dump.SwIfIndex {
				rows = append(rows, c.links[idx])
			}
		}
		c.mu.Unlock()
		return &fakeVPPDump{rows: rows}
	}
	c.mu.Unlock()
	return &emptyMultiCtx{}
}

func (c *linkHoldTestChannel) SubscribeNotification(notif chan api.Message, event api.Message) (api.SubscriptionCtx, error) {
	c.mu.Lock()
	if _, isDAD := event.(*ip6_dad.IP6DadEvent); !isDAD {
		c.notif = notif
	}
	c.mu.Unlock()
	return &linkHoldTestSub{ch: c, notif: notif}, nil
}

func (c *linkHoldTestChannel) SetReplyTimeout(time.Duration) {}

func (c *linkHoldTestChannel) CheckCompatiblity(...api.Message) error { return nil }

func (c *linkHoldTestChannel) Close() {}

func (c *linkHoldTestChannel) setFlagsCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.setFlagsCalls)
}

func (c *linkHoldTestChannel) swDumpCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, req := range c.requests {
		if _, ok := req.(*interfaces.SwInterfaceDump); ok {
			n++
		}
	}
	return n
}

func (c *linkHoldTestChannel) waitForSwDumps(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if c.swDumpCount() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d SwInterfaceDump requests (got %d)", want, c.swDumpCount())
}

func (c *linkHoldTestChannel) setAdminUp(idx interface_types.InterfaceIndex) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.links[idx]
	if !ok {
		return
	}
	d.Flags |= interface_types.IF_STATUS_API_FLAG_ADMIN_UP
	c.links[idx] = d
}

func (c *linkHoldTestChannel) setLinkUp(idx interface_types.InterfaceIndex) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.links[idx]
	if !ok {
		return
	}
	d.Flags |= interface_types.IF_STATUS_API_FLAG_ADMIN_UP | interface_types.IF_STATUS_API_FLAG_LINK_UP
	c.links[idx] = d
}

func (c *linkHoldTestChannel) clearLinkUp(idx interface_types.InterfaceIndex) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.links[idx]
	if !ok {
		return
	}
	d.Flags &^= interface_types.IF_STATUS_API_FLAG_LINK_UP
	c.links[idx] = d
}

type linkHoldTestSub struct {
	ch    *linkHoldTestChannel
	notif chan api.Message
	once  sync.Once
}

func (s *linkHoldTestSub) Unsubscribe() error {
	s.once.Do(func() {
		close(s.notif)
	})
	return nil
}

type linkHoldTestReqCtx struct {
	ch  *linkHoldTestChannel
	req api.Message
}

func (r *linkHoldTestReqCtx) ReceiveReply(msg api.Message) error {
	c := r.ch
	c.mu.Lock()
	defer c.mu.Unlock()
	switch reply := msg.(type) {
	case *interfaces.SwInterfaceSetFlagsReply:
		if req, ok := r.req.(*interfaces.SwInterfaceSetFlags); ok {
			c.setFlagsCalls = append(c.setFlagsCalls, *req)
			if d, exists := c.links[req.SwIfIndex]; exists {
				d.Flags = req.Flags
				c.links[req.SwIfIndex] = d
			}
		}
	case *interfaces.HwInterfaceSetMtuReply:
		if c.hwMTUErr != nil {
			return c.hwMTUErr
		}
	case *interfaces.CreateLoopbackReply:
		idx := c.nextCreateIdx
		reply.SwIfIndex = idx
		c.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    "loop",
			InterfaceDevType: vppDevClassLoopback,
		}
	case *interfaces.CreateVlanSubifReply:
		req, ok := r.req.(*interfaces.CreateVlanSubif)
		if !ok {
			return nil
		}
		idx := c.nextCreateIdx
		reply.SwIfIndex = idx
		c.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:      idx,
			SupSwIfIndex:   uint32(req.SwIfIndex),
			Type:           interface_types.IF_API_TYPE_SUB,
			InterfaceName:  "subif",
			SubOuterVlanID: uint16(req.VlanID),
		}
	case *gre.GreTunnelAddDelReply:
		req, ok := r.req.(*gre.GreTunnelAddDel)
		if !ok {
			return nil
		}
		if !req.IsAdd {
			delete(c.links, req.Tunnel.SwIfIndex)
			return nil
		}
		idx := c.nextCreateIdx
		reply.SwIfIndex = idx
		c.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    "gre0",
			InterfaceDevType: vppDevClassGRE,
		}
	case *ipip.IpipAddTunnelReply:
		idx := c.nextCreateIdx
		reply.SwIfIndex = idx
		c.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    "ipip0",
			InterfaceDevType: vppDevClassIPIP,
		}
	case *ipip.IpipDelTunnelReply:
		if req, ok := r.req.(*ipip.IpipDelTunnel); ok {
			delete(c.links, req.SwIfIndex)
		}
	case *vlib.AddNodeNextReply:
		reply.NextIndex = 1
	case *vxlan.VxlanAddDelTunnelV3Reply:
		req, ok := r.req.(*vxlan.VxlanAddDelTunnelV3)
		if !ok {
			return nil
		}
		if !req.IsAdd {
			delete(c.links, interface_types.InterfaceIndex(req.Instance))
			return nil
		}
		idx := c.nextCreateIdx
		reply.SwIfIndex = idx
		c.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    "vxlan0",
			InterfaceDevType: vppDevClassVxlan,
		}
	case *wireguard.WireguardInterfaceCreateReply:
		idx := c.nextCreateIdx
		reply.SwIfIndex = idx
		c.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    "wg0",
			InterfaceDevType: vppDevClassWireguard,
		}
	case *wireguard.WireguardInterfaceDeleteReply:
		if req, ok := r.req.(*wireguard.WireguardInterfaceDelete); ok {
			delete(c.links, req.SwIfIndex)
		}
	case *bond.BondCreate2Reply:
		idx := c.nextCreateIdx
		reply.SwIfIndex = idx
		c.links[idx] = interfaces.SwInterfaceDetails{
			SwIfIndex:        idx,
			SupSwIfIndex:     uint32(idx),
			InterfaceName:    "BondEthernet0",
			InterfaceDevType: iface.TypeBond,
		}
	case *bond.BondDeleteReply:
		if req, ok := r.req.(*bond.BondDelete); ok {
			delete(c.links, req.SwIfIndex)
		}
	case *interfaces.SwInterfaceTagAddDelReply:
		req, ok := r.req.(*interfaces.SwInterfaceTagAddDel)
		if !ok {
			return nil
		}
		if d, exists := c.links[req.SwIfIndex]; exists {
			if req.IsAdd {
				d.Tag = req.Tag
			} else {
				d.Tag = ""
			}
			c.links[req.SwIfIndex] = d
		}
	case *interfaces.DeleteSubifReply:
		req, ok := r.req.(*interfaces.DeleteSubif)
		if !ok {
			return nil
		}
		c.deleteSubCalls++
		d, exists := c.links[req.SwIfIndex]
		if !exists || d.Type != interface_types.IF_API_TYPE_SUB {
			return api.INVALID_SUB_SW_IF_INDEX
		}
		delete(c.links, req.SwIfIndex)
	case *interfaces.DeleteLoopbackReply:
		if req, ok := r.req.(*interfaces.DeleteLoopback); ok {
			delete(c.links, req.SwIfIndex)
		}
	}
	return nil
}

// newIsolatedLinkHoldBackend builds a vppBackendImpl wired to a fresh
// vppcomp.LinkHold and linkHoldTestChannel with raiseInterfaceLink registered.
func newIsolatedLinkHoldBackend(t *testing.T) (*vppBackendImpl, *vppcomp.LinkHold, *linkHoldTestChannel, vppcomp.LinkOwner) {
	t.Helper()
	hold := vppcomp.NewLinkHold()
	owner, err := hold.RegisterLinkRaiser(ifaceLinkOwnerName, raiseInterfaceLink)
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}
	ch := newLinkHoldTestChannel()
	b := newVPPBackend()
	b.ch = ch
	b.hold = hold
	b.linkOwner = owner
	b.names.Add(lhTestEth0, 5, lhTestEth0)
	b.names.Add(lhTestEth1, 6, lhTestEth1)
	return b, hold, ch, owner
}

// withRaiseConnectors overrides resolveRaiseConnector for the duration of t.
func withRaiseConnectors(t *testing.T, fn func(*vppcomp.Connector) vppConnector) {
	t.Helper()
	prev := resolveRaiseConnector
	resolveRaiseConnector = fn
	t.Cleanup(func() { resolveRaiseConnector = prev })
}

func decodeStateEvents(t *testing.T, bus *recordingBus, eventType string) []stateEventPayload {
	t.Helper()
	var out []stateEventPayload
	for i := range bus.len() {
		ev := bus.at(i)
		if ev.Namespace != ifaceevents.Namespace {
			continue
		}
		if ev.Type != eventType {
			continue
		}
		var payload stateEventPayload
		if err := json.Unmarshal([]byte(ev.Payload), &payload); err != nil {
			t.Fatalf("unmarshal %s payload %q: %v", eventType, ev.Payload, err)
		}
		out = append(out, payload)
	}
	return out
}

// silentGoVPPAdapter implements adapter.VppAPI and drops every sent message
// without invoking the reply callback, so a real GoVPP api.Channel genuinely
// hits core.ErrReplyTimeout when its reply timer expires.
type silentGoVPPAdapter struct {
	mu     sync.Mutex
	nextID uint16
	ids    map[string]uint16
}

var _ adapter.VppAPI = (*silentGoVPPAdapter)(nil)

func (a *silentGoVPPAdapter) Connect() error                     { return nil }
func (a *silentGoVPPAdapter) Disconnect() error                  { return nil }
func (a *silentGoVPPAdapter) WaitReady() error                   { return nil }
func (a *silentGoVPPAdapter) SetMsgCallback(adapter.MsgCallback) {}

func (a *silentGoVPPAdapter) GetMsgID(msgName, msgCrc string) (uint16, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ids == nil {
		a.ids = make(map[string]uint16)
	}
	key := msgName + "_" + msgCrc
	if id, ok := a.ids[key]; ok {
		return id, nil
	}
	a.nextID++
	a.ids[key] = a.nextID
	return a.nextID, nil
}

func (a *silentGoVPPAdapter) SendMsg(_ uint32, _ []byte) error { return nil }

// realGoVPPTimeoutConnector wraps a live GoVPP *core.Connection over
// silentGoVPPAdapter and configures a short reply timeout on every opened
// channel so ReceiveReply returns a real GoVPP core.ErrReplyTimeout.
type realGoVPPTimeoutConnector struct {
	conn    *core.Connection
	timeout time.Duration
}

var _ vppConnector = (*realGoVPPTimeoutConnector)(nil)

func (c *realGoVPPTimeoutConnector) IsConnected() bool { return true }

func (c *realGoVPPTimeoutConnector) ConnectionGeneration() (uint64, error) { return 1, nil }

func (c *realGoVPPTimeoutConnector) NewChannel() (api.Channel, error) {
	ch, err := c.conn.NewAPIChannel()
	if err != nil {
		return nil, err
	}
	ch.SetReplyTimeout(c.timeout)
	return ch, nil
}

// VALIDATES: AC-1, AC-11, AC-17 -- SetAdminUp holds unfiltered links without
// sending sw_interface_set_flags, SetAdminDown cancels the wait, CreateVLAN
// records its parent relationship and waits, and an MTU busy-port bounce never
// bypasses the hold for an unfiltered link.
// PREVENTS: VPP interfaces going admin up before firewall ACLs are bound, a
// downed link coming back up on the next firewall apply, or SetMTU bypassing
// the link hold.
func TestSetAdminUpWaitsForTheFilter(t *testing.T) {
	b, hold, ch, owner := newIsolatedLinkHoldBackend(t)
	hold.SetDesiredHold(true)

	// Unfiltered link: SetAdminUp returns nil and sends zero SwInterfaceSetFlags.
	if err := b.SetAdminUp(lhTestEth0); err != nil {
		t.Fatalf("SetAdminUp(%s): %v", lhTestEth0, err)
	}
	if ch.setFlagsCount() != 0 {
		t.Fatalf("SwInterfaceSetFlags count = %d while held, want 0", ch.setFlagsCount())
	}
	if !b.HasWaitingLinks() {
		t.Fatal("HasWaitingLinks = false after held SetAdminUp, want true")
	}
	waiting := hold.WaitingLinks(false)
	if len(waiting) != 1 || waiting[0].SwIfIndex != 5 || waiting[0].Name != lhTestEth0 || waiting[0].Owner != owner {
		t.Fatalf("WaitingLinks = %+v, want single entry for eth0 (5)", waiting)
	}

	// SetAdminDown cancels the wait and sends admin-down.
	if err := b.SetAdminDown(lhTestEth0); err != nil {
		t.Fatalf("SetAdminDown(%s): %v", lhTestEth0, err)
	}
	if b.HasWaitingLinks() {
		t.Fatal("HasWaitingLinks = true after SetAdminDown, want false")
	}
	ticket := hold.TakeTicket()
	hold.MarkFiltered(ticket, []uint32{5}, false)
	conn := vppcomp.NewConnector("/tmp/unused-cancel.sock")
	fake := &fakeVPP{connected: true, generation: 1}
	withRaiseConnectors(t, func(*vppcomp.Connector) vppConnector { return fake })
	report := hold.ReleaseWaiting(conn, true)
	if len(report.Raised) != 0 || fake.received() != 0 {
		t.Fatalf("canceled link was raised: report=%+v received=%d", report, fake.received())
	}

	// CreateVLAN while hold is on: records parent and waits with no SetFlags.
	ch.nextCreateIdx = 12
	beforeFlags := ch.setFlagsCount()
	if err := b.CreateVLAN(iface.VLANSpec{Parent: lhTestEth0, VLANID: 100}); err != nil {
		t.Fatalf("CreateVLAN: %v", err)
	}
	if ch.setFlagsCount() != beforeFlags {
		t.Fatalf("CreateVLAN sent SwInterfaceSetFlags while hold was on")
	}
	waiting = hold.WaitingLinks(false)
	if len(waiting) != 1 || waiting[0].SwIfIndex != 12 || !waiting[0].HasParent || waiting[0].ParentSwIfIndex != 5 {
		t.Fatalf("VLAN WaitingLinks = %+v, want sw_if_index 12 with parent 5", waiting)
	}

	// MTU busy-port bounce MUST NOT bypass the hold for an unfiltered link.
	ch.setAdminUp(6)
	ch.hwMTUErr = api.BUSY
	beforeFlags = ch.setFlagsCount()
	// First HwInterfaceSetMtu returns BUSY, retry sets link down, retries MTU
	// (still BUSY), then requests admin-up via requestAdminUpLocked (held!).
	_ = b.SetMTU(lhTestEth1, 9000)
	ch.mu.Lock()
	flagsSince := append([]interfaces.SwInterfaceSetFlags(nil), ch.setFlagsCalls[beforeFlags:]...)
	ch.mu.Unlock()
	for _, call := range flagsSince {
		if call.SwIfIndex == 6 && call.Flags&interface_types.IF_STATUS_API_FLAG_ADMIN_UP != 0 {
			t.Fatalf("SetMTU bypassed LinkHold and sent ADMIN_UP for unfiltered link 6: %+v", flagsSince)
		}
	}
	if !hold.ShouldWait(6) {
		t.Fatal("link 6 should still wait in LinkHold")
	}

	// When hold is off, SetAdminUp sends SwInterfaceSetFlags immediately.
	hold.SetDesiredHold(false)
	beforeFlags = ch.setFlagsCount()
	if err := b.SetAdminUp(lhTestEth0); err != nil {
		t.Fatalf("SetAdminUp with hold off: %v", err)
	}
	if ch.setFlagsCount() != beforeFlags+1 {
		t.Fatalf("SetAdminUp with hold off sent %d SetFlags, want 1", ch.setFlagsCount()-beforeFlags)
	}
}

// VALIDATES: AC-11, AC-18 -- every interface creation path (dummy, VLAN, GRE,
// IPIP, VXLAN, WireGuard, bond) invalidates a reused sw_if_index mark in
// LinkHold; IPIP, GRE, and WireGuard bind the deny ACL before returning and
// delete the tunnel on bind failure; DeleteInterface notifies OnDeleted for
// the interface and its sub-interfaces.
// PREVENTS: a reused sw_if_index inheriting an old interface's filtered mark
// or a new tunnel forwarding packets before its deny ACL is installed.
func TestEveryCreateDropsTheMark(t *testing.T) {
	type createCase struct {
		name         string
		idx          interface_types.InterfaceIndex
		needsDenyACL bool
		create       func(b *vppBackendImpl) error
		ifaceName    string
	}
	var wgKey iface.WireguardKey
	wgKey[0] = 1

	cases := []createCase{
		{
			name:      "dummy",
			idx:       20,
			ifaceName: lhTestSubKey,
			create:    func(b *vppBackendImpl) error { return b.CreateDummy(lhTestSubKey) },
		},
		{
			name:      "vlan",
			idx:       21,
			ifaceName: lhTestVLAN,
			create:    func(b *vppBackendImpl) error { return b.CreateVLAN(iface.VLANSpec{Parent: lhTestEth0, VLANID: 100}) },
		},
		{
			name:         "gre",
			idx:          22,
			needsDenyACL: true,
			ifaceName:    "gre0",
			create: func(b *vppBackendImpl) error {
				return b.CreateTunnel(iface.TunnelSpec{
					Name:          "gre0",
					Kind:          iface.TunnelKindGRE,
					LocalAddress:  lhTestSrcIP,
					RemoteAddress: lhTestDstIP,
				})
			},
		},
		{
			name:         "ipip",
			idx:          23,
			needsDenyACL: true,
			ifaceName:    "ipip0",
			create: func(b *vppBackendImpl) error {
				return b.CreateTunnel(iface.TunnelSpec{
					Name:          "ipip0",
					Kind:          iface.TunnelKindIPIP,
					LocalAddress:  lhTestSrcIP,
					RemoteAddress: lhTestDstIP,
				})
			},
		},
		{
			name:      "vxlan",
			idx:       24,
			ifaceName: "vxlan0",
			create: func(b *vppBackendImpl) error {
				return b.CreateTunnel(iface.TunnelSpec{
					Name:          "vxlan0",
					Kind:          iface.TunnelKindVxlan,
					LocalAddress:  lhTestSrcIP,
					RemoteAddress: lhTestDstIP,
					VNI:           100,
					VNISet:        true,
				})
			},
		},
		{
			name:         "wireguard",
			idx:          25,
			needsDenyACL: true,
			ifaceName:    "wg0",
			create: func(b *vppBackendImpl) error {
				return b.ConfigureWireguardDevice(iface.WireguardSpec{
					Name:          "wg0",
					PrivateKey:    wgKey,
					ListenPort:    51820,
					ListenPortSet: true,
					SourceAddress: netip.MustParseAddr(lhTestSrcIP),
				})
			},
		},
		{
			name:      "bond",
			idx:       26,
			ifaceName: "bond0",
			create: func(b *vppBackendImpl) error {
				return b.CreateBond(iface.BondSpec{
					Name: "bond0",
					Mode: iface.BondMode8023AD,
				})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, hold, ch, _ := newIsolatedLinkHoldBackend(t)
			hold.SetDesiredHold(true)
			var bound []uint32
			b.bindDenyACLFn = func(swIfIndex uint32) error {
				bound = append(bound, swIfIndex)
				return nil
			}

			// Pre-mark the index that VPP is about to reuse.
			ticket := hold.TakeTicket()
			hold.MarkFiltered(ticket, []uint32{uint32(tc.idx)}, false)
			if hold.ShouldWait(uint32(tc.idx)) {
				t.Fatalf("index %d should be marked filtered before create", tc.idx)
			}

			ch.nextCreateIdx = tc.idx
			if err := tc.create(b); err != nil {
				t.Fatalf("create %s: %v", tc.name, err)
			}
			if !hold.ShouldWait(uint32(tc.idx)) {
				t.Fatalf("create %s did not drop filtered mark on reused index %d", tc.name, tc.idx)
			}
			if tc.needsDenyACL {
				if len(bound) != 1 || bound[0] != uint32(tc.idx) {
					t.Fatalf("create %s bound deny ACL on %v, want [%d]", tc.name, bound, tc.idx)
				}
				if err := b.SetAdminUp(tc.ifaceName); err != nil {
					t.Fatalf("SetAdminUp(%s): %v", tc.ifaceName, err)
				}
				waiting := hold.WaitingLinks(false)
				if len(waiting) != 1 || !waiting[0].NeedsDenyACL {
					t.Fatalf("WaitingLinks for %s = %+v, want NeedsDenyACL=true", tc.name, waiting)
				}
			} else if len(bound) != 0 {
				t.Fatalf("create %s unexpectedly bound deny ACL on %v", tc.name, bound)
			}
		})
	}

	t.Run("deny-acl bind failure deletes created tunnel", func(t *testing.T) {
		b, hold, ch, _ := newIsolatedLinkHoldBackend(t)
		hold.SetDesiredHold(true)
		bindErr := errors.New("acl_plugin unavailable")
		b.bindDenyACLFn = func(uint32) error { return bindErr }
		ch.nextCreateIdx = 30
		err := b.CreateTunnel(iface.TunnelSpec{
			Name:          "ipip-fail",
			Kind:          iface.TunnelKindIPIP,
			LocalAddress:  lhTestSrcIP,
			RemoteAddress: lhTestDstIP,
		})
		if !errors.Is(err, bindErr) {
			t.Fatalf("CreateTunnel err = %v, want %v", err, bindErr)
		}
		ch.mu.Lock()
		_, stillPresent := ch.links[30]
		ch.mu.Unlock()
		if stillPresent {
			t.Fatal("failed deny-ACL bind left created tunnel in VPP")
		}
	})

	t.Run("delete invalidates parent and sub-interface marks", func(t *testing.T) {
		b, hold, ch, _ := newIsolatedLinkHoldBackend(t)
		hold.SetDesiredHold(true)
		ch.nextCreateIdx = 40
		if err := b.CreateDummy(lhTestSubKey); err != nil {
			t.Fatalf("CreateDummy: %v", err)
		}
		ch.nextCreateIdx = 41
		if err := b.CreateVLAN(iface.VLANSpec{Parent: lhTestSubKey, VLANID: 10}); err != nil {
			t.Fatalf("CreateVLAN: %v", err)
		}
		ticket := hold.TakeTicket()
		hold.MarkFiltered(ticket, []uint32{40, 41}, false)
		if hold.ShouldWait(40) || hold.ShouldWait(41) {
			t.Fatal("expected parent 40 and VLAN 41 to be marked before delete")
		}
		if err := b.DeleteInterface(lhTestSubKey); err != nil {
			t.Fatalf("DeleteInterface: %v", err)
		}
		if !hold.ShouldWait(40) || !hold.ShouldWait(41) {
			t.Fatal("DeleteInterface did not drop marks for parent 40 and VLAN 41")
		}
	})
}

// VALIDATES: AC-9 -- raiseInterfaceLink uses the *vppcomp.Connector passed at
// release time (the connection of the moment), never the creation connection,
// and returns RaiseNotConnected when conn is nil.
// PREVENTS: a waiting link failing to come up after manager replacement on an
// external VPP because its raiser held a dead creation channel.
func TestRaiseUsesTheConnectionOfTheMoment(t *testing.T) {
	hold := vppcomp.NewLinkHold()
	owner, err := hold.RegisterLinkRaiser(ifaceLinkOwnerName, raiseInterfaceLink)
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}
	hold.SetDesiredHold(true)

	vpp1 := &fakeVPP{
		connected:  true,
		generation: 1,
		links: map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{
			5: {SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: lhTestEth0},
		},
	}
	vpp2 := &fakeVPP{
		connected:  true,
		generation: 2,
		links: map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{
			5: {SwIfIndex: 5, SupSwIfIndex: 5, InterfaceName: lhTestEth0},
		},
	}
	conn1 := vppcomp.NewConnector("/tmp/vpp-conn1.sock")
	conn2 := vppcomp.NewConnector("/tmp/vpp-conn2.sock")
	t.Cleanup(withConnector(vpp1))
	withRaiseConnectors(t, func(c *vppcomp.Connector) vppConnector {
		if c == conn1 {
			return vpp1
		}
		if c == conn2 {
			return vpp2
		}
		return nil
	})

	b := newVPPBackend()
	b.hold = hold
	b.linkOwner = owner
	if err := b.SetAdminUp(lhTestEth0); err != nil {
		t.Fatalf("SetAdminUp on conn1: %v", err)
	}
	sentOn1 := vpp1.received()

	ticket := hold.TakeTicket()
	hold.MarkFiltered(ticket, []uint32{5}, false)

	// Nil connection returns RaiseNotConnected and keeps the link waiting.
	nilReport := hold.ReleaseWaiting(nil, true)
	if len(nilReport.Failures) != 1 || nilReport.Failures[0].Result.Outcome != vppcomp.RaiseNotConnected {
		t.Fatalf("ReleaseWaiting(nil) = %+v, want RaiseNotConnected", nilReport)
	}
	if !errors.Is(nilReport.Failures[0].Result.Err, iface.ErrBackendNotConnected) {
		t.Fatalf("nil conn err = %v, want iface.ErrBackendNotConnected", nilReport.Failures[0].Result.Err)
	}

	// Releasing on conn2 sends SwInterfaceSetFlags on vpp2 and nothing on vpp1.
	report := hold.ReleaseWaiting(conn2, true)
	if len(report.Raised) != 1 || report.Raised[0].SwIfIndex != 5 || len(report.Failures) != 0 {
		t.Fatalf("ReleaseWaiting(conn2) = %+v, want Raised=[5] and 0 failures", report)
	}
	if vpp1.received() != sentOn1 {
		t.Fatalf("vpp1 received extra requests %v, want none", vpp1.receivedKinds(sentOn1))
	}
	if kinds := vpp2.receivedKinds(0); len(kinds) != 1 || kinds[0] != "sw_interface_set_flags" {
		t.Fatalf("vpp2 received %v, want [sw_interface_set_flags]", kinds)
	}
}

// VALIDATES: AC-20, AC-21 -- a real GoVPP channel timing out during raise
// flows through channelSet.explain into RaiseNoAnswer + iface.ErrBackendTimeout
// + core.ErrReplyTimeout and increments BackendTimeouts; a VPP refusal yields
// RaiseRefused; a broken connection yields RaiseNotConnected; and
// ReleaseWaitingLinksWhenHoldOff maps RaiseNoAnswer to iface.ErrBackendTimeout.
// PREVENTS: an unanswered raise being mistaken for a refusal (emitting false
// interface/down and skipping the 30 s retry) or a refusal being retried.
func TestUnansweredRaiseIsAMissingAnswer(t *testing.T) {
	t.Run("real GoVPP reply timeout produces RaiseNoAnswer", func(t *testing.T) {
		govppConn, err := core.Connect(&silentGoVPPAdapter{})
		if err != nil {
			t.Fatalf("core.Connect(silentGoVPPAdapter): %v", err)
		}
		t.Cleanup(govppConn.Disconnect)

		timeoutConn := &realGoVPPTimeoutConnector{conn: govppConn, timeout: 25 * time.Millisecond}
		connToken := vppcomp.NewConnector("/tmp/vpp-timeout.sock")
		withRaiseConnectors(t, func(c *vppcomp.Connector) vppConnector {
			if c == connToken {
				return timeoutConn
			}
			return nil
		})

		hold := vppcomp.NewLinkHold()
		owner, err := hold.RegisterLinkRaiser(ifaceLinkOwnerName, raiseInterfaceLink)
		if err != nil {
			t.Fatalf("RegisterLinkRaiser: %v", err)
		}
		hold.SetDesiredHold(true)
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: lhTestEth0, Owner: owner})
		ticket := hold.TakeTicket()
		hold.MarkFiltered(ticket, []uint32{5}, false)

		before := iface.BackendTimeouts()
		report := hold.ReleaseWaiting(connToken, true)
		if len(report.Failures) != 1 {
			t.Fatalf("failures = %+v, want 1", report.Failures)
		}
		res := report.Failures[0].Result
		if res.Outcome != vppcomp.RaiseNoAnswer {
			t.Fatalf("outcome = %v, want RaiseNoAnswer", res.Outcome)
		}
		if !errors.Is(res.Err, iface.ErrBackendTimeout) {
			t.Errorf("err = %v, want iface.ErrBackendTimeout", res.Err)
		}
		if !errors.Is(res.Err, core.ErrReplyTimeout) {
			t.Errorf("err = %v, want core.ErrReplyTimeout", res.Err)
		}
		if got := iface.BackendTimeouts() - before; got != 1 {
			t.Errorf("BackendTimeouts incremented by %d, want 1", got)
		}
		if !hold.HasPendingWaitingLinks(false) {
			t.Error("unanswered raise must keep link waiting without terminal-down")
		}
		if w := hold.WaitingLinks(false); len(w) != 1 || w[0].SwIfIndex != 5 {
			t.Errorf("WaitingLinks after unanswered raise = %+v, want link 5", w)
		}
	})

	t.Run("VPP refusal stays RaiseRefused and disconnect stays RaiseNotConnected", func(t *testing.T) {
		vppRefuse := &fakeVPP{connected: true, generation: 1}
		vppRefuse.setFailure(func(api.Message) error { return api.INVALID_SW_IF_INDEX })
		vppDown := &fakeVPP{connected: false, generation: 2}
		connRefuse := vppcomp.NewConnector("/tmp/vpp-refuse.sock")
		connDown := vppcomp.NewConnector("/tmp/vpp-down.sock")
		withRaiseConnectors(t, func(c *vppcomp.Connector) vppConnector {
			if c == connRefuse {
				return vppRefuse
			}
			if c == connDown {
				return vppDown
			}
			return nil
		})

		before := iface.BackendTimeouts()
		refused := raiseInterfaceLink(connRefuse, vppcomp.WaitingLink{SwIfIndex: 5, Name: lhTestEth0})
		if refused.Outcome != vppcomp.RaiseRefused {
			t.Fatalf("refused outcome = %v, want RaiseRefused", refused.Outcome)
		}
		if !errors.Is(refused.Err, api.INVALID_SW_IF_INDEX) {
			t.Errorf("refused err = %v, want api.INVALID_SW_IF_INDEX", refused.Err)
		}
		notConn := raiseInterfaceLink(connDown, vppcomp.WaitingLink{SwIfIndex: 5, Name: lhTestEth0})
		if notConn.Outcome != vppcomp.RaiseNotConnected {
			t.Fatalf("disconnected outcome = %v, want RaiseNotConnected", notConn.Outcome)
		}
		if !errors.Is(notConn.Err, iface.ErrBackendNotConnected) {
			t.Errorf("disconnected err = %v, want iface.ErrBackendNotConnected", notConn.Err)
		}
		if got := iface.BackendTimeouts() - before; got != 0 {
			t.Errorf("refusal and disconnect counted %d timeouts, want 0", got)
		}
	})

	t.Run("ReleaseWaitingLinksWhenHoldOff turns RaiseNoAnswer into ErrBackendTimeout", func(t *testing.T) {
		b, hold, _, _ := newIsolatedLinkHoldBackend(t)
		hold.SetDesiredHold(true)
		if err := b.SetAdminUp(lhTestEth0); err != nil {
			t.Fatalf("SetAdminUp: %v", err)
		}
		vppSilent := &fakeVPP{connected: true, generation: 1}
		vppSilent.setFailure(silence(everyMessage))
		connToken := vppcomp.NewConnector("/tmp/vpp-holdoff-timeout.sock")
		withRaiseConnectors(t, func(c *vppcomp.Connector) vppConnector {
			if c == connToken {
				return vppSilent
			}
			return nil
		})
		b.releaseConnFn = func() *vppcomp.Connector { return connToken }

		// Hold still on: no-op.
		if err := b.ReleaseWaitingLinksWhenHoldOff(); err != nil {
			t.Fatalf("ReleaseWaitingLinksWhenHoldOff with hold on = %v, want nil", err)
		}

		// Hold off: returns iface.ErrBackendTimeout.
		hold.SetDesiredHold(false)
		err := b.ReleaseWaitingLinksWhenHoldOff()
		if !errors.Is(err, iface.ErrBackendTimeout) {
			t.Fatalf("ReleaseWaitingLinksWhenHoldOff = %v, want iface.ErrBackendTimeout", err)
		}
	})
}

// VALIDATES: AC-20 -- the VPP interface monitor publishes no interface/down
// while a link is freshly created under the hold, waits for its rules, meets
// repeated unanswered passes/raises or socket breaks, or belongs to an open
// commit; a link that was already up still publishes interface/down.
// PREVENTS: premature route withdrawal (OSPF/IS-IS/LDP) during boot, restart,
// or 30 s retry recovery.
func TestMonitorIsSilentForAWaitingLink(t *testing.T) {
	b, hold, ch, owner := newIsolatedLinkHoldBackend(t)
	hold.SetDesiredHold(true)
	// eth1 (6) is already up with carrier before monitor starts.
	ch.setLinkUp(6)

	bus := &recordingBus{}
	if err := b.StartMonitor(bus); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	t.Cleanup(b.StopMonitor)

	// 1. Creation event (Flags=0) arriving before SetAdminUp is suppressed.
	ch.nextCreateIdx = 15
	if err := b.CreateDummy(lhTestSubKey); err != nil {
		t.Fatalf("CreateDummy: %v", err)
	}
	dumps := ch.swDumpCount()
	b.mon.handleEvent(&interfaces.SwInterfaceEvent{SwIfIndex: 15, Flags: 0})
	ch.waitForSwDumps(t, dumps+1)

	// 2. After SetAdminUp holds the link, Flags=0 remains suppressed.
	if err := b.SetAdminUp(lhTestSubKey); err != nil {
		t.Fatalf("SetAdminUp: %v", err)
	}
	dumps = ch.swDumpCount()
	b.mon.handleEvent(&interfaces.SwInterfaceEvent{SwIfIndex: 15, Flags: 0})
	ch.waitForSwDumps(t, dumps+1)

	// 3. Repeated unanswered raises and socket breaks keep monitor silent.
	vppSilent := &fakeVPP{connected: true, generation: 1}
	vppSilent.setFailure(silence(everyMessage))
	connSilent := vppcomp.NewConnector("/tmp/vpp-mon-silent.sock")
	connGone := vppcomp.NewConnector("/tmp/vpp-mon-gone.sock")
	vppGone := &fakeVPP{connected: false, generation: 2}
	withRaiseConnectors(t, func(c *vppcomp.Connector) vppConnector {
		if c == connSilent {
			return vppSilent
		}
		if c == connGone {
			return vppGone
		}
		return nil
	})
	ticket := hold.TakeTicket()
	hold.MarkFiltered(ticket, []uint32{15}, false)
	for range 3 {
		_ = hold.ReleaseWaiting(connSilent, true)
		dumps = ch.swDumpCount()
		b.mon.handleEvent(&interfaces.SwInterfaceEvent{SwIfIndex: 15, Flags: 0})
		ch.waitForSwDumps(t, dumps+1)
	}
	_ = hold.ReleaseWaiting(connGone, true)
	dumps = ch.swDumpCount()
	b.mon.handleEvent(&interfaces.SwInterfaceEvent{SwIfIndex: 15, Flags: 0})
	ch.waitForSwDumps(t, dumps+1)

	// Verify zero interface/down events were emitted for link 15 across
	// creation, waiting, repeated unanswered raises, and broken socket.
	if downs := decodeStateEvents(t, bus, ifaceevents.EventDown); len(downs) != 0 {
		t.Fatalf("unexpected interface/down for waiting link 15 before refusal: %+v (owner=%d)", downs, owner)
	}

	// 4. Open-commit link (16) stays silent even when another owner's rules are refused.
	b.BeginOpenCommit()
	ch.nextCreateIdx = 16
	if err := b.CreateDummy("lo-commit"); err != nil {
		t.Fatalf("CreateDummy(lo-commit): %v", err)
	}
	if err := b.SetAdminUp("lo-commit"); err != nil {
		t.Fatalf("SetAdminUp(lo-commit): %v", err)
	}
	hold.NotifyRulesRefused()
	dumps = ch.swDumpCount()
	b.mon.handleEvent(&interfaces.SwInterfaceEvent{SwIfIndex: 16, Flags: 0})
	ch.waitForSwDumps(t, dumps+1)
	b.EndOpenCommit()

	// Open-commit link 16 MUST have zero interface/down events.
	downs := decodeStateEvents(t, bus, ifaceevents.EventDown)
	for _, ev := range downs {
		if ev.Index == 16 {
			t.Fatalf("unexpected interface/down for open-commit link %+v (owner=%d)", ev, owner)
		}
	}

	// 5. Contrast: eth1 (index 6), which was up, publishes interface/down when its link drops.
	ch.clearLinkUp(6)
	dumps = ch.swDumpCount()
	b.mon.handleEvent(&interfaces.SwInterfaceEvent{SwIfIndex: 6, Flags: 0})
	ch.waitForSwDumps(t, dumps+1)
	downs = decodeStateEvents(t, bus, ifaceevents.EventDown)
	foundEth1 := false
	for _, ev := range downs {
		if ev.Index == 6 && ev.Name == lhTestEth1 {
			foundEth1 = true
		}
	}
	if !foundEth1 {
		t.Fatalf("downs after eth1 went down = %+v, want event for eth1 (6)", downs)
	}
}

// VALIDATES: AC-20 -- LinkHold terminal-down notifications publish exactly one
// interface/down for a rules refusal (including repeated refusals and a refusal
// following unanswered passes) and for a refused raise (plus its dependent
// VLAN), ignore other owners, and emit interface/up when the link later comes
// up.
// PREVENTS: a link left permanently down after refusal staying silent forever,
// or duplicate interface/down floods on repeated refusals.
func TestLinkLeftDownIsPublishedDown(t *testing.T) {
	t.Run("rules refused emits down once then up on recovery", func(t *testing.T) {
		b, hold, ch, _ := newIsolatedLinkHoldBackend(t)
		hold.SetDesiredHold(true)
		bus := &recordingBus{}
		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		if err := b.SetAdminUp(lhTestEth0); err != nil {
			t.Fatalf("SetAdminUp: %v", err)
		}
		// Unanswered pass first: still zero down events.
		vppSilent := &fakeVPP{connected: true, generation: 1}
		vppSilent.setFailure(silence(everyMessage))
		connSilent := vppcomp.NewConnector("/tmp/vpp-refusal-silent.sock")
		withRaiseConnectors(t, func(*vppcomp.Connector) vppConnector { return vppSilent })
		ticket := hold.TakeTicket()
		hold.MarkFiltered(ticket, []uint32{5}, false)
		_ = hold.ReleaseWaiting(connSilent, true)
		if got := decodeStateEvents(t, bus, ifaceevents.EventDown); len(got) != 0 {
			t.Fatalf("downs after unanswered raise = %+v, want 0", got)
		}

		// Two consecutive rules refusals emit interface/down exactly once.
		hold.NotifyRulesRefused()
		hold.NotifyRulesRefused()
		downs := decodeStateEvents(t, bus, ifaceevents.EventDown)
		if len(downs) != 1 || downs[0].Index != 5 || downs[0].Name != lhTestEth0 {
			t.Fatalf("downs after repeated NotifyRulesRefused = %+v, want 1 for eth0 (5)", downs)
		}

		// Later pass raises link with working link in VPP -> emits interface/up.
		ch.setLinkUp(5)
		dumps := ch.swDumpCount()
		b.mon.handleEvent(&interfaces.SwInterfaceEvent{
			SwIfIndex: 5,
			Flags:     interface_types.IF_STATUS_API_FLAG_ADMIN_UP | interface_types.IF_STATUS_API_FLAG_LINK_UP,
		})
		ch.waitForSwDumps(t, dumps+1)
		ups := decodeStateEvents(t, bus, ifaceevents.EventUp)
		if len(ups) != 1 || ups[0].Index != 5 || ups[0].Name != lhTestEth0 {
			t.Fatalf("ups after recovery = %+v, want 1 for eth0 (5)", ups)
		}
	})

	t.Run("refused raise publishes down once for parent and VLAN and ignores other owners", func(t *testing.T) {
		b, hold, ch, _ := newIsolatedLinkHoldBackend(t)
		otherOwner, err := hold.RegisterLinkRaiser("pppoe-test", func(*vppcomp.Connector, vppcomp.WaitingLink) vppcomp.RaiseResult {
			return vppcomp.RaiseResult{Outcome: vppcomp.RaiseRefused, Err: errors.New("session refused")}
		})
		if err != nil {
			t.Fatalf("RegisterLinkRaiser(pppoe-test): %v", err)
		}
		hold.SetDesiredHold(true)
		bus := &recordingBus{}
		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		if err := b.SetAdminUp(lhTestEth0); err != nil {
			t.Fatalf("SetAdminUp(eth0): %v", err)
		}
		ch.nextCreateIdx = 12
		if err := b.CreateVLAN(iface.VLANSpec{Parent: lhTestEth0, VLANID: 100}); err != nil {
			t.Fatalf("CreateVLAN: %v", err)
		}
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 99, Name: "pppoe0", Owner: otherOwner, OutsideCommit: true})

		ticket := hold.TakeTicket()
		hold.MarkFiltered(ticket, []uint32{5, 12, 99}, false)

		vppRefuse := &fakeVPP{connected: true, generation: 1}
		vppRefuse.setFailure(func(api.Message) error { return api.INVALID_SW_IF_INDEX })
		connRefuse := vppcomp.NewConnector("/tmp/vpp-raise-refuse.sock")
		withRaiseConnectors(t, func(*vppcomp.Connector) vppConnector { return vppRefuse })

		// Run ReleaseWaiting twice: each link must publish down once, and pppoe0 never.
		_ = hold.ReleaseWaiting(connRefuse, true)
		_ = hold.ReleaseWaiting(connRefuse, true)

		downs := decodeStateEvents(t, bus, ifaceevents.EventDown)
		if len(downs) != 2 {
			t.Fatalf("downs = %+v, want 2 (eth0 and eth0.100, excluding pppoe0)", downs)
		}
		if downs[0].Index != 5 || downs[1].Index != 12 {
			t.Fatalf("down indexes = [%d, %d], want [5, 12]", downs[0].Index, downs[1].Index)
		}
	})
}

// VALIDATES: AC-9 -- when a monitor starts after a link waited and went admin
// up while no monitor was listening (before first StartMonitor or across
// StopMonitor / manager replacement), StartMonitor reads live VPP admin state
// and publishes interface/up for the raised link only.
// PREVENTS: lost interface/up events across a manager replacement on an
// external VPP.
func TestMonitorThatStartsReadsTheWaitingLinks(t *testing.T) {
	t.Run("link raised before monitor starts emits interface/up", func(t *testing.T) {
		b, hold, ch, _ := newIsolatedLinkHoldBackend(t)
		hold.SetDesiredHold(true)

		// Hold both eth0 (5) and eth1 (6) before StartMonitor.
		if err := b.SetAdminUp(lhTestEth0); err != nil {
			t.Fatalf("SetAdminUp(eth0): %v", err)
		}
		if err := b.SetAdminUp(lhTestEth1); err != nil {
			t.Fatalf("SetAdminUp(eth1): %v", err)
		}

		// Raise only eth0 while no monitor is running.
		vppLive := &fakeVPP{connected: true, generation: 1}
		connLive := vppcomp.NewConnector("/tmp/vpp-catchup.sock")
		withRaiseConnectors(t, func(*vppcomp.Connector) vppConnector { return vppLive })
		ticket := hold.TakeTicket()
		hold.MarkFiltered(ticket, []uint32{5}, false)
		report := hold.ReleaseWaiting(connLive, true)
		if len(report.Raised) != 1 || report.Raised[0].SwIfIndex != 5 {
			t.Fatalf("ReleaseWaiting = %+v, want eth0 (5) raised", report)
		}
		ch.setLinkUp(5)

		bus := &recordingBus{}
		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		ups := decodeStateEvents(t, bus, ifaceevents.EventUp)
		if len(ups) != 1 || ups[0].Index != 5 || ups[0].Name != lhTestEth0 {
			t.Fatalf("ups on StartMonitor = %+v, want single event for eth0 (5)", ups)
		}
		if downs := decodeStateEvents(t, bus, ifaceevents.EventDown); len(downs) != 0 {
			t.Fatalf("downs on StartMonitor = %+v, want 0", downs)
		}
	})

	t.Run("link raised between StopMonitor and next StartMonitor emits interface/up", func(t *testing.T) {
		b, hold, ch, _ := newIsolatedLinkHoldBackend(t)
		hold.SetDesiredHold(true)

		bus1 := &recordingBus{}
		if err := b.StartMonitor(bus1); err != nil {
			t.Fatalf("first StartMonitor: %v", err)
		}
		if err := b.SetAdminUp(lhTestEth0); err != nil {
			t.Fatalf("SetAdminUp(eth0): %v", err)
		}
		b.StopMonitor()

		// Simulate eth0 going up in VPP while monitor is stopped.
		vppLive := &fakeVPP{connected: true, generation: 2}
		connLive := vppcomp.NewConnector("/tmp/vpp-catchup-stop.sock")
		withRaiseConnectors(t, func(*vppcomp.Connector) vppConnector { return vppLive })
		ticket := hold.TakeTicket()
		hold.MarkFiltered(ticket, []uint32{5}, false)
		report := hold.ReleaseWaiting(connLive, true)
		if len(report.Raised) != 1 {
			t.Fatalf("ReleaseWaiting while stopped = %+v, want 1 raised", report)
		}
		ch.setLinkUp(5)

		bus2 := &recordingBus{}
		if err := b.StartMonitor(bus2); err != nil {
			t.Fatalf("second StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		ups := decodeStateEvents(t, bus2, ifaceevents.EventUp)
		if len(ups) != 1 || ups[0].Index != 5 || ups[0].Name != lhTestEth0 {
			t.Fatalf("ups on restarted monitor = %+v, want single event for eth0 (5)", ups)
		}
	})

	t.Run("link raised without cable before monitor starts stays silent", func(t *testing.T) {
		b, hold, ch, _ := newIsolatedLinkHoldBackend(t)
		hold.SetDesiredHold(true)

		if err := b.SetAdminUp(lhTestEth0); err != nil {
			t.Fatalf("SetAdminUp(eth0): %v", err)
		}
		if err := b.SetAdminUp(lhTestEth1); err != nil {
			t.Fatalf("SetAdminUp(eth1): %v", err)
		}

		vppLive := &fakeVPP{connected: true, generation: 1}
		connLive := vppcomp.NewConnector("/tmp/vpp-catchup-nocable.sock")
		withRaiseConnectors(t, func(*vppcomp.Connector) vppConnector { return vppLive })
		ticket := hold.TakeTicket()
		hold.MarkFiltered(ticket, []uint32{5, 6}, false)
		report := hold.ReleaseWaiting(connLive, true)
		if len(report.Raised) != 2 {
			t.Fatalf("ReleaseWaiting = %+v, want 2 raised", report)
		}
		// eth0 has a cable (ADMIN_UP|LINK_UP), while eth1 was raised without a cable (ADMIN_UP only).
		ch.setLinkUp(5)
		ch.setAdminUp(6)

		bus := &recordingBus{}
		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		t.Cleanup(b.StopMonitor)

		ups := decodeStateEvents(t, bus, ifaceevents.EventUp)
		if len(ups) != 1 || ups[0].Index != 5 || ups[0].Name != lhTestEth0 {
			t.Fatalf("ups on StartMonitor = %+v, want single event for cabled eth0 (5)", ups)
		}
		if downs := decodeStateEvents(t, bus, ifaceevents.EventDown); len(downs) != 0 {
			t.Fatalf("downs on StartMonitor = %+v, want 0", downs)
		}
	})
}
