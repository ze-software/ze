// Design: docs/architecture/mpls/mpls-kernel.md -- per-(VRF, AF) L3VPN MPLS VPN label allocator and replay responder
// Related: rib_l3vpn_doctor.go -- doctor-bgp-l3vpn-label health tracking and reporting
// Related: register.go -- mpls-fib:entry send and mpls-fib:replay-request receive declarations

package rib

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/mplsfib"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// l3vpnLabelMin and l3vpnLabelMax define the default MPLS VPN label pool
	// partitioned above LDP (16+) and RSVP-TE (1000+) while staying within the
	// 20-bit MPLS label ceiling (mplsfib.MaxLabel = 1048575).
	l3vpnLabelMin uint32 = 100000
	l3vpnLabelMax uint32 = mplsfib.MaxLabel

	// l3vpnLabelMaxRetries bounds consecutive EEXIST collision skips per
	// allocation request before failing closed.
	l3vpnLabelMaxRetries = 64
)

var errNoL3VPNMPLSClient = errors.New("mpls-fib-apply: no plugin RPC client available")

type l3vpnLabelMetrics struct {
	labelsActive    metrics.Gauge
	labelCollisions metrics.Counter
	applyErrors     metrics.Counter
}

var l3vpnMetricsPtr atomic.Pointer[l3vpnLabelMetrics]

// SetL3VPNMetricsRegistry creates L3VPN label allocator metrics from reg.
// Called via ConfigureMetrics callback before RunEngine.
func SetL3VPNMetricsRegistry(reg metrics.Registry) {
	if reg == nil {
		l3vpnMetricsPtr.Store(nil)
		return
	}
	l3vpnMetricsPtr.Store(&l3vpnLabelMetrics{
		labelsActive:    reg.Gauge("ze_rib_l3vpn_labels_active", "Active L3VPN per-(VRF, AF) MPLS pop labels installed in the data plane."),
		labelCollisions: reg.Counter("ze_rib_l3vpn_label_collisions_total", "MPLS label collisions encountered while allocating L3VPN VRF labels."),
		applyErrors:     reg.Counter("ze_rib_l3vpn_apply_errors_total", "Errors returned by mpls-fib-apply while programming or removing L3VPN VRF labels."),
	})
}

type l3vpnAF uint8

const (
	l3vpnAFUnspecified l3vpnAF = 0
	l3vpnAFIPv4        l3vpnAF = 1
	l3vpnAFIPv6        l3vpnAF = 2
)

func (af l3vpnAF) String() string {
	switch af {
	case l3vpnAFIPv4:
		return "ipv4"
	case l3vpnAFIPv6:
		return "ipv6"
	case l3vpnAFUnspecified:
		return ""
	default:
		// Closed internal enum; unknown values surface explicitly.
		return ""
	}
}

func (af l3vpnAF) defaultFEC() string {
	switch af {
	case l3vpnAFIPv4:
		return "0.0.0.0/0"
	case l3vpnAFIPv6:
		return "::/0"
	case l3vpnAFUnspecified:
		return ""
	default:
		// Closed internal enum; unknown values surface explicitly.
		return ""
	}
}

type l3vpnLabelSlot struct {
	tableID uint32
	af      l3vpnAF
}

// l3vpnVRFLabels holds the distinct IPv4 and IPv6 MPLS pop labels assigned to
// one customer VRF routing table.
type l3vpnVRFLabels struct {
	IPv4 uint32
	IPv6 uint32
}

// l3vpnMPLSClient is the synchronous MPLS FIB RPC surface satisfied by
// *sdk.Plugin across both DirectBridge and framed socket transports.
type l3vpnMPLSClient interface {
	ApplyMPLSEntries(ctx context.Context, entries []rpc.MPLSFIBEntry) (uint32, error)
	ApplyMPLSReplayEntries(ctx context.Context, replayToken uint64, entries []rpc.MPLSFIBEntry) (uint32, error)
	RemoveMPLSLabelSource(ctx context.Context, source uint16) error
}

