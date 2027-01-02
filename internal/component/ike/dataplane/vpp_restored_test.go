// VALIDATES: VPP dataplane backend desired-state tracking and recovery on
// vpp/reconnected (via iface.FollowDataplaneRestored) and vpp/adopted, plus
// clean worker shutdown and unsubscribe in Close().
// PREVENTS: stale GoVPP channels, lost IPsec SAs/policies/WAN SPD bindings
// after VPP restart or adoption, duplicate SPD entries on adoption, and leaked
// recovery workers or EventBus subscriptions on backend teardown.

//go:build ze_vpp

package dataplane

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"

	"github.com/ze-software/ze/internal/core/slogutil"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	restoredTestWait      = 3 * time.Second
	restoredTestPoll      = 5 * time.Millisecond
	restoredTestWANIface  = "wan0"
	restoredTestLocalIP   = "192.0.2.1"
	restoredTestRemoteIP  = "198.51.100.1"
	restoredTestLocalNet  = "10.1.0.0/24"
	restoredTestRemoteNet = "10.2.0.0/24"
)

type restoredTestSub struct {
	id uint64
	fn func(any)
}

type restoredTestBus struct {
	mu     sync.Mutex
	nextID uint64
	subs   map[string][]restoredTestSub
}

var _ ze.EventBus = (*restoredTestBus)(nil)

func newRestoredTestBus() *restoredTestBus {
	return &restoredTestBus{subs: make(map[string][]restoredTestSub)}
}

func (b *restoredTestBus) key(ns, ev string) string { return ns + ":" + ev }

func (b *restoredTestBus) Subscribe(namespace, event string, handler func(any)) func() {
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	k := b.key(namespace, event)
	b.subs[k] = append(b.subs[k], restoredTestSub{id: id, fn: handler})
	b.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			list := b.subs[k]
			for i := range list {
				if list[i].id == id {
					b.subs[k] = slices.Delete(list, i, i+1)
					break
				}
			}
			if len(b.subs[k]) == 0 {
				delete(b.subs, k)
			}
			b.mu.Unlock()
		})
	}
}

func (b *restoredTestBus) Emit(namespace, event string, payload any) (int, error) {
	b.mu.Lock()
	list := slices.Clone(b.subs[b.key(namespace, event)])
	b.mu.Unlock()
	for _, s := range list {
		s.fn(payload)
	}
	return len(list), nil
}

func (b *restoredTestBus) subscriberCount(namespace, event string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs[b.key(namespace, event)])
}

func (b *restoredTestBus) totalSubscribers() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	total := 0
	for _, list := range b.subs {
		total += len(list)
	}
	return total
}

// restoredTestChannel simulates one GoVPP channel against an underlying VPP
// state store (shared across channels of the same VPP incarnation, or fresh on
// a restarted VPP).
type restoredTestVPPState struct {
	mu         sync.Mutex
	spds       []uint32
	sads       []uint32
	spdEntries []ipsec_types.IpsecSpdEntryV2
	boundIfs   map[uint32]uint32 // swIfIndex -> spdID
	bindings   bindingAnswers
	refuseIf   func(api.Message) bool
}

func newRestoredTestVPPState() *restoredTestVPPState {
	return &restoredTestVPPState{boundIfs: make(map[uint32]uint32)}
}

type restoredTestChannel struct {
	state  *restoredTestVPPState
	closed atomic.Bool

	mu     sync.Mutex
	sent   []api.Message
	dumps  []api.Message
	notify chan struct{}
}

func newRestoredTestChannel(state *restoredTestVPPState) *restoredTestChannel {
	return &restoredTestChannel{
		state:  state,
		notify: make(chan struct{}, 32),
	}
}

