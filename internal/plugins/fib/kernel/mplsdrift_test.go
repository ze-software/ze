// Design: docs/architecture/mpls/mpls-kernel.md -- tests of the AF_MPLS half of the drift check
// Related: mplsdrift.go -- checkLabelDrift, mplsDifferences, recordMPLSSwapLocked
// Related: drift.go -- checkDrift, checkRouteDrift
// Related: mplsdrift_linux_test.go -- the kernel listings behind mplsListBackend

package fibkernel

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/drift"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	driftPrefix  = "10.0.0.0/24"
	driftNextHop = "192.0.2.1"
	otherNextHop = "192.0.2.9"
	driftZone    = "uplink"
	driftSource  = uint16(2)

	loIndex, eth0Index, eth1Index, vrfIndex = 1, 2, 3, 7

	vrfTable = uint32(1001)
)

// labelDriftBackend is a kernel whose tables the test writes by hand: it accepts
// every change and lists only what the test put in routes and labels, so a
// finding never depends on the fake agreeing with itself. The hooks run around
// the nth listing, outside the lock: a before hook changes what that listing
// answers, an after hook only what the next one does.
type labelDriftBackend struct {
	mu           sync.Mutex
	routes       []installedRoute
	labels       []installedMPLSSwap
	labelErr     error
	addErr       error
	zones        map[string]int
	routeDumps   int
	labelDumps   int
	beforeRoutes func(dump int)
	afterRoutes  func(dump int)
	beforeLabels func(dump int)
	afterLabels  func(dump int)
}

var _ mplsListBackend = (*labelDriftBackend)(nil)

func newLabelDriftBackend() *labelDriftBackend {
	return &labelDriftBackend{zones: map[string]int{driftZone: eth1Index}}
}

func (b *labelDriftBackend) addRoute(_, _ string) error      { return nil }
func (b *labelDriftBackend) delRoute(_ string) (bool, error) { return true, nil }
func (b *labelDriftBackend) replaceRoute(_, _ string) error  { return nil }
func (b *labelDriftBackend) close() error                    { return nil }

func (b *labelDriftBackend) addMPLSSwap(uint32, []uint32, netip.Addr, uint32, uint32, bool) error {
	return b.addErr
}
func (b *labelDriftBackend) delMPLSSwap(uint32) error { return nil }

func (b *labelDriftBackend) setKernel(routes []installedRoute, labels []installedMPLSSwap) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.routes = routes
	b.labels = labels
}

func (b *labelDriftBackend) listZeRoutes() ([]installedRoute, error) {
	b.mu.Lock()
	b.routeDumps++
	dump := b.routeDumps
	b.mu.Unlock()
	if b.beforeRoutes != nil {
		b.beforeRoutes(dump)
	}
	b.mu.Lock()
	routes := slices.Clone(b.routes)
	b.mu.Unlock()
	if b.afterRoutes != nil {
		b.afterRoutes(dump)
	}
	return routes, nil
}

func (b *labelDriftBackend) listZeMPLSSwaps() ([]installedMPLSSwap, error) {
	b.mu.Lock()
	b.labelDumps++
	dump := b.labelDumps
	b.mu.Unlock()
	if b.beforeLabels != nil {
		b.beforeLabels(dump)
	}
	b.mu.Lock()
	labels := slices.Clone(b.labels)
	b.mu.Unlock()
	if b.afterLabels != nil {
		b.afterLabels(dump)
	}
	return labels, b.labelErr
}

func (b *labelDriftBackend) listMPLSDevices() (map[int]mplsDevice, error) {
	return map[int]mplsDevice{
		loIndex:   {name: "lo", table: mainTableID},
		eth0Index: {name: "eth0"},
		eth1Index: {name: "eth1"},
		vrfIndex:  {name: "vrf-red", table: vrfTable},
	}, nil
}

func (b *labelDriftBackend) mplsZoneIndex(zone string) (int, error) {
	index, ok := b.zones[zone]
	if !ok {
		return 0, errors.New("no such link")
	}
	return index, nil
}

func swapEntry(inLabel, outLabel uint32) mplsfibevents.Entry {
	return mplsfibevents.Entry{
		Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpSwap, InLabel: inLabel,
		OutLabels: []uint32{outLabel}, NextHop: netip.MustParseAddr(driftNextHop), Source: driftSource,
	}
}