// l3vpnLabelAllocator allocates distinct per-(VRF, AF) MPLS VPN labels and
// installs VRF OpPop entries synchronously via ze-plugin:mpls-fib-apply before
// any VPNv4/VPNv6 route is advertised.
//
// Safe for concurrent use. mu is NEVER held across RPC calls.
type l3vpnLabelAllocator struct {
	client     l3vpnMPLSClient
	minLabel   uint32
	maxLabel   uint32
	maxRetries int

	// vrfTurn holds one token. Who holds it installs or withdraws the labels of a
	// VRF, across the RPCs. Without it, two callers that find no label for one VRF
	// each install one, and nothing ever withdraws the first (takeVRFTurn).
	vrfTurn chan struct{}

	mu        sync.Mutex
	nextLabel uint32
	allocated map[l3vpnLabelSlot]uint32
	used      map[uint32]l3vpnLabelSlot
	pending   map[uint32]l3vpnLabelSlot

	doctor l3vpnLabelDoctorTracker
}

func newL3VPNLabelAllocator(client l3vpnMPLSClient) *l3vpnLabelAllocator {
	return newL3VPNLabelAllocatorRange(client, l3vpnLabelMin, l3vpnLabelMax, l3vpnLabelMaxRetries)
}

func newL3VPNLabelAllocatorRange(client l3vpnMPLSClient, minLabel, maxLabel uint32, maxRetries int) *l3vpnLabelAllocator {
	if minLabel > maxLabel {
		panic("BUG: l3vpn label allocator range inverted")
	}
	if maxLabel > mplsfib.MaxLabel {
		panic("BUG: l3vpn label allocator maxLabel exceeds 20-bit bound")
	}
	if maxRetries < 0 {
		maxRetries = 0
	}
	return &l3vpnLabelAllocator{
		client:     client,
		minLabel:   minLabel,
		maxLabel:   maxLabel,
		maxRetries: maxRetries,
		vrfTurn:    make(chan struct{}, 1),
		nextLabel:  minLabel,
		allocated:  make(map[l3vpnLabelSlot]uint32),
		used:       make(map[uint32]l3vpnLabelSlot),
		pending:    make(map[uint32]l3vpnLabelSlot),
	}
}

// SetIssues attaches an issuequeue.Queue for reporting doctor-bgp-l3vpn-label
// warnings and clears onto the daemon report bus.
func (a *l3vpnLabelAllocator) SetIssues(issues *issuequeue.Queue) {
	a.doctor.setIssues(issues)
}