func (c *restoredTestChannel) SendRequest(msg api.Message) api.RequestCtx {
	if c.closed.Load() {
		return errRequestCtx{err: errors.New("channel closed")}
	}
	c.state.mu.Lock()
	refused := c.state.refuseIf != nil && c.state.refuseIf(msg)
	answer, asked := c.state.bindings.feature(msg)
	c.state.mu.Unlock()
	if refused {
		return errRequestCtx{err: errors.New("refused by test")}
	}
	if asked {
		return answer
	}
	c.mu.Lock()
	c.sent = append(c.sent, msg)
	c.mu.Unlock()

	var retval int32
	c.state.mu.Lock()
	switch m := msg.(type) {
	case *ipsec.IpsecSpdAddDel:
		if m.IsAdd {
			if !slices.Contains(c.state.spds, m.SpdID) {
				c.state.spds = append(c.state.spds, m.SpdID)
			}
		} else if i := slices.Index(c.state.spds, m.SpdID); i >= 0 {
			c.state.spds = slices.Delete(c.state.spds, i, i+1)
		}
	case *ipsec.IpsecInterfaceAddDelSpd:
		idx := uint32(m.SwIfIndex)
		if m.IsAdd {
			if existing, bound := c.state.boundIfs[idx]; bound && existing != m.SpdID {
				retval = int32(api.SYSCALL_ERROR_2)
			} else {
				c.state.boundIfs[idx] = m.SpdID
				c.state.bindings.apply(msg)
			}
		} else if c.state.boundIfs[idx] == m.SpdID {
			delete(c.state.boundIfs, idx)
			c.state.bindings.apply(msg)
		}
	case *ipsec.IpsecSpdEntryAddDelV2:
		if m.IsAdd {
			c.state.spdEntries = append(c.state.spdEntries, m.Entry)
		} else if i := slices.Index(c.state.spdEntries, m.Entry); i >= 0 {
			c.state.spdEntries = slices.Delete(c.state.spdEntries, i, i+1)
		}
	case *ipsec.IpsecSadEntryAddDelV3:
		if m.IsAdd {
			if !slices.Contains(c.state.sads, m.Entry.SadID) {
				c.state.sads = append(c.state.sads, m.Entry.SadID)
			}
		} else if i := slices.Index(c.state.sads, m.Entry.SadID); i >= 0 {
			c.state.sads = slices.Delete(c.state.sads, i, i+1)
		}
	}
	c.state.mu.Unlock()

	select {
	case c.notify <- struct{}{}:
	default:
	}
	return capturedRequest{retval: retval}
}

func (c *restoredTestChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if c.closed.Load() {
		return &capturedMulti{err: errors.New("channel closed")}
	}
	c.mu.Lock()
	c.dumps = append(c.dumps, msg)
	c.mu.Unlock()

	c.state.mu.Lock()
	defer c.state.mu.Unlock()

	var fills []func(api.Message)
	switch m := msg.(type) {
	case *ipsec.IpsecSpdInterfaceDump:
		answer, _ := c.state.bindings.dump(msg)
		return answer
	case *ipsec.IpsecSpdsDump:
		for _, id := range c.state.spds {
			spdID := id
			fills = append(fills, func(reply api.Message) {
				if d, ok := reply.(*ipsec.IpsecSpdsDetails); ok {
					d.SpdID = spdID
				}
			})
		}
	case *ipsec.IpsecSaV3Dump:
		for _, id := range c.state.sads {
			sadID := id
			fills = append(fills, func(reply api.Message) {
				if d, ok := reply.(*ipsec.IpsecSaV3Details); ok {
					d.Entry.SadID = sadID
				}
			})
		}
	case *ipsec.IpsecSpdDump:
		for _, entry := range c.state.spdEntries {
			if entry.SpdID != m.SpdID {
				continue
			}
			e := entry
			fills = append(fills, func(reply api.Message) {
				if d, ok := reply.(*ipsec.IpsecSpdDetails); ok {
					d.Entry = ipsec_types.IpsecSpdEntry(e)
				}
			})
		}
	default:
		panic("unexpected multi-request " + msg.GetMessageName())
	}
	return &capturedMulti{fills: fills}
}

