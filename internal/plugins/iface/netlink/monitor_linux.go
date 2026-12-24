// Design: docs/features/interfaces.md -- Kernel interface monitor
// Overview: ifacenetlink.go -- package hub
// Detail: monitor_instance_linux.go -- the network instance each address is announced in

//go:build linux

package ifacenetlink

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	errIfaceMonitorAlreadyStarted = errors.New("iface monitor: already started")
	errIfaceNetlinkEventBusIsNil  = errors.New("ifacenetlink: event bus is nil")
)

// monitor watches OS interface changes via netlink multicast and emits
// namespaced events on the EventBus. It is a long-lived goroutine, not
// per-event.
//
// start MUST be called exactly once. stop MUST be called after a successful
// start to release resources. stop is safe to call multiple times.
type monitor struct {
	eventBus ze.EventBus
	done     chan struct{}
	stopCh   chan struct{}
	stopFn   sync.Once
	started  atomic.Bool
	ready    chan struct{}
	replay   chan struct{} // Depth one: simultaneous replay requests coalesce.
	// addresses is owned by run and bounded by the addresses currently held
	// on observed interfaces. Removals and link deletion reclaim entries. Each
	// entry remembers the table it was announced in (monitor_instance_linux.go).
	addresses map[addressKey]heldAddress
	// instances and masters are what the link messages said about the network
	// instances (recordLinkPlace). seedLinkNames fills them before run starts,
	// and run owns them after that.
	instances map[int]uint32 // instance device index to its route table
	masters   map[int]int    // link index to its master's index, absent for none
	use       instanceUse    // whether this router has a network instance
	watching  linkWatch      // what the monitor told the process about its watch
	known     sync.Map       // map[int]struct{} — known link indices
	linkNames sync.Map       // map[int]string — index to name, updated by link events
	// routers holds the routers that were announced and not lost. downLinks holds the index
	// of each link whose last message said it is down. seedLinkNames fills downLinks before
	// run starts, and run owns both after that.
	routers   map[neighKey]knownRouter
	downLinks map[int]struct{}
	// linkByIndex asks the kernel for a link the name cache does not hold yet, and
	// on a router with a network instance for the link of each added address
	// (resolveAddrLink, readLinkPlace). It is netlink.LinkByIndex outside tests.
	linkByIndex func(index int) (netlink.Link, error)
	// listLinks lists the links that exist at the start. It is listLinks outside tests.
	listLinks func() ([]netlink.Link, error)
	// ndSock is the RTNLGRP_ND_USEROPT socket; ndDone closes when its reader
	// ends (nduseropt_linux.go).
	ndSock *nl.NetlinkSocket
	ndDone chan struct{}
	// emitWarnMu guards emitWarned, which rate-limits repeated EventBus marshal
	// or emit failures to one WARN per (eventType, stage) until a subsequent
	// emit of that eventType succeeds. Bounded by the closed set of interface
	// event types times two stages.
	emitWarnMu    sync.Mutex
	emitWarned    map[string]bool
	hasEmitWarned atomic.Bool
}

// neighKey identifies a neighbor entry, for the routers here and for
// the neighbor watch (neighbor_watch_linux.go).
type neighKey struct {
	linkIndex int
	ip        string
}

type addressKey struct {
	index  int
	prefix netip.Prefix
}

func newMonitor(eb ze.EventBus) *monitor {
	return &monitor{
		eventBus:    eb,
		done:        make(chan struct{}),
		stopCh:      make(chan struct{}),
		ready:       make(chan struct{}),
		replay:      make(chan struct{}, 1),
		addresses:   make(map[addressKey]heldAddress),
		instances:   make(map[int]uint32),
		masters:     make(map[int]int),
		routers:     make(map[neighKey]knownRouter),
		downLinks:   make(map[int]struct{}),
		use:         processInstanceUse(),
		linkByIndex: netlink.LinkByIndex,
		listLinks:   listLinks,
	}
}

