// Design: docs/research/vpp-deployment-reference.md -- VPP IPv6 Duplicate Address Detection unit tests
// Related: dad.go -- dadTracker, startDAD, handleDADEvent, duplicate-removal worker
// Related: monitor.go -- monitor integration with ip6_dad notifications
// Related: ifacevpp.go -- AddAddress, ReplaceAddressWithLifetime, RemoveAddress
// Related: query.go -- fillAddresses DADReported, Tentative, and DADFailed

package ifacevpp

import (
	"bytes"
	"errors"
	"log/slog"
	"net/netip"
	"os"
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
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/binapi/urpf"

	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
)

const (
	dadTestIface = "xe0"
	dadTestDummy = "dum0"
	dadTestAddr1 = "2001:db8::10"
	dadTestAddr2 = "2001:db8::20"
	dadTestAddr3 = "2001:db8::30"
)

type lockedLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type dadTestChannel struct {
	mu sync.Mutex

	links map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails
	addrs map[interface_types.InterfaceIndex][]ip_types.AddressWithPrefix

	linkNotif    chan api.Message
	dadNotif     chan api.Message
	linkUnsub    int
	dadUnsub     int
	closeOnUnsub bool

	wantDADHistory  []bool
	enableDADCalls  []ip6_dad.IP6DadEnableDisable
	subDADErr       error
	wantDADErr      error
	wantDADRetval   int32
	enableDADErr    error
	enableDADRetval int32

	addDelOverride func(req *interfaces.SwInterfaceAddDelAddress) (int32, bool)
	delCh          chan interfaces.SwInterfaceAddDelAddress
	delCount       atomic.Int32
}

var _ api.Channel = (*dadTestChannel)(nil)

type dadTestSub struct {
	ch    *dadTestChannel
	notif chan api.Message
	isDAD bool
	once  sync.Once
}

type dadTestReqCtx struct {
	ch  *dadTestChannel
	req api.Message
}

type dadTestMultiCtx struct {
	rows []api.Message
	pos  int
}

func newDADTestChannel() *dadTestChannel {
	return &dadTestChannel{
		links: map[interface_types.InterfaceIndex]interfaces.SwInterfaceDetails{
			7: {
				SwIfIndex:     7,
				SupSwIfIndex:  7,
				InterfaceName: dadTestIface,
				Flags:         interface_types.IF_STATUS_API_FLAG_ADMIN_UP,
				LinkMtu:       1500,
				Mtu:           []uint32{1500, 0, 0, 0},
			},
		},
		addrs: make(map[interface_types.InterfaceIndex][]ip_types.AddressWithPrefix),
		delCh: make(chan interfaces.SwInterfaceAddDelAddress, 16),
	}
}

func (c *dadTestChannel) SendRequest(msg api.Message) api.RequestCtx {
	return &dadTestReqCtx{ch: c, req: msg}
}

func (c *dadTestChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch dump := msg.(type) {
	case *interfaces.SwInterfaceDump:
		var rows []api.Message
		for idx := range c.links {
			if dump.SwIfIndex == allSwIfIndex || dump.SwIfIndex == idx {
				row := c.links[idx]
				rows = append(rows, &row)
			}
		}
		return &dadTestMultiCtx{rows: rows}
	case *ip.IPAddressDump:
		var rows []api.Message
		for _, p := range c.addrs[dump.SwIfIndex] {
			if (p.Address.Af == ip_types.ADDRESS_IP6) == dump.IsIPv6 {
				rows = append(rows, &ip.IPAddressDetails{SwIfIndex: dump.SwIfIndex, Prefix: p})
			}
		}
		return &dadTestMultiCtx{rows: rows}
	case *mpls.MplsInterfaceDump, *urpf.UrpfInterfaceDump:
		return &dadTestMultiCtx{}
	default:
		return &dadTestMultiCtx{}
	}
}

func (c *dadTestChannel) SubscribeNotification(notif chan api.Message, event api.Message) (api.SubscriptionCtx, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, isDAD := event.(*ip6_dad.IP6DadEvent); isDAD {
		if c.subDADErr != nil {
			return nil, c.subDADErr
		}
		c.dadNotif = notif
		return &dadTestSub{ch: c, notif: notif, isDAD: true}, nil
	}
	c.linkNotif = notif
	return &dadTestSub{ch: c, notif: notif}, nil
}

func (c *dadTestChannel) SetReplyTimeout(time.Duration)          {}
func (c *dadTestChannel) CheckCompatiblity(...api.Message) error { return nil }
func (c *dadTestChannel) Close()                                 {}

func (c *dadTestChannel) pushLink(ev *interfaces.SwInterfaceEvent) {
	c.mu.Lock()
	ch := c.linkNotif
	c.mu.Unlock()
	ch <- ev
}

