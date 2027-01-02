// Design: docs/research/vpp-deployment-reference.md -- VPP interface event delivery
// Overview: ifacevpp.go -- VPP Backend implementation
// Related: query.go -- SwInterfaceDump used for initial name-map seed
// Related: dad.go -- ip6_dad event subscription, state tracking, and duplicate removal

package ifacevpp

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.fd.io/govpp/api"
	interfaces "go.fd.io/govpp/binapi/interface"
	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/plugins/iface/vpp/binapi/ip6_dad"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/ze"
)

var errIfacevppStartmonitorRequiresNonNilEvent = errors.New("ifacevpp: StartMonitor requires non-nil event bus")

// monitor drives the VPP interface event loop and its asynchronous look
// worker. It subscribes to sw_interface_event notifications via
// WantInterfaceEvents + GoVPP SubscribeNotification; deletions run directly
// on the event goroutine while all other interface events trigger the look
// worker to dump VPP's SwInterfaceDetails and emit (namespace, up/down, JSON)
// transitions matching ifacenetlink.
//
// start MUST be called exactly once. stop MUST be called after a successful
// start to release subscriptions and join all worker goroutines. stop is
// safe to call multiple times.
type monitor struct {
	b                    *vppBackendImpl
	eventBus             ze.EventBus
	subMu                sync.Mutex
	ownedCh              api.Channel
	sub                  api.SubscriptionCtx
	notif                chan api.Message
	dadSub               api.SubscriptionCtx
	dadNotif             chan api.Message
	dupCh                chan dadKey
	dupDone              chan struct{}
	stopped              chan struct{}
	done                 chan struct{}
	lookDone             chan struct{}
	stopOnce             sync.Once
	unsubOnce            sync.Once
	replay               chan struct{} // Depth one: simultaneous requests coalesce.
	adoptedCh            chan struct{}
	unsubscribeReplay    func()
	unsubscribeDown      func()
	unsubscribeWithdrawn func()
	unsubscribeRecovered func()
	unsubscribeAdopted   func()
	connMu               sync.Mutex
	connGen              uint64
	hasConnGen           bool
	lookMu               sync.Mutex
	lifecycleQueue       []lifecycleOp
	lookPending          bool
	recoveryOwed         bool
	recoveryWaitWake     bool
	lookWarned           bool
	lookWake             chan struct{}
	// publicationMu orders replay, announced state transitions, address
	// mutations, withdrawal/recovery publication, and interface deletion.
	// addresses holds only addresses on current VPP interfaces, seeded from
	// the API and reclaimed on removal or deletion.
	publicationMu sync.Mutex
	withdrawn     bool
	addresses     map[addressKey]addrEventPayload
	announced     map[uint32]announcedState
	mutSeq        uint64
	indexMutSeq   map[uint32]uint64
	// emitWarnMu guards emitWarned, which rate-limits repeated EventBus marshal
	// or emit failures to one WARN per (eventType, stage) until a subsequent
	// emit of that eventType succeeds. Bounded by the closed set of interface
	// event types times two stages.
	emitWarnMu    sync.Mutex
	emitWarned    map[string]bool
	hasEmitWarned atomic.Bool
}

type addressKey struct {
	index  interface_types.InterfaceIndex
	prefix netip.Prefix
}

// linkEventPayload matches the shape ifacenetlink emits on (interface,
// created/up/down). Keeping both backends on the same JSON keeps downstream
// subscribers (bgp/reactor, logging, web UI) backend-agnostic.
//
// MTU is omitted rather than reported as 0: no VPP create reply and no
// sw_interface_event carries the MTU, and a 0 would read as a real value.
type linkEventPayload struct {
	Name  string `json:"name"`
	Unit  int    `json:"unit"`
	Type  string `json:"type"`
	Index int    `json:"index"`
	MTU   int    `json:"mtu,omitempty"`
}

// addrEventPayload matches the shape ifacenetlink emits on (interface,
// addr-added/addr-removed), for the same reason as linkEventPayload.
type addrEventPayload struct {
	Name         string `json:"name"`
	Unit         int    `json:"unit"`
	Index        int    `json:"index"`
	Address      string `json:"address"`
	PrefixLength int    `json:"prefix-length"`
	Family       string `json:"family"`
	Origin       string `json:"origin,omitempty"`
	TableID      uint32 `json:"table-id,omitempty"`
}

func (b *vppBackendImpl) instanceTableForEmit(idx interface_types.InterfaceIndex) uint32 {
	if b.backendState == nil {
		return 0
	}
	b.ifTablesMu.RLock()
	tableID := b.ifTables[uint32(idx)]
	b.ifTablesMu.RUnlock()
	if iprule.VRFTables.Contains(tableID) {
		return tableID
	}
	return 0
}

