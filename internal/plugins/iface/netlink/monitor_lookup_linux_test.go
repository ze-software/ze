//go:build linux

// Design: docs/features/interfaces.md -- Bus Topics: the address events of the network instances
// Related: monitor_linux.go -- resolveAddrLink
// Related: monitor_instance_linux.go -- readLinkPlace, lastTable, placeDoubtful

package ifacenetlink

import (
	"slices"
	"sync/atomic"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/report"
)

const memberAddress = "198.51.100.0"

// testInstanceUse answers a fact of the test's own: whether the router has an instance.
func testInstanceUse(inUse bool) instanceUse {
	fact := &atomic.Bool{}
	fact.Store(inUse)
	return instanceUse{inUse: fact.Load, mark: func() { fact.Store(true) }, watch: func() func() { return func() {} }}
}

// countLookups makes m record each index it asks the kernel for.
func countLookups(m *monitor) *[]int {
	var asked []int
	ask := m.linkByIndex
	m.linkByIndex = func(index int) (netlink.Link, error) {
		asked = append(asked, index)
		return ask(index)
	}
	return &asked
}

// unattributed counts the errors that tell the operator an address was not announced.
func unattributed() int {
	count := 0
	for _, issue := range report.Errors(0) {
		if issue.Code == reportCodeIfaceAddressUnattributed {
			count++
		}
	}
	return count
}

// VALIDATES: a router with no network instance asks the kernel for no link the monitor
// knows, and one with an instance asks for the link and for its master.
// PREVENTS: one kernel request for each address of a router that has no instance.
//
// MUTATION: remove the inUse check at the top of resolveAddrLink.
func TestAddressOfKnownLinkAsksKernelOnlyWithInstance(t *testing.T) {
	for _, tc := range []struct {
		what  string
		inUse bool
		asked []int
		want  string
	}{
		{"no instance", false, nil, "addr-added " + memberAddress + " 0"},
		{"an instance", true, []int{memberIndex, redIndex}, "instance-addr-added " + memberAddress + " 1001"},
	} {
		t.Run(tc.what, func(t *testing.T) {
			m, bus, _ := newInstanceMonitor(redIndex)
			m.use = testInstanceUse(tc.inUse)
			m.linkNames.Store(memberIndex, "member0")
			asked := countLookups(m)
			m.handleAddrUpdate(gatewayAddr(memberIndex))
			if !slices.Equal(*asked, tc.asked) {
				t.Errorf("asked the kernel for %v, want %v", *asked, tc.asked)
			}
			requireAddressEvents(t, bus, tc.want)
		})
	}
}

// VALIDATES: the monitor learns by itself that the router has an instance, from a link
// message and from a lookup, and a VRF device without Ze's mark is none.
// PREVENTS: a router whose instance an earlier run of Ze made being read as having none.
//
// MUTATION: remove the call of mark from tableOf.
func TestMonitorLearnsOfInstance(t *testing.T) {
	m, _, kernel := newInstanceMonitor(redIndex)
	m.use = testInstanceUse(false)
	tellLink(m, unix.RTM_NEWLINK, vrfDevice(redIndex, "red", 1001, "made by hand"))
	if m.use.inUse() {
		t.Fatal("a VRF device without Ze's mark was taken for an instance")
	}
	tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
	if !m.use.inUse() {
		t.Error("the message of a marked VRF device was not taken for an instance")
	}

	m, _, _ = newInstanceMonitor(redIndex)
	m.use = testInstanceUse(false)
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	if !m.use.inUse() {
		t.Error("a lookup that found a marked VRF device was not taken for an instance")
	}
}

// VALIDATES: an address read while the router had no instance moves when the message of
// the join arrives.
// PREVENTS: an address left in the default instance because it was read before the first
// VRF device was made.
//
// MUTATION: remove the call of followLink from handleLinkUpdate.
func TestAddressReadBeforeFirstInstanceMoves(t *testing.T) {
	m, bus, kernel := newInstanceMonitor(0)
	m.use = testInstanceUse(false)
	tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
	kernel[memberIndex] = memberLink(redIndex)
	tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
	requireAddressEvents(t, bus,
		"addr-added "+memberAddress+" 0",
		"addr-removed "+memberAddress+" 0",
		"instance-addr-added "+memberAddress+" 1001",
	)
}

// VALIDATES: an interface that joins an instance the monitor was never told of moves its
// addresses all the same. That is the state after a failed listing at the start.
// PREVENTS: the addresses of such a member announced as the router's own for ever.
//
// MUTATION: remove the untold branch of placeDoubtful.
func TestJoinOfInstanceTheMonitorWasNotToldOf(t *testing.T) {
	m, bus, kernel := newInstanceMonitor(0)
	m.use = testInstanceUse(false)
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	kernel[memberIndex] = memberLink(redIndex)
	tellLink(m, unix.RTM_NEWLINK, kernel[memberIndex])
	requireAddressEvents(t, bus,
		"addr-added "+memberAddress+" 0",
		"addr-removed "+memberAddress+" 0",
		"instance-addr-added "+memberAddress+" 1001",
	)
}

