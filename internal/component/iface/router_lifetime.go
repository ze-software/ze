// Design: docs/architecture/iface/management.md -- When a router is lost
// Related: instance_route.go -- settleRouter, which writes the route of a router
// Related: register.go -- the router events, and the metric of the kernel's own routes
// Related: link_queue.go -- the resync that calls followDueRouters

package iface

import (
	"log/slog"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/rtproto"
)

// RouterBackend is a backend that can say which IPv6 default routes a device has, and how long
// the kernel still keeps each. The kernel learns the default routers of a link, and its routes
// are the Default Router List that Ze follows (RFC 4861 Section 6.3.4).
//
// Without it Ze takes each router event at its word, and knows no lifetime.
type RouterBackend interface {
	// ListDefaultRoutes lists the IPv6 default routes over device in table, 0 for the main one.
	ListDefaultRoutes(device string, table uint32) ([]DefaultRoute, error)
}

// DefaultRoute is one IPv6 default route over a device.
type DefaultRoute struct {
	Gateway string
	Metric  uint32
	Proto   rtproto.Proto
	// Left is the time until the route ends. It is negative for a route that ended and that
	// the kernel did not delete yet, and zero when the kernel names no end.
	Left time.Duration
}

const (
	// routerReadAgain is the wait before the routes are read again when a reading failed, and
	// while the kernel holds a route that ended. A new advertisement gives such a route
	// another end, with no event.
	routerReadAgain = time.Second
	// routerWriteAgain is the wait before a route that could not be written is tried again.
	routerWriteAgain = 10 * time.Second
	// routersPerInterface bounds the routers Ze uses on one interface.
	// RFC 4861 Section 6.3.4: "To limit the storage needed for the Default Router List, a host
	// MAY choose not to store all of the router addresses discovered via advertisements."
	routersPerInterface = 16
)

// defaultRoutes is one reading of the IPv6 default routes over a device, in the table the
// device is in at that moment.
type defaultRoutes struct {
	backend Backend
	device  string
	table   uint32
	routes  []DefaultRoute
	at      time.Time
}

// readDefaultRoutes reads the default routes of the interface name. It answers nil when the
// backend cannot.
func readDefaultRoutes(name string) (*defaultRoutes, error) {
	b, err := backendOrErr()
	if err != nil {
		return nil, err
	}
	reader, reads := b.(RouterBackend)
	// refuse-by-default: guards followRouters -- nil says that no list decides, and the caller takes the event at its word
	if !reads {
		return nil, nil //nolint:nilnil // documented: no reading and no failure
	}
	device, err := ResolveDevice(name)
	if err != nil {
		return nil, err
	}
	table, err := tableNow(b, device)
	if err != nil {
		return nil, err
	}
	routes, err := reader.ListDefaultRoutes(device, table)
	if err != nil {
		return nil, err
	}
	return &defaultRoutes{backend: b, device: device, table: table, routes: routes, at: time.Now()}, nil
}

// learned answers the route that the kernel learned from the router with this address.
func (h *defaultRoutes) learned(gateway string) (DefaultRoute, bool) {
	at := slices.IndexFunc(h.routes, func(r DefaultRoute) bool { return r.Proto == rtproto.RA && r.Gateway == gateway })
	if at < 0 {
		return DefaultRoute{}, false
	}
	return h.routes[at], true
}

// hasLearned reports whether the kernel learned route itself. No reading says no.
func (h *defaultRoutes) hasLearned(route RouteInfo) bool {
	if h == nil {
		return false
	}
	held, listed := h.learned(route.Gateway)
	return listed && int(held.Metric) == route.Metric
}

// holdsOwn reports whether Ze has a default route over the device. When it had one and has none
// now, the kernel dropped the routes of the device, and its own went the same way.
func (h *defaultRoutes) holdsOwn() bool {
	return slices.ContainsFunc(h.routes, func(r DefaultRoute) bool { return r.Proto == rtproto.Iface })
}

// lacksSeen reports whether a route is missing that was there at the last reading.
func (h *defaultRoutes) lacksSeen(name string, routers map[routerKey]routerEntry) bool {
	lacks := false
	for key, entry := range routers {
		if key.ifaceName == name && !entry.unseen {
			_, listed := h.learned(key.routerIP)
			lacks = lacks || !listed
		}
	}
	return lacks
}

// serves reports whether a default route may go through the router.
func (e *routerEntry) serves() bool { return !e.silent && !e.ended }

// hasEnd reports whether something ends an entry that has no route of Ze: its lifetime, or a
// reading that finds the lifetime or no route.
func (e *routerEntry) hasEnd() bool { return !e.until.IsZero() || !e.readAt.IsZero() }

// doubt says that the routes of the interface can have gone and that Ze wrote its own again. A
// route of the kernel that is missing now is no lost router. The next resync reads the routes,
// and trusts the entry again when that route is there.
func (e *routerEntry) doubt() {
	if e.until.IsZero() {
		return
	}
	e.unseen = true
	e.readSoon()
}

// readSoon has the next resync read the routes.
func (e *routerEntry) readSoon() {
	if !e.until.IsZero() {
		e.readAt = time.Now()
	}
}

