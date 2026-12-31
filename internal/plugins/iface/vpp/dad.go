// Design: docs/research/vpp-deployment-reference.md -- VPP IPv6 Duplicate Address Detection
// Overview: ifacevpp.go -- VPP Backend implementation
// Related: monitor.go -- VPP interface monitor owning ip6_dad subscription and duplicate-removal worker
// Related: query.go -- fillAddresses overlays dadTracker state onto InterfaceInfo

package ifacevpp

import (
	"errors"
	"fmt"
	"net/netip"
	"runtime/debug"
	"sync"
	"sync/atomic"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip"
	"go.fd.io/govpp/binapi/ip_types"

	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"

	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// vppDADTransmits and vppDADRetransmitDelay are the RFC 4862 default
	// DupAddrDetectTransmits (1) and RetransTimer (1.0 s) passed to VPP's
	// ip6_dad_enable_disable RPC.
	vppDADTransmits       = 1
	vppDADRetransmitDelay = 1.0

	// vppDADQueueDepth bounds the dedicated ip6_dad notification channel and
	// duplicate-removal work queue so monitor.run never blocks or leaks
	// goroutines.
	vppDADQueueDepth = 64

	fixVPPDAD = "ze show doctor"
)

// dadState represents the tracked IPv6 Duplicate Address Detection state for
// one (sw_if_index, addr) pair. Zero means untracked (neither tentative nor
// failed).
type dadState uint8

const (
	dadStateNone dadState = iota
	dadStateTentative
	dadStatePreferred
	dadStateDuplicate
)

// dadKey identifies one IPv6 address on one VPP interface. addr is always
// canonicalized via netip.Addr.Unmap().
type dadKey struct {
	index interface_types.InterfaceIndex
	addr  netip.Addr
}

// dadTracker stores per-(sw_if_index, addr) IPv6 DAD outcomes observed while
// VPP ip6_dad monitoring is active. The zero value is ready for use.
//
// Safe for concurrent use. mu is strictly a leaf lock (innermost in
// backendState lock order) and MUST NEVER acquire any other lock.
type dadTracker struct {
	mu             sync.Mutex
	activeFlag     atomic.Bool
	setupAttempted bool
	setupStep      string
	setupErr       error
	entries        map[dadKey]dadState
}

// shouldTrackDAD reports whether RFC 4862 DAD applies to addr on VPP. VPP's
// ip6_dad_start skips loopback (::1) and multicast addresses; IPv4 and
// unspecified (::) addresses never undergo IPv6 DAD.
func shouldTrackDAD(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.Is6() {
		return false
	}
	if addr.IsLoopback() {
		return false
	}
	if addr.IsMulticast() {
		return false
	}
	if addr.IsUnspecified() {
		return false
	}
	return true
}

func (t *dadTracker) active() bool {
	return t.activeFlag.Load()
}

func (t *dadTracker) setActive(on bool) {
	t.activeFlag.Store(on)
}

func (t *dadTracker) recordSetupSuccess() {
	t.mu.Lock()
	t.setupAttempted = true
	t.setupStep = ""
	t.setupErr = nil
	t.mu.Unlock()
}

func (t *dadTracker) recordSetupFailure(step string, err error) {
	t.mu.Lock()
	t.setupAttempted = true
	t.setupStep = step
	t.setupErr = err
	t.mu.Unlock()
}

func (t *dadTracker) doctorStatus() (attempted, active bool, step string, err error) {
	active = t.activeFlag.Load()
	t.mu.Lock()
	attempted = t.setupAttempted
	step = t.setupStep
	err = t.setupErr
	t.mu.Unlock()
	return attempted, active, step, err
}

func (t *dadTracker) markTentative(idx interface_types.InterfaceIndex, addr netip.Addr) {
	addr = addr.Unmap()
	if !shouldTrackDAD(addr) {
		return
	}
	t.mu.Lock()
	if t.entries == nil {
		t.entries = make(map[dadKey]dadState)
	}
	t.entries[dadKey{index: idx, addr: addr}] = dadStateTentative
	t.mu.Unlock()
}