func removeEntry(inLabel uint32) mplsfibevents.Entry {
	return mplsfibevents.Entry{
		Action: mplsfibevents.ActionRemove, Op: mplsfibevents.OpPop, InLabel: inLabel, Source: driftSource,
	}
}

// kernelSwap is the listing of swapEntry, out of eth0.
func kernelSwap(inLabel, outLabel uint32) installedMPLSSwap {
	return installedMPLSSwap{
		inLabel: inLabel, outLabels: []uint32{outLabel}, nextHop: netip.MustParseAddr(driftNextHop),
		device: eth0Index, nextHops: 1,
	}
}

func applyLabels(t *testing.T, f *fibKernel, entries ...mplsfibevents.Entry) {
	t.Helper()
	var refused error
	f.handleMPLSEntry(&mplsfibevents.EntryBatch{
		Entries:     entries,
		Acknowledge: func(err error) { refused = err },
	})
	require.NoError(t, refused)
}

func applyRoute(f *fibKernel, action routeaction.Action, prefix, nextHop string) {
	f.processEvent(makeSysribPayload([]incomingChange{{
		Action: action, Prefix: netip.MustParsePrefix(prefix), NextHop: netip.MustParseAddr(nextHop), TableID: mainTableID,
	}}))
}

func kernelRoute(prefix, nextHop string) installedRoute {
	return installedRoute{prefix: prefix, nextHop: nextHop, table: mainTableID}
}

// driftLabelFIB is a fib-kernel that installed one IP route and one label entry of
// each form, over a kernel that lists all of them the way Linux does. The
// returned map is keyed by incoming label, for a case to change before it puts it
// in the kernel.
func driftLabelFIB(t *testing.T) (*fibKernel, *labelDriftBackend, map[uint32]installedMPLSSwap) {
	t.Helper()
	backend := newLabelDriftBackend()
	f := newFIBKernel(backend)
	applyRoute(f, routeaction.Add, driftPrefix, driftNextHop)

	neighbor := netip.MustParseAddr(driftNextHop)
	linkLocal := netip.MustParseAddr("fe80::1")
	pop := mplsfibevents.Entry{Action: mplsfibevents.ActionAdd, Op: mplsfibevents.OpPop, Source: driftSource}
	popNextHop, popMain, popVRF := pop, pop, pop
	popNextHop.InLabel, popNextHop.NextHop = 1002, neighbor
	popMain.InLabel = 1003
	popVRF.InLabel, popVRF.TableID = 1004, vrfTable
	zoned := swapEntry(1005, 2005)
	zoned.OutLabels, zoned.NextHop = []uint32{2005, 3005}, linkLocal.WithZone(driftZone)
	applyLabels(t, f, swapEntry(1001, 2001), popNextHop, popMain, popVRF, zoned)

	return f, backend, map[uint32]installedMPLSSwap{
		1001: kernelSwap(1001, 2001),
		1002: {inLabel: 1002, nextHop: neighbor, device: eth0Index, nextHops: 1},
		1003: {inLabel: 1003, device: loIndex, nextHops: 1},
		1004: {inLabel: 1004, device: vrfIndex, nextHops: 1},
		1005: {inLabel: 1005, outLabels: []uint32{2005, 3005}, nextHop: linkLocal, device: eth1Index, nextHops: 1},
	}
}

func listLabels(byLabel map[uint32]installedMPLSSwap) []installedMPLSSwap {
	labels := make([]installedMPLSSwap, 0, len(byLabel))
	for _, swap := range byLabel {
		labels = append(labels, swap)
	}
	return labels
}