// takeVRFTurn waits until no other caller installs or withdraws the labels of a
// VRF. After a nil answer the caller MUST call giveVRFTurn. The wait is bounded by
// the RPC limits of the holder and by ctx.
func (a *l3vpnLabelAllocator) takeVRFTurn(ctx context.Context) error {
	select {
	case a.vrfTurn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *l3vpnLabelAllocator) giveVRFTurn() { <-a.vrfTurn }

// LabelsForTable returns the installed IPv4 and IPv6 MPLS VPN labels for
// tableID if both have been acknowledged by the data plane.
func (a *l3vpnLabelAllocator) LabelsForTable(tableID uint32) (l3vpnVRFLabels, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	v4, ok4 := a.allocated[l3vpnLabelSlot{tableID: tableID, af: l3vpnAFIPv4}]
	v6, ok6 := a.allocated[l3vpnLabelSlot{tableID: tableID, af: l3vpnAFIPv6}]
	if !ok4 {
		return l3vpnVRFLabels{}, false
	}
	if !ok6 {
		return l3vpnVRFLabels{}, false
	}
	return l3vpnVRFLabels{IPv4: v4, IPv6: v6}, true
}

// DoctorStatus returns active L3VPN label allocation and installation failures.
func (a *l3vpnLabelAllocator) DoctorStatus() []rpc.DoctorCheckDiagnostic {
	return a.doctor.diagnostics()
}

// EnsureVRFLabels ensures distinct IPv4 ("0.0.0.0/0") and IPv6 ("::/0") MPLS
// OpPop labels are allocated and synchronously acknowledged by the data plane
// for tableID. Fails closed if either address family cannot be installed.
func (a *l3vpnLabelAllocator) EnsureVRFLabels(ctx context.Context, tableID uint32) (l3vpnVRFLabels, error) {
	if err := ni.ValidateRouteTable(tableID); err != nil {
		return l3vpnVRFLabels{}, err
	}
	if a.client == nil {
		recordL3VPNApplyError()
		a.doctor.recordSlotFailure(tableID, l3vpnAFIPv4, 0, errNoL3VPNMPLSClient)
		return l3vpnVRFLabels{}, errNoL3VPNMPLSClient
	}

	if existing, ok := a.LabelsForTable(tableID); ok {
		return existing, nil
	}
	if err := a.takeVRFTurn(ctx); err != nil {
		recordL3VPNApplyError()
		a.doctor.recordSlotFailure(tableID, l3vpnAFIPv4, 0, err)
		return l3vpnVRFLabels{}, err
	}
	defer a.giveVRFTurn()

	// ensureAFLabel reads the labels again, so what the last holder installed is used.
	v4Label, newlyAllocatedV4, err := a.ensureAFLabel(ctx, tableID, l3vpnAFIPv4)
	if err != nil {
		return l3vpnVRFLabels{}, err
	}
	v6Label, _, err := a.ensureAFLabel(ctx, tableID, l3vpnAFIPv6)
	if err != nil {
		if newlyAllocatedV4 {
			a.rollbackAFLabel(ctx, tableID, l3vpnAFIPv4, v4Label)
		}
		return l3vpnVRFLabels{}, err
	}
	return l3vpnVRFLabels{IPv4: v4Label, IPv6: v6Label}, nil
}

func (a *l3vpnLabelAllocator) ensureAFLabel(ctx context.Context, tableID uint32, af l3vpnAF) (uint32, bool, error) {
	slot := l3vpnLabelSlot{tableID: tableID, af: af}
	var lastErr error
	var lastCand uint32

	for attempt := 0; attempt <= a.maxRetries; attempt++ {
		a.mu.Lock()
		if existing, ok := a.allocated[slot]; ok {
			a.mu.Unlock()
			return existing, false, nil
		}
		cand, free := a.nextFreeLabelLocked()
		if !free {
			a.mu.Unlock()
			err := fmt.Errorf("l3vpn label space [%d..%d] exhausted for table %d (%s)",
				a.minLabel, a.maxLabel, tableID, af.String())
			recordL3VPNApplyError()
			a.doctor.recordSlotFailure(tableID, af, 0, err)
			return 0, false, err
		}
		a.pending[cand] = slot
		a.mu.Unlock()

		entry := l3vpnPopWireEntry(cand, af, tableID, rpc.MPLSFIBActionAdd)
		_, err := a.client.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{entry})

		a.mu.Lock()
		delete(a.pending, cand)
		if err == nil {
			a.allocated[slot] = cand
			a.used[cand] = slot
			updateL3VPNActiveGaugeLocked(len(a.allocated))
			a.mu.Unlock()
			a.doctor.clearSlotFailure(tableID, af)
			a.doctor.clearGlobalFailure()
			return cand, true, nil
		}
		a.mu.Unlock()

		if isLabelCollisionError(err) {
			recordL3VPNCollision()
			lastErr = err
			lastCand = cand
			continue
		}

		a.mu.Lock()
		if cand == a.maxLabel && a.nextLabel == a.minLabel {
			a.nextLabel = cand
		} else if a.nextLabel == cand+1 {
			a.nextLabel = cand
		}
		a.mu.Unlock()

		recordL3VPNApplyError()
		a.doctor.recordSlotFailure(tableID, af, cand, err)
		return 0, false, err
	}

	err := fmt.Errorf("l3vpn label allocation for table %d (%s) exhausted %d collision retries: %w",
		tableID, af.String(), a.maxRetries, lastErr)
	recordL3VPNApplyError()
	a.doctor.recordSlotFailure(tableID, af, lastCand, err)
	return 0, false, err
}

