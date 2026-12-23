//go:build linux

// Design: docs/architecture/iface/management.md -- the device of a network instance, its members, rules and routes
// Related: instance_linux.go -- the capability this file asks the kernel about

package ifacenetlink

import (
	"errors"
	"testing"
	"time"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

const (
	redTable  uint32 = 1001
	blueTable uint32 = 1002
	redMark          = vrfnet.OwnedAliasPrefix + "red"
	blueMark         = vrfnet.OwnedAliasPrefix + "blue"
)

func instanceBackend(t *testing.T) *netlinkBackend {
	t.Helper()
	backend := &netlinkBackend{}
	t.Cleanup(func() {
		if err := backend.Close(); err != nil {
			t.Error(err)
		}
	})
	return backend
}

// addInstance makes an instance device with the capability, and skips the test on a
// kernel with no VRF driver.
func addInstance(t *testing.T, backend *netlinkBackend, name string, table uint32, alias string) {
	t.Helper()
	err := backend.CreateInstanceDevice(name, table, alias)
	if errors.Is(err, unix.EOPNOTSUPP) {
		t.Skip("this kernel has no VRF driver (CONFIG_NET_VRF)")
	}
	if err != nil {
		t.Fatal(err)
	}
}

func readLink(t *testing.T, name string) netlink.Link {
	t.Helper()
	link, err := netlink.LinkByName(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return link
}

func isUp(link netlink.Link) bool { return link.Attrs().RawFlags&unix.IFF_UP != 0 }

// countRules answers how many rules of the family do what rule does.
func countRules(t *testing.T, backend *netlinkBackend, rule iface.InstanceRule, v6 bool) int {
	t.Helper()
	held, err := backend.InstanceRules(v6)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for i := range held {
		if held[i].Rule == rule {
			count++
		}
	}
	return count
}

// linkMessages collects the link messages of the kernel, and answers those of one device.
type linkMessages struct {
	updates chan netlink.LinkUpdate
	seen    []netlink.LinkUpdate
}

func watchLinks(t *testing.T) *linkMessages {
	t.Helper()
	// Room for every message of the test, so that the reader of the socket never waits.
	messages := &linkMessages{updates: make(chan netlink.LinkUpdate, 1024)}
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	if err := netlink.LinkSubscribe(messages.updates, done); err != nil {
		t.Fatal(err)
	}
	return messages
}

// of answers every message about the device up to now. A device made here ends the read:
// the kernel sends the messages in order.
func (m *linkMessages) of(t *testing.T, name string) []netlink.LinkUpdate {
	t.Helper()
	const last = "zelast0"
	marker := &netlink.Dummy{Name: last}
	if err := netlink.LinkAdd(marker); err != nil {
		t.Fatal(err)
	}
	created := marker.Attrs().Index
	const wait = 10 * time.Second // Only a lost message takes it.
	expired := time.After(wait)
	for ended := false; !ended; {
		select {
		case update, open := <-m.updates:
			if !open {
				t.Fatal("the kernel ended the link messages")
			}
			m.seen = append(m.seen, update)
			ended = update.Attrs().Index == created
		case <-expired:
			t.Fatalf("the link message of the marker did not come in %v", wait)
		}
	}
	if err := netlink.LinkDel(marker); err != nil {
		t.Fatal(err)
	}
	var found []netlink.LinkUpdate
	for i := range m.seen {
		if m.seen[i].Attrs().Name == name {
			found = append(found, m.seen[i])
		}
	}
	return found
}

// VALIDATES: spec-vrf-3-linux-instances AC-1, AC-2, AC-3 and AC-11 -- the device of an
// instance is made down and marked, its table does not change, a device made by hand is
// adopted and given back, and a member joins and leaves with the link messages the readers
// wait for.
// The kernel adds the l3mdev rule once in a network namespace.
// PREVENTS: a member taken from its bridge or its other instance without a word, a port of
// a bridge released by a call that releases a member of an instance, and an instance with
// no l3mdev rule because the kernel was trusted to add it a second time.
//
// MUTATION: take the test of MasterIndex out of JoinInstance, the test of the type out of
// LeaveInstance or asInstanceDevice, LinkSetAlias out of CreateInstanceDevice, or the test
// of the table out of instanceTable.
func TestInstanceDeviceNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	backend := instanceBackend(t)
	addInstance(t, backend, "red", redTable, redMark)
	for _, v6 := range []bool{false, true} {
		if got := countRules(t, backend, iface.L3mdevRule, v6); got != 1 {
			t.Errorf("v6=%v: %d l3mdev rules after the first device, want 1", v6, got)
		}
	}
	addInstance(t, backend, "blue", blueTable, blueMark)
	for _, v6 := range []bool{false, true} {
		if got := countRules(t, backend, iface.L3mdevRule, v6); got != 1 {
			t.Errorf("v6=%v: %d l3mdev rules after the second device, want 1", v6, got)
		}
	}

	red, blue := readLink(t, "red"), readLink(t, "blue")
	if isUp(red) {
		t.Error("the new device of an instance is up")
	}
	devices, err := backend.ListInstanceDevices()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]iface.InstanceDevice{
		"red":  {Name: "red", Index: red.Attrs().Index, Alias: redMark, Table: redTable},
		"blue": {Name: "blue", Index: blue.Attrs().Index, Alias: blueMark, Table: blueTable},
	}
	if len(devices) != len(want) {
		t.Fatalf("listed %+v, want red and blue", devices)
	}
	for _, device := range devices {
		if device != want[device.Name] {
			t.Errorf("listed %+v, want %+v", device, want[device.Name])
		}
	}

	if err := backend.CreateInstanceDevice("red", 1003, redMark); err == nil {
		t.Error("a second device named red was made")
	}
	if err := backend.CreateInstanceDevice("green", unix.RT_TABLE_MAIN, redMark); err == nil {
		t.Error("an instance with the main table was made")
	}
	if err := backend.CreateInstanceDevice("green", 1003, ""); err == nil {
		t.Error("an instance device with no mark was made")
	}
	changed := &netlink.Vrf{LinkAttrs: *red.Attrs(), Table: 1003}
	if err := netlink.LinkModify(changed); err == nil {
		t.Error("the kernel changed the table of a VRF device, and Ze makes a new device for that")
	}

	vrftest.AddDevice(t, "hand", 1004, "")
	if err := backend.MarkInstanceDevice("hand", vrfnet.OwnedAliasPrefix+"hand"); err != nil {
		t.Error(err)
	}
	if got := readLink(t, "hand").Attrs().Alias; got != vrfnet.OwnedAliasPrefix+"hand" {
		t.Errorf("alias of the adopted device = %q", got)
	}
	if err := backend.MarkInstanceDevice("hand", ""); err != nil {
		t.Error(err)
	}
	if got := readLink(t, "hand").Attrs().Alias; got != "" {
		t.Errorf("alias after the adoption is undone = %q, want none", got)
	}

	t.Run("member", func(t *testing.T) { checkMember(t, backend, red, blue) })
	t.Run("refusals", func(t *testing.T) { checkRefusals(t, backend) })
	t.Run("vlan over a joining parent", func(t *testing.T) {
		vrftest.AddDummy(t, "par0", nil)
		if err := backend.CreateVLAN(iface.VLANSpec{Parent: "par0", VLANID: 5}); err != nil {
			t.Fatal(err)
		}
		if err := backend.JoinInstance("par0", "red"); err != nil {
			t.Fatal(err)
		}
		unit := readLink(t, "par0.5")
		if unit.Attrs().MasterIndex != 0 {
			t.Errorf("the VLAN went to master %d with its parent", unit.Attrs().MasterIndex)
		}
		if !isUp(unit) {
			t.Error("the VLAN is down after its parent joined")
		}
	})
	t.Run("the l3mdev rule after the last device", func(t *testing.T) { checkL3mdevRuleAgain(t, backend) })
}

