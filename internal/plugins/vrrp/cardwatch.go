// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- a group follows its network card
// Overview: groupkeeper.go -- the worker that reads the watch
// Related: register.go -- watchLinks, which turns link events into wake-ups

package vrrp

import "slices"

// groupCards answers the interfaces of specs, sorted, each once. A unit with a VLAN also has
// the name of its VLAN device, because that one can come later than the card under it.
func groupCards(specs []GroupSpec) []string {
	names := make([]string, 0, len(specs))
	for i := range specs {
		names = append(names, specs[i].Interface)
		if specs[i].VLANID != 0 {
			names = append(names, UnitDeviceName(specs[i].Interface, specs[i].VLANID))
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// cardWatch is one watch over a set of interfaces that changes with the configuration. Only
// the worker of groupKeeper uses it, and the worker MUST call end when it stops. One with a
// nil watch never signals.
type cardWatch struct {
	// watch starts a watch over the interfaces and answers how to end it (watchLinks).
	watch func(names []string) (<-chan struct{}, func())
	names []string
	// changes has a signal after an event of one of names. It is nil while nothing is watched.
	changes <-chan struct{}
	cancel  func()
}

// follow watches names in the place of the names before them. It drops a signal that waits, so
// the caller MUST look at the groups after it.
func (w *cardWatch) follow(names []string) {
	if w.watch == nil {
		return
	}
	if slices.Equal(names, w.names) {
		return
	}
	w.end()
	w.names = names
	if len(names) > 0 {
		w.changes, w.cancel = w.watch(names)
	}
}

// end stops the watch.
func (w *cardWatch) end() {
	if w.cancel != nil {
		w.cancel()
	}
	w.names, w.changes, w.cancel = nil, nil, nil
}