// emitAddress announces an address change the backend has just made.
//
// VPP sends no notification for an interface address, so no monitor event can
// report one. The binary API call is synchronous: a zero retval means the
// address is on (or off) the interface when the call returns. So the backend
// announces it itself, after that reply. Without it, the config transaction
// waits for (interface, addr-added) until its settlement timeout and rolls the
// whole reload back, and every other consumer of the event (the BGP listener
// start, connected routes) never learns of the address.
//
// Nothing is emitted before StartMonitor has given the backend an event bus.
func (b *vppBackendImpl) emitAddress(eventType, ifaceName string, idx interface_types.InterfaceIndex, prefix netip.Prefix) {
	isAdd := eventType == ifaceevents.EventAddrAdded
	b.emitAddressWithTable(isAdd, ifaceName, idx, prefix, b.instanceTableForEmit(idx))
}

func (b *vppBackendImpl) emitAddressWithTable(isAdd bool, ifaceName string, idx interface_types.InterfaceIndex, prefix netip.Prefix, tableID uint32) {
	b.monMu.Lock()
	m := b.mon
	b.monMu.Unlock()
	if m == nil {
		return
	}
	parent, unit := splitUnit(ifaceName)
	family := "ipv6"
	if prefix.Addr().Is4() {
		family = "ipv4"
	}
	var instanceTable uint32
	eventType := ifaceevents.EventAddrAdded
	if !isAdd {
		eventType = ifaceevents.EventAddrRemoved
	}
	if iprule.VRFTables.Contains(tableID) {
		instanceTable = tableID
		if isAdd {
			eventType = ifaceevents.EventInstanceAddrAdded
		} else {
			eventType = ifaceevents.EventInstanceAddrRemoved
		}
	}
	payload := addrEventPayload{
		Name:         parent,
		Unit:         unit,
		Index:        int(idx),
		Address:      prefix.Addr().String(),
		PrefixLength: prefix.Bits(),
		Family:       family,
		Origin:       "static",
		TableID:      instanceTable,
	}
	m.publicationMu.Lock()
	defer m.publicationMu.Unlock()
	select {
	case <-m.stopped:
		return
	default:
	}
	key := addressKey{index: idx, prefix: prefix}
	if isAdd {
		m.addresses[key] = payload
	} else {
		delete(m.addresses, key)
	}
	m.emit(eventType, payload)
}

// clearMonitorAddresses synchronously removes monitor-retained addresses for
// idx right after DeleteInterface deletes idx in VPP. Doing this before
// DeleteInterface returns prevents a delayed SwInterfaceEvent(Deleted) from
// wiping addresses of a later interface that reuses idx.
func (b *vppBackendImpl) clearMonitorAddresses(idx interface_types.InterfaceIndex) {
	b.monMu.Lock()
	m := b.mon
	b.monMu.Unlock()
	if m == nil {
		return
	}
	m.clearAddresses(idx)
}

func (m *monitor) clearAddresses(idx interface_types.InterfaceIndex) {
	m.publicationMu.Lock()
	defer m.publicationMu.Unlock()
	select {
	case <-m.stopped:
		return
	default:
	}
	for key, payload := range m.addresses {
		if key.index == idx {
			delete(m.addresses, key)
			m.emit(ifaceevents.EventAddrRemoved, payload)
		}
	}
}

// emitCreated announces an interface the backend has just created.
//
// VPP sends a sw_interface_event without the ADMIN_UP flag when an interface is
// created, which carries no creation indication (VPP sends the same shape for
// other state changes, so non-deletion events only trigger the look worker).
// Because no sw_interface_event announces creation, the backend announces
// EventCreated itself once every step of the create has succeeded. Without it,
// the config transaction waits for (interface, created) on an add-interface
// operation until its settlement timeout and rolls the whole reload back, and
// the interface resolver never learns that the link appeared.
//
// The name is the full ze name ("xe0.100" for a VLAN unit, unit 0), which is
// how ifacenetlink names a created link. kind is the ze interface type.
//
// Nothing is emitted before StartMonitor has given the backend an event bus.
func (b *vppBackendImpl) emitCreated(name, kind string, idx interface_types.InterfaceIndex) {
	b.monMu.Lock()
	m := b.mon
	b.monMu.Unlock()
	if m == nil {
		return
	}
	m.emit(ifaceevents.EventCreated, linkEventPayload{
		Name:  name,
		Type:  kind,
		Index: int(idx),
	})
}

// splitUnit splits "<parent>.<unit>" the way ifacenetlink names a VLAN unit
// in its address events. A name with no numeric suffix is unit 0.
func splitUnit(name string) (parent string, unit int) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return name, 0
	}
	n, err := strconv.Atoi(name[dot+1:])
	if err != nil || n < 0 {
		return name, 0
	}
	return name[:dot], n
}

// stateEventPayload matches ifacenetlink's (interface, up/down) shape for
// non-creation transitions.
type stateEventPayload struct {
	Name  string `json:"name"`
	Unit  int    `json:"unit"`
	Index int    `json:"index"`
}