func (c *dadTestChannel) pushDAD(ev *ip6_dad.IP6DadEvent) {
	c.mu.Lock()
	ch := c.dadNotif
	c.mu.Unlock()
	ch <- ev
}

func (s *dadTestSub) Unsubscribe() error {
	s.once.Do(func() {
		s.ch.mu.Lock()
		if s.isDAD {
			s.ch.dadUnsub++
		} else {
			s.ch.linkUnsub++
		}
		closeChan := s.ch.closeOnUnsub
		s.ch.mu.Unlock()
		if closeChan {
			close(s.notif)
		}
	})
	return nil
}

func (r *dadTestReqCtx) ReceiveReply(msg api.Message) error {
	c := r.ch
	c.mu.Lock()
	defer c.mu.Unlock()

	switch req := r.req.(type) {
	case *interfaces.WantInterfaceEvents:
		return nil
	case *ip6_dad.WantIP6DadEvents:
		c.wantDADHistory = append(c.wantDADHistory, req.EnableDisable)
		if req.EnableDisable && c.wantDADErr != nil {
			return c.wantDADErr
		}
		if reply, ok := msg.(*ip6_dad.WantIP6DadEventsReply); ok && req.EnableDisable {
			reply.Retval = c.wantDADRetval
		}
		return nil
	case *ip6_dad.IP6DadEnableDisable:
		c.enableDADCalls = append(c.enableDADCalls, *req)
		if c.enableDADErr != nil {
			return c.enableDADErr
		}
		if reply, ok := msg.(*ip6_dad.IP6DadEnableDisableReply); ok {
			reply.Retval = c.enableDADRetval
		}
		return nil
	case *interfaces.SwInterfaceAddDelAddress:
		reply, ok := msg.(*interfaces.SwInterfaceAddDelAddressReply)
		if !ok {
			return nil
		}
		if !req.IsAdd {
			c.delCount.Add(1)
			select {
			case c.delCh <- *req:
			default:
			}
		}
		if c.addDelOverride != nil {
			if rv, handled := c.addDelOverride(req); handled {
				reply.Retval = rv
				return nil
			}
		}
		cur := c.addrs[req.SwIfIndex]
		if req.IsAdd {
			for _, existing := range cur {
				if existing.Address == req.Prefix.Address {
					reply.Retval = int32(api.DUPLICATE_IF_ADDRESS)
					return nil
				}
			}
			c.addrs[req.SwIfIndex] = append(cur, req.Prefix)
			return nil
		}
		idx := slices.Index(cur, req.Prefix)
		if idx < 0 {
			reply.Retval = int32(api.ADDRESS_NOT_FOUND_FOR_INTERFACE)
			return nil
		}
		c.addrs[req.SwIfIndex] = slices.Delete(cur, idx, idx+1)
		return nil
	case *interfaces.DeleteSubif:
		if reply, ok := msg.(*interfaces.DeleteSubifReply); ok {
			if d, exists := c.links[req.SwIfIndex]; exists && d.Type == interface_types.IF_API_TYPE_SUB {
				delete(c.links, req.SwIfIndex)
				delete(c.addrs, req.SwIfIndex)
				return nil
			}
			reply.Retval = int32(api.INVALID_SUB_SW_IF_INDEX)
		}
		return nil
	case *interfaces.DeleteLoopback:
		delete(c.links, req.SwIfIndex)
		delete(c.addrs, req.SwIfIndex)
		return nil
	}
	return nil
}

func (m *dadTestMultiCtx) ReceiveReply(msg api.Message) (bool, error) {
	if m.pos >= len(m.rows) {
		return true, nil
	}
	row := m.rows[m.pos]
	m.pos++
	switch dst := msg.(type) {
	case *interfaces.SwInterfaceDetails:
		if src, ok := row.(*interfaces.SwInterfaceDetails); ok {
			*dst = *src
		}
	case *ip.IPAddressDetails:
		if src, ok := row.(*ip.IPAddressDetails); ok {
			*dst = *src
		}
	}
	return false, nil
}

func captureVPPLogs(t *testing.T, level slog.Level) *lockedLogBuffer {
	t.Helper()
	var buf lockedLogBuffer
	prev := logger
	captured := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: level}))
	logger = func() *slog.Logger { return captured }
	t.Cleanup(func() { logger = prev })
	return &buf
}

func toVPP6Addr(s string) ip_types.IP6Address {
	a := netip.MustParseAddr(s).As16()
	var out ip_types.IP6Address
	copy(out[:], a[:])
	return out
}

func findAddrInfo(info *iface.InterfaceInfo, addr string) (iface.AddrInfo, bool) {
	for _, a := range info.Addresses {
		if a.Address == addr {
			return a, true
		}
	}
	return iface.AddrInfo{}, false
}