func (a *l3vpnLabelAllocator) rollbackAFLabel(ctx context.Context, tableID uint32, af l3vpnAF, label uint32) {
	entry := l3vpnPopWireEntry(label, af, tableID, rpc.MPLSFIBActionRemove)
	if _, err := a.client.ApplyMPLSEntries(ctx, []rpc.MPLSFIBEntry{entry}); err != nil {
		recordL3VPNApplyError()
		a.doctor.recordSlotFailure(tableID, af, label, err)
		return
	}
	slot := l3vpnLabelSlot{tableID: tableID, af: af}
	a.mu.Lock()
	if cur, ok := a.allocated[slot]; ok {
		if cur == label {
			delete(a.allocated, slot)
			delete(a.used, label)
			updateL3VPNActiveGaugeLocked(len(a.allocated))
		}
	}
	a.mu.Unlock()
	a.doctor.clearSlotFailure(tableID, af)
}

// ReleaseVRFLabels withdraws both per-(VRF, AF) MPLS OpPop entries for
// tableID. Labels whose removal fails remain reserved so they cannot be
// reassigned while still present in the data plane.
func (a *l3vpnLabelAllocator) ReleaseVRFLabels(ctx context.Context, tableID uint32) error {
	if err := a.takeVRFTurn(ctx); err != nil {
		recordL3VPNApplyError()
		a.doctor.recordGlobalFailure("release", err)
		return err
	}
	defer a.giveVRFTurn()

	var (
		entries []rpc.MPLSFIBEntry
		slots   []l3vpnLabelSlot
	)
	a.mu.Lock()
	for _, af := range []l3vpnAF{l3vpnAFIPv4, l3vpnAFIPv6} {
		slot := l3vpnLabelSlot{tableID: tableID, af: af}
		if label, ok := a.allocated[slot]; ok {
			entries = append(entries, l3vpnPopWireEntry(label, af, tableID, rpc.MPLSFIBActionRemove))
			slots = append(slots, slot)
		}
	}
	a.mu.Unlock()

	if len(entries) == 0 {
		a.doctor.clearTable(tableID)
		return nil
	}
	if a.client == nil {
		recordL3VPNApplyError()
		a.doctor.recordGlobalFailure("release", errNoL3VPNMPLSClient)
		return errNoL3VPNMPLSClient
	}
	if _, err := a.client.ApplyMPLSEntries(ctx, entries); err != nil {
		recordL3VPNApplyError()
		a.doctor.recordGlobalFailure("release", err)
		return err
	}

	a.mu.Lock()
	for _, slot := range slots {
		if label, ok := a.allocated[slot]; ok {
			delete(a.allocated, slot)
			delete(a.used, label)
		}
	}
	updateL3VPNActiveGaugeLocked(len(a.allocated))
	a.mu.Unlock()

	a.doctor.clearTable(tableID)
	a.doctor.clearGlobalFailure()
	return nil
}

// ReleaseAllLabels retires all SourceL3VPN labels in the data plane via
// RemoveMPLSLabelSource and clears local allocations only on acknowledgement.
func (a *l3vpnLabelAllocator) ReleaseAllLabels(ctx context.Context) error {
	if a.client == nil {
		recordL3VPNApplyError()
		a.doctor.recordGlobalFailure("remove-label-source", errNoL3VPNMPLSClient)
		return errNoL3VPNMPLSClient
	}
	if err := a.client.RemoveMPLSLabelSource(ctx, mplsfib.SourceL3VPN); err != nil {
		recordL3VPNApplyError()
		a.doctor.recordGlobalFailure("remove-label-source", err)
		return err
	}

	a.mu.Lock()
	clear(a.allocated)
	clear(a.used)
	updateL3VPNActiveGaugeLocked(0)
	a.mu.Unlock()

	a.doctor.clearAll()
	return nil
}

