// Design: docs/architecture/config/apply-ordering.md -- what somebody removed in a confirmed-commit window stays removed
// Related: adoption.go -- the record that is marked and read here
// Related: commit_hold.go -- end, which marks the record once a commit is applied
// Related: adoption_store.go -- the stored form of the marks

package iface

import (
	"maps"
	"slices"
)

// settle answers the record of an open window with a mark at each address and route that is still
// there now that the commit is applied. One that has the mark and is gone later was removed by
// somebody else, so the end of the window does not write it again.
//
// The record keeps what is still there: the revert removes each address that it does not name.
func (r *adoptionRecord) settle(b Backend) *adoptionRecord {
	if !r.inWindow() {
		return r
	}
	if r.since == nil {
		return r
	}
	if b == nil {
		return r
	}
	now, err := r.since.heldNow(r.since.routed(false), b)
	if err != nil {
		loggerPtr.Load().Warn("iface config: could not read the interfaces after the commit, so the end of the window can write an address or a route again that somebody removed",
			"err", err, "code", codeDoctorIfaceStateUnread, "fix", "ze show interface")
		return r
	}
	settled := &adoptionRecord{trial: r.trial, since: r.since.settled(now), last: r.last, before: r.before, earlier: r.earlier}
	adoptions.CompareAndSwap(r, settled)
	return settled
}

// heldNow answers what the kernel has now, with the routes over devices.
func (a *adoption) heldNow(devices map[string]bool, b Backend) (heldInterfaces, error) {
	infos, err := b.ListInterfaces()
	if err != nil {
		return nil, err
	}
	now := heldIn(infos)
	if len(devices) == 0 {
		return now, nil
	}
	return now, now.readRoutes(devices, b)
}

// routed answers the devices that a holds a route over. With marked it answers only those with a
// route that was still there after the commit.
func (a *adoption) routed(marked bool) map[string]bool {
	devices := map[string]bool{}
	if a == nil {
		return devices
	}
	for device := range a.held {
		if slices.ContainsFunc(a.held[device].routes, func(r HeldRoute) bool { return r.Stayed || !marked }) {
			devices[device] = true
		}
	}
	return devices
}

// settled answers a with a mark at each address and route that now has.
func (a *adoption) settled(now heldInterfaces) *adoption {
	after := *a
	after.held = make(heldInterfaces, len(a.held))
	for device := range a.held {
		held, there := a.held[device], now[device]
		held.stayed = map[string]bool{}
		for _, cidr := range held.addrs {
			if slices.Contains(there.addrs, cidr) {
				held.stayed[cidr] = true
			}
		}
		held.routes = slices.Clone(held.routes)
		for i := range held.routes {
			held.routes[i].Stayed = there.hasRoute(&held.routes[i])
		}
		after.held[device] = held
	}
	return &after
}

// withoutRemoved answers a without each address and route that has the mark of settled and that
// found does not have. An empty found says that nobody read the kernel.
func (a *adoption) withoutRemoved(found heldInterfaces) *adoption {
	if a == nil {
		return nil
	}
	if len(found) == 0 {
		return a
	}
	after := *a
	after.held = make(heldInterfaces, len(a.held))
	for device := range a.held {
		held, there := a.held[device], found[device]
		removed := func(cidr string) bool { return held.stayed[cidr] && !slices.Contains(there.addrs, cidr) }
		held.addrs = slices.DeleteFunc(slices.Clone(held.addrs), removed)
		held.leases = maps.Clone(held.leases)
		maps.DeleteFunc(held.leases, func(cidr string, _ heldLease) bool { return removed(cidr) })
		if there.routes != nil || !found.has(device) { // Otherwise nobody read its routes.
			held.routes = slices.DeleteFunc(slices.Clone(held.routes), func(r HeldRoute) bool {
				return r.Stayed && !there.hasRoute(&r)
			})
		}
		after.held[device] = held
	}
	return &after
}