func pollCondition(t *testing.T, cond func() bool, desc string) {
	t.Helper()
	if cond() {
		return
	}
	ticker := time.NewTicker(2 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for %s", desc)
		case <-ticker.C:
			if cond() {
				return
			}
		}
	}
}

// TestVPPDADEnableSubscribeAndTransitions verifies AC-5: StartMonitor enables
// VPP ip6_dad with RFC 4862 defaults on a dedicated notification channel,
// AddAddress pre-marks unicast IPv6 addresses Tentative, PREFERRED clears
// Tentative with DADReported true, IPv4 and ::1 are never tentative, and a
// failed ip6_dad setup degrades cleanly to DADReported false without breaking
// link monitoring.
// VALIDATES: AC-5 -- VPP ip6_dad enable/subscribe, tentative pre-mark, preferred transition, and refuse-by-default degradation.
// PREVENTS: accepting unverified IPv6 addresses before DAD completes, double-closing shared notification channels, or stalling link monitoring when VPP refuses ip6_dad.
func TestVPPDADEnableSubscribeAndTransitions(t *testing.T) {
	t.Run("enable_subscribe_and_preferred", func(t *testing.T) {
		ch := newDADTestChannel()
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		bus := &recordingBus{}

		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		defer b.StopMonitor()

		ch.mu.Lock()
		wantHist := slices.Clone(ch.wantDADHistory)
		enableCalls := slices.Clone(ch.enableDADCalls)
		sameChan := ch.linkNotif == ch.dadNotif
		hasDADChan := ch.dadNotif != nil
		ch.mu.Unlock()

		if !hasDADChan || sameChan {
			t.Fatalf("expected dedicated dadNotif channel distinct from linkNotif (hasDAD=%t same=%t)", hasDADChan, sameChan)
		}
		if !slices.Equal(wantHist, []bool{true}) {
			t.Fatalf("WantIP6DadEvents history = %v, want [true]", wantHist)
		}
		if len(enableCalls) != 1 || !enableCalls[0].Enable || enableCalls[0].DadTransmits != vppDADTransmits || enableCalls[0].DadRetransmitDelay != vppDADRetransmitDelay {
			t.Fatalf("IP6DadEnableDisable calls = %+v, want Enable=true DadTransmits=%d DadRetransmitDelay=%v",
				enableCalls, vppDADTransmits, vppDADRetransmitDelay)
		}

		for _, cidr := range []string{dadTestAddr1 + "/64", "192.0.2.10/24", "::1/128"} {
			if err := b.AddAddress(dadTestIface, cidr); err != nil {
				t.Fatalf("AddAddress(%s): %v", cidr, err)
			}
		}

		info, err := b.GetInterface(dadTestIface)
		if err != nil {
			t.Fatalf("GetInterface: %v", err)
		}
		if !info.DADReported {
			t.Fatal("DADReported = false, want true while ip6_dad monitoring is active")
		}
		v6, ok := findAddrInfo(info, dadTestAddr1)
		if !ok || !v6.Tentative || v6.DADFailed {
			t.Fatalf("unicast IPv6 before event: ok=%t got %+v, want Tentative=true DADFailed=false", ok, v6)
		}
		v4, ok := findAddrInfo(info, "192.0.2.10")
		if !ok || v4.Tentative || v4.DADFailed {
			t.Fatalf("IPv4 address: ok=%t got %+v, want Tentative=false DADFailed=false", ok, v4)
		}
		lo, ok := findAddrInfo(info, "::1")
		if !ok || lo.Tentative || lo.DADFailed {
			t.Fatalf("loopback ::1: ok=%t got %+v, want Tentative=false DADFailed=false", ok, lo)
		}

		ch.pushDAD(&ip6_dad.IP6DadEvent{
			SwIfIndex: 7,
			Address:   toVPP6Addr(dadTestAddr1),
			State:     ip6_dad.IP6_DAD_STATE_TENTATIVE,
		})
		ch.pushDAD(&ip6_dad.IP6DadEvent{
			SwIfIndex: 7,
			Address:   toVPP6Addr(dadTestAddr1),
			State:     ip6_dad.IP6_DAD_STATE_PREFERRED,
		})

		pollCondition(t, func() bool {
			cur, err := b.GetInterface(dadTestIface)
			if err != nil {
				return false
			}
			a, found := findAddrInfo(cur, dadTestAddr1)
			return cur.DADReported && found && !a.Tentative && !a.DADFailed
		}, "IPv6 address to transition to preferred")
	})

	t.Run("failed_dad_setup_degrades_and_keeps_link_monitor", func(t *testing.T) {
		logs := captureVPPLogs(t, slog.LevelWarn)
		ch := newDADTestChannel()
		ch.enableDADRetval = int32(api.UNIMPLEMENTED)
		ch.closeOnUnsub = true
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		bus := &recordingBus{}

		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor must succeed when ip6_dad setup fails: %v", err)
		}
		defer b.StopMonitor()

		ch.mu.Lock()
		wantHist := slices.Clone(ch.wantDADHistory)
		dadUnsub := ch.dadUnsub
		ch.mu.Unlock()
		if !slices.Equal(wantHist, []bool{true, false}) {
			t.Fatalf("WantIP6DadEvents cleanup history = %v, want [true false]", wantHist)
		}
		if dadUnsub != 1 {
			t.Fatalf("dadUnsub = %d, want 1", dadUnsub)
		}

		logOut := logs.String()
		if !strings.Contains(logOut, codeDoctorVPPMonitorEmit) || !strings.Contains(logOut, fixVPPDAD) {
			t.Errorf("degraded WARN log missing code or fix: %s", logOut)
		}

		if err := b.AddAddress(dadTestIface, dadTestAddr1+"/64"); err != nil {
			t.Fatalf("AddAddress: %v", err)
		}
		info, err := b.GetInterface(dadTestIface)
		if err != nil {
			t.Fatalf("GetInterface: %v", err)
		}
		if info.DADReported {
			t.Fatal("DADReported = true after failed ip6_dad setup, want false (refuse-by-default)")
		}

		// Link monitoring MUST still work after degraded DAD setup.
		ch.mu.Lock()
		d7 := ch.links[7]
		d7.Flags |= interface_types.IF_STATUS_API_FLAG_LINK_UP
		ch.links[7] = d7
		ch.mu.Unlock()
		ch.pushLink(&interfaces.SwInterfaceEvent{
			SwIfIndex: 7,
			Flags:     interface_types.IF_STATUS_API_FLAG_ADMIN_UP | interface_types.IF_STATUS_API_FLAG_LINK_UP,
		})
		pollCondition(t, func() bool {
			for i := range bus.len() {
				if bus.at(i).Type == ifaceevents.EventUp {
					return true
				}
			}
			return false
		}, "SwInterfaceEvent up delivery after failed DAD setup")
	})
}

