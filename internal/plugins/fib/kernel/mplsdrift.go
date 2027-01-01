// Design: docs/architecture/mpls/mpls-kernel.md -- the AF_MPLS half of the fib-kernel drift check
// Overview: drift.go -- checkDriftWhile, which runs this after the IP routes
// Related: mplsentry.go -- the label entries recordMPLSSwapLocked remembers
// Related: mplsentry_linux.go -- the kernel listings of mplsListBackend
// Related: mplsstale.go -- mplsListBackend, and the leftovers this leaves out
//
// A label entry is compared in the form the kernel lists, which is not the form
// Ze asks in: a pop into a route table is a device there (lo or a VRF), and the
// zone of a next hop is a device index. Three things are not compared, because a
// difference in them is not drift: the device the kernel chose for a next hop
// with no zone, the path MTU, which only a patched kernel accepts, and whether
// the kernel marks the next hop down.
package fibkernel

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/drift"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// errMPLSNotSupported reports a data plane that holds no AF_MPLS table, which is
// not the same as a table with no label in it.
var errMPLSNotSupported = errors.New("the kernel has no MPLS table to read")

// deviceUnknown is the index of no device: the kernel numbers devices from 1. The
// zone map answers it for a zone it does not hold, so mplsDifferences compares no
// device with it.
const deviceUnknown = 0

// mplsForwarding is what Ze asked the kernel to do with one incoming label.
// Exactly one of nextHop and popTable is set: a packet goes to a neighbor, or
// back to a route lookup in a table of this router.
type mplsForwarding struct {
	outLabels []uint32
	nextHop   netip.Addr // without its zone
	zone      string     // the link the next hop is on, when the source named one
	popTable  uint32     // mainTableID for the main table, never 0 when set
}

// mplsSwap is one AF_MPLS label entry Ze installed. epoch is the value of
// fibKernel.routeEpoch that the last write of this label produced.
type mplsSwap struct {
	source     uint16
	epoch      uint64
	forwarding mplsForwarding
}

// installedMPLSSwap is one protocol-250 AF_MPLS route as the kernel lists it.
type installedMPLSSwap struct {
	inLabel   uint32
	outLabels []uint32
	nextHop   netip.Addr // invalid when the route names no next hop
	device    int        // kernel index, deviceUnknown when the route names none
	nextHops  int        // above 1 for a multipath route, which Ze never installs
}

// mplsDevice is what a label entry that leaves by a device does there. table is
// the route table of the lookup that follows, 0 when the device starts none.
type mplsDevice struct {
	name  string
	table uint32
}

// kernelLabels is one reading of the kernel's AF_MPLS table.
type kernelLabels struct {
	swaps   map[uint32]installedMPLSSwap
	devices map[int]mplsDevice
}

// labelIntent is the AF_MPLS state Ze wanted at one moment, as routeIntent is for
// the IP routes. stale holds the labels a previous run left, which the startup
// sweep owns and reports (doctor-fib-sweep-incomplete).
type labelIntent struct {
	swaps map[uint32]mplsSwap
	stale map[uint32]staleMPLSLabel
	epoch uint64
}

// forwardingOfEntry answers what e asks of the kernel. It copies the label stack,
// because the entry belongs to the label source.
func forwardingOfEntry(e *mplsfibevents.Entry) mplsForwarding {
	forwarding := mplsForwarding{outLabels: slices.Clone(e.OutLabels)}
	if e.NextHop.IsValid() {
		nextHop := e.NextHop.Unmap()
		forwarding.zone = nextHop.Zone()
		forwarding.nextHop = nextHop.WithZone("")
		return forwarding
	}
	forwarding.popTable = e.TableID
	if forwarding.popTable == 0 {
		forwarding.popTable = mainTableID
	}
	return forwarding
}

// recordMPLSSwapLocked records that the kernel accepted e. It MUST be called for
// every AF_MPLS write that succeeded, a replacement included, because checkDriftWhile
// compares the kernel with what is recorded here. Caller MUST hold f.mu.
func (f *fibKernel) recordMPLSSwapLocked(e *mplsfibevents.Entry) {
	f.routeEpoch++
	f.mplsSwaps[e.InLabel] = mplsSwap{source: e.Source, epoch: f.routeEpoch, forwarding: forwardingOfEntry(e)}
}