// VALIDATES: AC-4 -- checkDrift reports a label entry the kernel lost, one nobody
// wants, and each way an entry can differ, with the IP routes counted beside them;
// an entry the kernel lists in its own form of what Ze asked is clean.
// PREVENTS: a silent change of a label's stack, next hop, link or pop table, and a
// false report of a value the kernel chose or that cannot be told.
//
// Red when checkLabelDrift is not called, or when mplsDifferences drops the
// comparison of the named field.
func TestFIBKernelDriftMPLS(t *testing.T) {
	missing, extra, mismatch := string(drift.KindMissing), string(drift.KindExtra), string(drift.KindMismatch)
	cases := map[string]struct {
		change func(kernel map[uint32]installedMPLSSwap)
		want   []rpc.DriftFinding
	}{
		"every form as the kernel lists it": {
			change: func(map[uint32]installedMPLSSwap) {},
		},
		"the kernel chose another device for a next hop with no zone": {
			change: func(kernel map[uint32]installedMPLSSwap) {
				swap := kernel[1001]
				swap.device = eth1Index
				kernel[1001] = swap
			},
		},
		"the pop device is no longer listed": {
			change: func(kernel map[uint32]installedMPLSSwap) {
				kernel[1004] = installedMPLSSwap{inLabel: 1004, device: 99, nextHops: 1}
			},
		},
		"missing": {
			change: func(kernel map[uint32]installedMPLSSwap) { delete(kernel, 1001) },
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1001", Kind: missing,
				Expected: "swap to 2001 via 192.0.2.1", Actual: driftStateAbsent,
			}},
		},
		"extra": {
			change: func(kernel map[uint32]installedMPLSSwap) { kernel[1009] = kernelSwap(1009, 2009) },
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1009", Kind: extra,
				Expected: driftStateAbsent, Actual: "swap to 2009 via 192.0.2.1 dev eth0",
			}},
		},
		"out-labels": {
			change: func(kernel map[uint32]installedMPLSSwap) { kernel[1001] = kernelSwap(1001, 2002) },
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1001", Kind: mismatch, Detail: "out-labels",
				Expected: "swap to 2001 via 192.0.2.1", Actual: "swap to 2002 via 192.0.2.1 dev eth0",
			}},
		},
		"a pop that became a swap": {
			change: func(kernel map[uint32]installedMPLSSwap) { kernel[1002] = kernelSwap(1002, 2002) },
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1002", Kind: mismatch, Detail: "out-labels",
				Expected: "pop via 192.0.2.1", Actual: "swap to 2002 via 192.0.2.1 dev eth0",
			}},
		},
		"next hop": {
			change: func(kernel map[uint32]installedMPLSSwap) {
				swap := kernel[1001]
				swap.nextHop = netip.MustParseAddr(otherNextHop)
				kernel[1001] = swap
			},
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1001", Kind: mismatch, Detail: "next-hop",
				Expected: "swap to 2001 via 192.0.2.1", Actual: "swap to 2001 via 192.0.2.9 dev eth0",
			}},
		},
		"out-labels and next hop": {
			change: func(kernel map[uint32]installedMPLSSwap) {
				swap := kernelSwap(1001, 2002)
				swap.nextHop = netip.MustParseAddr(otherNextHop)
				kernel[1001] = swap
			},
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1001", Kind: mismatch, Detail: "out-labels next-hop",
				Expected: "swap to 2001 via 192.0.2.1", Actual: "swap to 2002 via 192.0.2.9 dev eth0",
			}},
		},
		"the link a next hop was given": {
			change: func(kernel map[uint32]installedMPLSSwap) {
				swap := kernel[1005]
				swap.device = eth0Index
				kernel[1005] = swap
			},
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1005", Kind: mismatch, Detail: "interface",
				Expected: "swap to 2005/3005 via fe80::1%uplink", Actual: "swap to 2005/3005 via fe80::1 dev eth0",
			}},
		},
		"a VRF pop that leaves by loopback": {
			change: func(kernel map[uint32]installedMPLSSwap) {
				kernel[1004] = installedMPLSSwap{inLabel: 1004, device: loIndex, nextHops: 1}
			},
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1004", Kind: mismatch, Detail: "pop-table",
				Expected: "pop into table 1001", Actual: "pop into table 254 dev lo",
			}},
		},
		"a pop out of a plain device": {
			change: func(kernel map[uint32]installedMPLSSwap) {
				kernel[1003] = installedMPLSSwap{inLabel: 1003, device: eth0Index, nextHops: 1}
			},
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1003", Kind: mismatch, Detail: "pop-table",
				Expected: "pop into table 254", Actual: "pop dev eth0",
			}},
		},
		"several next hops": {
			change: func(kernel map[uint32]installedMPLSSwap) {
				kernel[1001] = installedMPLSSwap{inLabel: 1001, nextHops: 2}
			},
			want: []rpc.DriftFinding{{
				Subject: "mpls label 1001", Kind: mismatch, Detail: "next-hop-count",
				Expected: "swap to 2001 via 192.0.2.1", Actual: "2 next hops",
			}},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f, backend, kernel := driftLabelFIB(t)
			tc.change(kernel)
			backend.setKernel([]installedRoute{kernelRoute(driftPrefix, driftNextHop)}, listLabels(kernel))

			out := f.checkDrift()

			assert.Equal(t, 6, out.Checked, "one IP route and five labels")
			assert.Equal(t, len(tc.want), out.Drifted)
			assert.False(t, out.Truncated)
			assert.Empty(t, out.Error)
			if len(tc.want) == 0 {
				assert.Equal(t, string(drift.StatusClean), out.Status)
				assert.Empty(t, out.Findings)
				return
			}
			assert.Equal(t, string(drift.StatusDrifted), out.Status)
			assert.Equal(t, tc.want, out.Findings)
		})
	}
}