// TestVPPDADDuplicateRemovesAddressAndReportsFailure verifies AC-6: an
// IP6_DAD_STATE_DUPLICATE event marks the address DADFailed, logs an RFC 4862
// Section 5.4.5 ERROR, deletes the duplicate address from VPP via the worker
// using its prefix length from IPAddressDump, ignores
// ADDRESS_NOT_FOUND_FOR_INTERFACE, logs once without retry on
// ADDRESS_NOT_DELETABLE, and RemoveAddress wraps ADDRESS_NOT_FOUND_FOR_INTERFACE
// as os.ErrNotExist.
// VALIDATES: AC-6 -- RFC 4862 Section 5.4.5 duplicate removal, error logging, and VPP delete error handling.
// PREVENTS: VPP keeping a duplicate IPv6 address assigned after conflict, infinite delete retries on link-local addresses, or RemoveAddress failing to signal os.ErrNotExist.
func TestVPPDADDuplicateRemovesAddressAndReportsFailure(t *testing.T) {
	t.Run("duplicate_logs_error_and_removes_address", func(t *testing.T) {
		logs := captureVPPLogs(t, slog.LevelWarn)
		ch := newDADTestChannel()
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		bus := &recordingBus{}

		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		defer b.StopMonitor()

		if err := b.AddAddress(dadTestIface, dadTestAddr2+"/64"); err != nil {
			t.Fatalf("AddAddress: %v", err)
		}

		ch.pushDAD(&ip6_dad.IP6DadEvent{
			SwIfIndex: 7,
			Address:   toVPP6Addr(dadTestAddr2),
			State:     ip6_dad.IP6_DAD_STATE_DUPLICATE,
		})

		select {
		case del := <-ch.delCh:
			if del.SwIfIndex != 7 || del.IsAdd || del.Prefix.Len != 64 {
				t.Fatalf("unexpected duplicate delete request: %+v", del)
			}
			gotAddr := netip.AddrFrom16(del.Prefix.Address.Un.GetIP6())
			if gotAddr != netip.MustParseAddr(dadTestAddr2) {
				t.Fatalf("deleted address = %s, want %s", gotAddr, dadTestAddr2)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("duplicate-removal worker did not send SwInterfaceAddDelAddress delete")
		}

		pollCondition(t, func() bool {
			for i := range bus.len() {
				if bus.at(i).Type == ifaceevents.EventAddrRemoved {
					return true
				}
			}
			return false
		}, "EventAddrRemoved after duplicate deletion")

		info, err := b.GetInterface(dadTestIface)
		if err != nil {
			t.Fatalf("GetInterface: %v", err)
		}
		if _, stillPresent := findAddrInfo(info, dadTestAddr2); stillPresent {
			t.Fatalf("duplicate address %s still present after worker removal", dadTestAddr2)
		}

		logOut := logs.String()
		if !strings.Contains(logOut, "ERROR") || !strings.Contains(logOut, dadTestIface) ||
			!strings.Contains(logOut, dadTestAddr2) || !strings.Contains(logOut, "5.4.5") {
			t.Errorf("duplicate conflict ERROR log missing expected fields: %s", logOut)
		}
	})

	t.Run("duplicate_ignores_address_not_found", func(t *testing.T) {
		ch := newDADTestChannel()
		ch.addDelOverride = func(req *interfaces.SwInterfaceAddDelAddress) (int32, bool) {
			if !req.IsAdd {
				return int32(api.ADDRESS_NOT_FOUND_FOR_INTERFACE), true
			}
			return 0, false
		}
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		if err := b.StartMonitor(&recordingBus{}); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		defer b.StopMonitor()

		if err := b.AddAddress(dadTestIface, dadTestAddr2+"/64"); err != nil {
			t.Fatalf("AddAddress: %v", err)
		}
		ch.pushDAD(&ip6_dad.IP6DadEvent{
			SwIfIndex: 7,
			Address:   toVPP6Addr(dadTestAddr2),
			State:     ip6_dad.IP6_DAD_STATE_DUPLICATE,
		})

		select {
		case <-ch.delCh:
		case <-time.After(2 * time.Second):
			t.Fatal("worker did not attempt duplicate deletion")
		}
		pollCondition(t, func() bool {
			return b.dad.state(7, netip.MustParseAddr(dadTestAddr2)) == dadStateNone
		}, "dad state cleared after ADDRESS_NOT_FOUND_FOR_INTERFACE")
		if got := ch.delCount.Load(); got != 1 {
			t.Fatalf("delete attempts = %d, want 1 (no retry)", got)
		}
	})

	t.Run("duplicate_link_local_not_deletable_reports_dad_failed_no_retry", func(t *testing.T) {
		logs := captureVPPLogs(t, slog.LevelWarn)
		ch := newDADTestChannel()
		ch.addDelOverride = func(req *interfaces.SwInterfaceAddDelAddress) (int32, bool) {
			if !req.IsAdd {
				return int32(api.ADDRESS_NOT_DELETABLE), true
			}
			return 0, false
		}
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		if err := b.StartMonitor(&recordingBus{}); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		defer b.StopMonitor()

		const llAddr = "fe80::1"
		if err := b.AddAddress(dadTestIface, llAddr+"/64"); err != nil {
			t.Fatalf("AddAddress: %v", err)
		}
		ch.pushDAD(&ip6_dad.IP6DadEvent{
			SwIfIndex: 7,
			Address:   toVPP6Addr(llAddr),
			State:     ip6_dad.IP6_DAD_STATE_DUPLICATE,
		})

		select {
		case <-ch.delCh:
		case <-time.After(2 * time.Second):
			t.Fatal("worker did not attempt link-local deletion")
		}
		pollCondition(t, func() bool {
			return strings.Contains(logs.String(), "refused to delete duplicate link-local")
		}, "ADDRESS_NOT_DELETABLE error log")
		if got := ch.delCount.Load(); got != 1 {
			t.Fatalf("delete attempts = %d, want 1 (must not retry ADDRESS_NOT_DELETABLE)", got)
		}

		info, err := b.GetInterface(dadTestIface)
		if err != nil {
			t.Fatalf("GetInterface: %v", err)
		}
		ll, ok := findAddrInfo(info, llAddr)
		if !ok || !info.DADReported || !ll.DADFailed || ll.Tentative {
			t.Fatalf("link-local after ADDRESS_NOT_DELETABLE: ok=%t DADReported=%t addr=%+v, want DADFailed=true Tentative=false",
				ok, info.DADReported, ll)
		}
	})

	t.Run("remove_address_not_found_wraps_os_err_not_exist", func(t *testing.T) {
		ch := newDADTestChannel()
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		err := b.RemoveAddress(dadTestIface, "2001:db8::99/64")
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("RemoveAddress(absent) = %v, want errors.Is(_, os.ErrNotExist)", err)
		}
		if !errors.Is(err, api.ADDRESS_NOT_FOUND_FOR_INTERFACE) {
			t.Fatalf("RemoveAddress(absent) = %v, want errors.Is(_, api.ADDRESS_NOT_FOUND_FOR_INTERFACE)", err)
		}
	})

	t.Run("duplicate_ignores_loopback_self_echo", func(t *testing.T) {
		logs := captureVPPLogs(t, slog.LevelInfo)
		ch := newDADTestChannel()
		ch.links[8] = interfaces.SwInterfaceDetails{
			SwIfIndex:        8,
			SupSwIfIndex:     8,
			InterfaceName:    "loop0",
			InterfaceDevType: vppDevClassLoopback,
			Tag:              "ze:" + dadTestDummy,
			LinkMtu:          1500,
			Mtu:              []uint32{1500, 0, 0, 0},
		}
		b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
		bus := &recordingBus{}
		if err := b.StartMonitor(bus); err != nil {
			t.Fatalf("StartMonitor: %v", err)
		}
		defer b.StopMonitor()

		const loopAddr = "fd00:255:1::1"
		if err := b.AddAddress(dadTestDummy, loopAddr+"/128"); err != nil {
			t.Fatalf("AddAddress(loopback): %v", err)
		}
		ch.pushDAD(&ip6_dad.IP6DadEvent{
			SwIfIndex: 8,
			Address:   toVPP6Addr(loopAddr),
			State:     ip6_dad.IP6_DAD_STATE_DUPLICATE,
		})

		parsed := netip.MustParseAddr(loopAddr)
		pollCondition(t, func() bool {
			return b.dad.state(8, parsed) == dadStatePreferred
		}, "loopback DAD self-echo cleared to preferred")

		if got := ch.delCount.Load(); got != 0 {
			t.Fatalf("delete count on loopback self-echo = %d, want 0", got)
		}
		for i := range bus.len() {
			if bus.at(i).Type == ifaceevents.EventAddrRemoved {
				t.Fatalf("unexpected EventAddrRemoved on loopback self-echo: %+v", bus.at(i))
			}
		}
		if strings.Contains(logs.String(), "ERROR") {
			t.Fatalf("unexpected ERROR log on loopback self-echo: %s", logs.String())
		}
		info, err := b.GetInterface(dadTestDummy)
		if err != nil {
			t.Fatalf("GetInterface: %v", err)
		}
		got, ok := findAddrInfo(info, loopAddr)
		if !ok || got.Tentative || got.DADFailed {
			t.Fatalf("loopback addr after self-echo: ok=%t addr=%+v, want Tentative=false DADFailed=false", ok, got)
		}
	})
}