// checkMember joins a running device to red and takes it out again.
func checkMember(t *testing.T, backend *netlinkBackend, red, blue netlink.Link) {
	vrftest.AddDummy(t, "mem0", nil, "192.0.2.1/24")
	messages := watchLinks(t)
	if err := backend.JoinInstance("mem0", "red"); err != nil {
		t.Fatal(err)
	}
	sawMaster, sawDown := false, false
	for _, update := range messages.of(t, "mem0") {
		if update.Attrs().MasterIndex == red.Attrs().Index {
			sawMaster = true
		}
		if update.Flags&unix.IFF_UP == 0 {
			sawDown = true
		}
	}
	if !sawMaster {
		t.Error("no link message told of the new master")
	}
	if !sawDown {
		t.Error("no link message told that the member went down for the join")
	}
	member := readLink(t, "mem0")
	if !isUp(member) {
		t.Error("the member is down after the join")
	}
	routes, err := backend.ListRoutesInTable("mem0", "192.0.2.0/24", redTable)
	if err != nil {
		t.Fatal(err)
	}
	if len(routes) != 1 {
		t.Errorf("table %d has %d connected routes of the member, want 1", redTable, len(routes))
	}
	if routes, err = backend.ListRoutes("mem0", "192.0.2.0/24"); err != nil || len(routes) != 0 {
		t.Errorf("the main table has routes %v of the member (error %v), want none", routes, err)
	}

	if err := backend.JoinInstance("mem0", "red"); err != nil {
		t.Errorf("a second join of the same instance: %v", err)
	}
	if err := backend.JoinInstance("mem0", "blue"); err == nil {
		t.Error("a member of red joined blue before it left")
	}
	if got := readLink(t, "mem0").Attrs().MasterIndex; got != red.Attrs().Index {
		t.Errorf("after a refused move the master is %d, want red (%d), blue is %d", got, red.Attrs().Index, blue.Attrs().Index)
	}
	for range 2 {
		if err := backend.LeaveInstance("mem0"); err != nil {
			t.Fatal(err)
		}
	}
	if got := readLink(t, "mem0").Attrs().MasterIndex; got != 0 {
		t.Errorf("after it left the member has master %d", got)
	}
}

