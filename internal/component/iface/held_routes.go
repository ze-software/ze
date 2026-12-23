// Design: docs/architecture/config/apply-ordering.md -- the routes of somebody else that go with an address
// Related: adopted.go -- readHeld, which holds them, and giveBack, which returns them
// Related: lease_routes.go -- the routes that wait for a lease of Ze
// Related: backend.go -- Backend, which this capability completes

package iface

import (
	"bytes"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
)

// HeldRoute is a route that neither Ze nor the kernel made, as a backend read it.
type HeldRoute struct {
	// Text is the route in the words of `ip route add`, and IPv6 says that it needs `ip -6`.
	Text string `json:"text"`
	IPv6 bool   `json:"ipv6"`
	// Message is the backend's own form of the route. Nobody else reads it.
	Message []byte `json:"message"`
	// Devices names the device of each interface index in Message. A device that was made again
	// has another index, and the old one can be that of another device.
	Devices map[int]string `json:"devices"`
	// Stayed says that the route was still there once the commits were applied (settled).
	Stayed bool `json:"stayed"`
}

// command answers the command that adds the route.
func (r *HeldRoute) command() string {
	if r.IPv6 {
		return "ip -6 route add " + r.Text
	}
	return "ip route add " + r.Text
}

// RouteHolder is what a backend offers beside Backend when it can hold routes. The kernel
// deletes the routes of a device with its last IPv4 address, those that have a deleted address
// as their source, and all of them when the device goes down. Nobody writes them again.
type RouteHolder interface {
	// HoldRoutes answers the routes over each of devices, in every table. It leaves out those
	// that the kernel, a router advertisement or a component of Ze made: each comes back on its
	// own. A route that needs another one comes after it.
	HoldRoutes(devices map[string]bool) (map[string][]HeldRoute, error)
	// ReturnRoutes writes routes again, in this order, and answers the outcome of each one. It
	// writes nothing for one whose table has a route with the same destination and metric. The
	// exception is one that the kernel kept without its source address: that one gets it back.
	// It MUST NOT write a route over another device than HoldRoutes read it on.
	ReturnRoutes(routes []HeldRoute) []error
}

// readRoutes fills in the routes over devices. One that has none gets an empty list: nil says
// that nobody read them.
func (h heldInterfaces) readRoutes(devices map[string]bool, b Backend) error {
	holder, capable := b.(RouteHolder)
	// refuse-by-default: guards HeldRoute -- the list stays nil, which says that nobody read the routes
	if !capable {
		return nil
	}
	devices = maps.Clone(devices)
	maps.DeleteFunc(devices, func(device string, _ bool) bool { return !h.has(device) })
	routes, err := holder.HoldRoutes(devices)
	if err != nil {
		return opererr.Wrap(err,
			"Ze could not read the routes of the system before the commit",
			"without that, a commit that fails later could remove a route that was there",
			"ip route show table all")
	}
	for name := range devices {
		device, found := h[name]
		if !found {
			continue
		}
		device.routes = append([]HeldRoute{}, routes[name]...)
		h[name] = device
	}
	return nil
}

func (h *heldInterface) hasRoute(route *HeldRoute) bool {
	return slices.ContainsFunc(h.routes, func(r HeldRoute) bool { return bytes.Equal(r.Message, route.Message) })
}

// awaitsLease reports whether device had an address of Ze's own DHCP client and does not have it
// now.
func (h heldInterfaces) awaitsLease(now heldInterfaces, device string) bool {
	for cidr := range h[device].leased {
		if !slices.Contains(now[device].addrs, cidr) {
			return true
		}
	}
	return false
}

// returnRoutes writes the held routes again, for each device that is where it was, and answers
// each failure. displaced names the other devices.
//
// ReturnRoutes waits up to three seconds while the kernel looks for a duplicate of an IPv6 source
// address. The caller holds the lock of the operations meanwhile, so every other change of the
// interfaces waits too.
func (h heldInterfaces) returnRoutes(now heldInterfaces, b Backend) []error {
	holder, capable := b.(RouteHolder)
	// refuse-by-default: guards readRoutes -- it read no route of a backend that holds none
	if !capable {
		return nil
	}
	var routes []HeldRoute
	var devices []string
	for _, name := range slices.Sorted(maps.Keys(h)) {
		if !h.inPlace(now, name) {
			continue
		}
		for _, route := range h[name].routes {
			routes, devices = append(routes, route), append(devices, name)
		}
	}
	if len(routes) == 0 {
		return nil
	}
	var errs []error
	for i, err := range holder.ReturnRoutes(routes) {
		if err == nil {
			continue
		}
		lost := &notGivenBack{device: devices[i], kind: "route", value: routes[i].Text, fix: routes[i].command(), cause: err}
		if h.awaitsLease(now, devices[i]) {
			lost.route = &routes[i]
		}
		errs = append(errs, lost)
	}
	return errs
}

// instanceOf answers the VRF device that device is in, or "" for the default instance.
func (h heldInterfaces) instanceOf(device string) string {
	master := h[device].master
	if h[master].kind == linkTypeVRF {
		return master
	}
	return ""
}

// inPlace reports whether device is there now, in the instance where it was held. An address or
// a route of another instance MUST NOT come to a device.
func (h heldInterfaces) inPlace(now heldInterfaces, device string) bool {
	return now.has(device) && now.instanceOf(device) == h.instanceOf(device)
}
