// Design: docs/architecture/config/apply-ordering.md -- the routes of somebody else that go with an address
// Related: held_routes_message_linux.go -- the code under test

//go:build linux

package ifacenetlink

import (
	"encoding/binary"
	"net"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
)

type testAttr struct {
	kind  int
	value []byte
}

func number(value uint32) []byte { return binary.NativeEndian.AppendUint32(nil, value) }

// routeMessage builds a default route of the kind the kernel reports.
func routeMessage(protocol uint8, flags uint32, attrs ...testAttr) []byte {
	header := &nl.RtMsg{RtMsg: unix.RtMsg{
		Family: unix.AF_INET, Table: unix.RT_TABLE_MAIN, Protocol: protocol, Type: unix.RTN_UNICAST, Flags: flags,
	}}
	message := slices.Clone(header.Serialize())
	for _, attr := range attrs {
		message = append(message, nl.NewRtAttr(attr.kind, attr.value).Serialize()...)
	}
	return message
}

// operatorAttrs are those of `default via 192.0.2.1 dev eth0`, whose eth0 has index 4.
func operatorAttrs(further ...testAttr) []testAttr {
	return append([]testAttr{
		{unix.RTA_TABLE, number(unix.RT_TABLE_MAIN)}, {unix.RTA_GATEWAY, []byte{192, 0, 2, 1}}, {unix.RTA_OIF, number(4)},
	}, further...)
}

// cacheInfo is a struct rta_cacheinfo with the time since the last use and the time to the end.
func cacheInfo(lastUse, expires uint32) testAttr {
	info := make([]byte, 32)
	binary.NativeEndian.PutUint32(info[4:], lastUse)
	binary.NativeEndian.PutUint32(info[8:], expires)
	return testAttr{unix.RTA_CACHEINFO, info}
}

// VALIDATES: a route of the operator is held without the state that the kernel reports with it, so
// two reads of one route are equal. One that ends, or that comes back on its own, is not held.
// PREVENTS: a route that the kernel refuses because it says "no link", and one that counts as
// another route because somebody used it.
//
// MUTATION: drop the mask of routeStateFlags, the clear of RTA_CACHEINFO, expires or comesBack
// from readHeldRoute.
func TestReadHeldRoute(t *testing.T) {
	names := map[int]string{4: "eth0"}
	first, kept, err := readHeldRoute(routeMessage(unix.RTPROT_STATIC, unix.RTNH_F_LINKDOWN|unix.RTNH_F_ONLINK, operatorAttrs(cacheInfo(1, 0))...), unix.AF_INET, names)
	require.NoError(t, err)
	require.True(t, kept)
	assert.True(t, first.gateway)
	assert.Equal(t, "default via 192.0.2.1 dev eth0 onlink table 254 proto 4", first.held.Text)
	assert.Equal(t, names, first.held.Devices)
	assert.Equal(t, uint32(unix.RTNH_F_ONLINK), nl.DeserializeRtMsg(first.held.Message).Flags)

	again, _, err := readHeldRoute(routeMessage(unix.RTPROT_STATIC, unix.RTNH_F_ONLINK, operatorAttrs(cacheInfo(900, 0))...), unix.AF_INET, names)
	require.NoError(t, err)
	assert.Equal(t, first.held.Message, again.held.Message)

	for name, message := range map[string][]byte{
		"ends":         routeMessage(unix.RTPROT_STATIC, 0, operatorAttrs(cacheInfo(0, 600))...),
		"kernel":       routeMessage(unix.RTPROT_KERNEL, 0, operatorAttrs()...),
		"router":       routeMessage(unix.RTPROT_RA, 0, operatorAttrs()...),
		"other family": append([]byte{unix.AF_INET6}, routeMessage(unix.RTPROT_STATIC, 0, operatorAttrs()...)[1:]...),
	} {
		_, kept, err := readHeldRoute(message, unix.AF_INET, names)
		require.NoError(t, err, name)
		assert.False(t, kept, name)
	}
	_, _, err = readHeldRoute([]byte{unix.AF_INET}, unix.AF_INET, names)
	require.Error(t, err)
}

