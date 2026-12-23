// Design: docs/architecture/config/apply-ordering.md -- the routes that need the lease of Ze's own DHCP client
// Related: held_routes.go -- returnRoutes, which answers the routes that the kernel refused
// Related: given_back.go -- notGivenBack, and the warning for one that is dropped
// Related: register.go -- the event of a lease, and the worker that calls retry

package iface

import (
	"errors"
	"sync"
)

// leaseRoutes are the held routes that the kernel refused because an address that Ze's own DHCP
// client leased was not back yet: the client asks for it again after the apply. Safe for
// concurrent use.
type leaseRoutes struct {
	mu      sync.Mutex
	waiting []*notGivenBack
	// wake tells the worker of the plugin that a lease arrived.
	wake chan struct{}
}

// routesForLease are those of this process. They are above one run of the plugin, as adoptions is.
var routesForLease = leaseRoutes{wake: make(chan struct{}, 1)}

// warnNotGivenBack logs a warning for each error of errs, but for a route that waits for a lease.
func warnNotGivenBack(message string, errs []error) {
	logNotGivenBack(message, routesForLease.keep(errs))
}

// keep takes the routes that wait for a lease from errs, and answers the others.
func (w *leaseRoutes) keep(errs []error) []error {
	w.mu.Lock()
	defer w.mu.Unlock()
	var others []error
	for _, err := range errs {
		lost, known := errors.AsType[*notGivenBack](err)
		if !known {
			others = append(others, err)
			continue
		}
		if lost.route == nil {
			others = append(others, err)
			continue
		}
		loggerPtr.Load().Info("iface config: a route waits for the lease of the interface", "iface", lost.device, "route", lost.value)
		w.waiting = append(w.waiting, lost)
	}
	return others
}

// retry writes the routes again, after a lease arrived. One that the kernel still refuses goes on
// waiting: the lease can be that of another interface.
//
// ReturnRoutes can wait for an address check, so the caller MUST NOT hold a lock.
func (w *leaseRoutes) retry(b Backend) {
	w.mu.Lock()
	defer w.mu.Unlock()
	holder, capable := b.(RouteHolder)
	if !capable {
		return
	}
	if len(w.waiting) == 0 {
		return
	}
	routes := make([]HeldRoute, len(w.waiting))
	for i, lost := range w.waiting {
		routes[i] = *lost.route
	}
	var refused []*notGivenBack
	for i, err := range holder.ReturnRoutes(routes) {
		if err != nil {
			w.waiting[i].cause = err
			refused = append(refused, w.waiting[i])
		}
	}
	w.waiting = refused
}

// drop ends the wait when a commit begins, with a warning for each route: the commit decides anew
// what its interfaces have.
func (w *leaseRoutes) drop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	errs := make([]error, len(w.waiting))
	for i, lost := range w.waiting {
		errs[i] = lost
	}
	w.waiting = nil
	logNotGivenBack("iface config: another commit begins, and a route that waited for a lease is not back", errs)
}
