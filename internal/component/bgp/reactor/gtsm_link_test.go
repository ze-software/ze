// Design: docs/architecture/gtsm.md -- the ranges the reactor publishes, and the link each one is on
// Overview: gtsm.go -- gtsmRangesLocked, gtsmSourceOf and gtsmGroupLocal, the code under test
// Related: gtsm_transaction_test.go -- recordGTSMSets, requireLastGTSMSet

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/gtsm"
)

// gtsmLinkGroup is a dynamic group with GTSM that listens on local, or on every
// address when local is empty.
func gtsmLinkGroup(name, local string, ranges ...string) *DynamicGroupConfig {
	template := NewPeerSettings(netip.Addr{}, 65000, 0, 0x01010101)
	template.OutTTL = 255
	template.MinTTL = 255
	if local != "" {
		template.LocalAddress = netip.MustParseAddr(local)
	}
	group := &DynamicGroupConfig{GroupName: name, Settings: template}
	for _, prefix := range ranges {
		group.Ranges = append(group.Ranges, netip.MustParsePrefix(prefix))
	}
	return group
}

// TestGTSMPublishesTheLinkOfAPlainPeer has a link-local peer without GTSM inside
// the ranges of a GTSM group, one of which is exactly the address of the peer. The
// peer is in the reactor in one run, and is being created in the other.
//
// VALIDATES: the peer is published on its own interface, or on that of its local
// address, and the group keeps its range of that address for the other interfaces.
// A peer that names no interface is not published and takes nothing.
// PREVENTS: a claim on every interface, or a range that is not published, either of
// which leaves the members of the group on another link without their rule.
func TestGTSMPublishesTheLinkOfAPlainPeer(t *testing.T) {
	host := netip.MustParsePrefix("fe80::1/128")
	group := []gtsm.Range{
		{Prefix: netip.MustParsePrefix("fe80::/10"), Port: 179, Floor: 255},
		{Prefix: host, Port: 179, Floor: 255},
	}
	for _, tc := range []struct {
		name, remote, local string
		want                []gtsm.Range
	}{
		{"its own interface", "fe80::1%eth1", "", append([]gtsm.Range{{Prefix: host, Link: "eth1", Port: 179}}, group...)},
		{"the interface of its local address", "fe80::1", "fe80::2%eth2", append([]gtsm.Range{{Prefix: host, Link: "eth2", Port: 179}}, group...)},
		{"no interface", "fe80::1", "", group},
	} {
		newReactor := func() (*Reactor, *PeerSettings) {
			r := New(&Config{Port: 179})
			r.SetDynamicGroups([]*DynamicGroupConfig{gtsmLinkGroup("links", "", "fe80::/10", "fe80::1/128")})
			plain := barrierTestPeer(tc.remote)
			if tc.local != "" {
				plain.LocalAddress = netip.MustParseAddr(tc.local)
			}
			return r, plain
		}
		t.Run(tc.name, func(t *testing.T) {
			r, plain := newReactor()
			require.NoError(t, r.AddPeer(plain))
			published := recordGTSMSets(t)
			r.publishGTSMKernelState()
			requireLastGTSMSet(t, published, gtsmSet{ranges: tc.want}, "a peer of the reactor")
		})
		t.Run(tc.name+", joining", func(t *testing.T) {
			r, plain := newReactor()
			published := recordGTSMSets(t)
			end := r.publishGTSMWithJoining([]*PeerSettings{plain})
			requireLastGTSMSet(t, published, gtsmSet{ranges: tc.want}, "a joining peer")
			end()
		})
	}
}

// TestGTSMPublishesTheLinkOfAGroup has two groups with one link-local range, that
// listen on link-local addresses of two interfaces.
//
// VALIDATES: each range is published on the interface of its group and to its local
// address, also a range of addresses that are not link-local: the group accepts on
// that interface alone. A group with no local address has neither.
// PREVENTS: the rule of the first group dropping the SYNs of the second link, and
// the range of the second group lost because the first has the same prefix.
func TestGTSMPublishesTheLinkOfAGroup(t *testing.T) {
	r := New(&Config{Port: 179})
	r.SetDynamicGroups([]*DynamicGroupConfig{
		gtsmLinkGroup("first", "fe80::a%eth1", "fe80::/10", "2001:db8::/32", "::/0"),
		gtsmLinkGroup("second", "fe80::a%eth2", "fe80::/10", "2001:db8::/32"),
		gtsmLinkGroup("everywhere", "", "fe80::/64"),
	})
	published := recordGTSMSets(t)

	r.publishGTSMKernelState()

	linkLocal, global := netip.MustParsePrefix("fe80::/10"), netip.MustParsePrefix("2001:db8::/32")
	local := netip.MustParseAddr("fe80::a")
	requireLastGTSMSet(t, published, gtsmSet{ranges: []gtsm.Range{
		{Prefix: linkLocal, Local: local, Link: "eth1", Port: 179, Floor: 255},
		{Prefix: global, Local: local, Link: "eth1", Port: 179, Floor: 255},
		{Prefix: netip.MustParsePrefix("::/0"), Local: local, Link: "eth1", Port: 179, Floor: 255},
		{Prefix: linkLocal, Local: local, Link: "eth2", Port: 179, Floor: 255},
		{Prefix: global, Local: local, Link: "eth2", Port: 179, Floor: 255},
		{Prefix: netip.MustParsePrefix("fe80::/64"), Port: 179, Floor: 255},
	}}, "one range for each group and interface")
}

