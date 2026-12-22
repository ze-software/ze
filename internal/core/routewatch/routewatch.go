// Design: docs/architecture/module-tiers.md -- shared netlink route subscription

package routewatch

import (
	"net/netip"
	"sync"
)

type Action uint8

const (
	ActionAdd    Action = 1
	ActionRemove Action = 2
)

// Placement says where the kernel put an added route among its routes of the
// same prefix, TOS and metric.
type Placement uint8

const (
	// PlacementUnspecified: the event does not say. A Watcher never does.
	PlacementUnspecified Placement = iota
	// PlacementFirst: the route was put before the others.
	PlacementFirst
	// PlacementLast: the route was put after the others.
	PlacementLast
	// PlacementReplaces: the route took the place of an earlier one, which has no
	// remove event. The event does not name that route.
	PlacementReplaces
)

// Hop is one next hop of a route.
type Hop struct {
	// NextHop is the gateway, invalid when the hop is a device alone.
	NextHop netip.Addr
	// OutIfindex is the kernel index of the output device.
	OutIfindex int
}

// IPv4Identity is what Linux tells two IPv4 routes apart by when they share a
// prefix, TOS, metric, protocol and next hops (fib_find_info). It is the zero
// value for an IPv6 route.
type IPv4Identity struct {
	// Type and Scope are rtm_type and rtm_scope.
	Type, Scope uint8
	// Source is the preferred source address, invalid for none.
	Source netip.Addr
	// Metrics is the octets of RTA_METRICS (mtu, advmss and the like), empty for
	// none. The kernel always writes them in one order. It is a string so that a
	// RouteEvent stays comparable.
	Metrics string
}

type RouteEvent struct {
	Prefix   netip.Prefix
	NextHop  netip.Addr
	Protocol int
	Metric   uint32
	TableID  uint32
	// OutIfindex is the kernel index of the route's output device (RTA_OIF),
	// 0 when the route names none (a multipath route carries one per hop).
	OutIfindex int
	Action     Action

	// Only a MainTable sets the fields below. A Watcher leaves them zero.

	// TOS is the type of service an IPv4 route is limited to, 0 for every packet.
	TOS uint8
	// Placement is for ActionAdd only.
	Placement Placement
	// NexthopID is the nexthop object the route uses, 0 for none. The route may
	// then name no gateway and no device (net.ipv4.nexthop_compat_mode).
	NexthopID uint32
	// IPv4 tells an IPv4 route from others like it.
	IPv4 IPv4Identity
	// Multipath holds the next hops of a multipath route, nil for any other. It
	// is a pointer so that a RouteEvent stays comparable. It MUST NOT be changed.
	Multipath *[]Hop
}

// Hops returns the next hops the event names, none when it names no gateway and
// no device. The caller MUST NOT change the slice.
func (ev RouteEvent) Hops() []Hop {
	if ev.Multipath != nil {
		return *ev.Multipath
	}
	if !ev.NextHop.IsValid() && ev.OutIfindex == 0 {
		return nil
	}
	return []Hop{{NextHop: ev.NextHop, OutIfindex: ev.OutIfindex}}
}

type Handler func(RouteEvent)

type handlerEntry struct {
	id int
	fn Handler
}

type Watcher struct {
	mu       sync.Mutex
	handlers []handlerEntry
	nextID   int

	startOnce sync.Once
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	errCb     func(error)

	// platform holds per-OS subscription state (the pinned network
	// namespace on Linux); see platformState in routewatch_linux.go and
	// routewatch_other.go.
	platform platformState
}

func New() *Watcher {
	return &Watcher{
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
		platform: newPlatformState(),
	}
}

func (w *Watcher) Register(fn Handler) func() {
	w.mu.Lock()
	id := w.nextID
	w.nextID++
	w.handlers = append(w.handlers, handlerEntry{id: id, fn: fn})
	w.mu.Unlock()
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		for i, h := range w.handlers {
			if h.id == id {
				w.handlers = append(w.handlers[:i], w.handlers[i+1:]...)
				return
			}
		}
	}
}

// Start opens the route subscription on its own goroutine and reports
// subscription errors through errCb. Stop ends it, and the caller MUST call Wait
// after Stop: once Wait returns no errCb call and no event runs. errCb MUST NOT
// call Wait, which deadlocks: the netlink receive goroutine waits on errCb, the
// stop drain waits on that goroutine, and Wait waits on the drain.
func (w *Watcher) Start(errCb func(error)) {
	w.startOnce.Do(func() {
		w.errCb = errCb
		// Capture platform state (the network namespace on Linux) on the
		// CALLER's goroutine: the subscription goroutine below runs on an
		// arbitrary OS thread whose namespace depends on when the runtime
		// cloned it, so it cannot capture this itself.
		w.captureNamespace()
		go func() {
			defer close(w.doneCh)
			w.subscribe()
		}()
	})
}

func (w *Watcher) Stop() {
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
}

func (w *Watcher) Wait() {
	<-w.doneCh
}

func (w *Watcher) deliver(ev RouteEvent) {
	if !ev.Prefix.IsValid() {
		return
	}
	w.mu.Lock()
	snap := make([]Handler, len(w.handlers))
	for i, h := range w.handlers {
		snap[i] = h.fn
	}
	w.mu.Unlock()
	for _, fn := range snap {
		fn(ev)
	}
}

var defaultWatcher = New()

func Global() *Watcher { return defaultWatcher }