// StartMonitor begins delivering VPP interface events to the EventBus.
// Registration uses WantInterfaceEvents with PID=0 (VPP fills in the
// caller's PID server-side); the goroutine runs until StopMonitor closes
// the subscription.
func (b *vppBackendImpl) StartMonitor(eb ze.EventBus) error {
	if eb == nil {
		return errIfacevppStartmonitorRequiresNonNilEvent
	}
	if err := b.ensureChannel(); err != nil {
		return err
	}
	// The monitor outlives a commit, so it never holds the view of one.
	return b.keep(b.shared().startMonitor(eb))
}

// startMonitor is StartMonitor on the shared handle, whose channel is ready.
func (b *vppBackendImpl) startMonitor(eb ze.EventBus) error {
	sawPipe := b.hasPipes()
	b.monLifecycleMu.Lock()
	defer b.monLifecycleMu.Unlock()
	b.addressMu.Lock()
	b.monMu.Lock()
	// Idempotent: a second StartMonitor after a first success is a no-op.
	// This is important because the iface register-time code retries
	// StartMonitor on vppevents.EventConnected when the initial attempt
	// fired too early (backend not ready); the retry must not error out
	// after the backend has reconnected and monitor was already installed.
	if b.mon != nil {
		b.monMu.Unlock()
		b.addressMu.Unlock()
		return nil
	}

	m := &monitor{
		b:           b,
		eventBus:    eb,
		notif:       make(chan api.Message, 64),
		stopped:     make(chan struct{}),
		done:        make(chan struct{}),
		lookDone:    make(chan struct{}),
		replay:      make(chan struct{}, 1),
		adoptedCh:   make(chan struct{}, 1),
		lookWake:    make(chan struct{}, 1),
		announced:   make(map[uint32]announcedState),
		indexMutSeq: make(map[uint32]uint64),
		addresses:   make(map[addressKey]addrEventPayload),
	}
	if set, ok := b.ch.(*channelSet); ok {
		gen, err := set.connection()
		if err != nil {
			b.monMu.Unlock()
			b.addressMu.Unlock()
			return fmt.Errorf("ifacevpp: monitor connection: %w", err)
		}
		m.setConnGen(gen)
	}
	b.names.forgetReleased()
	sub, err := b.ch.SubscribeNotification(m.notif, &interfaces.SwInterfaceEvent{})
	if err != nil {
		b.monMu.Unlock()
		b.addressMu.Unlock()
		return fmt.Errorf("ifacevpp: SubscribeNotification: %w", err)
	}
	m.sub = sub

	req := &interfaces.WantInterfaceEvents{EnableDisable: 1}
	reply := &interfaces.WantInterfaceEventsReply{}
	if err := b.ch.SendRequest(req).ReceiveReply(reply); err != nil {
		_ = sub.Unsubscribe() //nolint:errcheck // cleanup path
		b.monMu.Unlock()
		b.addressMu.Unlock()
		return fmt.Errorf("ifacevpp: WantInterfaceEvents enable: %w", err)
	}
	if reply.Retval != 0 {
		_ = sub.Unsubscribe() //nolint:errcheck // cleanup path
		b.monMu.Unlock()
		b.addressMu.Unlock()
		return fmt.Errorf("ifacevpp: WantInterfaceEvents retval=%d", reply.Retval)
	}

	m.unsubscribeReplay = ifaceevents.AddressReplayRequest.Subscribe(eb, m.requestReplay)
	m.unsubscribeDown = b.linkHold().RegisterTerminalDownListener(m.handleTerminalDown)
	m.unsubscribeWithdrawn = eb.Subscribe(vppevents.Namespace, vppevents.EventWithdrawn, events.AsString(func(_ string) {
		m.enqueueWithdrawn()
	}))
	m.unsubscribeRecovered = eb.Subscribe(vppevents.Namespace, vppevents.EventRecovered, events.AsString(func(_ string) {
		m.enqueueRecovered()
	}))
	m.unsubscribeAdopted = eb.Subscribe(vppevents.Namespace, vppevents.EventAdopted, events.AsString(func(_ string) {
		m.signalWake(m.adoptedCh)
	}))

	details, err := m.dumpAllBound()
	if err != nil {
		return m.abortStartupLocked(sub, err, "The VPP interface monitor could not read its initial interfaces",
			"Connected routes need a complete interface address inventory")
	}
	pipeParents, err := m.pipeParentsForDetailsBound(details, sawPipe)
	if err != nil {
		return m.abortStartupLocked(sub, err, "The VPP interface monitor could not read pipe interfaces",
			"Connected routes need a complete interface inventory")
	}
	seededAddrs, err := m.readAddressesMapBound(details, pipeParents)
	if err != nil {
		return m.abortStartupLocked(sub, err, "The VPP interface monitor could not read its initial addresses",
			"Connected routes need a complete interface address inventory")
	}
	m.addresses = seededAddrs

	var pendingUps []stateEventPayload
	if vppIsWithdrawn() {
		m.withdrawn = true
		_ = m.b.drainWaitedBeforeMonitorLocked()
	} else {
		m.seedAnnouncedLocked(details, pipeParents)
		pendingUps = m.collectMissedUpsLocked(details, pipeParents)
	}
	m.startDAD()
	b.mon = m

	go m.run()
	go m.runLook()
	b.monMu.Unlock()
	b.addressMu.Unlock()

	if len(pendingUps) > 0 {
		m.publicationMu.Lock()
		select {
		case <-m.stopped:
		default:
			if !vppIsWithdrawn() {
				for _, payload := range pendingUps {
					m.emit(ifaceevents.EventUp, payload)
				}
			}
		}
		m.publicationMu.Unlock()
	}
	return nil
}