// monitorReceiveBufferBytes is SO_RCVBUF for each of the three netlink sockets
// this monitor subscribes on. Without it they keep the kernel default, which is
// net.core.rmem_default, commonly 208 KiB and not sized for anything in
// particular.
//
// The kernel drops a multicast notification it cannot queue, and the loss
// happens before ze sees it: no amount of care on the reader side recovers a
// notification that was never delivered. A link that flaps rapidly, a bulk
// address change, or a neighbor table churning during a scan all produce
// bursts far faster than a Go channel hand-off, and a router that silently
// misses link-state transitions under exactly those conditions is a real
// operational defect rather than a test artifact.
//
// Measured on the arm64 QEMU VM on 2026-09-04: with the default buffer,
// test/plugin/iface-link-flap-during-commit lost 1054 and 207 notifications in
// two of three runs at 101 transitions per burst, which is well under the 401
// its own header records as where loss had previously been measured.
//
// One MiB, and not forced. SetReceiveBufferSize without the force flag asks for
// the size and the kernel clamps it to net.core.rmem_max, so a host with a
// smaller ceiling gets what it allows rather than an error. The forcing variant
// takes SO_RCVBUFFORCE, needs CAP_NET_ADMIN and overrides the sysctl, which is
// not a decision a monitor should make for the operator.
const monitorReceiveBufferBytes = 1 << 20

func (m *monitor) start() error {
	if !m.started.CompareAndSwap(false, true) {
		return errIfaceMonitorAlreadyStarted
	}

	linkCh := make(chan netlink.LinkUpdate, 64)
	addrCh := make(chan netlink.AddrUpdate, 64)
	neighCh := make(chan netlink.NeighUpdate, 64)

	if err := netlink.LinkSubscribeWithOptions(linkCh, m.stopCh, netlink.LinkSubscribeOptions{
		ReceiveBufferSize: monitorReceiveBufferBytes,
		ErrorCallback:     m.linkMessageLost,
	}); err != nil {
		m.started.Store(false)
		return fmt.Errorf("iface monitor: link subscribe: %w", err)
	}
	// ListExisting dumps every address the kernel already holds through the
	// same subscription, as addr-added events, before the changes that follow.
	// The subscription alone delivers only CHANGES, and the monitor starts
	// after boot-time applyConfig has assigned the operator's addresses, so
	// without the dump no consumer heard of any address that predated it: the
	// connected plugin published no prefix for them, sysrib's resolver could
	// prove no gateway inside them, and a gateway member of a multipath group
	// beside a device-only member was dropped from the group. Zebra reads the
	// same table at startup for the same reason. The dump is requested on the
	// subscribed socket, so an address changed while it runs is never missed;
	// it may be announced twice, which consumers of addr-added already meet
	// when the kernel re-announces an address. The dumped updates wait in
	// addrCh until run starts, after seedLinkNames, so each one resolves its
	// interface name.
	if err := netlink.AddrSubscribeWithOptions(addrCh, m.stopCh, netlink.AddrSubscribeOptions{
		ListExisting:      true,
		ReceiveBufferSize: monitorReceiveBufferBytes,
	}); err != nil {
		m.stopFn.Do(func() { close(m.stopCh) })
		m.started.Store(false)
		return fmt.Errorf("iface monitor: addr subscribe: %w", err)
	}
	if err := netlink.NeighSubscribeWithOptions(neighCh, m.stopCh, netlink.NeighSubscribeOptions{
		ReceiveBufferSize: monitorReceiveBufferBytes,
	}); err != nil {
		m.stopFn.Do(func() { close(m.stopCh) })
		m.started.Store(false)
		return fmt.Errorf("iface monitor: neigh subscribe: %w", err)
	}
	if err := m.startNDUserOpts(); err != nil {
		m.stopFn.Do(func() { close(m.stopCh) })
		m.started.Store(false)
		return fmt.Errorf("iface monitor: nd user option subscribe: %w", err)
	}

	m.seedLinkNames()

	go m.run(linkCh, addrCh, neighCh)
	// StartMonitor MUST return only after the request subscription is live.
	<-m.ready
	return nil
}

