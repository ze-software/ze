// Design: docs/architecture/config/apply-ordering.md -- the routes of somebody else that go with an address
// Overview: held_routes_linux.go -- HoldRoutes and ReturnRoutes, which read and write these messages

//go:build linux

package ifacenetlink

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"iter"
	"maps"
	"net/netip"
	"slices"
	"syscall"

	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// hopStateFlags are the flags that the kernel sets on a next hop it reports, and
	// routeStateFlags those on a route. It refuses a new route that is dead or has no link.
	hopStateFlags   = unix.RTNH_F_DEAD | unix.RTNH_F_LINKDOWN | unix.RTNH_F_OFFLOAD | unix.RTNH_F_TRAP
	routeStateFlags = hopStateFlags | unix.RTM_F_OFFLOAD | unix.RTM_F_TRAP | unix.RTM_F_OFFLOAD_FAILED

	// attrNexthopID is RTA_NH_ID of include/uapi/linux/rtnetlink.h, which the unix package
	// does not have.
	attrNexthopID = 30
)

// routeAttrs are the attributes of a route by type. Each value is a part of the message.
type routeAttrs = map[uint16]syscall.NetlinkRouteAttr

// readRoute is one route of a dump. gateway is true for one that the kernel accepts only when
// it has a route to that gateway.
type readRoute struct {
	held    iface.HeldRoute
	gateway bool
}

// readHeldRoute answers kept false for a route that is not one to hold. names has the device of
// each interface index.
func readHeldRoute(message []byte, family uint8, names map[int]string) (route readRoute, kept bool, err error) {
	if len(message) < unix.SizeofRtMsg {
		return readRoute{}, false, fmt.Errorf("iface: the kernel answered a route of %d octets", len(message))
	}
	message = slices.Clone(message) // The flags are cleared in it.
	header := nl.DeserializeRtMsg(message)
	if header.Family != family {
		return readRoute{}, false, nil // A kernel without the family answers with the routes of the others.
	}
	if header.Flags&unix.RTM_F_CLONED != 0 {
		return readRoute{}, false, nil
	}
	if comesBack(header.Protocol) {
		return readRoute{}, false, nil
	}
	attrs, err := nl.ParseRouteAttrAsMap(message[unix.SizeofRtMsg:])
	if err != nil {
		return readRoute{}, false, fmt.Errorf("iface: read a route of the kernel: %w", err)
	}
	if expires(attrs) {
		return readRoute{}, false, nil // Written back, it would have no end.
	}
	clear(attrs[unix.RTA_CACHEINFO].Value) // How long nobody used it. Two reads of one route are equal then.
	header.Flags &^= routeStateFlags
	for hop := range routeHops(attrs) {
		hop[2] &^= hopStateFlags
	}
	devices := map[int]string{}
	for _, place := range routeIndexes(attrs) {
		if index := readIndex(place); index != 0 {
			devices[index] = names[index]
		}
	}
	for _, kind := range []uint16{unix.RTA_GATEWAY, unix.RTA_VIA, unix.RTA_MULTIPATH} {
		if _, found := attrs[kind]; found {
			route.gateway = true
		}
	}
	route.held = iface.HeldRoute{
		Text: heldRouteText(header, attrs, devices), IPv6: family == unix.AF_INET6, Message: message, Devices: devices,
	}
	return route, true, nil
}

// comesBack reports whether the kernel, a router or a component of Ze writes a route of
// protocol again.
func comesBack(protocol uint8) bool {
	if slices.Contains([]uint8{unix.RTPROT_KERNEL, unix.RTPROT_RA, unix.RTPROT_REDIRECT}, protocol) {
		return true
	}
	return rtproto.Proto(protocol) == rtproto.Iface || rtproto.IsZe(int(protocol))
}

// expires reports whether the route ends on its own. The time is the third number of struct
// rta_cacheinfo, and 0 is none.
func expires(attrs routeAttrs) bool {
	info := attrs[unix.RTA_CACHEINFO].Value
	return len(info) >= 12 && binary.NativeEndian.Uint32(info[8:]) != 0
}

// routeHops walks the next hops of a multipath route. Each one is a struct rtnexthop, which is a
// length of two octets, the flags, a weight and the interface index, and its own attributes.
func routeHops(attrs routeAttrs) iter.Seq[[]byte] {
	return func(yield func([]byte) bool) {
		rest := attrs[unix.RTA_MULTIPATH].Value
		for len(rest) >= unix.SizeofRtNexthop {
			size := int(binary.NativeEndian.Uint16(rest))
			if size < unix.SizeofRtNexthop {
				return
			}
			if size > len(rest) {
				return
			}
			if !yield(rest[:size]) {
				return
			}
			aligned := (size + unix.RTA_ALIGNTO - 1) &^ (unix.RTA_ALIGNTO - 1)
			rest = rest[min(len(rest), aligned):]
		}
	}
}