func (c *restoredTestChannel) SubscribeNotification(chan api.Message, api.Message) (api.SubscriptionCtx, error) {
	return nil, errors.New("not implemented")
}
func (c *restoredTestChannel) SetReplyTimeout(time.Duration)          {}
func (c *restoredTestChannel) CheckCompatiblity(...api.Message) error { return nil }
func (c *restoredTestChannel) Close()                                 { c.closed.Store(true) }

type errRequestCtx struct{ err error }

func (r errRequestCtx) ReceiveReply(api.Message) error { return r.err }

func testSA(spi uint32, src, dst string, dir SADir) SAParams {
	key := make([]byte, 20)
	for i := range key {
		key[i] = byte(spi) + byte(i)
	}
	authKey := make([]byte, 32)
	for i := range authKey {
		authKey[i] = byte(spi>>8) + byte(i)
	}
	return SAParams{
		SPI:      spi,
		Src:      net.ParseIP(src),
		Dst:      net.ParseIP(dst),
		Dir:      dir,
		Proto:    ProtoESP,
		Mode:     ModeTunnel,
		EncAlgo:  "aes128gcm",
		EncKey:   key,
		AuthAlgo: "sha256",
		AuthKey:  authKey,
		IsAEAD:   true,
	}
}

func testProtectSP(srcCIDR, dstCIDR, tSrc, tDst string, dir SADir, spi uint32) SPParams {
	_, sNet, _ := net.ParseCIDR(srcCIDR)
	_, dNet, _ := net.ParseCIDR(dstCIDR)
	return SPParams{
		Src:       sNet,
		Dst:       dNet,
		Dir:       dir,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		Action:    SPActionProtect,
		Owner:     "peer-a",
		Role:      PolicyRoleChildSA,
		Priority:  PriorityChildSA,
		TunnelSrc: net.ParseIP(tSrc),
		TunnelDst: net.ParseIP(tDst),
		SAID:      spi,
	}
}

func testWildcardSP(dir SADir, action SPAction, role PolicyRole, priority int) SPParams {
	_, anyV4, _ := net.ParseCIDR("0.0.0.0/0")
	return SPParams{
		Src:      anyV4,
		Dst:      anyV4,
		Dir:      dir,
		Action:   action,
		Role:     role,
		Priority: priority,
	}
}