// TestGTSMJudgesAGroupAtItsLocalAddress has two groups with one range and one port,
// the first with GTSM and the second without, on local addresses that differ or not.
//
// VALIDATES: each group that can accept a connection from the range is published with
// its local address. A wildcard, an IPv4-mapped wildcard and `local ip auto` are
// every address, and an IPv4-mapped address is its IPv4 address. A group that comes
// after one with every local address, or after one with the same, gets no connection
// and is not published. Nor is a group that no connection from the range can reach.
// PREVENTS: the floor of the first group dropping the SYNs of the second. RFC 5082
// Section 3: "MUST NOT drop (as part of GTSM processing) packets classified as
// Trusted or Unknown."
func TestGTSMJudgesAGroupAtItsLocalAddress(t *testing.T) {
	const v4, v6 = "10.3.0.0/24", "2001:db8::/32"
	at := func(prefix, local, link string, floor uint8) gtsm.Range {
		r := gtsm.Range{Prefix: netip.MustParsePrefix(prefix), Link: link, Port: 179, Floor: floor}
		if local != "" {
			r.Local = netip.MustParseAddr(local)
		}
		return r
	}
	for _, tc := range []struct {
		name, prefix, first, second string
		want                        []gtsm.Range
	}{
		{"two addresses", v4, "192.0.2.1", "192.0.2.9", []gtsm.Range{at(v4, "192.0.2.1", "", 255), at(v4, "192.0.2.9", "", 0)}},
		{"two links", v6, "fe80::a%eth1", "fe80::a%eth2", []gtsm.Range{at(v6, "fe80::a", "eth1", 255), at(v6, "fe80::a", "eth2", 0)}},
		{"one address", v4, "192.0.2.1", "192.0.2.1", []gtsm.Range{at(v4, "192.0.2.1", "", 255)}},
		{"one address, mapped", v4, "::ffff:192.0.2.1", "192.0.2.1", []gtsm.Range{at(v4, "192.0.2.1", "", 255)}},
		{"one address, then every one", v4, "192.0.2.1", "", []gtsm.Range{at(v4, "192.0.2.1", "", 255), at(v4, "", "", 0)}},
		{"auto first", v4, "", "192.0.2.9", []gtsm.Range{at(v4, "", "", 255)}},
		{"IPv4 wildcard first", v4, "0.0.0.0", "192.0.2.9", []gtsm.Range{at(v4, "", "", 255)}},
		{"mapped wildcard first", v4, "::ffff:0.0.0.0", "192.0.2.9", []gtsm.Range{at(v4, "", "", 255)}},
		{"IPv6 wildcard first", v6, "::", "2001:db8::9", []gtsm.Range{at(v6, "", "", 255)}},
		{"the other family first", v4, "2001:db8::1", "192.0.2.9", []gtsm.Range{at(v4, "192.0.2.9", "", 0)}},
		{"link-local without interface first", v6, "fe80::a", "2001:db8::9", []gtsm.Range{at(v6, "2001:db8::9", "", 0)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plain := gtsmLinkGroup("plain", tc.second, tc.prefix)
			plain.Settings.OutTTL = 0
			plain.Settings.MinTTL = 0
			r := New(&Config{Port: 179})
			r.SetDynamicGroups([]*DynamicGroupConfig{gtsmLinkGroup("guarded", tc.first, tc.prefix), plain})
			published := recordGTSMSets(t)
			r.publishGTSMKernelState()
			requireLastGTSMSet(t, published, gtsmSet{ranges: tc.want}, "the ranges of the two groups")
		})
	}
}