// TestVPPReplaceAddressWithLifetimeIdempotentRefresh verifies AC-1: renewing an
// exact prefix already on the same VPP interface treats DUPLICATE_IF_ADDRESS as
// an idempotent refresh without re-marking Tentative, while a DUPLICATE_IF_ADDRESS
// for a different prefix length or an address absent from the interface returns
// the error intact.
// VALIDATES: AC-1 -- idempotent ReplaceAddressWithLifetime refresh vs genuine DUPLICATE_IF_ADDRESS conflicts.
// PREVENTS: DHCPv6 lease renewals failing with DUPLICATE_IF_ADDRESS or leaving already-preferred addresses stuck Tentative.
func TestVPPReplaceAddressWithLifetimeIdempotentRefresh(t *testing.T) {
	ch := newDADTestChannel()
	// Pre-populate an address that existed before monitor started (untracked in dadTracker).
	const preExisting = "2001:db8::31"
	ch.addrs[7] = append(ch.addrs[7], toAddressWithPrefix(netip.MustParsePrefix(preExisting+"/64")))

	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	if err := b.StartMonitor(&recordingBus{}); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}
	defer b.StopMonitor()

	// Fresh install marks Tentative, then transitions to PREFERRED.
	if err := b.ReplaceAddressWithLifetime(dadTestIface, dadTestAddr3+"/64", 3600, 1800); err != nil {
		t.Fatalf("initial ReplaceAddressWithLifetime: %v", err)
	}
	ch.pushDAD(&ip6_dad.IP6DadEvent{
		SwIfIndex: 7,
		Address:   toVPP6Addr(dadTestAddr3),
		State:     ip6_dad.IP6_DAD_STATE_PREFERRED,
	})
	pollCondition(t, func() bool {
		info, err := b.GetInterface(dadTestIface)
		if err != nil {
			return false
		}
		a, ok := findAddrInfo(info, dadTestAddr3)
		return ok && !a.Tentative && !a.DADFailed
	}, "initial address preferred")

	// Idempotent refresh of preferred exact prefix succeeds and stays non-tentative.
	if err := b.ReplaceAddressWithLifetime(dadTestIface, dadTestAddr3+"/64", 7200, 3600); err != nil {
		t.Fatalf("refresh ReplaceAddressWithLifetime(exact prefix): %v", err)
	}
	info, err := b.GetInterface(dadTestIface)
	if err != nil {
		t.Fatalf("GetInterface: %v", err)
	}
	a, ok := findAddrInfo(info, dadTestAddr3)
	if !ok || a.Tentative || a.DADFailed {
		t.Fatalf("after exact refresh: ok=%t addr=%+v, want Tentative=false DADFailed=false", ok, a)
	}

	// Idempotent refresh of pre-existing untracked address succeeds and is NOT stuck Tentative.
	if err := b.ReplaceAddressWithLifetime(dadTestIface, preExisting+"/64", 7200, 3600); err != nil {
		t.Fatalf("refresh ReplaceAddressWithLifetime(pre-existing): %v", err)
	}
	info, err = b.GetInterface(dadTestIface)
	if err != nil {
		t.Fatalf("GetInterface: %v", err)
	}
	pre, ok := findAddrInfo(info, preExisting)
	if !ok || pre.Tentative || pre.DADFailed {
		t.Fatalf("after pre-existing refresh: ok=%t addr=%+v, want Tentative=false DADFailed=false", ok, pre)
	}

	// Different prefix length (/128 vs /64) MUST return DUPLICATE_IF_ADDRESS.
	err = b.ReplaceAddressWithLifetime(dadTestIface, dadTestAddr3+"/128", 7200, 3600)
	if !errors.Is(err, api.DUPLICATE_IF_ADDRESS) {
		t.Fatalf("ReplaceAddressWithLifetime(different prefix len) = %v, want api.DUPLICATE_IF_ADDRESS", err)
	}

	// Conflict on another interface (absent from xe0, VPP returns DUPLICATE_IF_ADDRESS) MUST fail and clear pre-mark.
	const otherIfaceAddr = "2001:db8::40"
	ch.mu.Lock()
	ch.addDelOverride = func(req *interfaces.SwInterfaceAddDelAddress) (int32, bool) {
		if req.IsAdd && netip.AddrFrom16(req.Prefix.Address.Un.GetIP6()) == netip.MustParseAddr(otherIfaceAddr) {
			return int32(api.DUPLICATE_IF_ADDRESS), true
		}
		return 0, false
	}
	ch.mu.Unlock()

	err = b.ReplaceAddressWithLifetime(dadTestIface, otherIfaceAddr+"/64", 7200, 3600)
	if !errors.Is(err, api.DUPLICATE_IF_ADDRESS) {
		t.Fatalf("ReplaceAddressWithLifetime(other-interface conflict) = %v, want api.DUPLICATE_IF_ADDRESS", err)
	}
	if st := b.dad.state(7, netip.MustParseAddr(otherIfaceAddr)); st != dadStateNone {
		t.Fatalf("dad state after failed ReplaceAddressWithLifetime = %d, want dadStateNone", st)
	}
}