func (t *dadTracker) recordEvent(idx interface_types.InterfaceIndex, addr netip.Addr, state ip6_dad.IP6DadState) {
	addr = addr.Unmap()
	if !shouldTrackDAD(addr) {
		return
	}
	var next dadState
	switch state {
	case ip6_dad.IP6_DAD_STATE_IDLE:
		t.clearAddr(idx, addr)
		return
	case ip6_dad.IP6_DAD_STATE_TENTATIVE:
		next = dadStateTentative
	case ip6_dad.IP6_DAD_STATE_PREFERRED:
		next = dadStatePreferred
	case ip6_dad.IP6_DAD_STATE_DUPLICATE:
		next = dadStateDuplicate
	default: // VPP's ip6_dad_state enum is open; ignore unknown values safely.
		return
	}
	t.mu.Lock()
	if t.entries == nil {
		t.entries = make(map[dadKey]dadState)
	}
	t.entries[dadKey{index: idx, addr: addr}] = next
	t.mu.Unlock()
}

func (t *dadTracker) state(idx interface_types.InterfaceIndex, addr netip.Addr) dadState {
	addr = addr.Unmap()
	t.mu.Lock()
	st := t.entries[dadKey{index: idx, addr: addr}]
	t.mu.Unlock()
	return st
}

func (t *dadTracker) clearAddr(idx interface_types.InterfaceIndex, addr netip.Addr) {
	addr = addr.Unmap()
	t.mu.Lock()
	delete(t.entries, dadKey{index: idx, addr: addr})
	t.mu.Unlock()
}

func (t *dadTracker) clearIndex(idx interface_types.InterfaceIndex) {
	t.mu.Lock()
	for k := range t.entries {
		if k.index == idx {
			delete(t.entries, k)
		}
	}
	t.mu.Unlock()
}

func (t *dadTracker) reset() {
	t.activeFlag.Store(false)
	t.mu.Lock()
	t.setupAttempted = false
	t.setupStep = ""
	t.setupErr = nil
	clear(t.entries)
	t.mu.Unlock()
}

// startDAD enables VPP core IPv6 DAD and subscribes a dedicated GoVPP
// notification channel to IP6DadEvent. On any error, it cleans up partial
// subscriptions, leaves dadTracker inactive (refuse-by-default so callers never
// treat unverified addresses as unique), logs one WARN, and returns cleanly so
// SwInterfaceEvent link monitoring stays intact.
func (m *monitor) startDAD() {
	dadNotif := make(chan api.Message, vppDADQueueDepth)
	dadSub, err := m.b.ch.SubscribeNotification(dadNotif, &ip6_dad.IP6DadEvent{})
	if err != nil {
		m.logDADSetupDegraded("SubscribeNotification", err)
		return
	}

	wantReply := &ip6_dad.WantIP6DadEventsReply{}
	err = m.b.ch.SendRequest(&ip6_dad.WantIP6DadEvents{EnableDisable: true}).ReceiveReply(wantReply)
	if err == nil {
		err = api.RetvalToVPPApiError(wantReply.Retval)
	}
	if err != nil {
		_ = dadSub.Unsubscribe() //nolint:errcheck // failed DAD setup releases its subscription
		m.logDADSetupDegraded("WantIP6DadEvents", err)
		return
	}

	// RFC 4862 Section 5.4: "Duplicate Address Detection MUST be performed on all unicast addresses prior to assigning them to an interface"
	// RFC 9915 Section 18.2.10.1: "The client MUST perform duplicate address detection as per Section 5.4 of [RFC4862]"
	enableReply := &ip6_dad.IP6DadEnableDisableReply{}
	err = m.b.ch.SendRequest(&ip6_dad.IP6DadEnableDisable{
		Enable:             true,
		DadTransmits:       vppDADTransmits,
		DadRetransmitDelay: vppDADRetransmitDelay,
	}).ReceiveReply(enableReply)
	if err == nil {
		err = api.RetvalToVPPApiError(enableReply.Retval)
	}
	if err != nil {
		_ = m.b.ch.SendRequest(&ip6_dad.WantIP6DadEvents{EnableDisable: false}).ReceiveReply(&ip6_dad.WantIP6DadEventsReply{}) //nolint:errcheck // failed DAD setup cancels event registration
		_ = dadSub.Unsubscribe()                                                                                               //nolint:errcheck // failed DAD setup releases its subscription
		m.logDADSetupDegraded("IP6DadEnableDisable", err)
		return
	}

	m.dadNotif = dadNotif
	m.dadSub = dadSub
	m.dupCh = make(chan dadKey, vppDADQueueDepth)
	m.dupDone = make(chan struct{})
	m.b.dad.recordSetupSuccess()
	m.b.dad.setActive(true)
	go m.runDuplicateRemoval()
}