// VALIDATES: the link of a next hop is not compared when its zone names no link,
// because Ze cannot tell which device is right.
// PREVENTS: a label reported as drifted for as long as an interface is renamed.
func TestFIBKernelDriftMPLSUnknownZone(t *testing.T) {
	f, backend, kernel := driftLabelFIB(t)
	swap := kernel[1005]
	swap.device = eth0Index
	kernel[1005] = swap
	backend.zones = nil
	backend.setKernel([]installedRoute{kernelRoute(driftPrefix, driftNextHop)}, listLabels(kernel))

	out := f.checkDrift()

	assert.Equal(t, string(drift.StatusClean), out.Status)
	assert.Empty(t, out.Findings)
}

// VALIDATES: the state the check compares against follows each write the kernel
// took: a replacement changes it, a refused one does not, and a withdrawal by the
// source ends it. The label stack is a copy, so the source can reuse its own.
// PREVENTS: a label reported as drifted after an RSVP-TE local repair, which keeps
// the incoming label and changes the rest.
//
// Red when the replace path of addMPLSSwapOrPopLocked does not call
// recordMPLSSwapLocked, or when forwardingOfEntry keeps the caller's slice.
func TestFIBKernelDriftMPLSIntentFollowsWrites(t *testing.T) {
	backend := newLabelDriftBackend()
	f := newFIBKernel(backend)
	first := swapEntry(1001, 2001)
	applyLabels(t, f, first)
	first.OutLabels[0] = 4001
	backend.setKernel(nil, []installedMPLSSwap{kernelSwap(1001, 2001)})
	require.Equal(t, string(drift.StatusClean), f.checkDrift().Status, "after the source reused its stack")

	applyLabels(t, f, swapEntry(1001, 2002))
	backend.setKernel(nil, []installedMPLSSwap{kernelSwap(1001, 2002)})
	require.Equal(t, string(drift.StatusClean), f.checkDrift().Status, "after a replacement")

	backend.addErr = errors.New("kernel refused")
	var refused error
	f.handleMPLSEntry(&mplsfibevents.EntryBatch{
		Entries:     []mplsfibevents.Entry{swapEntry(1001, 2003)},
		Acknowledge: func(err error) { refused = err },
	})
	require.Error(t, refused)
	require.Equal(t, string(drift.StatusClean), f.checkDrift().Status, "after a refused replacement")

	applyLabels(t, f, mplsfibevents.Entry{Action: mplsfibevents.ActionRemoveLabelSource, Source: driftSource})
	out := f.checkDrift()
	require.Len(t, out.Findings, 1, "the kernel still lists the label its source withdrew")
	assert.Equal(t, string(drift.KindExtra), out.Findings[0].Kind)
	assert.Equal(t, 0, out.Checked)
}