// doubtRouters is doubt for each router of the interface name. The caller MUST hold dhcpMu.
func doubtRouters(name string, routers map[routerKey]routerEntry) {
	for key, entry := range routers {
		if key.ifaceName == name {
			entry.doubt()
			routers[key] = entry
		}
	}
}

// writeLater has the next write of a route that is not there tried in routerWriteAgain.
func (e *routerEntry) writeLater() {
	if e.until.IsZero() {
		return
	}
	if again := time.Now().Add(routerWriteAgain); again.Before(e.readAt) {
		e.readAt = again
	}
}

// follow takes what one reading says about the router, and answers false when the router is lost.
// own says that Ze has a default route on the interface.
func (e *routerEntry) follow(held *defaultRoutes, gateway string, own bool) bool {
	route, listed := held.learned(gateway)
	if listed {
		e.unseen = false
		// RFC 4861 Section 6.3.4: "If the address is already present in the host's Default
		// Router List as a result of a previously received advertisement, reset its
		// invalidation timer to the Router Lifetime value in the newly received advertisement."
		e.ended = route.Left < 0
		if route.Left > 0 {
			e.until = held.at.Add(route.Left)
			e.readAt = e.until
		} else {
			e.readAt = held.at.Add(routerReadAgain)
		}
		return true
	}
	if !e.serves() {
		return false
	}
	// RFC 4861 Section 6.3.4: "If the address is already present in the host's Default Router
	// List and the received Router Lifetime value is zero, immediately time-out the entry"
	if own && !e.unseen {
		return false
	}
	e.unseen = true
	e.readAt = e.until
	return held.at.Before(e.until)
}

// followRouters makes the routers of the interface name those that the kernel has a living
// default route for. It removes the route of Ze through each router that is lost or whose
// lifetime ended, and writes one through another router. It adds none (learnRouters does).
//
// It answers the reading, or nil when the backend has none. After an error it changed nothing,
// and followDueRouters reads again. The caller MUST hold dhcpMu.
func followRouters(name string, routers map[routerKey]routerEntry, log *slog.Logger) (*defaultRoutes, error) {
	held, err := readDefaultRoutes(name)
	if err == nil && held != nil && held.lacksSeen(name, routers) {
		// For a new metric the kernel deletes the route and then writes it again. This reading
		// can have come between the two, and a second one cannot.
		held, err = readDefaultRoutes(name)
	}
	if err != nil {
		again := time.Now().Add(routerReadAgain)
		for key, entry := range routers {
			if key.ifaceName == name {
				entry.readAt = again
				routers[key] = entry
			}
		}
		return nil, err
	}
	// refuse-by-default: guards handleRouterLost -- nil says that no list decides, and the caller takes the event at its word
	if held == nil {
		return nil, nil //nolint:nilnil // documented: no reading and no failure
	}
	own, rewrite := held.holdsOwn(), false
	for key, entry := range routers {
		if key.ifaceName != name {
			continue
		}
		served := entry.serves()
		if !entry.follow(held, key.routerIP, own) {
			dropRouter(key, routers, log)
			rewrite = rewrite || own
			continue
		}
		routers[key] = entry
		if entry.serves() == served {
			continue
		}
		rewrite = true
		if served {
			// RFC 4861 Section 6.3.5: "Whenever the Lifetime of an entry in the Default Router
			// List expires, that entry is discarded."
			log.Info("interface: the lifetime of the IPv6 router ended", "iface", name, "router", key.routerIP)
			withdrawRouter(key, routers)
		}
	}
	if rewrite {
		writeRemainingRouter(name, routers, log)
	}
	return held, nil
}

// withdrawRouter removes the route of Ze through a router that does not serve now, and keeps
// the entry. The caller MUST hold dhcpMu.
func withdrawRouter(key routerKey, routers map[routerKey]routerEntry) {
	entry := routers[key]
	removeRouterRoute(key, &entry, effectiveMetric(entry.metric, entry.metricState))
	entry.metricState, entry.waits = routeMetricUnknown, true
	routers[key] = entry
}

// dropRouter forgets a router, and removes the route of Ze through it. The caller MUST hold
// dhcpMu.
func dropRouter(key routerKey, routers map[routerKey]routerEntry, log *slog.Logger) {
	entry := routers[key]
	delete(routers, key)
	removeRouterRoute(key, &entry, effectiveMetric(entry.metric, entry.metricState))
	log.Info("interface: IPv6 default route removed (router lost)", "iface", key.ifaceName, "router", key.routerIP)
}

// admit adds the router of key as the reading shows it, with no route yet. It answers false for
// a router with no route in the kernel, and for one too many. The caller MUST hold dhcpMu.
func (h *defaultRoutes) admit(key routerKey, metric int, routers map[routerKey]routerEntry, log *slog.Logger) bool {
	kept := 0
	for other := range routers {
		if other.ifaceName == key.ifaceName {
			kept++
		}
	}
	if kept >= routersPerInterface {
		log.Debug("interface: IPv6 router not used, because the interface has enough of them",
			"iface", key.ifaceName, "router", key.routerIP)
		return false
	}
	entry := routerEntry{metric: metric, waits: true}
	if !entry.follow(h, key.routerIP, true) {
		return false
	}
	routers[key] = entry
	return true
}

