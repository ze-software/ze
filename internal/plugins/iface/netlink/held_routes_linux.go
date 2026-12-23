// Design: docs/architecture/config/apply-ordering.md -- the routes of somebody else that go with an address
// Overview: ifacenetlink.go -- package hub
// Related: held_routes_message_linux.go -- the message of one route
// Related: route_linux.go -- the routes an operator reads

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/nldump"
)

// The interface component finds the capability by type assertion, which says nothing when
// a method is missing.
var _ iface.RouteHolder = (*netlinkBackend)(nil)

// addressCheckLimit is how long one ReturnRoutes waits for the kernel to finish the duplicate
// address detection of the addresses that came back, which takes one second and a random part of
// another. No message says that it ended on every kernel, so addressCheckPoll asks.
const (
	addressCheckLimit = 3 * time.Second
	addressCheckPoll  = 50 * time.Millisecond
)

// HoldRoutes keeps each route as the message of the kernel, as `ip route save` does: a route
// has more attributes than a type here would name, and without one of them it is another route.
//
// It asks for one device at a time, and the kernel then sends the routes of that one only. A
// router with a full table would send a million of them for each commit.
func (b *netlinkBackend) HoldRoutes(devices map[string]bool) (map[string][]iface.HeldRoute, error) {
	held := make(map[string][]iface.HeldRoute, len(devices))
	if len(devices) == 0 {
		return held, nil
	}
	links, err := listLinks()
	if err != nil {
		return nil, fmt.Errorf("iface: list the links of the routes: %w", err)
	}
	names := make(map[int]string, len(links))
	for _, link := range links {
		names[link.Attrs().Index] = link.Attrs().Name
	}
	handle, err := openRouteList()
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	for _, link := range links {
		attrs := link.Attrs()
		if !devices[attrs.Name] {
			continue
		}
		var through []iface.HeldRoute
		for _, family := range []uint8{unix.AF_INET, unix.AF_INET6} {
			messages, err := deviceRoutes(handle, attrs.Index, family)
			if err != nil {
				return nil, fmt.Errorf("iface: list the routes over %s: %w", attrs.Name, err)
			}
			for _, message := range messages {
				route, kept, err := readHeldRoute(message, family, names)
				if err != nil {
					return nil, err
				}
				if !kept {
					continue
				}
				if route.gateway {
					through = append(through, route.held)
					continue
				}
				held[attrs.Name] = append(held[attrs.Name], route.held)
			}
		}
		held[attrs.Name] = append(held[attrs.Name], through...)
	}
	return held, nil
}

// openRouteList opens the socket that deviceRoutes asks. The caller MUST close it.
func openRouteList() (*nl.SocketHandle, error) {
	socket, err := nl.Subscribe(unix.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("iface: open a socket to list the routes: %w", err)
	}
	if err := socket.SetReceiveTimeout(&nl.SocketTimeoutTv); err != nil {
		socket.Close()
		return nil, fmt.Errorf("iface: set the timeout of the list of the routes: %w", err)
	}
	// Without this option the kernel ignores the device of the request.
	if err := unix.SetsockoptInt(socket.GetFd(), unix.SOL_NETLINK, unix.NETLINK_GET_STRICT_CHK, 1); err != nil {
		socket.Close()
		return nil, fmt.Errorf("iface: ask the kernel to filter the list of the routes: %w", err)
	}
	return &nl.SocketHandle{Socket: socket}, nil
}

// deviceRoutes answers the routes of one family over the device with this index.
func deviceRoutes(handle *nl.SocketHandle, index int, family uint8) ([][]byte, error) {
	messages, err := nldump.Complete(func() ([][]byte, error) {
		request := nl.NewNetlinkRequest(unix.RTM_GETROUTE, unix.NLM_F_DUMP)
		request.Sockets = map[int]*nl.SocketHandle{unix.NETLINK_ROUTE: handle}
		request.AddData(&nl.RtMsg{RtMsg: unix.RtMsg{Family: family}})
		request.AddData(nl.NewRtAttr(unix.RTA_OIF, nl.Uint32Attr(uint32(index)))) //nolint:gosec // an interface index is positive
		return request.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWROUTE)
	})
	if errors.Is(err, unix.ENODEV) {
		return nil, nil // The device went after the listing.
	}
	return messages, err
}