// VALIDATES: AC-4 -- a label a previous run left is not extra, whether its source is
// known or not, for as long as the startup sweep holds it.
// PREVENTS: a drift warning for a leftover that doctor-fib-sweep-incomplete or the
// coming sweep already answers for.
//
// Red when checkLabelDrift does not look at staleMPLS.
func TestFIBKernelDriftMPLSLeavesLeftovers(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	backend := newLabelDriftBackend()
	backend.setKernel(nil, []installedMPLSSwap{kernelSwap(500, 600), kernelSwap(501, 601)})
	store := newFakeLabelOwnerStore()
	store.seedBucket(t, labelOwnerBucket(500), map[uint32]uint16{500: driftSource})
	f := newFIBKernel(backend)
	f.setLabelOwnerStore(store)
	f.startupSweep()
	require.Equal(t, map[uint32]staleMPLSLabel{500: {source: driftSource, attributed: true}, 501: {}}, f.staleMPLS)

	out := f.checkDrift()
	assert.Equal(t, string(drift.StatusClean), out.Status)
	assert.Empty(t, out.Findings)

	// This kernel keeps what the sweep deletes, so the label the sweep let go of is
	// now a real leftover, and the one it never touches is still its own.
	f.mu.Lock()
	f.sweepStaleMPLSLocked()
	f.mu.Unlock()
	out = f.checkDrift()
	require.Len(t, out.Findings, 1)
	assert.Equal(t, "mpls label 500", out.Findings[0].Subject)
	assert.Equal(t, string(drift.KindExtra), out.Findings[0].Kind)
}

// VALIDATES: AC-4 -- without MPLS in the kernel the IP result stands when Ze wants no
// label, and is unavailable when it wants one; a listing that failed is an error
// with its cause. In each case the IP findings of the same pass are in the report.
// PREVENTS: a router without mpls_router that never reports IP drift, a label table
// nobody could read shown as clean, and an IP route that drifted lost behind the
// status of the labels.
func TestFIBKernelDriftMPLSUnread(t *testing.T) {
	missingRoute := []rpc.DriftFinding{{
		Subject: driftPrefix, Kind: string(drift.KindMissing), Expected: driftNextHop,
		Actual: driftStateAbsent, Detail: "metric 0",
	}}
	dumpFailed := errors.New("mpls label list: permission denied")
	for _, tc := range []struct {
		name     string
		labelErr error
		entries  []mplsfibevents.Entry
		status   drift.Status
		cause    string
	}{
		{"no MPLS and no label wanted", errMPLSNotSupported, nil, drift.StatusDrifted, ""},
		{
			"no MPLS and a label wanted", errMPLSNotSupported, []mplsfibevents.Entry{swapEntry(1001, 2001)},
			drift.StatusUnavailable, "the 1 label entries Ze installed are not checked",
		},
		{"the listing failed", dumpFailed, nil, drift.StatusError, dumpFailed.Error()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newLabelDriftBackend()
			f := newFIBKernel(backend)
			applyRoute(f, routeaction.Add, driftPrefix, driftNextHop)
			applyLabels(t, f, tc.entries...)
			backend.labelErr = tc.labelErr

			out := f.checkDrift()

			assert.Equal(t, string(tc.status), out.Status)
			assert.Equal(t, 1, out.Checked, "only the route was checked")
			assert.Equal(t, 1, out.Drifted)
			assert.Equal(t, missingRoute, out.Findings)
			if tc.cause == "" {
				assert.Empty(t, out.Error)
				return
			}
			assert.Contains(t, out.Error, tc.cause)
		})
	}
}