// checkLabelDrift records every difference between the label entries Ze wants
// and the ones the kernel lists, and answers how many entries it checked. With no
// MPLS in the kernel it has nothing to check when Ze wants no entry, and answers
// errMPLSNotSupported when Ze wants one.
func (f *fibKernel) checkLabelDrift(ctx context.Context, backend routeBackend, rec *driftRecorder) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	f.mu.RLock()
	want := labelIntent{swaps: maps.Clone(f.mplsSwaps), stale: maps.Clone(f.staleMPLS), epoch: f.routeEpoch}
	f.mu.RUnlock()

	kernel, err := readKernelLabels(backend)
	if errors.Is(err, errMPLSNotSupported) {
		if len(want.swaps) == 0 {
			return 0, nil
		}
		return 0, fmt.Errorf("%w, so the %d label entries Ze installed are not checked: "+
			"load the mpls_router kernel module, or use a kernel with CONFIG_MPLS_ROUTING", err, len(want.swaps))
	}
	if err != nil {
		return 0, err
	}
	zones := zoneDevices(backend, want.swaps, kernel.swaps)

	var differing, unwanted []uint32
	for label := range want.swaps {
		forwarding := want.swaps[label].forwarding
		got, listed := kernel.swaps[label]
		if !listed {
			differing = append(differing, label)
			continue
		}
		if len(mplsDifferences(&forwarding, &got, zones, kernel.devices)) > 0 {
			differing = append(differing, label)
		}
	}
	for label := range kernel.swaps {
		if _, wanted := want.swaps[label]; wanted {
			continue
		}
		if _, leftover := want.stale[label]; leftover {
			continue
		}
		unwanted = append(unwanted, label)
	}

	differing, unwanted, written := f.unmovedLabels(&want, differing, unwanted)
	slices.Sort(differing)
	for _, label := range differing {
		recordLabelDifference(label, want.swaps[label].forwarding, &kernel, zones, rec)
	}

	if written && len(unwanted) > 0 {
		// An entry written and withdrawn while the kernel was read is in neither
		// view of the intent, as in checkRouteDrift. A real leftover is still there.
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		kernel, err = readKernelLabels(backend)
		if err != nil {
			return 0, err
		}
		_, unwanted, _ = f.unmovedLabels(&want, nil, unwanted)
	}
	slices.Sort(unwanted)
	for _, label := range unwanted {
		got, listed := kernel.swaps[label]
		if !listed {
			continue
		}
		rec.record(rpc.DriftFinding{
			Subject:  mplsLabelSubject(label),
			Kind:     string(drift.KindExtra),
			Expected: driftStateAbsent,
			Actual:   got.describe(kernel.devices),
		})
	}
	return len(want.swaps), nil
}

// readKernelLabels lists the kernel's Ze label entries, and the devices when there
// is an entry to read them for. A backend that cannot list labels answers
// errMPLSNotSupported.
func readKernelLabels(backend routeBackend) (kernelLabels, error) {
	lister, ok := backend.(mplsListBackend)
	if !ok {
		return kernelLabels{}, errMPLSNotSupported
	}
	listed, err := lister.listZeMPLSSwaps()
	if err != nil {
		return kernelLabels{}, err
	}
	kernel := kernelLabels{swaps: make(map[uint32]installedMPLSSwap, len(listed))}
	for i := range listed {
		kernel.swaps[listed[i].inLabel] = listed[i]
	}
	if len(listed) == 0 {
		return kernel, nil
	}
	kernel.devices, err = lister.listMPLSDevices()
	if err != nil {
		return kernelLabels{}, err
	}
	return kernel, nil
}

// zoneDevices resolves the link zone of each wanted next hop the kernel lists a
// route for. A zone that names no link resolves to deviceUnknown: the output
// device of its labels is then not compared, and the log says so.
func zoneDevices(
	backend routeBackend, wanted map[uint32]mplsSwap, listed map[uint32]installedMPLSSwap,
) map[string]int {
	devices := make(map[string]int)
	lister, ok := backend.(mplsListBackend)
	if !ok {
		return devices
	}
	for label := range wanted {
		zone := wanted[label].forwarding.zone
		if zone == "" {
			continue
		}
		if _, resolved := devices[zone]; resolved {
			continue
		}
		if _, present := listed[label]; !present {
			continue
		}
		index, err := lister.mplsZoneIndex(zone)
		if err != nil {
			logger().Warn("fib-kernel: the drift check cannot find the link of a label next hop, so it does not compare the output device of the labels there",
				"link", zone, "error", err, "fix", "ze show interface", "code", drift.CodeDoctorDataplaneDrift)
			index = deviceUnknown
		}
		devices[zone] = index
	}
	return devices
}

