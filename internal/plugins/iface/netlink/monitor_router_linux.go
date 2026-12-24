// Design: docs/architecture/iface/management.md -- Which routers Ze uses
// Overview: monitor_linux.go -- the monitor that owns this subscription
// Related: default_routes_linux.go -- readDefaultRoute, and the list of the same routes

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"
	"net/netip"
	"runtime/debug"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/nldump"
)

// readSubjectRouters is the subject of a failed read of the learned default routes.
const readSubjectRouters = "routers of the links"

// routerFlag is what the monitor knows of NTF_ROUTER on the neighbor entry of a router.
type routerFlag uint8

const (
	flagUnknown routerFlag = iota // No message of the entry came since the kernel wrote the route.
	flagSet
	flagClear // The entry has no flag, or there is no entry and the next one starts without it.
)

// routerLoss is why a router that is still known was announced as lost.
type routerLoss uint8

const (
	lossNone   routerLoss = iota
	lossSilent            // It did not answer. It is announced again once it is heard.
	lossHost              // It became a host. It is announced again once it has the flag again.
	// While the kernel has no route for the router, only an advertisement ends either loss: the
	// router can have advertised a Router Lifetime of 0, and nothing would show it.
)

// knownRouter is what the monitor remembers of a router it announced. It outlives the neighbor
// entry of the kernel, which goes at each carrier loss, and the route, which goes when the link
// is set down.
type knownRouter struct {
	// routed says that the kernel has a default route through the router.
	routed bool
	// routeGone is when the kernel deleted the route, for a router that has none.
	routeGone time.Time
	flag      routerFlag
	loss      routerLoss
	// doubtful says that the link came back and nothing was heard from the router since. The
	// next failure can belong to a resolution that began while the link was down.
	doubtful bool
	// unasked says that a packet of the neighbor made its entry, and that the kernel has not
	// asked for its address since. Such an entry can become NUD_REACHABLE with no answer of
	// the neighbor: a TCP session that goes on through it is enough.
	unasked bool
}

// routersKeptMax bounds, for each link, the routers the monitor remembers, so that a host that
// advertises from ever new addresses does not fill the memory (rememberRouter). The interface
// component uses no more than that either (routersPerInterface).
const routersKeptMax = 16

// routerRoute is a change of a default route that the kernel learned from a Router
// Advertisement.
type routerRoute struct {
	index   int
	gateway string
	added   bool
}

// routerRoutes is what the reader hands to run. complete says that changes names every such
// route there is, and so that any other one is gone.
type routerRoutes struct {
	complete bool
	changes  []routerRoute
}

// routerRouteFilter has the kernel deliver the messages of learned default routes alone. A
// router with a full table changes thousands of other routes in a second. The offsets are those
// of rtm_protocol and rtm_dst_len of struct rtmsg, after the header of a netlink message.
var routerRouteFilter = []unix.SockFilter{
	{Code: unix.BPF_LD | unix.BPF_B | unix.BPF_ABS, K: unix.SizeofNlMsghdr + 5},
	{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: unix.RTPROT_RA, Jf: 3},
	{Code: unix.BPF_LD | unix.BPF_B | unix.BPF_ABS, K: unix.SizeofNlMsghdr + 1},
	{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: 0, Jf: 1},
	{Code: unix.BPF_RET | unix.BPF_K, K: 0xffffffff},
	{Code: unix.BPF_RET | unix.BPF_K, K: 0},
}

// startRouterRoutes joins RTNLGRP_IPV6_ROUTE and starts the reader. stop closes the socket,
// which ends the reader.
func (m *monitor) startRouterRoutes() error {
	sock, err := nl.Subscribe(unix.NETLINK_ROUTE, unix.RTNLGRP_IPV6_ROUTE)
	if err != nil {
		return err
	}
	program := unix.SockFprog{Len: uint16(len(routerRouteFilter)), Filter: &routerRouteFilter[0]} //nolint:gosec // six instructions
	if err := unix.SetsockoptSockFprog(sock.GetFd(), unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &program); err != nil {
		sock.Close()
		return fmt.Errorf("filter the route messages: %w", err)
	}
	if err := sock.SetReceiveBufferSize(monitorReceiveBufferBytes, false); err != nil {
		sock.Close()
		return err
	}
	m.routeSock = sock
	m.routeDone = make(chan struct{})
	go m.readRouterRoutes(sock)
	return nil
}