// seedLinkNames fills the index->name cache with the links that ALREADY exist.
//
// LinkSubscribe delivers only CHANGES, so without this the cache starts empty
// and stays empty for every interface that predates the monitor. handleAddrUpdate
// resolves an address event's interface through that cache. Before a miss asked
// the kernel (resolveAddrLink), it returned early, so every address event on
// such an interface was silently dropped; the seed still saves the dumped
// addresses one lookup each.
//
// That is not a cosmetic gap. The interface component starts its monitor AFTER
// boot-time applyConfig has already created the configured interfaces
// (internal/component/iface/register.go:430 logs "interface config applied", the
// monitor starts after it), so the dropped set was exactly the operator's own
// interfaces. The config-transaction settlement waiter for an address add blocks
// on that `interface/addr-added` event (internal/component/iface/operation.go:57-65,
// 5s timeout), so a SIGHUP reload changing an interface address always timed out
// and rolled back: the address could not be changed by reload at all. Reproduced
// in QEMU before this fix as
//
//	config apply partial failure: operation interface-add-address-zdiag0-10.77.0.2_24
//	settlement timeout waiting for interface/addr-added 10.77.0.2 after 5s
//
// Seeded AFTER the subscriptions are live so a link appearing between the two is
// still delivered by the subscription; a duplicate Store is harmless.
//
// `m.known` remains empty so the first update still announces each interface.
// handleLinkUpdate also emits that update's carrier state.
//
// A complete list also lets the process know whether the router has a network instance,
// with no request to the kernel (vrfnet.Watching): each device in it is marked, and the
// subscription delivers each later one.
func (m *monitor) seedLinkNames() {
	links, err := m.listLinks()
	if err != nil {
		logger().Warn("iface monitor: could not list the interfaces that exist at the start", "error", err,
			"effect", "none is lost: the monitor asks the kernel for the interface of each address it does not know",
			"fix", "none; if a later warning names an address that was not announced, follow the fix it gives",
			"code", codeDoctorIfaceNetlinkRead)
		raiseNetlinkRead(readSubjectLinksAtStart, "The interface monitor could not list the interfaces, so it asks the kernel for each one", err)
		return
	}
	for _, l := range links {
		attrs := l.Attrs()
		if attrs == nil {
			continue
		}
		m.linkNames.Store(attrs.Index, attrs.Name)
		m.recordLinkPlace(l)
		m.recordCarrier(attrs.Index, isLinkUp(attrs))
	}
	m.watching.begin(m.use.watch)
}

// linkMessageLost is told of each error of the link subscription. The kernel can have
// dropped messages, or one could not be read.
func (m *monitor) linkMessageLost(err error) {
	m.watching.lose()
	logger().Debug("iface monitor: the link subscription reported an error; readers of the network instances ask the kernel from now on", "error", err)
}

func (m *monitor) stop() {
	if !m.started.Load() {
		return
	}
	m.stopFn.Do(func() { close(m.stopCh) })
	if m.ndSock != nil {
		m.ndSock.Close()
		<-m.ndDone
	}
	<-m.done
}

func (m *monitor) run(linkCh <-chan netlink.LinkUpdate, addrCh <-chan netlink.AddrUpdate, neighCh <-chan netlink.NeighUpdate) {
	defer close(m.done)
	defer m.watching.lose()
	unsubscribe := ifaceevents.AddressReplayRequest.Subscribe(m.eventBus, m.requestReplay)
	defer unsubscribe()
	close(m.ready)
	// This owner runs until stop or a producer closes. All address changes
	// and replay publications are serialized here, including link deletion.
	for {
		select {
		case <-m.stopCh:
			return
		default:
		}
		select {
		case <-m.stopCh:
			return
		case <-m.replay:
			for _, held := range m.addresses {
				m.emitAddr(true, held)
			}
		case lu, ok := <-linkCh:
			if !ok {
				return
			}
			m.safeHandleLinkUpdate(lu)
		case au, ok := <-addrCh:
			if !ok {
				return
			}
			m.safeHandleAddrUpdate(au)
		case nu, ok := <-neighCh:
			if !ok {
				return
			}
			m.safeHandleNeighUpdate(nu)
		}
	}
}