// unmovedLabels drops the labels whose intent changed since want was taken, and
// answers the rest with whether Ze wrote any route or label since then. It reuses
// the two slices. Safe for concurrent use.
func (f *fibKernel) unmovedLabels(want *labelIntent, differing, unwanted []uint32) ([]uint32, []uint32, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	differing = slices.DeleteFunc(differing, func(label uint32) bool {
		now, installed := f.mplsSwaps[label]
		if !installed {
			return true
		}
		return now.epoch > want.epoch
	})
	unwanted = slices.DeleteFunc(unwanted, func(label uint32) bool {
		if _, installed := f.mplsSwaps[label]; installed {
			return true
		}
		_, leftover := f.staleMPLS[label]
		return leftover
	})
	return differing, unwanted, f.routeEpoch != want.epoch
}

// mplsDifferences names the fields in which the kernel's entry differs from the
// one Ze wants, and none when they agree. A field whose kernel value cannot be
// told apart from a right one is not a difference: a device that is no longer
// listed, or a zone that no longer names a link.
func mplsDifferences(
	want *mplsForwarding, got *installedMPLSSwap, zones map[string]int, devices map[int]mplsDevice,
) []string {
	if got.nextHops > 1 {
		return []string{"next-hop-count"}
	}
	var fields []string
	if !slices.Equal(want.outLabels, got.outLabels) {
		fields = append(fields, "out-labels")
	}
	if want.nextHop != got.nextHop {
		return append(fields, "next-hop")
	}
	if want.nextHop.IsValid() {
		index := zones[want.zone]
		if index == deviceUnknown {
			return fields
		}
		if index != got.device {
			fields = append(fields, "interface")
		}
		return fields
	}
	if got.device == deviceUnknown {
		return append(fields, "pop-table")
	}
	device, listed := devices[got.device]
	if !listed {
		return fields
	}
	if device.table != want.popTable {
		fields = append(fields, "pop-table")
	}
	return fields
}

func recordLabelDifference(
	label uint32, want mplsForwarding, kernel *kernelLabels, zones map[string]int, rec *driftRecorder,
) {
	finding := rpc.DriftFinding{Subject: mplsLabelSubject(label), Expected: want.describe()}
	got, listed := kernel.swaps[label]
	if !listed {
		finding.Kind = string(drift.KindMissing)
		finding.Actual = driftStateAbsent
		rec.record(finding)
		return
	}
	finding.Kind = string(drift.KindMismatch)
	finding.Actual = got.describe(kernel.devices)
	var tb textbuf.Buffer
	for i, field := range mplsDifferences(&want, &got, zones, kernel.devices) {
		if i > 0 {
			tb.Byte(' ')
		}
		tb.Str(field)
	}
	finding.Detail = tb.String()
	rec.record(finding)
}

func mplsLabelSubject(label uint32) string {
	var tb textbuf.Buffer
	return tb.Str("mpls label ").Uint(uint64(label)).String()
}

// writeLabelAction writes what happens to the label stack: a swap to the new
// stack, or a pop when there is none.
func writeLabelAction(tb *textbuf.Buffer, outLabels []uint32) {
	if len(outLabels) == 0 {
		tb.Str("pop")
		return
	}
	tb.Str("swap to ")
	for i, label := range outLabels {
		if i > 0 {
			tb.Byte('/')
		}
		tb.Uint(uint64(label))
	}
}

func (want *mplsForwarding) describe() string {
	var tb textbuf.Buffer
	writeLabelAction(&tb, want.outLabels)
	if !want.nextHop.IsValid() {
		return tb.Str(" into table ").Uint(uint64(want.popTable)).String()
	}
	tb.Str(" via ").Str(want.nextHop.String())
	if want.zone != "" {
		tb.Byte('%').Str(want.zone)
	}
	return tb.String()
}

func (got *installedMPLSSwap) describe(devices map[int]mplsDevice) string {
	var tb textbuf.Buffer
	if got.nextHops > 1 {
		return tb.Int(int64(got.nextHops)).Str(" next hops").String()
	}
	device := devices[got.device]
	writeLabelAction(&tb, got.outLabels)
	if got.nextHop.IsValid() {
		tb.Str(" via ").Str(got.nextHop.String())
	} else if device.table != 0 {
		tb.Str(" into table ").Uint(uint64(device.table))
	}
	if device.name != "" {
		tb.Str(" dev ").Str(device.name)
	}
	return tb.String()
}
