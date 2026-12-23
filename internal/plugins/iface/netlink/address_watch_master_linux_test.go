//go:build linux

// Design: docs/features/interfaces.md -- Bus Topics: the address watch and the network instances
// Related: address_watch_linux.go -- moved, watchKernelAddresses

package ifacenetlink

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

// VALIDATES: spec-vrf-3-linux-instances AC-20: the watch signals when the master of a
// device changes, and when a VRF device gains or loses Ze's mark.
// PREVENTS: BGP keeping the prefix of an interface that joined an instance as its own,
// and a signal for each link message, which a flapping link sends in bursts.
// METHOD: one link message after another through the decision the watch takes on each.
func TestAddressWatchSignalsNewMaster(t *testing.T) {
	member := func(master int, state netlink.LinkOperState) netlink.Link {
		return &netlink.Dummy{LinkAttrs: netlink.LinkAttrs{Name: "member0", Index: memberIndex, MasterIndex: master, OperState: state}}
	}
	w := newAddressWatch()
	w.use = testInstanceUse(true)
	for _, step := range []struct {
		what        string
		messageType uint16
		link        netlink.Link
		signals     bool
	}{
		{"the first message of a link", unix.RTM_NEWLINK, member(0, netlink.OperUp), true},
		{"the link goes down", unix.RTM_NEWLINK, member(0, netlink.OperDown), false},
		{"it joins red", unix.RTM_NEWLINK, member(redIndex, netlink.OperDown), true},
		{"it comes up", unix.RTM_NEWLINK, member(redIndex, netlink.OperUp), false},
		{"it moves to blue", unix.RTM_NEWLINK, member(blueIndex, netlink.OperUp), true},
		{"it leaves", unix.RTM_NEWLINK, member(0, netlink.OperUp), true},
		{"it is deleted", unix.RTM_DELLINK, member(0, netlink.OperDown), false},
		{"its index is used again", unix.RTM_NEWLINK, member(0, netlink.OperUp), true},
		{"the first message of a VRF device", unix.RTM_NEWLINK, vrfDevice(redIndex, "red", 1001, ""), true},
		{"it gets Ze's mark", unix.RTM_NEWLINK, vrfDevice(redIndex, "red", 1001, vrfnet.OwnedAliasPrefix+"red"), true},
		{"it is sent again", unix.RTM_NEWLINK, vrfDevice(redIndex, "red", 1001, vrfnet.OwnedAliasPrefix+"red"), false},
		{"it loses Ze's mark", unix.RTM_NEWLINK, vrfDevice(redIndex, "red", 1001, ""), true},
	} {
		update := netlink.LinkUpdate{Header: unix.NlMsghdr{Type: step.messageType}, Link: step.link}
		if got := w.moved(update); got != step.signals {
			t.Errorf("%s: signals = %v, want %v", step.what, got, step.signals)
		}
	}
	if len(w.places) != 2 {
		t.Errorf("the watch keeps %d links, want the 2 that exist", len(w.places))
	}
}

// VALIDATES: on a router with no network instance no link message signals, and the watch
// learns of the first instance from the message about its VRF device. A watch that could
// not look for instances signals as if there were one.
// PREVENTS: BGP reading the whole address table for each subscriber interface that comes
// or goes on a router with no instance.
//
// MUTATION: answer true from moved for every changed place.
func TestAddressWatchIgnoresLinksWithoutInstance(t *testing.T) {
	link := func(index, master int) netlink.LinkUpdate {
		return netlink.LinkUpdate{
			Header: unix.NlMsghdr{Type: unix.RTM_NEWLINK},
			Link:   &netlink.Dummy{LinkAttrs: netlink.LinkAttrs{Name: "member0", Index: index, MasterIndex: master}},
		}
	}
	w := newAddressWatch()
	w.use = testInstanceUse(false)
	if w.moved(link(memberIndex, 0)) {
		t.Error("a new link signaled on a router with no instance")
	}
	if w.moved(link(memberIndex, 5)) {
		t.Error("a link that joined a bridge signaled on a router with no instance")
	}
	red := netlink.LinkUpdate{
		Header: unix.NlMsghdr{Type: unix.RTM_NEWLINK},
		Link:   vrfDevice(redIndex, "red", 1001, vrfnet.OwnedAliasPrefix+"red"),
	}
	if !w.moved(red) {
		t.Error("the first VRF device with Ze's mark did not signal")
	}
	if !w.moved(link(memberIndex, redIndex)) {
		t.Error("the first join did not signal")
	}

	w = newAddressWatch()
	w.use = testInstanceUse(false)
	w.unlisted = true
	if !w.moved(link(memberIndex, redIndex)) {
		t.Error("a watch that could not look for instances missed a join")
	}
}

// VALIDATES: AC-20: the kernel message of a join and of a leave reaches the watch, for
// an interface that keeps its IPv4 address, so that no address message comes.
// PREVENTS: a watch that decides well and subscribes to nothing.
// METHOD: a VRF device and a dummy interface in a network namespace of the test. The
// interface has no IPv6: a join takes it down, and its IPv6 addresses would send address
// messages of their own. One unrelated link change comes first, because the first message
// of a link signals whatever it says. So only the new master can raise the signals of the
// join and of the leave.
//
// MUTATION: leave the link subscription or the call of lookForInstances out of
// watchKernelAddresses, or let moved signal for the first message of a link alone.
func TestIntegrationAddressWatchSignalsNewMaster(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	red := vrftest.AddDevice(t, "red", 1001, vrfnet.OwnedAliasPrefix+"test")
	member := vrftest.AddDummy(t, "member0", nil, "192.0.2.1/24")
	if err := os.WriteFile("/proc/sys/net/ipv6/conf/member0/disable_ipv6", []byte("1"), 0o644); err != nil {
		if !errors.Is(err, os.ErrNotExist) { // A kernel without IPv6 has no such file.
			t.Fatalf("disable IPv6 on member0: %v", err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	changes, err := watchKernelAddresses(ctx)
	if err != nil {
		t.Fatalf("start the watch: %v", err)
	}
	drainAddressSignals(changes)
	if err := netlink.LinkSetMTU(member, 1400); err != nil {
		t.Fatalf("change the MTU of member0: %v", err)
	}
	awaitAddressSignal(t, changes, "the first message of a link raised no signal while an instance exists")
	drainAddressSignals(changes)

	if err := netlink.LinkSetMaster(member, red); err != nil {
		t.Fatalf("join: %v", err)
	}
	awaitAddressSignal(t, changes, "joining an instance raised no signal")
	drainAddressSignals(changes)
	if err := netlink.LinkSetNoMaster(member); err != nil {
		t.Fatalf("leave: %v", err)
	}
	awaitAddressSignal(t, changes, "leaving an instance raised no signal")

	cancel()
	for range changes {
		// The channel closes once both subscriptions have ended.
	}
}