func (m *monitor) logDADSetupDegraded(step string, err error) {
	m.b.dad.recordSetupFailure(step, err)
	logger().Warn("ifacevpp monitor: could not enable VPP IPv6 Duplicate Address Detection; IPv6 DAD outcomes will remain unreported while link monitoring continues",
		"step", step, "err", err, "code", codeDoctorVPPMonitorEmit, "fix", fixVPPDAD)
}

// safeHandleDADEvent shields the monitor loop from a panic while processing
// an IP6DadEvent notification.
func (m *monitor) safeHandleDADEvent(ev *ip6_dad.IP6DadEvent) {
	defer func() {
		if r := recover(); r != nil {
			logger().Error("ifacevpp monitor: panic in IPv6 DAD event handler",
				"code", codeDoctorVPPMonitorEmit, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	m.handleDADEvent(ev)
}

// handleDADEvent records an IPv6 DAD transition reported by VPP. On
// IP6_DAD_STATE_DUPLICATE it logs an RFC 4862 Section 5.4.5 conflict error and
// enqueues non-blocking removal onto dupCh.
//
// NEVER acquires opMu: lock ordering puts opMu strictly outside monitor
// dispatch.
func (m *monitor) handleDADEvent(ev *ip6_dad.IP6DadEvent) {
	addr := netip.AddrFrom16(ev.Address)
	m.b.dad.recordEvent(ev.SwIfIndex, addr, ev.State)
	if ev.State != ip6_dad.IP6_DAD_STATE_DUPLICATE {
		return
	}
	name := m.interfaceNameForDAD(ev.SwIfIndex)
	if m.dupCh == nil {
		// RFC 4862 Section 5.4.5: "A tentative address that is determined to be a duplicate as described above MUST NOT be assigned to an interface, and the node SHOULD log a system management error."
		logger().Error("ifacevpp: IPv6 Duplicate Address Detection failed (RFC 4862 Section 5.4.5 conflict); removing duplicate address from VPP interface",
			"interface", name, "sw_if_index", uint32(ev.SwIfIndex), "address", addr.String(),
			"code", codeDoctorVPPMonitorEmit, "fix", fixVPPMonitorEmit)
		return
	}
	key := dadKey{index: ev.SwIfIndex, addr: addr}
	select {
	case m.dupCh <- key:
	default:
		logger().Warn("ifacevpp monitor: IPv6 duplicate-address removal queue is full; dropping duplicate removal request so interface event delivery does not stall",
			"interface", name, "address", addr.String(),
			"code", codeDoctorVPPMonitorEmit, "fix", fixVPPMonitorEmit)
	}
}

func (m *monitor) interfaceNameForDAD(idx interface_types.InterfaceIndex) string {
	name, hasName := m.b.names.lookupName(uint32(idx))
	if hasName {
		return name
	}
	var tb textbuf.Buffer
	return tb.Reset().Str("sw_if_index_").Int(int64(idx)).String()
}

// runDuplicateRemoval is the single long-lived worker owned by monitor that
// removes duplicate IPv6 addresses from VPP outside monitor.run so opMu lock
// order is preserved. stop closes m.stopped and MUST wait on m.dupDone.
func (m *monitor) runDuplicateRemoval() {
	defer close(m.dupDone)
	for {
		select {
		case <-m.stopped:
			return
		default:
		}
		select {
		case <-m.stopped:
			return
		case key := <-m.dupCh:
			m.removeDuplicateAddress(key)
		}
	}
}

// removeDuplicateAddress deletes a duplicate IPv6 address from VPP using the
// canonical opMu -> addressMu lock order. VPP v26.06 ip6_dad.c leaves a
// duplicate address configured after emitting IP6_DAD_STATE_DUPLICATE, so Ze
// removes it here per RFC 4862 Section 5.4.5.
func (m *monitor) removeDuplicateAddress(key dadKey) {
	b := m.b
	b.opMu.Lock()
	defer b.opMu.Unlock()
	b.addressMu.Lock()
	defer b.addressMu.Unlock()
	select {
	case <-m.stopped:
		return
	default:
	}
	if b.dad.state(key.index, key.addr) != dadStateDuplicate {
		return
	}
	name := m.interfaceNameForDAD(key.index)
	isLoopback, lbErr := b.isLoopbackInterfaceLocked(key.index)
	if lbErr != nil {
		logger().Warn("ifacevpp: could not check interface type before handling VPP IPv6 DAD duplicate event",
			"interface", name, "sw_if_index", uint32(key.index), "address", key.addr.String(), "err", lbErr,
			"code", codeDoctorVPPMonitorEmit, "fix", fixVPPMonitorEmit)
		return
	}
	if isLoopback {
		b.dad.recordEvent(key.index, key.addr, ip6_dad.IP6_DAD_STATE_PREFERRED)
		return
	}
	// RFC 4862 Section 5.4.5: "A tentative address that is determined to be a duplicate as described above MUST NOT be assigned to an interface, and the node SHOULD log a system management error."
	logger().Error("ifacevpp: IPv6 Duplicate Address Detection failed (RFC 4862 Section 5.4.5 conflict); removing duplicate address from VPP interface",
		"interface", name, "sw_if_index", uint32(key.index), "address", key.addr.String(),
		"code", codeDoctorVPPMonitorEmit, "fix", fixVPPMonitorEmit)
	prefix, found, err := b.dumpIPv6PrefixForAddrLocked(key.index, key.addr)
	if err != nil {
		logger().Warn("ifacevpp: could not read VPP IPv6 prefix length to remove duplicate address",
			"interface", name, "address", key.addr.String(), "err", err,
			"code", codeDoctorVPPMonitorEmit, "fix", fixVPPMonitorEmit)
		return
	}
	if !found {
		b.dad.clearAddr(key.index, key.addr)
		return
	}
	// RFC 4862 Section 5.4.5: "A tentative address that is determined to be a duplicate as described above MUST NOT be assigned to an interface, and the node SHOULD log a system management error."
	if err := b.sendAddress("RemoveDuplicateAddress", key.index, prefix, false); err != nil {
		if errors.Is(err, api.ADDRESS_NOT_FOUND_FOR_INTERFACE) {
			b.dad.clearAddr(key.index, key.addr)
			return
		}
		if errors.Is(err, api.ADDRESS_NOT_DELETABLE) {
			logger().Error("ifacevpp: VPP refused to delete duplicate link-local IPv6 address (RFC 4862 Section 5.4.5 conflict); address remains marked DAD-failed without retry",
				"interface", name, "address", prefix.String(), "err", err,
				"code", codeDoctorVPPMonitorEmit, "fix", fixVPPMonitorEmit)
			return
		}
		logger().Warn("ifacevpp: could not remove duplicate IPv6 address from VPP interface",
			"interface", name, "address", prefix.String(), "err", err,
			"code", codeDoctorVPPMonitorEmit, "fix", fixVPPMonitorEmit)
		return
	}
	b.dad.clearAddr(key.index, key.addr)
	b.emitAddress(ifaceevents.EventAddrRemoved, name, key.index, prefix)
}

// isLoopbackInterfaceLocked reports whether VPP's sw_if_index idx is a
// simulated-Ethernet loopback interface. RFC 4862 Section 5.4 exempts
// loopback interfaces from Duplicate Address Detection, and VPP v26.06
// ip6_dad only skips ::1 rather than loopback interfaces; an LCP-mirrored
// loopback echoes its own DAD probes via Linux and triggers spurious
// IP6_DAD_STATE_DUPLICATE events. The caller MUST hold opMu.
func (b *vppBackendImpl) isLoopbackInterfaceLocked(idx interface_types.InterfaceIndex) (bool, error) {
	ctx := b.ch.SendMultiRequest(&interfaces.SwInterfaceDump{SwIfIndex: idx})
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		details := &interfaces.SwInterfaceDetails{}
		last, err := ctx.ReceiveReply(details)
		if err != nil {
			return false, fmt.Errorf("SwInterfaceDump(sw_if_index %d): %w", idx, err)
		}
		if last {
			return false, nil
		}
		if details.SwIfIndex == idx {
			return trimCString(details.InterfaceDevType) == vppDevClassLoopback, nil
		}
	}
}

// dumpIPv6PrefixForAddrLocked queries VPP's IPv6 addresses on idx and returns
// the matching prefix for target. The caller MUST hold opMu and addressMu.
func (b *vppBackendImpl) dumpIPv6PrefixForAddrLocked(idx interface_types.InterfaceIndex, target netip.Addr) (netip.Prefix, bool, error) {
	target = target.Unmap()
	ctx := b.ch.SendMultiRequest(&ip.IPAddressDump{SwIfIndex: idx, IsIPv6: true})
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		details := &ip.IPAddressDetails{}
		last, err := ctx.ReceiveReply(details)
		if err != nil {
			return netip.Prefix{}, false, fmt.Errorf("IPAddressDump(sw_if_index %d, ipv6 true): %w", idx, err)
		}
		if last {
			return netip.Prefix{}, false, nil
		}
		if details.Prefix.Address.Af != ip_types.ADDRESS_IP6 {
			continue
		}
		addr := netip.AddrFrom16(details.Prefix.Address.Un.GetIP6())
		if addr != target {
			continue
		}
		prefix := netip.PrefixFrom(addr, int(details.Prefix.Len))
		if !prefix.IsValid() {
			return netip.Prefix{}, false, fmt.Errorf("invalid IPv6 prefix length %d for %s on sw_if_index %d", details.Prefix.Len, addr, idx)
		}
		return prefix, true, nil
	}
}

// hasExactPrefixLocked reports whether VPP already holds the exact (addr, bits)
// prefix on idx. Used by ReplaceAddressWithLifetime to distinguish an
// idempotent refresh (DUPLICATE_IF_ADDRESS on the same interface with the same
// prefix length) from a conflict on another interface or with a different
// prefix length. The caller MUST hold opMu and addressMu.
func (b *vppBackendImpl) hasExactPrefixLocked(idx interface_types.InterfaceIndex, want netip.Prefix) (bool, error) {
	wantAddr := want.Addr().Unmap()
	isIPv6 := wantAddr.Is6()
	ctx := b.ch.SendMultiRequest(&ip.IPAddressDump{SwIfIndex: idx, IsIPv6: isIPv6})
	// Bounded by VPP: the dump ends with its last-reply marker.
	for {
		details := &ip.IPAddressDetails{}
		last, err := ctx.ReceiveReply(details)
		if err != nil {
			return false, fmt.Errorf("IPAddressDump(sw_if_index %d, ipv6 %t): %w", idx, isIPv6, err)
		}
		if last {
			return false, nil
		}
		var gotAddr netip.Addr
		switch details.Prefix.Address.Af {
		case ip_types.ADDRESS_IP4:
			gotAddr = netip.AddrFrom4(details.Prefix.Address.Un.GetIP4())
		case ip_types.ADDRESS_IP6:
			gotAddr = netip.AddrFrom16(details.Prefix.Address.Un.GetIP6())
		default: // VPP's address family set is open; skip unknown families.
			continue
		}
		if gotAddr == wantAddr && int(details.Prefix.Len) == want.Bits() {
			return true, nil
		}
	}
}