// ReturnRoutes writes each message back, with the index that its devices have now.
func (b *netlinkBackend) ReturnRoutes(routes []iface.HeldRoute) []error {
	outcomes := make([]error, len(routes))
	links, err := listLinks()
	if err != nil {
		for i := range outcomes {
			outcomes[i] = fmt.Errorf("list the links of the route: %w", err)
		}
		return outcomes
	}
	indexes := make(map[string]int, len(links))
	for _, link := range links {
		indexes[link.Attrs().Name] = link.Attrs().Index
	}
	deadline := time.Now().Add(addressCheckLimit)
	for i := range routes {
		outcomes[i] = returnRoute(&routes[i], indexes, deadline)
	}
	return outcomes
}

func returnRoute(route *iface.HeldRoute, indexes map[string]int, deadline time.Time) error {
	message, err := messageNow(route, indexes)
	if err != nil {
		return err
	}
	attrs, err := nl.ParseRouteAttrAsMap(message[unix.SizeofRtMsg:])
	if err != nil {
		return fmt.Errorf("read the held route: %w", err)
	}
	source, _ := netip.AddrFromSlice(attrs[unix.RTA_PREFSRC].Value)
	forms, err := newRouteForms(message, attrs)
	if err != nil {
		return fmt.Errorf("read the held route: %w", err)
	}
	for _, form := range forms {
		err = addRouteFrom(form, source, deadline)
		if errors.Is(err, unix.EEXIST) {
			return returnSource(form, message, attrs)
		}
		if !errors.Is(err, unix.EINVAL) {
			return err
		}
	}
	return err
}

// addRouteFrom writes a new route. The kernel refuses an IPv6 one from an address that it still
// checks for a duplicate, and an address that came back a moment ago is such a one.
func addRouteFrom(message []byte, source netip.Addr, deadline time.Time) error {
	for {
		err := writeRoute(message, unix.NLM_F_EXCL)
		if !errors.Is(err, unix.EINVAL) {
			return err
		}
		if !source.Is6() {
			return err
		}
		checking, readErr := isChecked(source)
		if readErr != nil {
			return errors.Join(err, readErr)
		}
		if !checking {
			return err
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(addressCheckPoll)
	}
}

// isChecked reports whether the kernel still looks for a duplicate of address.
func isChecked(address netip.Addr) (bool, error) {
	held, err := nldump.Complete(func() ([]netlink.Addr, error) { return netlink.AddrList(nil, netlink.FAMILY_V6) })
	if err != nil {
		return false, fmt.Errorf("list the addresses of the source of the route: %w", err)
	}
	for i := range held {
		if held[i].IP.Equal(address.AsSlice()) {
			return held[i].Flags&unix.IFA_F_TENTATIVE != 0 && held[i].Flags&unix.IFA_F_DADFAILED == 0, nil
		}
	}
	return false, nil
}

// returnSource gives an IPv6 route its source address back. The kernel keeps such a route when
// the address goes, and takes the source from it. It deletes an IPv4 one. A route that differs in
// anything else is the one of somebody who wrote it since, and stays.
func returnSource(form, message []byte, attrs routeAttrs) error {
	if nl.DeserializeRtMsg(message).Family != unix.AF_INET6 {
		return nil
	}
	// refuse-by-default: guards lacksOnlySource -- the held route had no source that the kernel could take
	if _, found := attrs[unix.RTA_PREFSRC]; !found {
		return nil
	}
	places := routeIndexes(attrs)
	if len(places) == 0 {
		return nil
	}
	handle, err := openRouteList()
	if err != nil {
		return err
	}
	defer handle.Close()
	present, err := deviceRoutes(handle, readIndex(places[0]), unix.AF_INET6)
	if err != nil {
		return fmt.Errorf("list the routes that are there: %w", err)
	}
	for _, other := range present {
		same, err := lacksOnlySource(other, message)
		if err != nil {
			return err
		}
		if same {
			return writeRoute(form, unix.NLM_F_REPLACE)
		}
	}
	return nil
}

// writeRoute makes the route of message. how is NLM_F_EXCL or NLM_F_REPLACE.
func writeRoute(message []byte, how int) error {
	request := nl.NewNetlinkRequest(unix.RTM_NEWROUTE, unix.NLM_F_CREATE|unix.NLM_F_ACK|how)
	request.AddRawData(message)
	_, err := request.Execute(unix.NETLINK_ROUTE, 0)
	return err
}