// TestVPPDADStopMonitorAndDeleteCleanup verifies AC-5/AC-6 cleanup: StopMonitor
// unsubscribes dadSub cleanly without double-closing linkNotif, joins the
// duplicate-removal worker, and resets DADReported to false; RemoveAddress and
// DeleteInterface reclaim per-address and per-interface DAD state.
// VALIDATES: AC-5/AC-6 -- clean monitor teardown, worker join, and DAD state reclamation.
// PREVENTS: double-close panics on GoVPP Unsubscribe, leaked duplicate-removal workers, or stale DAD state after delete/stop.
func TestVPPDADStopMonitorAndDeleteCleanup(t *testing.T) {
	ch := newDADTestChannel()
	ch.closeOnUnsub = true
	ch.links[8] = interfaces.SwInterfaceDetails{
		SwIfIndex:        8,
		SupSwIfIndex:     8,
		InterfaceName:    "loop0",
		InterfaceDevType: vppDevClassLoopback,
		Tag:              "ze:" + dadTestDummy,
		LinkMtu:          1500,
		Mtu:              []uint32{1500, 0, 0, 0},
	}

	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}
	if err := b.StartMonitor(&recordingBus{}); err != nil {
		t.Fatalf("StartMonitor: %v", err)
	}

	const removedAddr = "2001:db8::50"
	const deletedIfaceAddr = "2001:db8::51"
	const stoppedAddr = "2001:db8::52"

	if err := b.AddAddress(dadTestIface, removedAddr+"/64"); err != nil {
		t.Fatalf("AddAddress(removedAddr): %v", err)
	}
	if err := b.RemoveAddress(dadTestIface, removedAddr+"/64"); err != nil {
		t.Fatalf("RemoveAddress: %v", err)
	}
	if st := b.dad.state(7, netip.MustParseAddr(removedAddr)); st != dadStateNone {
		t.Fatalf("dad state after RemoveAddress = %d, want dadStateNone", st)
	}

	if err := b.AddAddress(dadTestDummy, deletedIfaceAddr+"/64"); err != nil {
		t.Fatalf("AddAddress(dum0): %v", err)
	}
	if st := b.dad.state(8, netip.MustParseAddr(deletedIfaceAddr)); st != dadStateTentative {
		t.Fatalf("dad state on dum0 before delete = %d, want dadStateTentative", st)
	}
	if err := b.DeleteInterface(dadTestDummy); err != nil {
		t.Fatalf("DeleteInterface(dum0): %v", err)
	}
	if st := b.dad.state(8, netip.MustParseAddr(deletedIfaceAddr)); st != dadStateNone {
		t.Fatalf("dad state after DeleteInterface = %d, want dadStateNone", st)
	}

	if err := b.AddAddress(dadTestIface, stoppedAddr+"/64"); err != nil {
		t.Fatalf("AddAddress(stoppedAddr): %v", err)
	}
	m := b.mon

	// StopMonitor called twice MUST NOT double-close or panic.
	b.StopMonitor()
	b.StopMonitor()

	select {
	case <-m.done:
	default:
		t.Fatal("StopMonitor returned before monitor.run joined")
	}
	select {
	case <-m.dupDone:
	default:
		t.Fatal("StopMonitor returned before duplicate-removal worker joined")
	}

	ch.mu.Lock()
	linkUnsub := ch.linkUnsub
	dadUnsub := ch.dadUnsub
	wantHist := slices.Clone(ch.wantDADHistory)
	ch.mu.Unlock()

	if linkUnsub != 1 || dadUnsub != 1 {
		t.Fatalf("unsubscribes link=%d dad=%d, want 1 and 1", linkUnsub, dadUnsub)
	}
	if !slices.Equal(wantHist, []bool{true, false}) {
		t.Fatalf("WantIP6DadEvents history = %v, want [true false]", wantHist)
	}

	info, err := b.GetInterface(dadTestIface)
	if err != nil {
		t.Fatalf("GetInterface after StopMonitor: %v", err)
	}
	if info.DADReported {
		t.Fatal("DADReported = true after StopMonitor, want false")
	}
	a, ok := findAddrInfo(info, stoppedAddr)
	if !ok || a.Tentative || a.DADFailed {
		t.Fatalf("address after StopMonitor: ok=%t addr=%+v, want Tentative=false DADFailed=false", ok, a)
	}
}