// StopMonitor halts the monitor goroutine and unsubscribes. Safe to call
// when no monitor is running.
func (b *vppBackendImpl) StopMonitor() {
	b.monLifecycleMu.Lock()
	defer b.monLifecycleMu.Unlock()
	b.addressMu.Lock()
	b.monMu.Lock()
	m := b.mon
	if m != nil {
		b.snapshotWaitingOnMonitorStopLocked()
	}
	b.mon = nil
	b.monMu.Unlock()
	b.addressMu.Unlock()
	if m == nil {
		return
	}
	m.stop()
}

// stop disables event delivery on the VPP side, unsubscribes from the
// GoVPP channel, and waits for the dispatch and duplicate-removal goroutines
// to drain. It MUST close only stopped: GoVPP owns closing notif and dadNotif
// during Unsubscribe. run MUST join even when an unsuccessful unsubscribe
// leaves notif open.
func (m *monitor) unsubscribeAll() {
	m.unsubOnce.Do(func() {
		if m.unsubscribeReplay != nil {
			m.unsubscribeReplay()
		}
		if m.unsubscribeDown != nil {
			m.unsubscribeDown()
		}
		if m.unsubscribeWithdrawn != nil {
			m.unsubscribeWithdrawn()
		}
		if m.unsubscribeRecovered != nil {
			m.unsubscribeRecovered()
		}
		if m.unsubscribeAdopted != nil {
			m.unsubscribeAdopted()
		}
	})
}

func (m *monitor) stop() {
	m.stopOnce.Do(func() {
		m.b.dad.reset()
		m.unsubscribeAll()
		m.publicationMu.Lock()
		close(m.stopped)
		m.publicationMu.Unlock()
		m.signalLookWake()

		m.subMu.Lock()
		ch := m.ownedCh
		if ch == nil {
			ch = m.b.ch
		}
		sub := m.sub
		dadSub := m.dadSub
		m.subMu.Unlock()

		if ch != nil {
			req := &interfaces.WantInterfaceEvents{EnableDisable: 0}
			reply := &interfaces.WantInterfaceEventsReply{}
			_ = ch.SendRequest(req).ReceiveReply(reply) //nolint:errcheck // best-effort on stop
		}

		if sub != nil {
			_ = sub.Unsubscribe() //nolint:errcheck // best-effort on stop
		}
		if dadSub != nil {
			if ch != nil {
				dadReq := &ip6_dad.WantIP6DadEvents{EnableDisable: false}
				dadReply := &ip6_dad.WantIP6DadEventsReply{}
				_ = ch.SendRequest(dadReq).ReceiveReply(dadReply) //nolint:errcheck // best-effort on stop
			}
			_ = dadSub.Unsubscribe() //nolint:errcheck // best-effort on stop
		}
		if m.ownedCh != nil && m.ownedCh != m.b.ch {
			m.ownedCh.Close()
		}
	})
	<-m.done
	if m.lookDone != nil {
		<-m.lookDone
	}
	if m.dupDone != nil {
		<-m.dupDone
	}
	m.b.dad.reset()
}

// run dispatches incoming SwInterfaceEvent and IP6DadEvent notifications. It
// MUST drain the queued notifications and join when stop closes stopped, even
// if GoVPP did not close notif. Closing m.notif disables only the link
// notification branch (like dadNotif) so vpp/adopted stays active until stop
// closes m.stopped.
func (m *monitor) run() {
	defer close(m.done)
	defer m.unsubscribeAll()
	dadNotif := m.dadNotif
	for {
		// Prefer the stop signal even if a failed unsubscribe left a
		// producer continuously ready to send.
		select {
		case <-m.stopped:
			m.drainQueued(dadNotif)
			return
		default:
		}
		select {
		case <-m.stopped:
			m.drainQueued(dadNotif)
			return
		case <-m.replay:
			m.replayAddresses()
		case <-m.adoptedCh:
			dadNotif = m.renewAdopted(dadNotif)
		case msg, ok := <-m.notif:
			if !ok {
				m.notif = nil
				continue
			}
			if ev, ok := msg.(*interfaces.SwInterfaceEvent); ok {
				m.safeHandleEvent(ev)
			}
		case msg, ok := <-dadNotif:
			if !ok {
				dadNotif = nil
				continue
			}
			if ev, ok := msg.(*ip6_dad.IP6DadEvent); ok {
				m.safeHandleDADEvent(ev)
			}
		}
	}
}

