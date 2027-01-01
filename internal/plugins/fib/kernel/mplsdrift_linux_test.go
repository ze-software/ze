//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- what the drift check reads from an AF_MPLS dump
// Related: mplsentry_linux.go -- listZeMPLSSwaps, installedSwapOf, listMPLSDevices
// Related: mplsdrift_integration_linux_test.go -- the same readings from a live kernel

package fibkernel

import (
	"errors"
	"io/fs"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/kernelcap"
)

// labelDumpHandle answers the AF_MPLS dump and the device dump, and reports the
// first interrupted dumps as changed while they were read.
type labelDumpHandle struct {
	netlinkHandle
	routes      []netlink.Route
	routeErr    error
	links       []netlink.Link
	interrupted int
	dumps       int
}

func (h *labelDumpHandle) RouteList(netlink.Link, int) ([]netlink.Route, error) {
	h.dumps++
	if h.dumps <= h.interrupted {
		return h.routes[:1], netlink.ErrDumpInterrupted
	}
	return h.routes, h.routeErr
}

func (h *labelDumpHandle) LinkList() ([]netlink.Link, error) { return h.links, nil }

func setMPLSTable(t *testing.T, result kernelcap.Result) {
	t.Helper()
	previous := probeMPLSTable
	probeMPLSTable = func() kernelcap.Result { return result }
	t.Cleanup(func() { probeMPLSTable = previous })
}

func dumpedLabel(label int) netlink.Route {
	return netlink.Route{Family: unix.AF_MPLS, Protocol: rtprotZE, MPLSDst: &label}
}

// VALIDATES: a listing holds Ze's own labels in order, each with the stack, next hop
// and device the dump carries; a pop has no stack; a dump the kernel interrupted is
// read again.
// PREVENTS: a field the drift check compares being lost on the way, which reads as a
// mismatch on every label of that form.
func TestListZeMPLSSwapsReadsEachField(t *testing.T) {
	swap := dumpedLabel(300)
	swap.NewDst = &netlink.MPLSDestination{Labels: []int{16001, 80000}}
	swap.Via = &netlink.Via{AddrFamily: unix.AF_INET6, Addr: net.ParseIP("fe80::1")}
	swap.LinkIndex = 3
	popNextHop := dumpedLabel(200)
	popNextHop.Via = &netlink.Via{AddrFamily: unix.AF_INET, Addr: net.IPv4(192, 0, 2, 1).To4()}
	popNextHop.LinkIndex = 2
	pop := dumpedLabel(100)
	pop.LinkIndex = 1
	several := dumpedLabel(400)
	several.MultiPath = []*netlink.NexthopInfo{{LinkIndex: 2}, {LinkIndex: 3}}
	foreign := dumpedLabel(500)
	foreign.Protocol = unix.RTPROT_STATIC

	handle := &labelDumpHandle{routes: []netlink.Route{swap, foreign, several, pop, popNextHop}, interrupted: 1}
	listed, err := (&netlinkBackend{handle: handle}).listZeMPLSSwaps()

	require.NoError(t, err)
	assert.Equal(t, 2, handle.dumps, "the interrupted dump is read again")
	assert.Equal(t, []installedMPLSSwap{
		{inLabel: 100, device: 1, nextHops: 1},
		{inLabel: 200, nextHop: netip.MustParseAddr("192.0.2.1"), device: 2, nextHops: 1},
		{inLabel: 300, outLabels: []uint32{16001, 80000}, nextHop: netip.MustParseAddr("fe80::1"), device: 3, nextHops: 1},
		{inLabel: 400, nextHops: 2},
	}, listed)
}

// VALIDATES: no AF_MPLS in the kernel is errMPLSNotSupported, whether the dump
// refuses the family or answers nothing while the table is absent; an empty table,
// and one the probe could not look for, list no label; any other refusal is an
// error with its cause.
// PREVENTS: a kernel without MPLS taken for an empty label table, and a failed dump
// taken for a kernel without MPLS.
func TestListZeMPLSSwapsTellsNoMPLSFromNoLabel(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dumpErr error
		table   kernelcap.State
		want    error
	}{
		{"family refused", unix.EAFNOSUPPORT, kernelcap.StatePresent, errMPLSNotSupported},
		{"operation refused", unix.EOPNOTSUPP, kernelcap.StatePresent, errMPLSNotSupported},
		{"no answer and no table", nil, kernelcap.StateAbsent, errMPLSNotSupported},
		{"empty table", nil, kernelcap.StatePresent, nil},
		{"the probe could not look", nil, kernelcap.StateUnknown, nil},
		{"permission", unix.EPERM, kernelcap.StatePresent, unix.EPERM},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setMPLSTable(t, kernelcap.Result{State: tc.table, Reason: fs.ErrNotExist})
			listed, err := (&netlinkBackend{handle: &labelDumpHandle{routeErr: tc.dumpErr}}).listZeMPLSSwaps()
			assert.Empty(t, listed)
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tc.want)
			assert.Equal(t, errors.Is(tc.want, errMPLSNotSupported), errors.Is(err, errMPLSNotSupported))
		})
	}
}

// VALIDATES: a device is named with the table a popped label is looked up in: the
// main table for lo, its own for a VRF, none for any other, as resolvePopDevice
// chooses them at install.
// PREVENTS: every egress pop reported as a mismatch.
func TestListMPLSDevicesNamesThePopTable(t *testing.T) {
	lo := &netlink.Device{}
	lo.Index, lo.Name = 1, "lo"
	dummy := &netlink.Dummy{}
	dummy.Index, dummy.Name = 2, "eth0"
	vrf := &netlink.Vrf{Table: 1001}
	vrf.Index, vrf.Name = 7, "vrf-red"

	devices, err := (&netlinkBackend{handle: &labelDumpHandle{links: []netlink.Link{lo, dummy, vrf}}}).listMPLSDevices()

	require.NoError(t, err)
	assert.Equal(t, map[int]mplsDevice{
		1: {name: "lo", table: mainTableID},
		2: {name: "eth0"},
		7: {name: "vrf-red", table: 1001},
	}, devices)
}