func waitUntil(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(restoredTestWait)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(restoredTestPoll) // sleep(poll-interval): waiting for asynchronous EventBus worker completion
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func waitGoroutinesBaseline(t *testing.T, baseline int) {
	t.Helper()
	deadline := time.Now().Add(restoredTestWait)
	for time.Now().Before(deadline) {
		runtime.Gosched()
		if runtime.NumGoroutine() <= baseline {
			return
		}
		time.Sleep(restoredTestPoll) // sleep(poll-interval): waiting for stopped worker goroutines to exit
	}
	t.Fatalf("goroutine leak: baseline=%d, current=%d", baseline, runtime.NumGoroutine())
}

func TestVPPBackendReplaysDesiredStateOnReconnected(t *testing.T) {
	vpp1 := newRestoredTestVPPState()
	ch1 := newRestoredTestChannel(vpp1)

	// New VPP incarnation already holds an SA of Ze's range, so nextSadID must jump past it.
	heldSadID := VPPSADIDFirst + 4
	vpp2 := newRestoredTestVPPState()
	vpp2.sads = []uint32{heldSadID}
	ch2 := newRestoredTestChannel(vpp2)

	var currentSwIf atomic.Uint32
	currentSwIf.Store(3)

	var opened atomic.Int32
	b := &vppBackend{
		ch:  ch1,
		log: slogutil.DiscardLogger(),
		resolveVPPIndex: func(name string) (uint32, error) {
			if name == restoredTestWANIface {
				return currentSwIf.Load(), nil
			}
			return 0, fmt.Errorf("unknown interface %q", name)
		},
		resolveInterfaceAddrs: func(string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(restoredTestLocalIP)}, nil
		},
		openChannel: func() (api.Channel, error) {
			if opened.Add(1) == 1 {
				return ch2, nil
			}
			return nil, errors.New("unexpected extra openChannel")
		},
	}

	bus := newRestoredTestBus()
	b.AttachEventBus(bus)
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	if err := b.SetPolicyInterface(restoredTestWANIface); err != nil {
		t.Fatalf("SetPolicyInterface: %v", err)
	}

	inSA := testSA(0x1001, restoredTestRemoteIP, restoredTestLocalIP, SADirIn)
	outSA := testSA(0x2002, restoredTestLocalIP, restoredTestRemoteIP, SADirOut)
	staleSA := testSA(0x3003, "198.51.100.2", restoredTestLocalIP, SADirIn)

	for _, sa := range []SAParams{inSA, outSA, staleSA} {
		if err := b.InstallSA(sa); err != nil {
			t.Fatalf("InstallSA(%#x): %v", sa.SPI, err)
		}
	}
	if err := b.RemoveSA(staleSA.SPI, staleSA.Dst, staleSA.Proto); err != nil {
		t.Fatalf("RemoveSA(staleSA): %v", err)
	}

	catchAll := testWildcardSP(SADirIn, SPActionDiscard, PolicyRoleCatchAll, PriorityUnmatched)
	opBypass := testWildcardSP(SADirOut, SPActionBypass, PolicyRoleOperator, 100)
	_, bypassSrcNet, _ := net.ParseCIDR("10.99.0.0/24")
	_, bypassDstNet, _ := net.ParseCIDR("10.99.1.0/24")
	removedBypass := SPParams{
		Src:      bypassSrcNet,
		Dst:      bypassDstNet,
		Dir:      SADirIn,
		Action:   SPActionBypass,
		Role:     PolicyRoleOperator,
		Priority: 200,
	}
	inProtect := testProtectSP(restoredTestRemoteNet, restoredTestLocalNet, restoredTestRemoteIP, restoredTestLocalIP, SADirIn, inSA.SPI)
	outProtect := testProtectSP(restoredTestLocalNet, restoredTestRemoteNet, restoredTestLocalIP, restoredTestRemoteIP, SADirOut, outSA.SPI)

	for _, sp := range []SPParams{catchAll, opBypass, removedBypass, inProtect, outProtect} {
		if err := b.InstallPolicy(sp); err != nil {
			t.Fatalf("InstallPolicy(%v): %v", sp.Role, err)
		}
	}
	if err := b.RemovePolicyParams(removedBypass); err != nil {
		t.Fatalf("RemovePolicyParams(removedBypass): %v", err)
	}

	// Simulate VPP restart with a recreated WAN interface at sw_if_index 9.
	currentSwIf.Store(9)
	delivered, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "{}")
	if err != nil {
		t.Fatalf("Emit(reconnected): %v", err)
	}
	if delivered != 1 {
		t.Fatalf("reconnected delivered = %d, want 1", delivered)
	}

	waitUntil(t, "reconnected replay on new VPP channel", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.ch == ch2 && b.policySwIfIndex == 9 && len(b.spdEntries) == 4
	})

	if !ch1.closed.Load() {
		t.Error("old channel ch1 was not closed on vpp/reconnected")
	}
	if opened.Load() != 1 {
		t.Errorf("openChannel called %d times, want 1", opened.Load())
	}

	vpp2.mu.Lock()
	spdBound := vpp2.boundIfs[9]
	spdBoundOld := vpp2.boundIfs[3]
	vpp2Sads := slices.Clone(vpp2.sads)
	vpp2Entries := slices.Clone(vpp2.spdEntries)
	vpp2.mu.Unlock()

	if spdBound != VPPSPDID {
		t.Errorf("vpp2 boundIfs[9] = %d, want SPD %d", spdBound, VPPSPDID)
	}
	if spdBoundOld != 0 {
		t.Errorf("vpp2 boundIfs[3] = %d, want 0 (old sw_if_index must not be bound)", spdBoundOld)
	}
	// vpp2 started with heldSadID, so inSA and outSA get the next two; staleSA must not exist.
	wantSads := []uint32{heldSadID, heldSadID + 1, heldSadID + 2}
	if !slices.Equal(vpp2Sads, wantSads) {
		t.Errorf("vpp2 SADs = %v, want %v", vpp2Sads, wantSads)
	}

	// Verify PROTECT entries in vpp2 reference the new sadIDs, IKE
	// bypasses + encap bypass exist, and removedBypass was not replayed.
	var protectSADs []uint32
	var sawDiscard, sawOpBypass, sawEncapBypass int
	var sawRemovedBypass bool
	for _, e := range vpp2Entries {
		switch e.Policy {
		case ipsec_types.IPSEC_API_SPD_ACTION_PROTECT:
			protectSADs = append(protectSADs, e.SaID)
		case ipsec_types.IPSEC_API_SPD_ACTION_DISCARD:
			sawDiscard++
		case ipsec_types.IPSEC_API_SPD_ACTION_RESOLVE:
			// Not expected here.
		case ipsec_types.IPSEC_API_SPD_ACTION_BYPASS:
			switch e.Priority {
			case vppIKEBypassPriority:
				if e.Protocol == ProtoESP {
					sawEncapBypass++
				}
			case vppPriority(100):
				sawOpBypass++
			case vppPriority(200):
				sawRemovedBypass = true
			}
		}
	}
	if !slices.Equal(protectSADs, wantSads[1:]) {
		t.Errorf("vpp2 PROTECT SaIDs = %v, want %v", protectSADs, wantSads[1:])
	}
	if sawDiscard != 1 || sawOpBypass != 1 || sawEncapBypass != 1 || sawRemovedBypass {
		t.Errorf("vpp2 entries unexpected: discard=%d opBypass=%d encapBypass=%d removedBypass=%v",
			sawDiscard, sawOpBypass, sawEncapBypass, sawRemovedBypass)
	}
}