// hopAttrs answers the attributes of one next hop. It answers none for a hop it cannot read: the
// kernel wrote it.
func hopAttrs(hop []byte) routeAttrs {
	attrs, err := nl.ParseRouteAttrAsMap(hop[unix.SizeofRtNexthop:])
	if err != nil {
		return nil
	}
	return attrs
}

// routeIndexes answers the places in a message that have an interface index: that of the route,
// that of each next hop, and those in an SRv6 action.
func routeIndexes(attrs routeAttrs) [][]byte {
	const indexSize = 4
	var places [][]byte
	add := func(value []byte) {
		if len(value) == indexSize {
			places = append(places, value)
		}
	}
	add(attrs[unix.RTA_OIF].Value)
	addAction := func(attrs routeAttrs) {
		kind := attrs[unix.RTA_ENCAP_TYPE].Value
		if len(kind) < 2 {
			return
		}
		if binary.NativeEndian.Uint16(kind) != unix.LWTUNNEL_ENCAP_SEG6_LOCAL {
			return
		}
		action, err := nl.ParseRouteAttrAsMap(attrs[unix.RTA_ENCAP].Value)
		if err != nil {
			return
		}
		add(action[nl.SEG6_LOCAL_IIF].Value)
		add(action[nl.SEG6_LOCAL_OIF].Value)
	}
	addAction(attrs)
	for hop := range routeHops(attrs) {
		add(hop[4:unix.SizeofRtNexthop])
		addAction(hopAttrs(hop))
	}
	return places
}

func readIndex(place []byte) int { return int(binary.NativeEndian.Uint32(place)) }

// messageNow answers the message of route with the index that each of its devices has now.
func messageNow(route *iface.HeldRoute, indexes map[string]int) ([]byte, error) {
	if len(route.Message) < unix.SizeofRtMsg {
		return nil, fmt.Errorf("the held route has %d octets", len(route.Message))
	}
	message := slices.Clone(route.Message)
	attrs, err := nl.ParseRouteAttrAsMap(message[unix.SizeofRtMsg:])
	if err != nil {
		return nil, fmt.Errorf("read the held route: %w", err)
	}
	for _, place := range routeIndexes(attrs) {
		held := readIndex(place)
		if held == 0 {
			continue
		}
		name := route.Devices[held]
		index, present := indexes[name]
		if !present {
			return nil, fmt.Errorf("the route goes over the interface %q, which is not there now", name)
		}
		binary.NativeEndian.PutUint32(place, uint32(index)) //nolint:gosec // an interface index is positive
	}
	return message, nil
}

// newRouteForms answers message in each form that the kernel can accept for a new route, the best
// one first. A route over a nexthop object is reported with the object and with what the object
// says, and the kernel refuses the two together. The second form is for an object that is gone.
func newRouteForms(message []byte, attrs routeAttrs) ([][]byte, error) {
	// refuse-by-default: guards withoutAttrs -- a route without a nexthop object has one form, the message itself
	if _, found := attrs[attrNexthopID]; !found {
		return [][]byte{message}, nil
	}
	expanded := []uint16{unix.RTA_GATEWAY, unix.RTA_VIA, unix.RTA_OIF, unix.RTA_MULTIPATH, unix.RTA_ENCAP, unix.RTA_ENCAP_TYPE}
	byObject, err := withoutAttrs(message, expanded...)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(expanded, func(kind uint16) bool { _, found := attrs[kind]; return found }) {
		return [][]byte{byObject}, nil // net.ipv4.nexthop_compat_mode is 0.
	}
	byHops, err := withoutAttrs(message, attrNexthopID)
	if err != nil {
		return nil, err
	}
	return [][]byte{byObject, byHops}, nil
}

func withoutAttrs(message []byte, kinds ...uint16) ([]byte, error) {
	attrs, err := nl.ParseRouteAttr(message[unix.SizeofRtMsg:])
	if err != nil {
		return nil, err
	}
	kept := slices.Clone(message[:unix.SizeofRtMsg])
	for i := range attrs {
		if !slices.Contains(kinds, attrs[i].Attr.Type) {
			kept = append(kept, nl.NewRtAttr(int(attrs[i].Attr.Type), attrs[i].Value).Serialize()...)
		}
	}
	return kept, nil
}

// routeKey is what the header of a route says, without its flags and its scope.
type routeKey struct{ destination, source, tos, table, protocol, kind uint8 }

func keyOf(header *nl.RtMsg) routeKey {
	return routeKey{
		destination: header.Dst_len, source: header.Src_len, tos: header.Tos,
		table: header.Table, protocol: header.Protocol, kind: header.Type,
	}
}