// drainQueued preserves events queued before successful unsubscribe. Its
// snapshot is bounded by each channel's capacity (64), so a producer still
// sending after an unsuccessful unsubscribe cannot keep shutdown alive
// indefinitely.
func (m *monitor) drainQueued(dadNotif chan api.Message) {
	for queued := len(m.notif); queued > 0; queued-- {
		msg, ok := <-m.notif
		if !ok {
			break
		}
		if ev, ok := msg.(*interfaces.SwInterfaceEvent); ok {
			m.safeHandleEvent(ev)
		}
	}
	if dadNotif == nil {
		return
	}
	for queued := len(dadNotif); queued > 0; queued-- {
		msg, ok := <-dadNotif
		if !ok {
			return
		}
		if ev, ok := msg.(*ip6_dad.IP6DadEvent); ok {
			m.safeHandleDADEvent(ev)
		}
	}
}

// safeHandleEvent shields the event loop from a panicking consumer so one
// bad event cannot kill the monitor.
func (m *monitor) safeHandleEvent(ev *interfaces.SwInterfaceEvent) {
	defer func() {
		if r := recover(); r != nil {
			logger().Error("ifacevpp monitor: panic in event handler",
				"code", codeDoctorVPPMonitorEmit, "panic", r, "stack", string(debug.Stack()))
		}
	}()
	m.handleEvent(ev)
}

// handleEvent processes VPP sw_interface_event notifications. Deletions run
// directly on the event goroutine (draining retained addresses before emitting
// down, or evicting a reused index when VPP reports a new occupant). Every
// other event asks the look worker to inspect fresh SwInterfaceDetails rather
// than deriving link state from ev.Flags.
//
// NEVER acquires opMu: lock ordering puts opMu strictly outside publicationMu
// and names.mu.
func (m *monitor) handleEvent(ev *interfaces.SwInterfaceEvent) {
	idx := uint32(ev.SwIfIndex)
	if !ev.Deleted {
		m.requestLook()
		return
	}
	// Ze-initiated delete: DeleteInterface already synchronously cleared
	// the prior occupant's addresses and marked released[idx]. A delayed
	// ev.Deleted MUST NOT wipe a newly created occupant's addresses or
	// emit a spurious EventDown for it.
	if m.b.names.consumeReleased(idx) {
		return
	}
	// Unexpected external delete: probe VPP before touching m.addresses
	// or emitting EventDown in case VPP already reused idx for a new live
	// occupant before this notification arrived.
	if details, err := m.dumpByIndexOptionalBound(ev.SwIfIndex); err == nil {
		m.b.evictStaleAtLiveIndex(ev.SwIfIndex, details)
		m.noteIndexMutated(idx)
		m.requestLook()
		return
	}
	m.b.dad.clearIndex(ev.SwIfIndex)
	m.b.linkHold().OnDeleted(idx)
	m.publicationMu.Lock()
	defer m.publicationMu.Unlock()
	name := m.interfaceName(idx, "")
	for key, payload := range m.addresses {
		if uint32(key.index) == idx {
			delete(m.addresses, key)
			m.emit(ifaceevents.EventAddrRemoved, payload)
		}
	}
	m.noteIndexMutatedLocked(idx)
	reportedName, wasReleased := m.b.names.removeReported(idx)
	if wasReleased {
		return
	}
	if reportedName != "" {
		name = reportedName
	}
	m.emit(ifaceevents.EventDown, linkEventPayload{
		Name: name, Index: int(idx),
	})
}

func (m *monitor) seedAnnouncedLocked(details []interfaces.SwInterfaceDetails, pipeParents map[interface_types.InterfaceIndex]bool) {
	if m.announced == nil {
		m.announced = make(map[uint32]announcedState)
	}
	for i := range details {
		if shouldSkipMonitorDetails(&details[i], pipeParents) {
			continue
		}
		if detailsIsUp(&details[i]) {
			m.announced[uint32(details[i].SwIfIndex)] = announcedUp
		}
	}
}

// handleTerminalDown emits one interface/down event when LinkHold reports that
// Ze has no further try to raise a link that Ze has not yet announced.
func (m *monitor) handleTerminalDown(link vppcomp.WaitingLink) {
	if link.Owner != m.b.linkOwnerID() {
		return
	}
	m.publicationMu.Lock()
	defer m.publicationMu.Unlock()
	select {
	case <-m.stopped:
		return
	default:
	}
	if m.withdrawn {
		return
	}
	if vppIsWithdrawn() {
		return
	}
	if _, hasEntry := m.announced[link.SwIfIndex]; hasEntry {
		return
	}
	if m.announced == nil {
		m.announced = make(map[uint32]announcedState)
	}
	m.announced[link.SwIfIndex] = announcedDown
	name := m.interfaceName(link.SwIfIndex, link.Name)
	m.emit(ifaceevents.EventDown, stateEventPayload{
		Name: name, Index: int(link.SwIfIndex),
	})
}