// readRouterRoutes hands the learned default routes that exist to run, and then each change,
// until stop closes the socket. One long-lived goroutine for the monitor's lifetime.
func (m *monitor) readRouterRoutes(sock *nl.NetlinkSocket) {
	defer close(m.routeDone)
	m.listRouterRoutes()
	for {
		messages, from, err := sock.Receive()
		if err != nil {
			select {
			case <-m.stopCh:
				return
			default:
			}
			if errors.Is(err, unix.ENOBUFS) {
				// refuse-by-default: guards handleRouterRoutes -- nothing is lost, because the complete list replaces the dropped messages
				logger().Debug("iface monitor: the kernel dropped route messages, so the routers are listed again", "error", err)
				m.listRouterRoutes()
				continue
			}
			logger().Warn("iface monitor: route messages are no longer read, so Ze learns no new IPv6 router until it restarts",
				"error", err, "fix", "restart Ze", "code", codeDoctorIfaceNetlinkRead)
			raiseNetlinkRead(readSubjectRouters, "The interface monitor no longer reads the routes of the kernel, so Ze learns no new IPv6 router until it restarts", err)
			return
		}
		if from.Pid != nl.PidKernel {
			continue
		}
		for _, message := range messages {
			added := message.Header.Type == unix.RTM_NEWROUTE
			if !added && message.Header.Type != unix.RTM_DELROUTE {
				continue
			}
			changes, err := learnedRoutes(message.Data, added)
			if err != nil {
				logger().Warn("iface monitor: a route message is unreadable, so an IPv6 router can be missed", "error", err,
					"fix", "none; the next change of the route is read again", "code", codeDoctorIfaceNetlinkRead)
				continue
			}
			if len(changes) > 0 {
				m.handRouterRoutes(routerRoutes{changes: changes})
			}
		}
	}
}

// handRouterRoutes gives update to run, unless the monitor stops.
func (m *monitor) handRouterRoutes(update routerRoutes) {
	select {
	case m.routes <- update:
	case <-m.stopCh:
	}
}

// listRouterRoutes hands every learned default route to run.
func (m *monitor) listRouterRoutes() {
	update, err := listLearnedRoutes()
	if err != nil {
		logger().Warn("iface monitor: could not list the default routes the kernel learned", "error", err,
			"effect", "a router that is there already is used after the next change of its route, or the next commit",
			"fix", "ze request reload", "code", codeDoctorIfaceNetlinkRead)
		raiseNetlinkRead(readSubjectRouters, "The interface monitor could not list the default routes that the kernel learned", err)
		return
	}
	m.handRouterRoutes(update)
}

// listLearnedRoutes asks the kernel for the routes of one protocol, in every table.
func listLearnedRoutes() (routerRoutes, error) {
	handle, err := openRouteList()
	if err != nil {
		return routerRoutes{}, err
	}
	defer handle.Close()
	messages, err := nldump.Complete(func() ([][]byte, error) {
		request := nl.NewNetlinkRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
		request.Sockets = map[int]*nl.SocketHandle{unix.NETLINK_ROUTE: handle}
		wanted := &nl.RtMsg{}
		wanted.Family = unix.AF_INET6
		wanted.Protocol = unix.RTPROT_RA
		request.AddData(wanted)
		return request.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE)
	})
	if err != nil {
		return routerRoutes{}, fmt.Errorf("list the learned default routes: %w", err)
	}
	update := routerRoutes{complete: true}
	for _, message := range messages {
		changes, err := learnedRoutes(message, true)
		if err != nil {
			return routerRoutes{}, err
		}
		update.changes = append(update.changes, changes...)
	}
	return update, nil
}

// learnedRoutes reads the message of one route. It answers nothing for a route that is no
// default route the kernel learned. Before the filter is attached the socket can have received
// any route.
func learnedRoutes(message []byte, added bool) ([]routerRoute, error) {
	route, isDefault, err := readDefaultRoute(message)
	if err != nil {
		return nil, err
	}
	// refuse-by-default: guards readRouterRoutes -- a route that is no default route changes no router
	if !isDefault {
		return nil, nil
	}
	if route.proto != unix.RTPROT_RA {
		return nil, nil
	}
	var changes []routerRoute
	for _, hop := range route.hops {
		if hop.gateway.IsValid() {
			changes = append(changes, routerRoute{index: hop.index, gateway: hop.gateway.String(), added: added})
		}
	}
	return changes, nil
}

func (m *monitor) safeHandleRouterRoutes(update routerRoutes) {
	defer func() {
		if r := recover(); r != nil {
			logger().Error("iface monitor: panic in router handler",
				"panic", r, "stack", string(debug.Stack()), "code", codeDoctorIfaceNetlinkMonitorEmit)
		}
	}()
	m.handleRouterRoutes(update)
}