func TestVPPBackendReconcilesIdempotentlyOnAdopted(t *testing.T) {
	vppSame := newRestoredTestVPPState()
	ch1 := newRestoredTestChannel(vppSame)
	ch2 := newRestoredTestChannel(vppSame)

	var opened atomic.Int32
	b := &vppBackend{
		ch:  ch1,
		log: slogutil.DiscardLogger(),
		sameProcess: func() bool {
			return true
		},
		resolveVPPIndex: func(name string) (uint32, error) {
			if name == restoredTestWANIface {
				return 3, nil
			}
			return 0, fmt.Errorf("unknown interface %q", name)
		},
		resolveInterfaceAddrs: func(string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(restoredTestLocalIP)}, nil
		},
		openChannel: func() (api.Channel, error) {
			if opened.Add(1) == 1 {
				return ch2, nil
			}
			return nil, errors.New("unexpected extra openChannel")
		},
	}

	bus := newRestoredTestBus()
	b.AttachEventBus(bus)
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	if err := b.SetPolicyInterface(restoredTestWANIface); err != nil {
		t.Fatalf("SetPolicyInterface: %v", err)
	}
	inSA := testSA(0x1101, restoredTestRemoteIP, restoredTestLocalIP, SADirIn)
	outSA := testSA(0x2202, restoredTestLocalIP, restoredTestRemoteIP, SADirOut)
	if err := b.InstallSA(inSA); err != nil {
		t.Fatalf("InstallSA(in): %v", err)
	}
	if err := b.InstallSA(outSA); err != nil {
		t.Fatalf("InstallSA(out): %v", err)
	}

	inProtect := testProtectSP(restoredTestRemoteNet, restoredTestLocalNet, restoredTestRemoteIP, restoredTestLocalIP, SADirIn, inSA.SPI)
	outProtect := testProtectSP(restoredTestLocalNet, restoredTestRemoteNet, restoredTestLocalIP, restoredTestRemoteIP, SADirOut, outSA.SPI)
	if err := b.InstallPolicy(inProtect); err != nil {
		t.Fatalf("InstallPolicy(in): %v", err)
	}
	if err := b.InstallPolicy(outProtect); err != nil {
		t.Fatalf("InstallPolicy(out): %v", err)
	}

	// Simulate one SPD entry missing in VPP while the other stays intact, so
	// adoption must re-add only the missing one and keep the existing one without
	// duplicating it.
	b.mu.Lock()
	missingEntry := b.spdEntries[1]
	b.mu.Unlock()
	vppSame.mu.Lock()
	if i := slices.Index(vppSame.spdEntries, missingEntry); i >= 0 {
		vppSame.spdEntries = slices.Delete(vppSame.spdEntries, i, i+1)
	}
	entriesBeforeAdopt := len(vppSame.spdEntries)
	vppSame.mu.Unlock()

	delivered, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, "{}")
	if err != nil {
		t.Fatalf("Emit(adopted): %v", err)
	}
	if delivered != 1 {
		t.Fatalf("adopted delivered = %d, want 1", delivered)
	}

	waitUntil(t, "adopted reconciliation on ch2", func() bool {
		b.mu.Lock()
		chReady := b.ch == ch2
		b.mu.Unlock()
		if !chReady {
			return false
		}
		vppSame.mu.Lock()
		count := len(vppSame.spdEntries)
		vppSame.mu.Unlock()
		return count == entriesBeforeAdopt+1
	})

	if !ch1.closed.Load() {
		t.Error("old channel ch1 was not closed on vpp/adopted")
	}

	// Check ch2 requests: SAs updated with their original sadIDs, no new SPD created,
	// no interface re-bind, and only the 1 missing SPD entry re-added.
	ch2.mu.Lock()
	sent := slices.Clone(ch2.sent)
	ch2.mu.Unlock()

	var saAdds, spdAdds, bindCalls, entryAdds int
	for _, msg := range sent {
		switch m := msg.(type) {
		case *ipsec.IpsecSadEntryAddDelV3:
			if m.IsAdd {
				saAdds++
			}
		case *ipsec.IpsecSpdAddDel:
			spdAdds++
		case *ipsec.IpsecInterfaceAddDelSpd:
			bindCalls++
		case *ipsec.IpsecSpdEntryAddDelV2:
			if m.IsAdd {
				entryAdds++
			}
		}
	}
	if saAdds != 2 {
		t.Errorf("adoption sent %d SA adds, want 2", saAdds)
	}
	if spdAdds != 0 || bindCalls != 0 {
		t.Errorf("adoption sent spdAdds=%d bindCalls=%d, want 0 and 0 for same VPP", spdAdds, bindCalls)
	}
	if entryAdds != 1 {
		t.Errorf("adoption sent %d SPD entry adds, want 1 (only missing entry)", entryAdds)
	}

	vppSame.mu.Lock()
	finalSADs := slices.Clone(vppSame.sads)
	vppSame.mu.Unlock()
	wantSADs := []uint32{VPPSADIDFirst, VPPSADIDFirst + 1}
	if !slices.Equal(finalSADs, wantSADs) {
		t.Errorf("vppSame SADs = %v, want %v (idempotent)", finalSADs, wantSADs)
	}
}