// collectMissedUpsLocked checks live VPP interface flags from details against
// links that waited before this monitor started, returning EventUp payloads
// for any link that is now up in VPP (both ADMIN_UP and link-up flags). The
// caller MUST hold b.monMu.
func (m *monitor) collectMissedUpsLocked(details []interfaces.SwInterfaceDetails, pipeParents map[interface_types.InterfaceIndex]bool) []stateEventPayload {
	waited := m.b.drainWaitedBeforeMonitorLocked()
	if len(waited) == 0 {
		return nil
	}
	var ups []stateEventPayload
	for i := range details {
		if shouldSkipMonitorDetails(&details[i], pipeParents) {
			continue
		}
		idx := uint32(details[i].SwIfIndex)
		savedName, ok := waited[idx]
		if !ok {
			continue
		}
		if !detailsIsUp(&details[i]) {
			continue
		}
		if m.announced == nil {
			m.announced = make(map[uint32]announcedState)
		}
		m.announced[idx] = announcedUp
		name, hasName := m.b.names.lookupName(idx)
		if !hasName {
			if savedName == "" {
				name = m.interfaceName(idx, trimCString(details[i].InterfaceName))
			} else {
				name = savedName
			}
		}
		ups = append(ups, stateEventPayload{
			Name: name, Index: int(idx),
		})
	}
	return ups
}

func (m *monitor) abortStartupLocked(sub api.SubscriptionCtx, err error, summary, impact string) error {
	m.unsubscribeAll()
	disable := &interfaces.WantInterfaceEvents{EnableDisable: 0}
	_ = m.b.ch.SendRequest(disable).ReceiveReply(&interfaces.WantInterfaceEventsReply{}) //nolint:errcheck // failed startup releases its notification request
	_ = sub.Unsubscribe()                                                                //nolint:errcheck // failed startup releases its subscription
	m.b.monMu.Unlock()
	m.b.addressMu.Unlock()
	return opererr.Wrap(err, summary, impact, "ze show errors")
}

func (m *monitor) signalWake(ch chan struct{}) {
	if ch == nil {
		return
	}
	select {
	case <-m.stopped:
		return
	default:
	}
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (m *monitor) requestReplay() {
	m.signalWake(m.replay)
}

func (m *monitor) sortedAddressKeysLocked() []addressKey {
	keys := make([]addressKey, 0, len(m.addresses))
	for k := range m.addresses {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b addressKey) int {
		if c := cmp.Compare(a.index, b.index); c != 0 {
			return c
		}
		return cmp.Compare(a.prefix.String(), b.prefix.String())
	})
	return keys
}

// publishWithdrawn announces addr-removed (and instance-addr-removed for
// named instances) for every held address, then down for every known VPP
// interface, without clearing b.names so connected withdraws connected routes
// and protocols learn the data plane is withdrawn (D-8). When ignoreStopped
// is true, a queued withdrawal finishes even after stop closed m.stopped.
func (m *monitor) publishWithdrawn(ignoreStopped bool) {
	m.publicationMu.Lock()
	defer m.publicationMu.Unlock()
	if !ignoreStopped {
		select {
		case <-m.stopped:
			return
		default:
		}
	}
	m.withdrawn = true

	for _, key := range m.sortedAddressKeysLocked() {
		payload := m.addresses[key]
		if iprule.VRFTables.Contains(payload.TableID) {
			m.emit(ifaceevents.EventInstanceAddrRemoved, payload)
		} else {
			m.emit(ifaceevents.EventAddrRemoved, payload)
		}
	}

	ifaces := make(map[uint32]string)
	for _, entry := range m.b.names.snapshot() {
		ifaces[entry.index] = entry.name
	}
	for key := range m.addresses {
		idx := uint32(key.index)
		if _, ok := ifaces[idx]; !ok {
			ifaces[idx] = m.interfaceName(idx, "")
		}
	}
	for idx := range m.announced {
		if _, ok := ifaces[idx]; !ok {
			ifaces[idx] = m.interfaceName(idx, "")
		}
	}

	if m.announced == nil {
		m.announced = make(map[uint32]announcedState)
	}
	indices := slices.Sorted(maps.Keys(ifaces))
	for _, idx := range indices {
		m.announced[idx] = announcedDown
		m.emit(ifaceevents.EventDown, stateEventPayload{
			Name:  ifaces[idx],
			Index: int(idx),
		})
	}
}