// VALIDATES: a route or a label that changes while the kernel is read is not
// reported, in each order a change can take: replaced, withdrawn, added, and added
// then withdrawn. A route or label nobody wants is still reported while others
// change.
// PREVENTS: the background monitor raising a warning for a router that is only
// converging, and a router that always converges never reporting a leftover.
//
// Red when checkRouteDrift or checkLabelDrift records without the second look at
// the intent (unmovedRoutes, unmovedLabels), and, for the last two cases, without
// the second listing.
func TestFIBKernelDriftIgnoresChangesDuringTheRead(t *testing.T) {
	const addedPrefix, leftoverPrefix = "10.1.0.0/24", "10.8.0.0/24"
	route := kernelRoute(driftPrefix, driftNextHop)
	label := kernelSwap(1001, 2001)
	onFirst := func(change func()) func(int) {
		return func(dump int) {
			if dump == 1 {
				change()
			}
		}
	}
	for _, tc := range []struct {
		name  string
		hooks func(t *testing.T, f *fibKernel, b *labelDriftBackend)
		want  []string
	}{
		{"route replaced", func(_ *testing.T, f *fibKernel, b *labelDriftBackend) {
			b.beforeRoutes = onFirst(func() {
				applyRoute(f, routeaction.Update, driftPrefix, otherNextHop)
				b.setKernel([]installedRoute{kernelRoute(driftPrefix, otherNextHop)}, []installedMPLSSwap{label})
			})
		}, nil},
		{"route withdrawn", func(_ *testing.T, f *fibKernel, b *labelDriftBackend) {
			b.beforeRoutes = onFirst(func() {
				applyRoute(f, routeaction.Withdraw, driftPrefix, driftNextHop)
				b.setKernel(nil, []installedMPLSSwap{label})
			})
		}, nil},
		{"route added", func(_ *testing.T, f *fibKernel, b *labelDriftBackend) {
			b.beforeRoutes = onFirst(func() {
				applyRoute(f, routeaction.Add, addedPrefix, driftNextHop)
				b.setKernel([]installedRoute{route, kernelRoute(addedPrefix, driftNextHop)}, []installedMPLSSwap{label})
			})
		}, nil},
		{"label replaced", func(t *testing.T, f *fibKernel, b *labelDriftBackend) {
			b.beforeLabels = onFirst(func() {
				applyLabels(t, f, swapEntry(1001, 2002))
				b.setKernel([]installedRoute{route}, []installedMPLSSwap{kernelSwap(1001, 2002)})
			})
		}, nil},
		{"label withdrawn", func(t *testing.T, f *fibKernel, b *labelDriftBackend) {
			b.beforeLabels = onFirst(func() {
				applyLabels(t, f, removeEntry(1001))
				b.setKernel([]installedRoute{route}, nil)
			})
		}, nil},
		{"label added", func(t *testing.T, f *fibKernel, b *labelDriftBackend) {
			b.beforeLabels = onFirst(func() {
				applyLabels(t, f, swapEntry(1002, 2002))
				b.setKernel([]installedRoute{route}, []installedMPLSSwap{label, kernelSwap(1002, 2002)})
			})
		}, nil},
		{"route added and withdrawn, beside a leftover", func(_ *testing.T, f *fibKernel, b *labelDriftBackend) {
			leftover := kernelRoute(leftoverPrefix, driftNextHop)
			b.beforeRoutes = onFirst(func() {
				applyRoute(f, routeaction.Add, addedPrefix, driftNextHop)
				b.setKernel([]installedRoute{route, kernelRoute(addedPrefix, driftNextHop), leftover}, []installedMPLSSwap{label})
			})
			b.afterRoutes = onFirst(func() {
				applyRoute(f, routeaction.Withdraw, addedPrefix, driftNextHop)
				b.setKernel([]installedRoute{route, leftover}, []installedMPLSSwap{label})
			})
		}, []string{leftoverPrefix}},
		{"label added and withdrawn, beside a leftover", func(t *testing.T, f *fibKernel, b *labelDriftBackend) {
			leftover := kernelSwap(1009, 2009)
			b.beforeLabels = onFirst(func() {
				applyLabels(t, f, swapEntry(1002, 2002))
				b.setKernel([]installedRoute{route}, []installedMPLSSwap{label, kernelSwap(1002, 2002), leftover})
			})
			b.afterLabels = onFirst(func() {
				applyLabels(t, f, removeEntry(1002))
				b.setKernel([]installedRoute{route}, []installedMPLSSwap{label, leftover})
			})
		}, []string{"mpls label 1009"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := newLabelDriftBackend()
			f := newFIBKernel(backend)
			applyRoute(f, routeaction.Add, driftPrefix, driftNextHop)
			applyLabels(t, f, swapEntry(1001, 2001))
			backend.setKernel([]installedRoute{route}, []installedMPLSSwap{label})
			tc.hooks(t, f, backend)

			out := f.checkDrift()

			var subjects []string
			for _, finding := range out.Findings {
				subjects = append(subjects, finding.Subject)
			}
			assert.Equal(t, tc.want, subjects)
			assert.Equal(t, len(tc.want), out.Drifted)
		})
	}
}