func (m *monitor) requestReplay() {
	select {
	case <-m.stopCh:
		return
	default:
	}
	select {
	case m.replay <- struct{}{}:
	default: // One pending replay already covers this request.
	}
}

func (m *monitor) safeHandleLinkUpdate(lu netlink.LinkUpdate) {
	defer func() {
		if r := recover(); r != nil {
			m.watching.lose() // The message can have been the one of an instance.
			logger().Error("iface monitor: panic in link handler",
				"panic", r, "stack", string(debug.Stack()))
		}
	}()
	m.handleLinkUpdate(lu)
}

func (m *monitor) safeHandleAddrUpdate(au netlink.AddrUpdate) {
	defer func() {
		if r := recover(); r != nil {
			logger().Error("iface monitor: panic in addr handler",
				"panic", r, "stack", string(debug.Stack()))
		}
	}()
	m.handleAddrUpdate(au)
}

func (m *monitor) safeHandleNeighUpdate(nu netlink.NeighUpdate) {
	defer func() {
		if r := recover(); r != nil {
			logger().Error("iface monitor: panic in neigh handler",
				"panic", r, "stack", string(debug.Stack()))
		}
	}()
	m.handleNeighUpdate(nu)
}

// linkEventPayload is the JSON payload emitted on (interface, created/down)
// events. The Unit field is always 0 for link events (these describe the
// physical/parent interface; per-unit events use addrEventPayload).
type linkEventPayload struct {
	Name  string `json:"name"`
	Unit  int    `json:"unit"`
	Type  string `json:"type"`
	Index int    `json:"index"`
	MTU   int    `json:"mtu"`
}

// stateEventPayload is the JSON payload emitted on (interface, up/down).
type stateEventPayload struct {
	Name  string `json:"name"`
	Unit  int    `json:"unit"`
	Index int    `json:"index"`
}

// addrEventPayload is the JSON payload emitted on (interface, addr-added/addr-removed).
type addrEventPayload = ifaceevents.AddrPayload

func (m *monitor) handleLinkUpdate(lu netlink.LinkUpdate) {
	attrs := lu.Attrs()
	if attrs == nil {
		return
	}
	name := attrs.Name
	idx := attrs.Index

	m.linkNames.Store(idx, name)

	switch lu.Header.Type {
	case unix.RTM_NEWLINK:
		wasInstance := m.instances[idx]
		m.recordLinkPlace(lu.Link)
		m.followLink(idx, name)
		if m.instances[idx] != wasInstance {
			m.followMembers(idx)
		}
		if _, seen := m.known.LoadOrStore(idx, struct{}{}); !seen {
			m.emit(ifaceevents.EventCreated, linkEventPayload{
				Name: name, Type: lu.Type(), Index: idx, MTU: attrs.MTU,
			})
		}
		// A link can predate this monitor. Its first observed update can be
		// the failure itself, so announcing it must not consume its state.
		up := isLinkUp(attrs)
		m.recordCarrier(idx, up)
		if up {
			m.emit(ifaceevents.EventUp, stateEventPayload{Name: name, Index: idx})
		} else {
			m.emit(ifaceevents.EventDown, stateEventPayload{Name: name, Index: idx})
		}
	case unix.RTM_DELLINK:
		m.known.Delete(idx)
		m.linkNames.Delete(idx)
		delete(m.instances, idx)
		delete(m.masters, idx)
		delete(m.downLinks, idx)
		for key := range m.routers {
			if key.linkIndex == idx {
				m.loseRouter(key, name)
			}
		}
		for key, held := range m.addresses {
			if key.index == idx {
				delete(m.addresses, key)
				m.emitAddr(false, held)
			}
		}
		// Interface deletion maps to (interface, down): there is no
		// separate "deleted" event type in the stream registry. Down is
		// the closest semantic match (link is no longer operational).
		m.emit(ifaceevents.EventDown, linkEventPayload{
			Name: name, Type: lu.Type(), Index: idx, MTU: attrs.MTU,
		})
	}
}