// publishRecovered refreshes live interface and address state from VPP and
// replays EventUp (for every link passing detailsIsUp) and EventAddrAdded /
// EventInstanceAddrAdded on recovery after a withdrawal. If any VPP read
// fails, m.addresses and m.announced are left intact and the caller keeps
// recovery owed.
func (m *monitor) publishRecovered() error {
	sawPipe := m.b.hasPipes()
	m.publicationMu.Lock()
	defer m.publicationMu.Unlock()
	select {
	case <-m.stopped:
		return nil
	default:
	}
	if vppIsWithdrawn() {
		m.withdrawn = true
		return nil
	}

	details, err := m.dumpAllBound()
	if err != nil {
		return err
	}
	pipeParents, err := m.pipeParentsForDetailsBound(details, sawPipe)
	if err != nil {
		return err
	}
	newAddrs, err := m.readAddressesMapBound(details, pipeParents)
	if err != nil {
		return err
	}
	if vppIsWithdrawn() {
		m.withdrawn = true
		return nil
	}

	m.withdrawn = false
	m.addresses = newAddrs
	clear(m.announced)
	if m.announced == nil {
		m.announced = make(map[uint32]announcedState)
	}

	for i := range details {
		d := &details[i]
		if shouldSkipMonitorDetails(d, pipeParents) {
			continue
		}
		if !detailsIsUp(d) {
			continue
		}
		idx := uint32(d.SwIfIndex)
		m.announced[idx] = announcedUp
		m.emit(ifaceevents.EventUp, stateEventPayload{
			Name:  m.interfaceName(idx, trimCString(d.InterfaceName)),
			Index: int(idx),
		})
	}

	for _, key := range m.sortedAddressKeysLocked() {
		payload := m.addresses[key]
		if iprule.VRFTables.Contains(payload.TableID) {
			m.emit(ifaceevents.EventInstanceAddrAdded, payload)
		} else {
			m.emit(ifaceevents.EventAddrAdded, payload)
		}
	}
	return nil
}

// renewAdopted opens a fresh GoVPP notification channel on the adopted VPP
// connection, renews SwInterfaceEvent (and DAD if active), re-issues
// WantInterfaceEvents{EnableDisable: 1}, updates the monitor's allowed
// connection generation, and triggers a look for anything that changed (V-6).
func (m *monitor) renewAdopted(dadNotif chan api.Message) chan api.Message {
	select {
	case <-m.stopped:
		return dadNotif
	default:
	}
	set, isSet := m.b.ch.(*channelSet)
	var newGen uint64
	if isSet {
		var genErr error
		newGen, genErr = set.connection()
		if genErr != nil {
			logger().Warn("ifacevpp monitor: no connection when renewing interface events on adoption",
				"code", codeDoctorVPPMonitorEmit, "err", genErr)
			return dadNotif
		}
	}
	newCh, owned, err := m.openAdoptChannel()
	if err != nil {
		logger().Warn("ifacevpp monitor: could not open channel to renew interface events on adoption",
			"code", codeDoctorVPPMonitorEmit, "err", err)
		return dadNotif
	}
	notif := make(chan api.Message, 64)
	sub, err := newCh.SubscribeNotification(notif, &interfaces.SwInterfaceEvent{})
	if err != nil {
		if owned && newCh != nil {
			newCh.Close()
		}
		logger().Warn("ifacevpp monitor: SubscribeNotification failed on adoption",
			"code", codeDoctorVPPMonitorEmit, "err", err)
		return dadNotif
	}
	req := &interfaces.WantInterfaceEvents{EnableDisable: 1}
	reply := &interfaces.WantInterfaceEventsReply{}
	if err := newCh.SendRequest(req).ReceiveReply(reply); err != nil {
		_ = sub.Unsubscribe() //nolint:errcheck // cleanup path
		if owned && newCh != nil {
			newCh.Close()
		}
		logger().Warn("ifacevpp monitor: WantInterfaceEvents enable failed on adoption",
			"code", codeDoctorVPPMonitorEmit, "err", err)
		return dadNotif
	}
	if reply.Retval != 0 {
		_ = sub.Unsubscribe() //nolint:errcheck // cleanup path
		if owned && newCh != nil {
			newCh.Close()
		}
		logger().Warn("ifacevpp monitor: WantInterfaceEvents enable rejected on adoption",
			"code", codeDoctorVPPMonitorEmit, "retval", reply.Retval)
		return dadNotif
	}

	var newDADSub api.SubscriptionCtx
	var nextDADNotif chan api.Message
	if dadNotif != nil {
		nextDADNotif = make(chan api.Message, 64)
		var dadErr error
		newDADSub, dadErr = newCh.SubscribeNotification(nextDADNotif, &ip6_dad.IP6DadEvent{})
		if dadErr != nil {
			nextDADNotif = nil
			newDADSub = nil
		} else {
			dadReq := &ip6_dad.WantIP6DadEvents{EnableDisable: true}
			dadReply := &ip6_dad.WantIP6DadEventsReply{}
			if err := newCh.SendRequest(dadReq).ReceiveReply(dadReply); err != nil {
				_ = newDADSub.Unsubscribe() //nolint:errcheck // cleanup path
				newDADSub = nil
				nextDADNotif = nil
			}
		}
	}

	if isSet {
		if lostErr := set.lost(newGen); lostErr != nil {
			_ = sub.Unsubscribe() //nolint:errcheck // cleanup path
			if newDADSub != nil {
				_ = newDADSub.Unsubscribe() //nolint:errcheck // cleanup path
			}
			if owned && newCh != nil {
				newCh.Close()
			}
			logger().Warn("ifacevpp monitor: adopted connection changed before renewal finished",
				"code", codeDoctorVPPMonitorEmit, "err", lostErr)
			return dadNotif
		}
		m.setConnGen(newGen)
	}

	m.subMu.Lock()
	oldSub := m.sub
	oldDADSub := m.dadSub
	oldOwned := m.ownedCh
	m.sub = sub
	m.notif = notif
	if newDADSub != nil {
		m.dadSub = newDADSub
	}
	if owned {
		m.ownedCh = newCh
	} else {
		m.ownedCh = nil
	}
	m.subMu.Unlock()

	if oldSub != nil {
		_ = oldSub.Unsubscribe() //nolint:errcheck // best-effort cleanup of retired subscription
	}
	if oldDADSub != nil && newDADSub != nil {
		_ = oldDADSub.Unsubscribe() //nolint:errcheck // best-effort cleanup of retired DAD subscription
	}
	if oldOwned != nil && oldOwned != m.b.ch {
		oldOwned.Close()
	}
	m.requestLook()
	if nextDADNotif != nil {
		return nextDADNotif
	}
	return dadNotif
}