// lacksOnlySource reports whether present is the route of held, without its source address.
func lacksOnlySource(present, held []byte) (bool, error) {
	if len(present) < unix.SizeofRtMsg {
		return false, fmt.Errorf("the kernel answered a route of %d octets", len(present))
	}
	if keyOf(nl.DeserializeRtMsg(present)) != keyOf(nl.DeserializeRtMsg(held)) {
		return false, nil
	}
	attrs, err := nl.ParseRouteAttrAsMap(present[unix.SizeofRtMsg:])
	if err != nil {
		return false, fmt.Errorf("read a route that is there: %w", err)
	}
	wanted, err := nl.ParseRouteAttrAsMap(held[unix.SizeofRtMsg:])
	if err != nil {
		return false, fmt.Errorf("read the held route: %w", err)
	}
	if _, found := attrs[unix.RTA_PREFSRC]; found {
		return false, nil
	}
	delete(wanted, unix.RTA_PREFSRC)
	for _, both := range []routeAttrs{attrs, wanted} {
		delete(both, unix.RTA_CACHEINFO) // How long nobody used it.
		for hop := range routeHops(both) {
			hop[2] &^= hopStateFlags
		}
	}
	return maps.EqualFunc(attrs, wanted, func(a, b syscall.NetlinkRouteAttr) bool { return bytes.Equal(a.Value, b.Value) }), nil
}

// routeTypeWords are the types that `ip route add` names. A unicast route has no word.
var routeTypeWords = map[uint8]string{
	unix.RTN_LOCAL: "local ", unix.RTN_BROADCAST: "broadcast ", unix.RTN_ANYCAST: "anycast ", unix.RTN_MULTICAST: "multicast ",
	unix.RTN_BLACKHOLE: "blackhole ", unix.RTN_UNREACHABLE: "unreachable ", unix.RTN_PROHIBIT: "prohibit ", unix.RTN_THROW: "throw ",
}

// heldRouteText answers the route in the words of `ip route add`. An encapsulation and the metrics
// of a path have no words here: the text is for an operator, and nothing writes a route from it.
func heldRouteText(header *nl.RtMsg, attrs routeAttrs, devices map[int]string) string {
	var text textbuf.Buffer
	text.Str(routeTypeWords[header.Type])
	if address, found := netip.AddrFromSlice(attrs[unix.RTA_DST].Value); found {
		text.Str(address.String()).Byte('/').Uint(uint64(header.Dst_len))
	} else {
		text.Str("default")
	}
	number := func(word string, kind uint16) {
		if value := attrs[kind].Value; len(value) == 4 {
			text.Str(word).Uint(uint64(binary.NativeEndian.Uint32(value)))
		}
	}
	_, byObject := attrs[attrNexthopID]
	_, multipath := attrs[unix.RTA_MULTIPATH]
	switch {
	case byObject:
		number(" nhid ", attrNexthopID)
	case multipath:
	default:
		writeHopWords(&text, attrs, devices[indexOf(attrs)], header.Flags&unix.RTNH_F_ONLINK != 0)
	}
	if header.Tos != 0 {
		text.Str(" tos ").Uint(uint64(header.Tos))
	}
	number(" table ", unix.RTA_TABLE)
	text.Str(" proto ").Uint(uint64(header.Protocol))
	if source, found := netip.AddrFromSlice(attrs[unix.RTA_PREFSRC].Value); found {
		text.Str(" src ").Str(source.String())
	}
	number(" metric ", unix.RTA_PRIORITY)
	if byObject {
		return text.String()
	}
	for hop := range routeHops(attrs) { // `ip route` takes the next hops last.
		text.Str(" nexthop")
		index := readIndex(hop[4:unix.SizeofRtNexthop])
		writeHopWords(&text, hopAttrs(hop), devices[index], hop[2]&unix.RTNH_F_ONLINK != 0)
		text.Str(" weight ").Uint(uint64(hop[3]) + 1)
	}
	return text.String()
}

func indexOf(attrs routeAttrs) int {
	if value := attrs[unix.RTA_OIF].Value; len(value) == 4 {
		return readIndex(value)
	}
	return 0
}

func writeHopWords(text *textbuf.Buffer, attrs routeAttrs, device string, onlink bool) {
	if gateway, found := netip.AddrFromSlice(attrs[unix.RTA_GATEWAY].Value); found {
		text.Str(" via ").Str(gateway.String())
	}
	// struct rtvia: a family of two octets, then the address.
	if via := attrs[unix.RTA_VIA].Value; len(via) > 2 {
		if gateway, found := netip.AddrFromSlice(via[2:]); found {
			text.Str(" via inet6 ").Str(gateway.String())
		}
	}
	if device != "" {
		text.Str(" dev ").Str(device)
	}
	if onlink {
		text.Str(" onlink")
	}
}