func (m *monitor) handleAddrUpdate(au netlink.AddrUpdate) {
	ip, ok := netip.AddrFromSlice(au.LinkAddress.IP)
	if !ok {
		return
	}
	ip = ip.Unmap()
	if ip.IsUnspecified() {
		return
	}
	if ip.IsMulticast() {
		return
	}
	ones, bits := au.LinkAddress.Mask.Size()
	if bits != ip.BitLen() {
		return
	}
	key := addressKey{index: au.LinkIndex, prefix: netip.PrefixFrom(ip, ones)}
	if !ip.Is4() {
		if au.Flags&(unix.IFA_F_TENTATIVE|unix.IFA_F_DADFAILED) != 0 {
			if held, exists := m.addresses[key]; exists {
				delete(m.addresses, key)
				m.emitAddr(false, held)
			}
			return
		}
	}

	held, wasHeld := m.addresses[key]
	var ifaceName string
	var table uint32
	if wasHeld && !au.NewAddr {
		// A removal names the table its addition named, whatever instance the
		// interface is in by now. It asks the kernel nothing, so no failed lookup
		// can keep an address that is gone.
		ifaceName, _ = m.cachedLinkName(au.LinkIndex)
		table = held.table
	} else {
		var err error
		ifaceName, table, err = m.resolveAddrLink(key)
		if err != nil {
			dropAddress(key, au.NewAddr, err)
			return
		}
	}
	parent, unit, _ := resolveVLANUnit(ifaceName)
	addr := ip.String()

	fam, ok := addrFamily(au.LinkAddress.String())
	if !ok {
		return
	}

	origin := addrOrigin(au.LinkAddress.IP.To4() == nil, au.Flags)
	// Observe kernel-autoconfigured (SLAAC/RA) address churn distinctly (AC-6).
	// This rides the monitor's existing coalesced event path (R-6), so a high-RA
	// network does not need a separate observer.
	if origin == originSlaac || origin == originTemporary {
		logger().Debug("iface monitor: kernel-autoconfigured (SLAAC) address",
			"interface", ifaceName, "address", addr, "origin", origin, "added", au.NewAddr,
			"valid-lft", normalizeLifetime(au.ValidLft), "preferred-lft", normalizeLifetime(au.PreferedLft))
	}

	current := heldAddress{
		table:        table,
		Name:         parent,
		Unit:         unit,
		Index:        au.LinkIndex,
		Address:      addr,
		PrefixLength: ones,
		Family:       fam,
		Origin:       origin,
	}
	if !au.NewAddr {
		delete(m.addresses, key)
		m.emitAddr(false, current)
		return
	}
	m.addresses[key] = current
	// The interface can have changed its instance before the link message that
	// says so is read. The address leaves its old table first.
	if wasHeld && held.table != current.table {
		m.emitAddr(false, held)
	}
	m.emitAddr(true, current)
}