// VALIDATES: an address of an interface whose name is known is announced although the
// kernel does not answer, and the operator is not told that it was lost.
// PREVENTS: a connected route missing because one netlink request failed.
//
// MUTATION: answer the error of readLinkPlace from resolveAddrLink when the name is cached.
func TestAddressOfKnownLinkSurvivesFailedLookup(t *testing.T) {
	for _, tc := range []struct {
		what   string
		inUse  bool
		told   bool // The link messages placed member0 in red.
		err    error
		expect string
	}{
		{"no instance, no answer", false, false, unix.ENOBUFS, "addr-added " + memberAddress + " 0"},
		{"an instance, no answer", true, true, unix.ENOBUFS, "instance-addr-added " + memberAddress + " 1001"},
		{"an instance elsewhere, no answer", true, false, unix.ENOBUFS, "addr-added " + memberAddress + " 0"},
		{"no instance, link gone", false, false, netlink.LinkNotFoundError{}, "addr-added " + memberAddress + " 0"},
		{"an instance, link gone", true, true, netlink.LinkNotFoundError{}, "instance-addr-added " + memberAddress + " 1001"},
	} {
		t.Run(tc.what, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			m, bus, kernel := newInstanceMonitor(0)
			m.use = testInstanceUse(tc.inUse)
			if tc.told {
				tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
				tellLink(m, unix.RTM_NEWLINK, memberLink(redIndex))
			} else {
				tellLink(m, unix.RTM_NEWLINK, memberLink(0))
			}
			m.linkByIndex = func(int) (netlink.Link, error) { return nil, tc.err }
			m.handleAddrUpdate(gatewayAddr(memberIndex))
			requireAddressEvents(t, bus, tc.expect)
			if got := unattributed(); got != 0 {
				t.Errorf("the operator was told %d times that the address was not announced", got)
			}
		})
	}
}

// VALIDATES: when the kernel answers for the interface and not for its master, the
// address is announced under the name the kernel gave.
// PREVENTS: an address lost although its interface was read.
//
// MUTATION: answer nil for the link when readLinkPlace cannot look up the master.
func TestAddressSurvivesFailedLookupOfMaster(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	m, bus, kernel := newInstanceMonitor(redIndex)
	m.linkByIndex = func(index int) (netlink.Link, error) {
		if index == redIndex {
			return nil, unix.ENOBUFS
		}
		return kernel.linkByIndex(index)
	}
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	requireAddressEvents(t, bus, "addr-added "+memberAddress+" 0")
	if got := unattributed(); got != 0 {
		t.Errorf("the operator was told %d times that the address was not announced", got)
	}

	// With the message of red read, its master needs no lookup.
	m, bus, kernel = newInstanceMonitor(redIndex)
	tellLink(m, unix.RTM_NEWLINK, kernel[redIndex])
	m.linkByIndex = func(index int) (netlink.Link, error) {
		if index == redIndex {
			return nil, unix.ENOBUFS
		}
		return kernel.linkByIndex(index)
	}
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	requireAddressEvents(t, bus, "instance-addr-added "+memberAddress+" 1001")
}

// VALIDATES: an address announced again while the kernel does not answer stays in the
// table it is in, although the link messages did not yet say so.
// PREVENTS: a failed lookup moving the address of a member to the default instance.
//
// MUTATION: make lastTable answer toldTable alone.
func TestHeldAddressStaysOnFailedLookup(t *testing.T) {
	m, bus, _ := newInstanceMonitor(redIndex)
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	m.linkByIndex = func(int) (netlink.Link, error) { return nil, unix.ENOBUFS }
	m.handleAddrUpdate(gatewayAddr(memberIndex))
	requireAddressEvents(t, bus,
		"instance-addr-added "+memberAddress+" 1001",
		"instance-addr-added "+memberAddress+" 1001",
	)
}

// VALIDATES: the operator is not told to add an address again when it is its removal that
// could not be attributed.
// PREVENTS: a fix that puts back an address somebody took away.
//
// MUTATION: remove the added check from dropAddress.
func TestUnattributedRemovalIsNoLostAddress(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	m, bus, _ := newInstanceMonitor(0)
	m.linkByIndex = func(int) (netlink.Link, error) { return nil, unix.ENOBUFS }
	removal := gatewayAddr(memberIndex)
	removal.NewAddr = false
	m.handleAddrUpdate(removal)
	requireAddressEvents(t, bus)
	if got := unattributed(); got != 0 {
		t.Errorf("the operator was told %d times that the address was not announced", got)
	}
}