func TestVPPBackendCloseStopsRecoveryWorkersCleanly(t *testing.T) {
	baseline := runtime.NumGoroutine()

	vppState := newRestoredTestVPPState()
	ch1 := newRestoredTestChannel(vppState)
	b := &vppBackend{
		ch:  ch1,
		log: slogutil.DiscardLogger(),
		openChannel: func() (api.Channel, error) {
			return newRestoredTestChannel(vppState), nil
		},
	}

	bus := newRestoredTestBus()
	// Idempotent AttachEventBus via dataplane interface.
	var attacher EventBusAttacher = b
	attacher.AttachEventBus(bus)
	attacher.AttachEventBus(bus)

	if got := bus.subscriberCount(vppevents.Namespace, vppevents.EventAdopted); got != 1 {
		t.Errorf("EventAdopted subscribers = %d, want 1", got)
	}
	if got := bus.subscriberCount(vppevents.Namespace, vppevents.EventReconnected); got != 1 {
		t.Errorf("EventReconnected subscribers = %d, want 1", got)
	}

	// Emit concurrent events while Close() runs to verify zero deadlock and clean teardown.
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 10 {
			_, _ = bus.Emit(vppevents.Namespace, vppevents.EventAdopted, "{}")
			_, _ = bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "{}")
		}
	})

	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	wg.Wait()

	// Second Close and post-Close AttachEventBus must be safe no-ops.
	if err := b.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	attacher.AttachEventBus(bus)

	if total := bus.totalSubscribers(); total != 0 {
		t.Errorf("EventBus subscribers remaining after Close = %d, want 0", total)
	}
	waitGoroutinesBaseline(t, baseline)
}