func checkRefusals(t *testing.T, backend *netlinkBackend) {
	bridge := &netlink.Bridge{Name: "br0"}
	if err := netlink.LinkAdd(bridge); err != nil {
		t.Fatal(err)
	}
	vrftest.AddDummy(t, "port0", bridge)
	vrftest.AddDummy(t, "free0", nil)
	for _, member := range []string{"port0", "lo", "blue"} {
		if err := backend.JoinInstance(member, "red"); err == nil {
			t.Errorf("%s joined red", member)
		}
	}
	if err := backend.LeaveInstance("port0"); err != nil {
		t.Errorf("a port of a bridge asked to leave its instance: %v", err)
	}
	if got := readLink(t, "port0").Attrs().MasterIndex; got != bridge.Attrs().Index {
		t.Errorf("the port of the bridge has master %d, want %d", got, bridge.Attrs().Index)
	}
	if err := backend.JoinInstance("free0", "br0"); err == nil {
		t.Error("a device joined a bridge as if it were an instance")
	}
	if err := backend.MarkInstanceDevice("free0", redMark); err == nil {
		t.Error("a dummy was marked as the device of an instance")
	}
	if err := backend.JoinInstance("absent0", "red"); !errors.Is(err, iface.ErrInterfaceNotFound) {
		t.Errorf("join of an absent member: %v, want ErrInterfaceNotFound", err)
	}
	if err := backend.LeaveInstance("absent0"); !errors.Is(err, iface.ErrInterfaceNotFound) {
		t.Errorf("leave of an absent member: %v, want ErrInterfaceNotFound", err)
	}
	err := backend.JoinInstance("free0", "absent0")
	if err == nil {
		t.Fatal("a member joined an instance that has no device")
	}
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		t.Errorf("an absent instance reads as an absent member: %v", err)
	}
}

// checkL3mdevRuleAgain deletes the rule and makes one more device: the kernel does not add
// the rule again, and the capability does, once.
func checkL3mdevRuleAgain(t *testing.T, backend *netlinkBackend) {
	for _, v6 := range []bool{false, true} {
		if err := backend.DeleteInstanceRule(iface.L3mdevRule, v6); err != nil {
			t.Fatal(err)
		}
	}
	addInstance(t, backend, "green", 1003, vrfnet.OwnedAliasPrefix+"green")
	for _, v6 := range []bool{false, true} {
		if got := countRules(t, backend, iface.L3mdevRule, v6); got != 0 {
			t.Errorf("v6=%v: the kernel added the l3mdev rule again", v6)
		}
		for range 2 {
			if err := backend.AddInstanceRule(iface.L3mdevRule, v6); err != nil {
				t.Fatal(err)
			}
		}
		if got := countRules(t, backend, iface.L3mdevRule, v6); got != 1 {
			t.Errorf("v6=%v: %d l3mdev rules after two adds, want 1", v6, got)
		}
	}
}

// tableHolds reports whether the table has a route of that type to destination.
func tableHolds(t *testing.T, table uint32, routeType int, destination string) bool {
	t.Helper()
	prefix, err := netlink.ParseIPNet(destination)
	if err != nil {
		t.Fatal(err)
	}
	family := netlink.FAMILY_V6
	if prefix.IP.To4() != nil {
		family = netlink.FAMILY_V4
	}
	filter := &netlink.Route{Table: int(table), Type: routeType}
	routes, err := netlink.RouteListFiltered(family, filter, netlink.RT_FILTER_TABLE|netlink.RT_FILTER_TYPE)
	if err != nil {
		t.Fatal(err)
	}
	for i := range routes {
		if routes[i].Dst != nil && routes[i].Dst.String() == prefix.String() {
			return true
		}
	}
	return false
}

