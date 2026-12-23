// Design: docs/architecture/core-design.md -- kernel route redistribution
// Detail: maintable_linux.go -- the netlink socket behind MainTable
// Related: routewatch.go -- RouteEvent, and the Watcher other consumers share

package routewatch

import "errors"

// ProtocolAny selects the routes of every protocol.
const ProtocolAny = -1

var (
	// ErrEventsLost says that the kernel had to drop messages. The MainTable goes
	// on, and only reads tell what changed meanwhile. The kernel says it once, and
	// drops every event until the queue is empty (Linux v7.3, netlink_overrun and
	// netlink_rcv_wake). A read keeps the queue from being empty, so the first read
	// asked for after this error can lose events too, up to its end.
	ErrEventsLost = errors.New("kernel route events were lost")
	// ErrNoMessage says that nothing arrived within the wait.
	ErrNoMessage = errors.New("no message from the kernel within the wait")
)

// TableHandler is given what a MainTable receives, in the order the kernel queued
// it. MainTable.Receive calls it on the goroutine of its caller. It is told nothing
// of an IPv6 route limited to a source prefix, which a RouteEvent cannot describe.
type TableHandler interface {
	// RouteChanged is given each change of a route of the table followed and of a
	// wanted protocol, and each add of PlacementReplaces whatever its protocol, because
	// the route it replaced may have been a wanted one.
	RouteChanged(ev RouteEvent)
	// RouteListed is given each route a read finds, as an add of no placement. The
	// kernel fills a message of several routes and then queues it, so the event of
	// a change made in between comes first, and the route listed after it is out of
	// date.
	RouteListed(ev RouteEvent)
	// ReadEnded ends a read. After an error, it may have found only some of the
	// routes. mayMiss says that it may have passed over one the kernel holds.
	ReadEnded(mayMiss bool, err error)
	// LinkChanged says that Linux may have dropped IPv4 routes with no event, or
	// is about to, and with ipv6 that this holds for IPv6 routes too. The event of
	// each route added before the change came earlier.
	LinkChanged(ipv6 bool)
}