func TestVPPBackendDesiredStateSurvivesFailedReapply(t *testing.T) {
	vpp1 := newRestoredTestVPPState()
	ch1 := newRestoredTestChannel(vpp1)
	vpp2 := newRestoredTestVPPState()
	ch2 := newRestoredTestChannel(vpp2)

	var attempt atomic.Int32
	b := &vppBackend{
		ch:  ch1,
		log: slogutil.DiscardLogger(),
		resolveVPPIndex: func(name string) (uint32, error) {
			if name == restoredTestWANIface {
				return 5, nil
			}
			return 0, fmt.Errorf("unknown interface %q", name)
		},
		resolveInterfaceAddrs: func(string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(restoredTestLocalIP)}, nil
		},
		openChannel: func() (api.Channel, error) {
			if attempt.Add(1) == 1 {
				return nil, errors.New("transient connector failure")
			}
			return ch2, nil
		},
	}

	bus := newRestoredTestBus()
	b.AttachEventBus(bus)
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	if err := b.SetPolicyInterface(restoredTestWANIface); err != nil {
		t.Fatalf("SetPolicyInterface: %v", err)
	}
	inSA := testSA(0x4001, restoredTestRemoteIP, restoredTestLocalIP, SADirIn)
	if err := b.InstallSA(inSA); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	inProtect := testProtectSP(restoredTestRemoteNet, restoredTestLocalNet, restoredTestRemoteIP, restoredTestLocalIP, SADirIn, inSA.SPI)
	if err := b.InstallPolicy(inProtect); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}

	// First reconnect fails to open a channel; b.ch becomes nil and desired state survives.
	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "{}"); err != nil {
		t.Fatalf("first Emit(reconnected): %v", err)
	}
	waitUntil(t, "first failed openChannel attempt", func() bool {
		return attempt.Load() == 1 && ch1.closed.Load()
	})
	b.mu.Lock()
	chAfterFail := b.ch
	b.mu.Unlock()
	if chAfterFail != nil {
		t.Fatalf("b.ch after failed openChannel = %v, want nil", chAfterFail)
	}

	// Operations while b.ch == nil fail closed with ErrVPPRead rather than panicking.
	if err := b.InstallSA(testSA(0x4002, "198.51.100.2", restoredTestLocalIP, SADirIn)); !errors.Is(err, ErrVPPRead) {
		t.Errorf("InstallSA with nil channel = %v, want ErrVPPRead", err)
	}

	// Second reconnect succeeds and replays the preserved desired state.
	if _, err := bus.Emit(vppevents.Namespace, vppevents.EventReconnected, "{}"); err != nil {
		t.Fatalf("second Emit(reconnected): %v", err)
	}
	waitUntil(t, "second reconnect replay", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.ch == ch2 && len(b.spdEntries) == 1
	})

	vpp2.mu.Lock()
	bound := vpp2.boundIfs[5]
	sads := slices.Clone(vpp2.sads)
	vpp2.mu.Unlock()
	if bound != VPPSPDID || len(sads) != 1 {
		t.Errorf("vpp2 state after delayed recovery: bound=%d sads=%v, want bound=%d and 1 SA", bound, sads, VPPSPDID)
	}
}