// VALIDATES: what Ze has to do before it deletes the device of an instance, because the
// kernel does not. A running member comes back up in the default instance with its IPv4
// addresses and without its global IPv6 ones. The unreachable default routes stay in the
// table, and so does an unreachable route of the operator. The routes over the device and
// over the member go. DeleteUnreachableDefault then takes the routes of Ze alone.
// Method: the expectation comes from vrf_dellink, do_vrf_del_slave and cycle_netdev in
// drivers/net/vrf.c, and addrconf_ifdown in net/ipv6/addrconf.c, of Linux v7.3. An
// unreachable route names no device (IPv4) or the loopback one (IPv6).
// PREVENTS: a delete that trusts the kernel to leave a member down, and a table that sends
// the packets of the next instance with its number to "unreachable" for no reason one sees.
//
// MUTATION: have DeleteUnreachableDefault return nil at once, and "after the delete of Ze"
// is red. The rest pins the kernel: no line of Ze is in it.
func TestDeletedInstanceDeviceNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	backend := instanceBackend(t)
	addInstance(t, backend, "red", redTable, redMark)
	for _, v6 := range []bool{false, true} {
		if err := backend.ReplaceUnreachableDefault(redTable, v6); err != nil {
			t.Fatal(err)
		}
	}
	if err := backend.SetAdminUp("red"); err != nil {
		t.Fatal(err)
	}
	red := readLink(t, "red")
	member := vrftest.AddDummy(t, "mem0", red, "192.0.2.1/24", "2001:db8::1/64")

	unreachable := []string{"203.0.113.0/24", "2001:db8:1::/64"}
	overDevice := map[string]netlink.Link{"198.51.100.0/24": member, "198.18.0.0/15": red, "2001:db8:2::/64": member, "2001:db8:3::/64": red}
	add := func(destination string, route netlink.Route) {
		t.Helper()
		prefix, err := netlink.ParseIPNet(destination)
		if err != nil {
			t.Fatal(err)
		}
		route.Dst, route.Table, route.Protocol = prefix, int(redTable), unix.RTPROT_STATIC
		if err := netlink.RouteAdd(&route); err != nil {
			t.Fatalf("add %s: %v", destination, err)
		}
	}
	for _, destination := range unreachable {
		add(destination, netlink.Route{Type: unix.RTN_UNREACHABLE})
	}
	for destination, link := range overDevice {
		add(destination, netlink.Route{LinkIndex: link.Attrs().Index})
		if !tableHolds(t, redTable, unix.RTN_UNICAST, destination) {
			t.Fatalf("the route to %s is not in the table before the delete", destination)
		}
	}

	if err := backend.DeleteInterface("red"); err != nil {
		t.Fatal(err)
	}
	after := readLink(t, "mem0")
	if !isUp(after) || after.Attrs().MasterIndex != 0 {
		t.Errorf("the member is up: %v, with master %d, want it up in the default instance", isUp(after), after.Attrs().MasterIndex)
	}
	addresses, err := netlink.AddrList(after, netlink.FAMILY_ALL)
	if err != nil {
		t.Fatal(err)
	}
	held := map[string]bool{}
	for i := range addresses {
		held[addresses[i].IPNet.String()] = true
	}
	if !held["192.0.2.1/24"] || held["2001:db8::1/64"] {
		t.Errorf("the member has %v, want its IPv4 address and not the IPv6 one", held)
	}
	for destination := range overDevice {
		if tableHolds(t, redTable, unix.RTN_UNICAST, destination) {
			t.Errorf("the route to %s is there after its device went", destination)
		}
	}

	expect := func(when string, ofZe bool) {
		t.Helper()
		for _, v6 := range []bool{false, true} {
			got, err := backend.HasUnreachableDefault(redTable, v6)
			if err != nil {
				t.Fatal(err)
			}
			if got != ofZe {
				t.Errorf("%s, v6=%v: the unreachable default route of Ze is there: %v, want %v", when, v6, got, ofZe)
			}
		}
		for _, destination := range unreachable {
			if !tableHolds(t, redTable, unix.RTN_UNREACHABLE, destination) {
				t.Errorf("%s: the unreachable route of the operator to %s is gone", when, destination)
			}
		}
	}
	expect("after the delete of the device", true)
	for _, v6 := range []bool{false, true} {
		if err := backend.DeleteUnreachableDefault(redTable, v6); err != nil {
			t.Fatal(err)
		}
	}
	expect("after the delete of Ze", false)
}