// handleRouterRoutes announces the routers of the default routes that the kernel learned.
//
// The kernel holds one such route for each router whose Router Lifetime has not ended. It
// deletes it at an advertisement with a lifetime of 0, up to half a minute after the lifetime
// ended, and when a Neighbor Advertisement says that the router is a host. It also deletes it
// when the link is set down or moved to another network instance, so a reader of the event looks
// at the routes itself.
func (m *monitor) handleRouterRoutes(update routerRoutes) {
	if update.complete {
		there := make(map[neighKey]struct{}, len(update.changes))
		for _, change := range update.changes {
			there[neighKey{linkIndex: change.index, ip: change.gateway}] = struct{}{}
		}
		for key, router := range m.routers {
			if _, held := there[key]; !held && router.routed {
				m.routeDeleted(key)
			}
		}
	}
	for _, change := range update.changes {
		key := neighKey{linkIndex: change.index, ip: change.gateway}
		if !change.added {
			m.routeDeleted(key)
			continue
		}
		name, named := m.linkName(key.linkIndex)
		if !named {
			continue // The link is deleted, and its routes with it.
		}
		if update.complete {
			// The list says nothing about the neighbor entry, nor when the advertisement came.
			// So a router that is lost for its entry stays lost.
			if router := m.routers[key]; router.routed {
				if router.loss != lossNone {
					continue
				}
			} else {
				m.rememberRouter(key)
			}
		} else {
			// The kernel writes the route for an advertisement, so the router was heard now.
			m.rememberRouter(key)
		}
		m.emit(ifaceevents.EventRouterDiscovered, iface.RouterEventPayload{Name: name, RouterIP: key.ip})
	}
}

// rememberRouter starts to follow the neighbor entry of a router that the kernel wrote a route
// for.
//
// The route says nothing about the router flag: its message and those of the neighbor entry come
// on two channels, and an older one of the entry can be handled after it. So only a flag that was
// seen counts. The advertisement sets the flag of an entry that had none, which is not seen yet.
//
// A link with routersKeptMax routers takes a new one in place of a router that has no route in
// the kernel. When all have a route, the new one is not remembered. It is announced all the same,
// and the interface component decides if it uses it, but its loss is seen in the route alone. So
// a newcomer never takes the place of a router with a route. For one without a route that Ze
// still uses, no loss is announced: Ze keeps its route until the lifetime ends.
func (m *monitor) rememberRouter(key neighKey) {
	router, known := m.routers[key]
	if !known && !m.roomForRouter(key.linkIndex) {
		return
	}
	next := knownRouter{routed: true}
	if router.flag == flagSet {
		next.flag = flagSet
	}
	if _, seen := m.flagged[key]; seen {
		next.flag = flagSet
		delete(m.flagged, key)
	}
	m.routers[key] = next
}

// roomForRouter reports whether the link can have one more router, and makes the room when a
// router has no route: a lost one first, and then the one whose route went first.
func (m *monitor) roomForRouter(linkIndex int) bool {
	kept, found := 0, false
	var oldest neighKey
	for key, router := range m.routers {
		if key.linkIndex != linkIndex {
			continue
		}
		kept++
		if router.routed {
			continue
		}
		if !found || router.goesBefore(m.routers[oldest]) {
			oldest, found = key, true
		}
	}
	if kept < routersKeptMax {
		return true
	}
	if found {
		delete(m.routers, oldest)
	}
	return found
}

// goesBefore reports whether r makes room before other does. Neither has a route.
func (r knownRouter) goesBefore(other knownRouter) bool {
	lost := r.loss != lossNone
	if lost != (other.loss != lossNone) {
		return lost
	}
	return r.routeGone.Before(other.routeGone)
}

// noteFlag remembers the router flag of a neighbor that is no known router, for rememberRouter.
func (m *monitor) noteFlag(key neighKey, address netip.Addr, flagged bool) {
	if !flagged {
		delete(m.flagged, key)
		return
	}
	if !address.IsLinkLocalUnicast() {
		return // Only a link-local address is that of a default router.
	}
	kept := 0
	for other := range m.flagged {
		if other.linkIndex == key.linkIndex {
			kept++
		}
	}
	if kept < routersKeptMax {
		m.flagged[key] = struct{}{}
	}
}

// routeDeleted announces a router that has no route in the kernel any more.
func (m *monitor) routeDeleted(key neighKey) {
	name, named := m.linkName(key.linkIndex)
	if !named {
		delete(m.routers, key) // The link is deleted, and its message announced the routers as lost.
		return
	}
	if router, known := m.routers[key]; known {
		router.routed, router.routeGone = false, time.Now()
		m.routers[key] = router
	}
	m.emit(ifaceevents.EventRouterLost, iface.RouterEventPayload{Name: name, RouterIP: key.ip, Cause: iface.RouterRouteDeleted})
}

// heardStates are the states of a neighbor entry whose address the kernel has. A packet of the
// neighbor made it so, or an answer.
const heardStates = unix.NUD_REACHABLE | unix.NUD_STALE | unix.NUD_DELAY | unix.NUD_PERMANENT | unix.NUD_NOARP