// VALIDATES: the limit of 64 findings covers the IP routes and the labels of one
// check together, IP first, and drifted counts every one of them.
// PREVENTS: 64 findings of each kind in one report, and a cut report that does not
// say so.
func TestFIBKernelDriftMPLSCap(t *testing.T) {
	const routes = 40
	for _, tc := range []struct {
		name      string
		labels    uint32
		truncated bool
	}{
		{"64 findings", drift.MaxFindingsPerSubsystem - routes, false},
		{"65 findings", drift.MaxFindingsPerSubsystem - routes + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFIBKernel(newLabelDriftBackend())
			for i := range routes {
				var tb textbuf.Buffer
				applyRoute(f, routeaction.Add, tb.Str("10.0.").Int(int64(i)).Str(".0/24").String(), driftNextHop)
			}
			for i := range tc.labels {
				applyLabels(t, f, swapEntry(1000+i, 2000+i))
			}

			out := f.checkDrift()

			assert.Equal(t, string(drift.StatusDrifted), out.Status)
			assert.Equal(t, routes+int(tc.labels), out.Checked)
			assert.Equal(t, routes+int(tc.labels), out.Drifted)
			assert.Equal(t, tc.truncated, out.Truncated)
			require.Len(t, out.Findings, drift.MaxFindingsPerSubsystem)
			assert.NotContains(t, out.Findings[routes-1].Subject, "mpls label")
			assert.Equal(t, "mpls label 1000", out.Findings[routes].Subject)
			assert.Equal(t, "mpls label 1023", out.Findings[drift.MaxFindingsPerSubsystem-1].Subject)
		})
	}
}

// VALIDATES: AC-4 wiring -- the plugin declares the fib-kernel drift subsystem in
// Stage 1, and the drift-check callback the daemon sends it answers for the IP
// routes and the labels together, the routes first.
// PREVENTS: a label audit that passes its unit tests and that `ze show system
// drift` never reaches.
//
// Red when runFIBKernelPluginObserved does not register the drift check (the SDK then
// answers unavailable), or when checkDrift leaves the labels out.
func TestFIBKernelDriftMPLSAndIPWiring(t *testing.T) {
	t.Run("declares the subsystem", func(t *testing.T) {
		harness := newConformanceHarness()
		defer func() { require.NoError(t, harness.Close()) }()
		ctx, cancel := context.WithTimeout(t.Context(), conformanceFKTimeout)
		defer cancel()

		select {
		case request := <-harness.mux.Requests():
			require.NotNil(t, request)
			require.Equal(t, rpc.MethodDeclareRegistration, request.Method)
			var declared rpc.DeclareRegistrationInput
			require.NoError(t, json.Unmarshal(request.Params, &declared))
			assert.Equal(t, []string{pluginName}, declared.DriftSubsystems)
		case <-ctx.Done():
			t.Fatal("the plugin sent no Stage 1 registration")
		}
	})

	t.Run("answers the callback", func(t *testing.T) {
		harness := newConformanceHarness()
		defer func() { require.NoError(t, harness.Close()) }()
		// The harness restores newFIBBackend at Close, and the plugin reads it only
		// once Apply lets it start.
		backend := newLabelDriftBackend()
		newFIBBackend = func() routeBackend { return backend }
		ctx, cancel := context.WithTimeout(t.Context(), conformanceFKTimeout)
		defer cancel()
		config, _ := conformanceTrees()
		require.NoError(t, harness.Apply(ctx, config))
		harness.fkMu.Lock()
		f := harness.fk
		harness.fkMu.Unlock()

		applyRoute(f, routeaction.Add, driftPrefix, driftNextHop)
		applyLabels(t, f, swapEntry(1001, 2001))
		backend.setKernel(nil, []installedMPLSSwap{kernelSwap(1001, 2002)})

		params, err := json.Marshal(&rpc.DriftCheckInput{Subsystem: pluginName})
		require.NoError(t, err)
		answer, err := harness.bridge.SendCallback(ctx, "ze-plugin-callback:drift-check", params)
		require.NoError(t, err)
		var out rpc.DriftCheckOutput
		require.NoError(t, json.Unmarshal(answer, &out))

		assert.Equal(t, pluginName, out.Subsystem)
		assert.Equal(t, string(drift.StatusDrifted), out.Status)
		assert.Equal(t, 2, out.Checked)
		require.Len(t, out.Findings, 2)
		assert.Equal(t, driftPrefix, out.Findings[0].Subject)
		assert.Equal(t, string(drift.KindMissing), out.Findings[0].Kind)
		assert.Equal(t, "mpls label 1001", out.Findings[1].Subject)
		assert.Equal(t, string(drift.KindMismatch), out.Findings[1].Kind)
		assert.Equal(t, "out-labels", out.Findings[1].Detail)
	})
}