// VALIDATES: same-process adoption (vppBindingJudging) while one or more final
// catch-all entries are held back does not replay desiredFinals prematurely and
// does not emit a false recovery event claiming all four finals are in force.
// PREVENTS: vpp/adopted bypassing an active discard hold on an already-bound VPP.
func TestVPPBackendAdoptionDoesNotInstallHeldDesiredFinals(t *testing.T) {
	vppSame := newRestoredTestVPPState()
	vppSame.refuseIf = func(msg api.Message) bool {
		m, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
		return ok && m.IsAdd && isTestFinal(&m.Entry) && !m.Entry.IsOutbound && m.Entry.LocalAddressStart.Af == ip_types.ADDRESS_IP4
	}
	ch1 := newRestoredTestChannel(vppSame)
	ch2 := newRestoredTestChannel(vppSame)
	b := &vppBackend{
		ch:          ch1,
		log:         slogutil.DiscardLogger(),
		sameProcess: func() bool { return true },
		resolveVPPIndex: func(name string) (uint32, error) {
			if name == restoredTestWANIface {
				return 3, nil
			}
			return 0, fmt.Errorf("unknown interface %q", name)
		},
		resolveInterfaceAddrs: func(string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(restoredTestLocalIP)}, nil
		},
		openChannel: func() (api.Channel, error) { return ch2, nil },
	}
	bus := newRestoredTestBus()
	b.AttachEventBus(bus)
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})

	finals := testFinals(t, SPActionDiscard)
	bindErr, finalsErr := b.BindPolicyInterface(restoredTestWANIface, finals, true)
	if bindErr != nil || finalsErr == nil {
		t.Fatalf("BindPolicyInterface(bestEffort): bindErr=%v finalsErr=%v", bindErr, finalsErr)
	}
	vppSame.mu.Lock()
	vppSame.refuseIf = nil
	vppSame.mu.Unlock()

	var (
		eventsMu sync.Mutex
		events   []VPPRecoveryCatchAllEvent
	)
	RegisterVPPRecoveryCatchAllSink(func(ev VPPRecoveryCatchAllEvent) {
		eventsMu.Lock()
		events = append(events, ev)
		eventsMu.Unlock()
	})
	t.Cleanup(func() { RegisterVPPRecoveryCatchAllSink(nil) })

	delivered, err := bus.Emit(vppevents.Namespace, vppevents.EventAdopted, "{}")
	if err != nil {
		t.Fatalf("Emit(adopted): %v", err)
	}
	if delivered != 1 {
		t.Fatalf("adopted delivered = %d, want 1", delivered)
	}
	waitUntil(t, "adopted reconciliation on ch2", func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.ch == ch2
	})

	eventsMu.Lock()
	gotEvents := len(events)
	eventsMu.Unlock()
	if gotEvents != 0 {
		t.Errorf("emitted %d recovery events during incomplete-finals adoption, want 0", gotEvents)
	}
	vppSame.mu.Lock()
	held := 0
	for i := range vppSame.spdEntries {
		if isTestFinal(&vppSame.spdEntries[i]) {
			held++
		}
	}
	vppSame.mu.Unlock()
	if held != 3 {
		t.Errorf("VPP holds %d final entries after adoption, want 3 (held 4th must not install)", held)
	}
}