// learnRouters takes over each router that the kernel has a default route for on the interface
// name, at the route-priority metric. The routers of an interface can have advertised before
// the commit that gives Ze its default routes. The caller MUST hold dhcpMu.
func learnRouters(name string, metric int, routers map[routerKey]routerEntry, log *slog.Logger) {
	held, err := followRouters(name, routers, log)
	if err != nil {
		reportRoutersNotRead(log, name, err)
		return
	}
	if held == nil {
		return
	}
	for _, route := range held.routes {
		if route.Proto != rtproto.RA {
			continue
		}
		key := routerKey{ifaceName: name, routerIP: route.Gateway}
		_, tracked := routers[key]
		if !tracked && !held.admit(key, metric, routers, log) {
			continue
		}
		held.displace(key, routers, log)
		if tracked {
			continue
		}
		if err := settleRouter(key, routers, metric, log); err != nil {
			reportRouteUnlessGone(log, key, metric, err)
		}
	}
}

// displace removes the route of the kernel through the router of key when it would win over
// that of Ze, or has the same metric. The kernel wrote such a route before Ze set the metric of
// its routes. The next advertisement writes it at the metric Ze asked for, and until then the
// lifetime that was read counts. A caller that writes the route of Ze calls this first: the
// kernel takes no two routes at one metric. The caller MUST hold dhcpMu.
func (h *defaultRoutes) displace(key routerKey, routers map[routerKey]routerEntry, log *slog.Logger) {
	route, listed := h.learned(key.routerIP)
	if !listed {
		return
	}
	if route.Metric == rtproto.DemotedRAMetric {
		return
	}
	entry, tracked := routers[key]
	if !tracked {
		return
	}
	if int(route.Metric) > effectiveMetric(entry.metric, entry.metricState) {
		return
	}
	// Without a known end the entry could not outlive the route.
	if entry.until.IsZero() {
		return
	}
	old := deviceRoute{device: h.device, destination: defaultRouteV6, gateway: route.Gateway, metric: int(route.Metric), proto: rtproto.RA}
	if err := old.remove(h.backend, h.table); err != nil {
		// The kernel can have deleted it first. When it did not, the next reading finds it.
		entry.readAt = h.at.Add(routerReadAgain)
		routers[key] = entry
		log.Debug("interface: kernel IPv6 default route not removed", "iface", key.ifaceName, "router", key.routerIP, "err", err)
		return
	}
	entry.unseen, entry.readAt = true, entry.until
	routers[key] = entry
	log.Info("interface: removed the IPv6 default route of the kernel, which would win over that of Ze",
		"iface", key.ifaceName, "router", key.routerIP, "metric", route.Metric)
}

// followDueRouters reads the routes of each interface that has a router whose lifetime, as last
// read, is over, or that another reading was promised for. A refreshed lifetime causes no event,
// so only a reading tells it from one that ended. The resync calls it each second, and it reads
// nothing when nothing is due. The caller MUST hold dhcpMu.
func followDueRouters(routers map[routerKey]routerEntry, log *slog.Logger) {
	now := time.Now()
	due := map[string]struct{}{}
	for key, entry := range routers {
		if !entry.readAt.IsZero() && !now.Before(entry.readAt) {
			due[key.ifaceName] = struct{}{}
		}
	}
	for name := range due {
		held, err := followRouters(name, routers, log)
		// refuse-by-default: guards applyLinkEvent -- the event or the commit before it is a warning, and one each second would hide the rest of the log
		if err != nil {
			log.Debug("interface: IPv6 default routes still not read", "iface", name, "err", err)
			continue
		}
		if held == nil {
			continue
		}
		for key := range routers {
			if key.ifaceName == name {
				held.displace(key, routers, log)
				writeMissing(key, routers, log)
			}
		}
	}
}

// writeMissing tries the write of a route again that failed before. The first failure was
// reported. The caller MUST hold dhcpMu.
func writeMissing(key routerKey, routers map[routerKey]routerEntry, log *slog.Logger) {
	entry := routers[key]
	if entry.metricState != routeMetricUnknown {
		return
	}
	// refuse-by-default: guards followDueRouters -- the first failure is reported, and one each ten seconds would hide the rest of the log
	if err := settleRouter(key, routers, entry.metric, log); err != nil {
		log.Debug("interface: IPv6 default route still not written", "iface", key.ifaceName, "router", key.routerIP, "err", err)
	}
}

// reportRoutersNotRead reports default routes that could not be read, unless the device is gone.
func reportRoutersNotRead(log *slog.Logger, name string, err error) {
	if hasNoDevice(name) {
		log.Debug("interface: IPv6 default routes not read, because the interface has no device", "iface", name, "err", err)
		return
	}
	log.Warn("interface: could not read the IPv6 default routes of the kernel, so a router whose lifetime ended can keep its route; trying again each second",
		"iface", name, "err", err, "fix", "ip -6 route show default dev "+name, "code", codeDoctorIfaceDefaultRoute)
}