// resolveAddrLink names the interface an address event belongs to, and the route
// table of the network instance that interface is in, 0 for the default one.
//
// Links and addresses arrive on two netlink sockets, each read by its own
// goroutine (LinkSubscribeWithOptions, AddrSubscribeWithOptions in start), and
// run selects between the two channels at random. The kernel announces a new
// link before its first address, but nothing keeps that order between the
// sockets: an `ip link add`, `ip link set up`, `ip addr add` sequence can put
// the address in front of run while the link's RTM_NEWLINK still waits on the
// other channel. The cache then misses for a link that exists, and dropping the
// address there lost it for good: it was never retained, so no replay restored
// it, and the kernel sends no second RTM_NEWADDR. The connected plugin then
// never offered the prefix (test/plugin/rib-import-central-bogons under load).
//
// The same race hides an instance: the messages that say the interface joined can
// still wait when its first address is read. So on a router with an instance the kernel
// is asked for the link of every address, and the name cache decides only what the
// interface is called. A router with no instance needs the cache alone (vrfnet.InUse says
// why no address is misplaced when the first instance comes).
//
// On a miss the kernel's answer also names the link; it is the authority the cache
// copies. The answer is stored, so the RTM_NEWLINK that follows still announces
// the link (m.known is untouched) and finds the address identity unchanged.
//
// A lookup that fails never loses an address whose interface has a name, in the cache or
// from the kernel: the address goes where it was last known to be (lastTable). A link
// message still to come moves it, and the queued RTM_DELLINK of a link the kernel no
// longer holds withdraws it. The error is answered only when nothing names the interface.
func (m *monitor) resolveAddrLink(key addressKey) (name string, table uint32, err error) {
	name, cached := m.cachedLinkName(key.index)
	if cached && !m.use.inUse() {
		return name, 0, nil
	}
	link, table, err := m.readLinkPlace(key.index)
	if !cached {
		if link == nil {
			return "", 0, err
		}
		name = link.Attrs().Name
		m.linkNames.Store(key.index, name)
	}
	if err == nil {
		return name, table, nil
	}
	table = m.lastTable(key)
	if _, gone := errors.AsType[netlink.LinkNotFoundError](err); !gone {
		logger().Warn("iface monitor: could not ask the kernel which network instance an address is in; used the last one known",
			"address", key.prefix, "interface", name, "table", table, "error", err,
			"effect", "a later link message moves the address if this is wrong",
			"fix", "none, unless this repeats: then look for kernel messages with: dmesg | grep -i netlink",
			"code", codeDoctorIfaceNetlinkRead)
		raiseNetlinkRead(readSubjectAddressInstance, "The kernel did not say which network instance address "+
			key.prefix.String()+" of "+name+" is in, so Ze used the last one it knew", err)
	}
	return name, table, nil
}

// dropAddress ends the event of an address whose interface has no name, in the cache or
// from the kernel. A link the kernel no longer holds took its addresses with it. Any other
// cause loses an added address, and the operator is told. A removal loses nothing: an
// address this monitor announced is withdrawn without a lookup.
func dropAddress(key addressKey, added bool, cause error) {
	if _, gone := errors.AsType[netlink.LinkNotFoundError](cause); gone {
		logger().Debug("iface monitor: address event for a deleted link", "index", key.index)
		return
	}
	if !added {
		logger().Warn("iface monitor: did not pass on the removal of an address that was never announced",
			"address", key.prefix, "index", key.index, "error", cause,
			"effect", "none, because no reader had the address", "fix", "none", "code", codeDoctorIfaceNetlinkRead)
		raiseNetlinkRead(readSubjectAddressRemoval, "The kernel did not name the interface of an address that was removed and never announced", cause)
		return
	}
	reportAddressUnattributed(key.index, key.prefix, cause)
}

func (m *monitor) cachedLinkName(index int) (string, bool) {
	value, cached := m.linkNames.Load(index)
	if !cached {
		return "", false
	}
	name, isStr := value.(string)
	return name, isStr
}

// knownRouter is what the monitor remembers of a router it announced. It outlives the
// neighbor entry of the kernel, which goes at each carrier loss.
type knownRouter struct {
	// flagged says that the entry the kernel holds now carries NTF_ROUTER.
	flagged bool
	// doubtful says that the link came back and nothing was heard from the router since. The
	// next failure can belong to a resolution that began while the link was down.
	doubtful bool
	// unasked says that a packet of the neighbor made its entry, and that the kernel has not
	// asked for its address since. Such an entry can become NUD_REACHABLE with no answer of
	// the neighbor: a TCP session that goes on through it is enough.
	unasked bool
}

// routersKeptMax bounds, for each link, the routers the monitor keeps after the kernel
// dropped their neighbor entry. The entries themselves are bounded by the neighbor table.
// Without this limit a host that advertises from ever new addresses fills the memory.
const routersKeptMax = 16

