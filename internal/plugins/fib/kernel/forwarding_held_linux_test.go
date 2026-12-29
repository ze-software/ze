//go:build linux

// Design: docs/architecture/fib/README.md -- the routes the kernel still holds
// Related: forwarding_held_linux.go -- parseTableRoute, applyNexthopObject

package fibkernel

import (
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"
)

// routeMessage builds the body of an RTM_NEWROUTE as the kernel sends it.
func routeMessage(header unix.RtMsg, attrs ...*nl.RtAttr) []byte {
	body := (&nl.RtMsg{RtMsg: header}).Serialize()
	msg := append([]byte(nil), body...)
	for _, attr := range attrs {
		msg = append(msg, attr.Serialize()...)
	}
	return msg
}

// multipathHop builds one rtnexthop record with an optional encapsulation type.
func multipathHop(flags uint8, encap uint16) []byte {
	var attrs []byte
	if encap != 0 {
		attrs = nl.NewRtAttr(unix.RTA_ENCAP_TYPE, nl.Uint16Attr(encap)).Serialize()
	}
	record := make([]byte, unix.SizeofRtNexthop, unix.SizeofRtNexthop+len(attrs))
	binary.NativeEndian.PutUint16(record, uint16(unix.SizeofRtNexthop+len(attrs)))
	record[2] = flags
	return append(record, attrs...)
}

// Goal: a raw route message is read into what decides whether it forwards.
// Method: build messages in the kernel's layout and compare the parsed route.
//
// VALIDATES: AC-23 -- the listing of the table a redirect names.
// PREVENTS: a redirect read as an ordinary device route, and a dead, discard or
// cached route read as one that forwards.
func TestParseTableRoute(t *testing.T) {
	destination := nl.NewRtAttr(unix.RTA_DST, []byte{192, 0, 2, 0})
	table := nl.NewRtAttr(unix.RTA_TABLE, nl.Uint32Attr(1001))
	header := unix.RtMsg{Family: unix.AF_INET, Dst_len: 24, Table: unix.RT_TABLE_COMPAT, Type: unix.RTN_UNICAST}
	with := func(change func(*unix.RtMsg)) unix.RtMsg {
		changed := header
		change(&changed)
		return changed
	}
	key := routeKey{prefix: "192.0.2.0/24", table: 1001}
	several := append(multipathHop(unix.RTNH_F_DEAD, 0), multipathHop(0, lwtunnelEncapNextTable)...)

	for _, tc := range []struct {
		name   string
		msg    []byte
		want   tableRoute
		object uint32
		listed bool
	}{
		{"a device route", routeMessage(header, destination, table, nl.NewRtAttr(unix.RTA_PRIORITY, nl.Uint32Attr(20))),
			tableRoute{key: key, priority: 20, hops: []tableHop{{}}}, 0, true},
		{"a redirect", routeMessage(header, destination, table, nl.NewRtAttr(unix.RTA_ENCAP_TYPE, nl.Uint16Attr(lwtunnelEncapNextTable))),
			tableRoute{key: key, hops: []tableHop{{redirects: true}}}, 0, true},
		{"another encapsulation", routeMessage(header, destination, table, nl.NewRtAttr(unix.RTA_ENCAP_TYPE, nl.Uint16Attr(1))),
			tableRoute{key: key, hops: []tableHop{{}}}, 0, true},
		{"a dead route", routeMessage(with(func(h *unix.RtMsg) { h.Flags = unix.RTNH_F_DEAD }), destination, table),
			tableRoute{key: key, hops: []tableHop{{dead: true}}}, 0, true},
		{"a blackhole", routeMessage(with(func(h *unix.RtMsg) { h.Type = unix.RTN_BLACKHOLE }), destination, table),
			tableRoute{key: key, discards: true, hops: []tableHop{{}}}, 0, true},
		{"the address of an interface", routeMessage(with(func(h *unix.RtMsg) { h.Type = unix.RTN_LOCAL }), destination, table),
			tableRoute{key: key, hops: []tableHop{{}}}, 0, true},
		{"several next hops", routeMessage(header, destination, table, nl.NewRtAttr(unix.RTA_MULTIPATH, several)),
			tableRoute{key: key, hops: []tableHop{{dead: true}, {redirects: true}}}, 0, true},
		{"a nexthop object", routeMessage(header, destination, table, nl.NewRtAttr(attrNexthopID, nl.Uint32Attr(7))),
			tableRoute{key: key, hops: []tableHop{{}}}, 7, true},
		{"the default route of the main table", routeMessage(unix.RtMsg{Family: unix.AF_INET6, Table: unix.RT_TABLE_MAIN, Type: unix.RTN_UNICAST}),
			tableRoute{key: routeKey{prefix: "::/0", table: mainTableID}, hops: []tableHop{{}}}, 0, true},
		{"a cached copy", routeMessage(with(func(h *unix.RtMsg) { h.Flags = unix.RTM_F_CLONED }), destination, table),
			tableRoute{}, 0, false},
		{"a truncated message", make([]byte, unix.SizeofRtMsg-1), tableRoute{}, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			route, object, listed, err := parseTableRoute(tc.msg)
			if err != nil {
				t.Fatal(err)
			}
			if listed != tc.listed || object != tc.object {
				t.Errorf("listed %v with object %d, want %v with %d", listed, object, tc.listed, tc.object)
			}
			if !reflect.DeepEqual(route, tc.want) {
				t.Errorf("route = %+v, want %+v", route, tc.want)
			}
		})
	}

	t.Run("a next hop record longer than its attribute", func(t *testing.T) {
		record := multipathHop(0, 0)
		binary.NativeEndian.PutUint16(record, 64)
		if _, _, _, err := parseTableRoute(routeMessage(header, destination, nl.NewRtAttr(unix.RTA_MULTIPATH, record))); err == nil {
			t.Error("no error, want the malformed record refused")
		}
	})
}

// VALIDATES: AC-23 -- a route that uses a nexthop object is judged by the object.
// PREVENTS: a target behind a dead, blackhole, redirecting or deleted object
// counted as one that forwards.
func TestApplyNexthopObject(t *testing.T) {
	byID := map[uint32]*dumpedNexthop{
		1: {id: 1},
		2: {id: 2, flags: unix.RTNH_F_DEAD},
		3: {id: 3, blackhole: true},
		4: {id: 4, encapType: lwtunnelEncapNextTable},
		5: {id: 5, group: []nhGroupMember{{id: 2}, {id: 1}}},
		6: {id: 6, group: []nhGroupMember{{id: 2}, {id: 99}}},
		7: {id: 7, group: []nhGroupMember{{id: 1}, {id: 4}}},
	}
	for _, tc := range []struct {
		name     string
		object   uint32
		forwards bool
	}{
		{"a live object", 1, true},
		{"a dead object", 2, false},
		{"a blackhole object", 3, false},
		{"a redirect object", 4, false},
		{"a group with one live member", 5, true},
		{"a group with none", 6, false},
		{"a group with a redirect", 7, false},
		{"an object that is gone", 99, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			route := tableRoute{key: routeKey{prefix: "192.0.2.0/24", table: 1001}, hops: []tableHop{{}}}
			applyNexthopObject(&route, tc.object, byID)
			_, forwards := forwardingTargets([]tableRoute{route})[route.key]
			if forwards != tc.forwards {
				t.Errorf("forwards = %v, want %v (%+v)", forwards, tc.forwards, route)
			}
		})
	}
}