// TestGTSMStaticPeerHoldsItsAddressAtEveryLocalAddress has a peer without GTSM whose
// address is also a range of a GTSM group, on another local address.
//
// VALIDATES: the peer is published for every local address, and the group's range of
// that one address is not, with the peer in the reactor and while it is created.
// PREVENTS: a rule for a group that the listener never gives the connection: it
// looks for a static peer by the address of the neighbor alone.
func TestGTSMStaticPeerHoldsItsAddressAtEveryLocalAddress(t *testing.T) {
	for _, tc := range []struct{ name, remote, local, link, groupLocal string }{
		{"IPv4", "10.3.0.7", "192.0.2.1", "", "192.0.2.9"},
		{"link-local", "fe80::7%eth1", "fe80::1%eth1", "eth1", "fe80::9%eth1"},
	} {
		remote := netip.MustParseAddr(tc.remote).WithZone("")
		host := netip.PrefixFrom(remote, remote.BitLen())
		want := gtsmSet{ranges: []gtsm.Range{{Prefix: host, Link: tc.link, Port: 179}}}
		newReactor := func() (*Reactor, *PeerSettings) {
			r := New(&Config{Port: 179})
			r.SetDynamicGroups([]*DynamicGroupConfig{gtsmLinkGroup("guarded", tc.groupLocal, host.String())})
			plain := barrierTestPeer(tc.remote)
			plain.LocalAddress = netip.MustParseAddr(tc.local)
			return r, plain
		}
		t.Run(tc.name, func(t *testing.T) {
			r, plain := newReactor()
			require.NoError(t, r.AddPeer(plain))
			published := recordGTSMSets(t)
			r.publishGTSMKernelState()
			requireLastGTSMSet(t, published, want, "a peer of the reactor")
		})
		t.Run(tc.name+", joining", func(t *testing.T) {
			r, plain := newReactor()
			published := recordGTSMSets(t)
			end := r.publishGTSMWithJoining([]*PeerSettings{plain})
			requireLastGTSMSet(t, published, want, "a joining peer")
			end()
		})
	}
}

// TestGTSMPublishesARangeOnEachListenPort has groups with one range on two listen
// ports, with and without a local address, and a static peer inside one of them.
//
// VALIDATES: each group is published on its own port, whichever comes first. A second
// group with the range, the local address and the port of an earlier one is not, nor
// is one after a group with every local address of its port. A static peer holds its
// address on every port: the listener gives its connections to no group.
// PREVENTS: a group whose range another port already has, left without its listen rule.
//
// MUTATION: leave the port out of the key of a group in gtsmRangesLocked: the group on
// port 1790 is not published.
func TestGTSMPublishesARangeOnEachListenPort(t *testing.T) {
	const shared, host = "10.3.0.0/24", "10.3.0.7/32"
	onPort := func(name, local string, port uint16, ranges ...string) *DynamicGroupConfig {
		group := gtsmLinkGroup(name, local, ranges...)
		group.Settings.LocalPort = port
		return group
	}
	at := func(prefix, local string, port uint16, floor uint8) gtsm.Range {
		r := gtsm.Range{Prefix: netip.MustParsePrefix(prefix), Port: port, Floor: floor}
		if local != "" {
			r.Local = netip.MustParseAddr(local)
		}
		return r
	}
	for _, tc := range []struct {
		name   string
		groups []*DynamicGroupConfig
		want   []gtsm.Range
	}{
		{"every local address", []*DynamicGroupConfig{
			onPort("first", "", 0, shared), onPort("second", "", 1790, shared), onPort("third", "", 1790, shared),
		}, []gtsm.Range{at(shared, "", 179, 255), at(shared, "", 1790, 255)}},
		{"one local address", []*DynamicGroupConfig{
			onPort("first", "192.0.2.1", 1790, shared), onPort("second", "192.0.2.1", 0, shared), onPort("third", "192.0.2.1", 0, shared),
		}, []gtsm.Range{at(shared, "192.0.2.1", 1790, 255), at(shared, "192.0.2.1", 179, 255)}},
		{"every local address of one port", []*DynamicGroupConfig{
			onPort("first", "", 0, shared), onPort("second", "192.0.2.1", 0, shared), onPort("third", "192.0.2.1", 1790, shared),
		}, []gtsm.Range{at(shared, "", 179, 255), at(shared, "192.0.2.1", 1790, 255)}},
		{"the address of a static peer", []*DynamicGroupConfig{
			onPort("first", "", 0, host), onPort("second", "", 1790, host, shared),
		}, []gtsm.Range{at(shared, "", 1790, 255)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(&Config{Port: 179})
			r.SetDynamicGroups(tc.groups)
			plain := barrierTestPeer("10.3.0.7")
			plain.LocalAddress = netip.MustParseAddr("192.0.2.1")
			require.NoError(t, r.AddPeer(plain))
			published := recordGTSMSets(t)
			r.publishGTSMKernelState()
			want := append([]gtsm.Range{at(host, "", 179, 0)}, tc.want...)
			requireLastGTSMSet(t, published, gtsmSet{ranges: want}, "one range for each group and port")
		})
	}
}