// handleNeighUpdate follows the IPv6 routers of the neighbor table. Only a link-local
// neighbor can be the gateway of a default route.
//
// The kernel sets NTF_ROUTER on the entry of a neighbor that sends a Router Advertisement.
// A router is lost when the kernel gives its resolution up with the link up (NUD_FAILED), or
// when it became a host (routerUnflagged).
//
// The deletion of an entry says nothing about the router. At a carrier loss the kernel
// deletes every entry of the link, and does so before it sends the link message. It also
// deletes an entry that nobody used for a while. "ip neigh del" sends NUD_FAILED first.
//
// A Router Advertisement with a lifetime of 0 is not seen here: it leaves the flag as it is.
func (m *monitor) handleNeighUpdate(nu netlink.NeighUpdate) {
	if nu.IP == nil || nu.IP.To4() != nil {
		return // only IPv6 neighbors
	}
	if !nu.IP.IsLinkLocalUnicast() {
		return // only link-local (fe80::) routers are default route gateways
	}
	ifaceName, named := m.cachedLinkName(nu.LinkIndex)
	if !named {
		return
	}

	key := neighKey{linkIndex: nu.LinkIndex, ip: nu.IP.String()}
	router, known := m.routers[key]
	if nu.Type == unix.RTM_DELNEIGH {
		if known {
			m.keepRouter(key, router, ifaceName)
		}
		return
	}
	if nu.State == unix.NUD_FAILED {
		if known {
			m.routerFailed(key, router, ifaceName)
		}
		return
	}
	if nu.Flags&netlink.NTF_ROUTER != 0 {
		m.routers[key] = knownRouter{flagged: true}
		// A router whose entry was made again is announced again. Its default route can
		// have failed the first time, and a reader that has the route ignores this.
		if !router.flagged {
			m.emit(ifaceevents.EventRouterDiscovered, iface.RouterEventPayload{Name: ifaceName, RouterIP: key.ip})
		}
		return
	}
	if known {
		m.routerUnflagged(key, router, nu.State, ifaceName)
	}
}

// routerUnflagged handles an entry of a known router that has no router flag. The router is a
// host now when the entry had the flag, or when the neighbor answered a solicitation of the
// kernel without it: a router that restarted with forwarding off does that. The next
// advertisement of a router announces it again.
//
// An entry that a packet of the neighbor made (NUD_STALE) says nothing, and it can become
// NUD_REACHABLE with no solicitation. NUD_PROBE says that the kernel asks now.
func (m *monitor) routerUnflagged(key neighKey, router knownRouter, state int, ifaceName string) {
	// RFC 4861 Section 7.3.3: "When a node detects that a neighbor has changed from being a
	// router to being a host, the node MUST remove that router from the Default Router List"
	if router.flagged {
		m.loseRouter(key, ifaceName)
		return
	}
	switch state {
	case unix.NUD_REACHABLE:
		if !router.unasked {
			m.loseRouter(key, ifaceName)
		}
		return
	case unix.NUD_STALE:
		router.unasked = true
	case unix.NUD_PROBE:
		router.unasked = false
	}
	m.routers[key] = router
}

// keepRouter remembers a router whose neighbor entry the kernel deleted.
func (m *monitor) keepRouter(key neighKey, router knownRouter, ifaceName string) {
	router.flagged = false
	router.unasked = false // The next entry starts with a solicitation, or says NUD_STALE.
	m.routers[key] = router
	kept := 0
	for other, state := range m.routers {
		if other.linkIndex == key.linkIndex && !state.flagged {
			kept++
		}
	}
	if kept > routersKeptMax {
		m.loseRouter(key, ifaceName)
	}
}

// routerFailed handles a resolution of a router that the kernel gave up. A failure while the
// link is down is one of the link. The first one after the link came back is not counted: the
// kernel resolves again at the next packet, and a router that is gone fails again.
func (m *monitor) routerFailed(key neighKey, router knownRouter, ifaceName string) {
	router.unasked = false // The kernel asks again before this entry is of use.
	m.routers[key] = router
	if _, down := m.downLinks[key.linkIndex]; down {
		return
	}
	if router.doubtful {
		router.doubtful = false
		m.routers[key] = router
		return
	}
	m.loseRouter(key, ifaceName)
}

func (m *monitor) loseRouter(key neighKey, ifaceName string) {
	delete(m.routers, key)
	m.emit(ifaceevents.EventRouterLost, iface.RouterEventPayload{Name: ifaceName, RouterIP: key.ip})
}