func (m *monitor) openAdoptChannel() (api.Channel, bool, error) {
	if m.b.adoptChannelFn != nil {
		ch, err := m.b.adoptChannelFn()
		return ch, true, err
	}
	if connector := getActiveConnector(); connector != nil && connector.IsConnected() {
		ch, err := connector.NewChannel()
		return ch, true, err
	}
	if set, ok := m.b.ch.(*channelSet); ok && set.open != nil {
		ch, err := set.open()
		return ch, true, err
	}
	if m.b.ch != nil {
		return m.b.ch, false, nil
	}
	return nil, false, errors.New("no channel available")
}

func (m *monitor) replayAddresses() {
	m.publicationMu.Lock()
	defer m.publicationMu.Unlock()
	select {
	case <-m.stopped:
		return
	default:
	}
	for _, key := range m.sortedAddressKeysLocked() {
		payload := m.addresses[key]
		if iprule.VRFTables.Contains(payload.TableID) {
			m.emit(ifaceevents.EventInstanceAddrAdded, payload)
		} else {
			m.emit(ifaceevents.EventAddrAdded, payload)
		}
	}
}

const (
	reportSourceIface      = "iface"
	vppMonitorEmitWindow   = time.Minute
	fixVPPMonitorEmit      = "ze show interface; ze show doctor"
	vppMonitorStageMarshal = "marshal"
	vppMonitorStageEmit    = "emit"
)

// emit marshals payload and publishes it on the EventBus under the iface
// namespace. A marshal or emit failure is warned and raised on the report bus
// once per (eventType, stage) until a later emit of eventType succeeds so a
// single failure does not silence the stream or flood the log.
func (m *monitor) emit(eventType string, payload any) {
	if m.eventBus == nil {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		m.reportEmitFailed(vppMonitorStageMarshal, eventType, err)
		return
	}
	if _, err := m.eventBus.Emit(ifaceevents.Namespace, eventType, string(data)); err != nil {
		m.reportEmitFailed(vppMonitorStageEmit, eventType, err)
		return
	}
	m.clearEmitWarned(eventType)
}

func (m *monitor) reportEmitFailed(stage, eventType string, err error) {
	key := eventType + ":" + stage
	m.emitWarnMu.Lock()
	if m.emitWarned == nil {
		m.emitWarned = make(map[string]bool)
	}
	already := m.emitWarned[key]
	if !already {
		m.emitWarned[key] = true
		m.hasEmitWarned.Store(true)
	}
	m.emitWarnMu.Unlock()
	if already {
		return
	}
	logger().Warn("ifacevpp monitor: could not publish VPP interface event on the EventBus; downstream subscribers may have missed the state change",
		"event", eventType, "stage", stage, "err", err,
		"fix", fixVPPMonitorEmit, "code", codeDoctorVPPMonitorEmit)
	report.RaiseErrorFixOnce(reportSourceIface, codeDoctorVPPMonitorEmit, key,
		report.FitMessage("VPP interface monitor failed to "+stage+" "+eventType+" event: "+err.Error()),
		fixVPPMonitorEmit, vppMonitorEmitWindow)
}

// reportUnidentified reports a VPP whose process Ze cannot identify, so the next reconnect
// applies the whole interface config again.
func reportUnidentified(err error) {
	const fix = "ze show doctor"
	logger().Warn("ifacevpp: cannot identify the VPP process, so the next reconnect applies the whole interface config again",
		"err", err, "code", codeDoctorVPPIdentity, "fix", fix)
	report.RaiseErrorFixOnce(reportSourceIface, codeDoctorVPPIdentity, "vpp process",
		report.FitMessage("The VPP process cannot be identified, so the next reconnect applies the whole interface config again: "+err.Error()),
		fix, vppMonitorEmitWindow)
}

func (m *monitor) clearEmitWarned(eventType string) {
	if !m.hasEmitWarned.Load() {
		return
	}
	m.emitWarnMu.Lock()
	delete(m.emitWarned, eventType+":"+vppMonitorStageMarshal)
	delete(m.emitWarned, eventType+":"+vppMonitorStageEmit)
	if len(m.emitWarned) == 0 {
		m.hasEmitWarned.Store(false)
	}
	m.emitWarnMu.Unlock()
}