// VALIDATES: a route goes to the index that its device has now, and nowhere when the device is
// not there.
// PREVENTS: a route over another device that got the old index.
//
// MUTATION: drop PutUint32 from messageNow, or its test of present.
func TestMessageNow(t *testing.T) {
	route := &iface.HeldRoute{Message: routeMessage(unix.RTPROT_STATIC, 0, operatorAttrs()...), Devices: map[int]string{4: "eth0"}}
	message, err := messageNow(route, map[string]int{"eth0": 9, "eth1": 4})
	require.NoError(t, err)
	assert.Equal(t, 9, messageIndex(t, message))
	assert.Equal(t, 4, messageIndex(t, route.Message), "the held route is unchanged")
	_, err = messageNow(route, map[string]int{"eth1": 4})
	require.ErrorContains(t, err, `"eth0"`)
}

func messageIndex(t *testing.T, message []byte) int {
	t.Helper()
	attrs, err := nl.ParseRouteAttrAsMap(message[unix.SizeofRtMsg:])
	require.NoError(t, err)
	return indexOf(attrs)
}

// VALIDATES: a route over a nexthop object is written with the object alone first, and then with
// the gateway alone. Every other route has one form.
// PREVENTS: a route that the kernel refuses because it has both.
//
// MUTATION: answer message alone from newRouteForms.
func TestNewRouteForms(t *testing.T) {
	forms := func(message []byte) []routeAttrs {
		t.Helper()
		attrs, err := nl.ParseRouteAttrAsMap(message[unix.SizeofRtMsg:])
		require.NoError(t, err)
		written, err := newRouteForms(message, attrs)
		require.NoError(t, err)
		var parsed []routeAttrs
		for _, form := range written {
			attrs, err := nl.ParseRouteAttrAsMap(form[unix.SizeofRtMsg:])
			require.NoError(t, err)
			parsed = append(parsed, attrs)
		}
		return parsed
	}
	assert.Len(t, forms(routeMessage(unix.RTPROT_STATIC, 0, operatorAttrs()...)), 1)
	both := forms(routeMessage(unix.RTPROT_STATIC, 0, operatorAttrs(testAttr{attrNexthopID, number(7)})...))
	require.Len(t, both, 2)
	assert.Contains(t, both[0], uint16(attrNexthopID))
	assert.NotContains(t, both[0], uint16(unix.RTA_GATEWAY))
	assert.NotContains(t, both[1], uint16(attrNexthopID))
	assert.Contains(t, both[1], uint16(unix.RTA_GATEWAY))
}

// VALIDATES: only the held route without its source address counts as the one that the kernel kept.
// PREVENTS: a route that somebody wrote since, replaced by the old one.
//
// MUTATION: drop the test of RTA_PREFSRC, or the last comparison, from lacksOnlySource.
func TestLacksOnlySource(t *testing.T) {
	source := testAttr{unix.RTA_PREFSRC, []byte{192, 0, 2, 10}}
	held := routeMessage(unix.RTPROT_STATIC, 0, operatorAttrs(source)...)
	for name, tc := range map[string]struct {
		present []byte
		want    bool
	}{
		"kept":           {routeMessage(unix.RTPROT_STATIC, 0, operatorAttrs()...), true},
		"has its source": {held, false},
		"other metric":   {routeMessage(unix.RTPROT_STATIC, 0, operatorAttrs(testAttr{unix.RTA_PRIORITY, number(5)})...), false},
		"other protocol": {routeMessage(unix.RTPROT_BOOT, 0, operatorAttrs()...), false},
	} {
		same, err := lacksOnlySource(tc.present, held)
		require.NoError(t, err, name)
		assert.Equal(t, tc.want, same, name)
	}
}

// VALIDATES: the settings of an address that Ze does not write are read, and only those.
// PREVENTS: an address that goes back without noprefixroute, with no word to the operator.
//
// MUTATION: drop one of the four tests from addrSettings.
func TestAddrSettings(t *testing.T) {
	address, err := netlink.ParseAddr("192.0.2.10/24")
	require.NoError(t, err)
	address.Label = "eth0"
	assert.Empty(t, addrSettings(address, "eth0"))
	address.Label, address.Scope, address.Flags = "eth0:1", unix.RT_SCOPE_LINK, unix.IFA_F_NOPREFIXROUTE
	address.Peer = &net.IPNet{IP: net.IPv4(192, 0, 2, 1), Mask: net.CIDRMask(32, 32)}
	assert.Equal(t, "peer 192.0.2.1/32 label eth0:1 scope 253 noprefixroute", addrSettings(address, "eth0"))
}