// recordCarrier remembers whether the link is up, as its last message said, for routerFailed.
func (m *monitor) recordCarrier(index int, up bool) {
	if !up {
		m.downLinks[index] = struct{}{}
		return
	}
	if _, wasDown := m.downLinks[index]; !wasDown {
		return
	}
	delete(m.downLinks, index)
	for key, router := range m.routers {
		if key.linkIndex == index {
			router.doubtful = true
			m.routers[key] = router
		}
	}
}

const (
	monitorEmitReportWindow = time.Minute
	fixNetlinkMonitorEmit   = "ze show interface; ze show doctor"
	monitorStageMarshal     = "marshal"
	monitorStageEmit        = "emit"
)

// emit marshals the payload and emits it on the interface namespace.
func (m *monitor) emit(eventType string, payload any) {
	if m.eventBus == nil {
		return
	}
	data, err := json.Marshal(payload)
	if err != nil {
		m.reportEmitFailed(monitorStageMarshal, eventType, err)
		return
	}
	if _, err := m.eventBus.Emit(ifaceevents.Namespace, eventType, string(data)); err != nil {
		m.reportEmitFailed(monitorStageEmit, eventType, err)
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
	logger().Warn("iface monitor: could not publish interface event on the EventBus; downstream subscribers may have missed the kernel change",
		"event", eventType, "stage", stage, "err", err,
		"fix", fixNetlinkMonitorEmit, "code", codeDoctorIfaceNetlinkMonitorEmit)
	report.RaiseErrorFixOnce(reportSourceIface, codeDoctorIfaceNetlinkMonitorEmit, key,
		report.FitMessage("Kernel interface monitor failed to "+stage+" "+eventType+" event: "+err.Error()),
		fixNetlinkMonitorEmit, monitorEmitReportWindow)
}

func (m *monitor) clearEmitWarned(eventType string) {
	if !m.hasEmitWarned.Load() {
		return
	}
	m.emitWarnMu.Lock()
	delete(m.emitWarned, eventType+":"+monitorStageMarshal)
	delete(m.emitWarned, eventType+":"+monitorStageEmit)
	if len(m.emitWarned) == 0 {
		m.hasEmitWarned.Store(false)
	}
	m.emitWarnMu.Unlock()
}

func addrUpdateToEventType(isNew bool) string {
	if isNew {
		return ifaceevents.EventAddrAdded
	}
	return ifaceevents.EventAddrRemoved
}

func resolveVLANUnit(name string) (parent string, unit int, isVLAN bool) {
	idx := strings.LastIndex(name, ".")
	if idx <= 0 {
		return name, 0, false
	}
	suffix := name[idx+1:]
	vid, err := strconv.Atoi(suffix)
	if err != nil || vid < 0 {
		return name, 0, false
	}
	return name[:idx], vid, true
}

func isLinkUp(attrs *netlink.LinkAttrs) bool {
	if attrs.OperState == netlink.OperUp {
		return true
	}
	if attrs.OperState == netlink.OperUnknown {
		return attrs.RawFlags&unix.IFF_UP != 0
	}
	return false
}

func addrFamily(cidr string) (string, bool) {
	ip, _, err := net.ParseCIDR(cidr)
	if err != nil {
		return "", false
	}
	if ip.To4() != nil {
		return "ipv4", true //nolint:goconst // AFI label; see ifacenetlink.go for siblings
	}
	return "ipv6", true //nolint:goconst // AFI label; see ifacenetlink.go for siblings
}

// StartMonitor and StopMonitor implement the iface.Backend interface.

func (b *netlinkBackend) StartMonitor(eb ze.EventBus) error {
	if eb == nil {
		return errIfaceNetlinkEventBusIsNil
	}
	b.mon = newMonitor(eb)
	return b.mon.start()
}

func (b *netlinkBackend) StopMonitor() {
	if b.mon != nil {
		b.mon.stop()
		b.mon = nil
	}
}

// Ensure iface is referenced so goimports does not remove the import when
// the Backend interface evolves (the StartMonitor signature change above
// already removed the last direct iface reference from this file's tree).
var _ = iface.TopicPrefix