// handleNeighUpdate follows which of the known routers answer, and which became a host. It does
// so also for a router that the kernel has no route for now: Ze keeps its own route through it
// after the link was set down, or after Ze removed that of the kernel.
//
// A router does not answer when the kernel gives its resolution up with the link up
// (NUD_FAILED). The deletion of an entry says nothing about the router. At a carrier loss the
// kernel deletes every entry of the link, and does so before it sends the link message. It also
// deletes an entry that nobody used for a while. "ip neigh del" sends NUD_FAILED first.
func (m *monitor) handleNeighUpdate(nu netlink.NeighUpdate) {
	address, valid := netip.AddrFromSlice(nu.IP)
	if !valid {
		return
	}
	key := neighKey{linkIndex: nu.LinkIndex, ip: address.String()}
	router, known := m.routers[key]
	if !known {
		m.noteFlag(key, address, nu.Type == unix.RTM_NEWNEIGH && nu.Flags&netlink.NTF_ROUTER != 0)
		return
	}
	if nu.Type == unix.RTM_DELNEIGH {
		// The next entry starts with a solicitation of the kernel, or says NUD_STALE.
		router.flag, router.unasked = flagClear, false
		m.routers[key] = router
		return
	}
	name, named := m.cachedLinkName(nu.LinkIndex)
	if !named {
		return
	}
	if nu.State == unix.NUD_FAILED {
		m.routerFailed(key, router, name)
		return
	}
	heard := nu.State&heardStates != 0
	if nu.Flags&netlink.NTF_ROUTER != 0 {
		m.routerFlagged(key, router, heard, name)
		return
	}
	m.routerUnflagged(key, router, nu.State, name)
}

// routerFlagged handles an entry of a known router that has the router flag.
//
// The flag says that an advertisement came, or an answer of a router. Linux also sets it for a
// Router Lifetime of 0, so it makes no router: only the route of the kernel does. For a router
// that has this route, a flag that was not there before is the one event of an advertisement
// that refreshed the route. It ends a loss, and a write of Ze that failed is tried again.
func (m *monitor) routerFlagged(key neighKey, router knownRouter, heard bool, ifaceName string) {
	advertised := router.flag == flagClear
	answersAgain := heard && router.loss == lossSilent
	announce := router.routed && (advertised || answersAgain)
	router.flag = flagSet
	if advertised || heard {
		router.doubtful = false
	}
	if announce {
		router.loss = lossNone
	}
	m.routers[key] = router
	if announce {
		m.emit(ifaceevents.EventRouterDiscovered, iface.RouterEventPayload{Name: ifaceName, RouterIP: key.ip})
	}
}

// routerUnflagged handles an entry of a known router that has no router flag. The router is a
// host now when the entry was seen with the flag, or when the neighbor answered a solicitation
// of the kernel without it: a router that restarted with forwarding off does that. A living
// router that sends a Router Solicitation loses the flag too, until its next Neighbor
// Advertisement or Router Advertisement.
//
// An entry that a packet of the neighbor made (NUD_STALE) says nothing, and it can become
// NUD_REACHABLE with no solicitation. NUD_PROBE says that the kernel asks now.
func (m *monitor) routerUnflagged(key neighKey, router knownRouter, state int, ifaceName string) {
	host := router.flag == flagSet
	switch state {
	case unix.NUD_REACHABLE:
		if router.flag == flagClear && !router.unasked {
			host = true
		}
		// The message can be older than the advertisement that made the route.
		if router.flag == flagUnknown {
			router.unasked = true
		}
	case unix.NUD_STALE:
		router.unasked = true
	case unix.NUD_PROBE:
		router.unasked = false
	}
	router.flag = flagClear
	heard := state&heardStates != 0
	if heard {
		router.doubtful = false
	}
	before := router.loss
	if host {
		// RFC 4861 Section 7.3.3: "When a node detects that a neighbor has changed from being a
		// router to being a host, the node MUST remove that router from the Default Router List"
		router.loss = lossHost
	} else if heard && router.routed && before == lossSilent {
		router.loss = lossNone
	}
	m.routers[key] = router
	if router.loss == before {
		return
	}
	if router.loss == lossNone {
		m.emit(ifaceevents.EventRouterDiscovered, iface.RouterEventPayload{Name: ifaceName, RouterIP: key.ip})
		return
	}
	m.emit(ifaceevents.EventRouterLost, iface.RouterEventPayload{Name: ifaceName, RouterIP: key.ip, Cause: iface.RouterBecameHost})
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
	if router.loss != lossNone {
		return
	}
	if router.doubtful {
		router.doubtful = false
		m.routers[key] = router
		return
	}
	router.loss = lossSilent
	m.routers[key] = router
	m.emit(ifaceevents.EventRouterLost, iface.RouterEventPayload{Name: ifaceName, RouterIP: key.ip, Cause: iface.RouterUnreachable})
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