type blockingDumpChannel struct {
	*dadTestChannel
	onSwIfDump func()
}

func (c *blockingDumpChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if _, ok := msg.(*interfaces.SwInterfaceDump); ok && c.onSwIfDump != nil {
		c.onSwIfDump()
	}
	return c.dadTestChannel.SendMultiRequest(msg)
}

func TestListInterfacesSerializedWithConcurrentClose(t *testing.T) {
	inner := newDADTestChannel()
	inner.addrs[7] = append(inner.addrs[7], toAddressWithPrefix(netip.MustParsePrefix(dadTestAddr1+"/64")))

	inDump := make(chan struct{})
	releaseDump := make(chan struct{})
	var dumpOnce sync.Once
	ch := &blockingDumpChannel{
		dadTestChannel: inner,
		onSwIfDump: func() {
			dumpOnce.Do(func() {
				close(inDump)
				<-releaseDump
			})
		},
	}

	b := &vppBackendImpl{ch: ch, backendState: &backendState{names: newNameMap()}}

	type listRes struct {
		infos []iface.InterfaceInfo
		err   error
	}
	listDone := make(chan listRes, 1)
	go func() {
		infos, err := b.ListInterfaces()
		listDone <- listRes{infos: infos, err: err}
	}()

	<-inDump

	closeDone := make(chan error, 1)
	go func() {
		closeDone <- b.Close()
	}()

	select {
	case err := <-closeDone:
		close(releaseDump)
		t.Fatalf("Close returned %v while ListInterfaces held opMu", err)
	case <-time.After(20 * time.Millisecond):
	}

	close(releaseDump)
	got := <-listDone
	if got.err != nil {
		t.Fatalf("ListInterfaces() error = %v", got.err)
	}
	if len(got.infos) == 0 {
		t.Fatal("ListInterfaces() returned no interfaces")
	}
	if err := <-closeDone; err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	if _, err := b.ListInterfaces(); !errors.Is(err, errBackendClosed) {
		t.Fatalf("ListInterfaces() after Close = %v, want errors.Is(_, errBackendClosed)", err)
	}
	if _, err := b.GetInterface(dadTestIface); !errors.Is(err, errBackendClosed) {
		t.Fatalf("GetInterface() after Close = %v, want errors.Is(_, errBackendClosed)", err)
	}
	if _, err := b.GetLink(dadTestIface); !errors.Is(err, errBackendClosed) {
		t.Fatalf("GetLink() after Close = %v, want errors.Is(_, errBackendClosed)", err)
	}
}