// HandleReplayRequest answers an (mpls-fib, replay-request) event carrying
// a nonzero token by re-applying all active L3VPN VRF OpPop entries via
// ApplyMPLSReplayEntries.
func (a *l3vpnLabelAllocator) HandleReplayRequest(ctx context.Context, req *replay.Request) error {
	if req == nil {
		return nil
	}
	if !replay.IsReplay(req.ReplayID) {
		return nil
	}

	type replayItem struct {
		slot  l3vpnLabelSlot
		label uint32
	}
	a.mu.Lock()
	items := make([]replayItem, 0, len(a.allocated))
	for slot, label := range a.allocated {
		items = append(items, replayItem{slot: slot, label: label})
	}
	a.mu.Unlock()

	if len(items) == 0 {
		a.doctor.clearGlobalFailure()
		return nil
	}
	if a.client == nil {
		recordL3VPNApplyError()
		a.doctor.recordGlobalFailure("replay", errNoL3VPNMPLSClient)
		return errNoL3VPNMPLSClient
	}

	slices.SortFunc(items, func(x, y replayItem) int {
		if c := cmp.Compare(x.slot.tableID, y.slot.tableID); c != 0 {
			return c
		}
		return cmp.Compare(x.slot.af, y.slot.af)
	})
	entries := make([]rpc.MPLSFIBEntry, 0, len(items))
	for _, it := range items {
		entries = append(entries, l3vpnPopWireEntry(it.label, it.slot.af, it.slot.tableID, rpc.MPLSFIBActionAdd))
	}

	if _, err := a.client.ApplyMPLSReplayEntries(ctx, req.ReplayID, entries); err != nil {
		recordL3VPNApplyError()
		a.doctor.recordGlobalFailure("replay", err)
		return err
	}

	for _, it := range items {
		a.doctor.clearSlotFailure(it.slot.tableID, it.slot.af)
	}
	a.doctor.clearGlobalFailure()
	return nil
}

func (a *l3vpnLabelAllocator) nextFreeLabelLocked() (uint32, bool) {
	span := a.maxLabel - a.minLabel + 1
	if a.nextLabel < a.minLabel {
		a.nextLabel = a.minLabel
	}
	if a.nextLabel > a.maxLabel {
		a.nextLabel = a.minLabel
	}
	for range span {
		cand := a.nextLabel
		if a.nextLabel >= a.maxLabel {
			a.nextLabel = a.minLabel
		} else {
			a.nextLabel++
		}
		if _, taken := a.used[cand]; taken {
			continue
		}
		if _, inflight := a.pending[cand]; inflight {
			continue
		}
		return cand, true
	}
	return 0, false
}

func l3vpnPopWireEntry(label uint32, af l3vpnAF, tableID uint32, action string) rpc.MPLSFIBEntry {
	return rpc.MPLSFIBEntry{
		Action:  action,
		Op:      rpc.MPLSFIBOpPop,
		InLabel: label,
		FEC:     af.defaultFEC(),
		TableID: tableID,
		Source:  mplsfib.SourceL3VPN,
	}
}

func isLabelCollisionError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, unix.EEXIST) {
		return true
	}
	if errors.Is(err, os.ErrExist) {
		return true
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "file exists") {
		return true
	}
	return strings.Contains(lower, "eexist")
}

func updateL3VPNActiveGaugeLocked(count int) {
	if m := l3vpnMetricsPtr.Load(); m != nil {
		m.labelsActive.Set(float64(count))
	}
}

func recordL3VPNCollision() {
	if m := l3vpnMetricsPtr.Load(); m != nil {
		m.labelCollisions.Inc()
	}
}

func recordL3VPNApplyError() {
	if m := l3vpnMetricsPtr.Load(); m != nil {
		m.applyErrors.Inc()
	}
}
