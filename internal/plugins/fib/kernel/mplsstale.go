// Design: docs/architecture/mpls/mpls-kernel.md -- AF_MPLS startup listing, reconcile, reclaim, sweep, and stop flush
// Related: mplsowner.go -- bucketed in-label -> source persistent state store
// Related: mplsentry.go -- handleMPLSEntry reclaim, refusal, and removal
// Related: mplsentry_linux.go -- netlinkBackend.listZeMPLSSwaps
// Related: mplsdrift.go -- the drift check, which leaves staleMPLS out
// Related: fibkernel.go -- startupSweep, sweepShared, waitAndSweepStale, flushRoutes
//
// Linux keeps protocol-250 AF_MPLS routes when fib-kernel stops with
// flush-on-stop false (or crashes). At open, startupMPLSSweep lists those
// protocol-250 in-labels, attaches each saved source from the persistent state
// store, drops unlisted saved entries from the store without writing to the
// kernel, and reports any listing failure, unreadable bucket, or unattributed
// leftover in-label under doctor-fib-sweep-incomplete. Only the saved source
// may reclaim or delete a leftover in-label; unreclaimed attributed leftovers
// are swept once, after the IP stale sweep of the last network instance
// (sweepShared), and unattributed leftovers stay untouched until removed
// manually.
package fibkernel

import (
	"errors"
	"io/fs"
	"slices"
	"syscall"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	// mplsSweepFix lists Ze's protocol-250 AF_MPLS routes and shows how to
	// remove a leftover in-label manually.
	mplsSweepFix = "ip -f mpls route show proto 250; ip -f mpls route del <label>"

	// mplsSweepSubject is the report-bus subject for AF_MPLS startup/sweep errors.
	mplsSweepSubject = "mpls-sweep"

	// mplsUnattributedOverflowSubject is the summary subject when more than
	// maxUnattributedLabelReports unattributed in-labels are found at startup.
	mplsUnattributedOverflowSubject = "mpls-unattributed-overflow"

	// maxUnattributedLabelReports bounds individual error-ring entries raised
	// at startup for unattributed leftover AF_MPLS in-labels.
	maxUnattributedLabelReports = 32

	opMPLSUnattributed  = "mpls-unattributed"
	keyMPLSOwned        = "mpls-owned"
	keyMPLSFailed       = "mpls-failed"
	keyMPLSUnattributed = "mpls-unattributed"
	keyMPLSFirstLabel   = "mpls-first-label"
)

// mplsListBackend reads the kernel's label state and changes nothing there. Kept
// beside mplsBackend so existing swap/pop test doubles need no third method.
type mplsListBackend interface {
	// listZeMPLSSwaps lists the protocol-250 (rtproto.FIBKernel) AF_MPLS routes,
	// one for each incoming label, in label order. It answers errMPLSNotSupported
	// when the kernel holds no AF_MPLS table.
	listZeMPLSSwaps() ([]installedMPLSSwap, error)
	// listMPLSDevices names every kernel device by its index, with the route
	// table a label popped out of that device is looked up in.
	listMPLSDevices() (map[int]mplsDevice, error)
	// mplsZoneIndex answers the kernel index of the link a next-hop zone names.
	mplsZoneIndex(zone string) (int, error)
}

// staleMPLSLabel records one protocol-250 AF_MPLS in-label startup listed.
// attributed separates a label whose saved source came from the persistent
// state store from an unattributed leftover whose owner is unknown.
type staleMPLSLabel struct {
	source     uint16
	attributed bool
}

// mplsFlushOutcome summarizes the AF_MPLS half of flushRoutes for reporting.
type mplsFlushOutcome struct {
	owned          int
	failed         int
	firstFailLabel uint32
	firstErr       error
	unattributed   []uint32
}

func (o mplsFlushOutcome) hasIssues() bool {
	if o.failed > 0 {
		return true
	}
	return len(o.unattributed) > 0
}

func (o mplsFlushOutcome) firstLeftoverLabel() uint32 {
	if o.failed > 0 {
		return o.firstFailLabel
	}
	if len(o.unattributed) > 0 {
		return o.unattributed[0]
	}
	return 0
}

func mplsRouteDelFix(inLabel uint32) string {
	var tb textbuf.Buffer
	return tb.Str("ip -f mpls route del ").Uint(uint64(inLabel)).String()
}

func mplsUnattributedSubject(inLabel uint32) string {
	var tb textbuf.Buffer
	return tb.Str("mpls-label-").Uint(uint64(inLabel)).String()
}

func (f *fibKernel) asMPLSListBackend() mplsListBackend {
	if lb, ok := f.backend.(mplsListBackend); ok {
		return lb
	}
	return nil
}

// hasStaleMPLS reports whether startup listed any leftover AF_MPLS in-labels
// waiting for reclaim or sweep. Safe for concurrent use.
func (f *fibKernel) hasStaleMPLS() bool {
	f.mu.RLock()
	has := len(f.staleMPLS) > 0
	f.mu.RUnlock()
	return has
}

// startupMPLSSweep lists protocol-250 AF_MPLS in-labels at open, loads saved
// sources from the persistent state store, reconciles unlisted saved entries
// out of the store (unless the kernel listing failed), and reports any listing
// failure, unreadable bucket, or unattributed leftover under
// doctor-fib-sweep-incomplete. Performs zero kernel writes.
func (f *fibKernel) startupMPLSSweep() {
	lb := f.asMPLSListBackend()
	if lb == nil {
		return
	}
	listed, listErr := lb.listZeMPLSSwaps()
	if errors.Is(listErr, errMPLSNotSupported) {
		// A kernel with no AF_MPLS table holds no leftover, so the saved owners
		// are dropped as they are for an empty table.
		listErr = nil
	}
	if listErr != nil {
		logger().Warn("fib-kernel: list ze AF_MPLS labels failed; skipping AF_MPLS reconcile and sweep",
			"error", listErr, "fix", mplsSweepFix, "code", reportCodeFIBSweepIncomplete)
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, mplsSweepSubject,
			report.FitMessage("FIB startup sweep could not list the kernel's protocol-250 AF_MPLS labels, "+
				"so leftover label entries are not reclaimed or swept and saved ownership was kept unchanged: "+
				listErr.Error()),
			mplsSweepFix, map[string]any{keyOperation: "mpls-list", keyListError: listErr.Error()})
		return
	}

	listedSet := make(map[uint32]struct{}, len(listed))
	for i := range listed {
		listedSet[listed[i].inLabel] = struct{}{}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	saved, reconcileBuckets := f.loadLabelOwnerStoreLocked(listedSet)

	var unattributed []uint32
	for i := range listed {
		label := listed[i].inLabel
		if source, ok := saved[label]; ok {
			f.staleMPLS[label] = staleMPLSLabel{source: source, attributed: true}
			continue
		}
		f.staleMPLS[label] = staleMPLSLabel{attributed: false}
		unattributed = append(unattributed, label)
	}

	if len(reconcileBuckets) > 0 {
		_ = f.writeLabelBucketsLocked(reconcileBuckets, nil) //nolint:errcheck // writeLabelBucketsLocked already marks remaining buckets dirty, raises fib-label-owner-unsaved, and logs at WARN
	}

	if len(unattributed) > 0 {
		slices.Sort(unattributed)
		f.reportUnattributedMPLSLocked(unattributed)
	}

	logger().Info("fib-kernel: startup AF_MPLS sweep",
		"stale-labels", len(f.staleMPLS),
		"unattributed-labels", len(unattributed),
		"reconciled-buckets", len(reconcileBuckets))
}

// loadLabelOwnerStoreLocked reads saved in-label owner buckets at startup.
// Unreadable or corrupt buckets are reported under doctor-fib-sweep-incomplete
// and skipped without modifying them. Returns the saved owners whose in-label
// is present in listedSet and the set of readable buckets that held at least
// one unlisted saved in-label to drop. Caller MUST hold f.mu.
func (f *fibKernel) loadLabelOwnerStoreLocked(
	listedSet map[uint32]struct{},
) (map[uint32]uint16, map[uint32]struct{}) {
	saved := make(map[uint32]uint16)
	reconcileBuckets := make(map[uint32]struct{})
	if f.labelStore == nil {
		return saved, reconcileBuckets
	}

	keys, err := f.labelStore.ListKeys(labelOwnerStatePrefix)
	if err != nil {
		logger().Warn("fib-kernel: list AF_MPLS label-owner store keys failed",
			"error", err, "fix", mplsSweepFix, "code", reportCodeFIBSweepIncomplete)
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, mplsSweepSubject,
			report.FitMessage("FIB startup sweep could not list saved AF_MPLS label ownership, "+
				"so leftover protocol-250 labels cannot be attributed: "+err.Error()),
			mplsSweepFix, map[string]any{keyOperation: "mpls-list-store", keyError: err.Error()})
		return saved, reconcileBuckets
	}

	slices.Sort(keys)
	for _, key := range keys {
		bucket, validKey := parseLabelOwnerBucketKey(key)
		if !validKey {
			logger().Warn("fib-kernel: ignoring malformed AF_MPLS label-owner key",
				"key", key, "fix", mplsSweepFix, "code", reportCodeFIBSweepIncomplete)
			report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, mplsSweepSubject,
				report.FitMessage("FIB startup sweep found malformed AF_MPLS label-owner key "+key),
				mplsSweepFix, map[string]any{keyOperation: "mpls-read-store", "key": key})
			continue
		}
		data, readErr := f.labelStore.ReadKey(key)
		if readErr != nil {
			if errors.Is(readErr, fs.ErrNotExist) {
				continue
			}
			logger().Warn("fib-kernel: read AF_MPLS label-owner bucket failed",
				keyBucket, bucket, "error", readErr, "fix", mplsSweepFix, "code", reportCodeFIBSweepIncomplete)
			var msg textbuf.Buffer
			msg.Str("FIB startup sweep could not read AF_MPLS label-owner bucket ").
				Uint(uint64(bucket)).Str(": ").Str(readErr.Error())
			report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, mplsSweepSubject,
				report.FitMessage(msg.String()),
				mplsSweepFix, map[string]any{keyOperation: "mpls-read-store", keyBucket: bucket, keyError: readErr.Error()})
			continue
		}
		entries, decErr := decodeLabelOwnerBucket(bucket, data)
		if decErr != nil {
			logger().Warn("fib-kernel: decode AF_MPLS label-owner bucket failed",
				keyBucket, bucket, "error", decErr, "fix", mplsSweepFix, "code", reportCodeFIBSweepIncomplete)
			var msg textbuf.Buffer
			msg.Str("FIB startup sweep could not decode AF_MPLS label-owner bucket ").
				Uint(uint64(bucket)).Str(": ").Str(decErr.Error())
			report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, mplsSweepSubject,
				report.FitMessage(msg.String()),
				mplsSweepFix, map[string]any{keyOperation: "mpls-decode-store", keyBucket: bucket, keyError: decErr.Error()})
			continue
		}
		for inLabel, source := range entries {
			if _, present := listedSet[inLabel]; present {
				saved[inLabel] = source
				continue
			}
			reconcileBuckets[bucket] = struct{}{}
		}
	}
	return saved, reconcileBuckets
}

func (f *fibKernel) reportUnattributedMPLSLocked(unattributed []uint32) {
	shown := min(len(unattributed), maxUnattributedLabelReports)
	for _, label := range unattributed[:shown] {
		fix := mplsRouteDelFix(label)
		var msg textbuf.Buffer
		msg.Str("FIB startup sweep found protocol-250 AF_MPLS in-label ").Uint(uint64(label)).
			Str(" with no saved owner; leaving it untouched until removed manually")
		logger().Warn("fib-kernel: unattributed protocol-250 AF_MPLS in-label left in kernel",
			"in-label", label, "fix", fix, "code", reportCodeFIBSweepIncomplete)
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, mplsUnattributedSubject(label),
			report.FitMessage(msg.String()), fix,
			map[string]any{keyOperation: opMPLSUnattributed, "in-label": label})
	}
	if rest := len(unattributed) - shown; rest > 0 {
		var msg textbuf.Buffer
		msg.Str("FIB startup sweep found ").Int(int64(rest)).
			Str(" additional protocol-250 AF_MPLS in-labels with no saved owner; leaving them untouched")
		logger().Warn("fib-kernel: additional unattributed protocol-250 AF_MPLS in-labels left in kernel",
			"count", rest, "fix", mplsSweepFix, "code", reportCodeFIBSweepIncomplete)
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, mplsUnattributedOverflowSubject,
			report.FitMessage(msg.String()), mplsSweepFix,
			map[string]any{keyOperation: opMPLSUnattributed, "additional": rest})
	}
}

// sweepStaleMPLSLocked deletes every remaining attributed stale AF_MPLS
// in-label via delMPLSSwap, forgets removed entries in the state store in
// Pass 3, and reports failed deletes under doctor-fib-sweep-incomplete with
// the ip -f mpls route del <label> fix. Unattributed in-labels stay untouched.
// Caller MUST hold f.mu.
func (f *fibKernel) sweepStaleMPLSLocked() {
	var attributed []uint32
	for label, st := range f.staleMPLS {
		if st.attributed {
			attributed = append(attributed, label)
		}
	}
	if len(attributed) == 0 {
		return
	}
	slices.Sort(attributed)

	mb := f.asMPLSBackend()
	pass3Buckets := make(map[uint32]struct{})
	failed := 0
	var firstLabel uint32
	var firstErr error

	for _, label := range attributed {
		var err error
		if mb == nil {
			err = errors.New("mpls-fib: no AF_MPLS backend")
		} else {
			err = mb.delMPLSSwap(label)
		}
		if err != nil {
			if errors.Is(err, syscall.EEXIST) {
				// Another kernel protocol took over this label; mplsSwapOwned
				// left the kernel entry untouched, so drop Ze's stale claim.
				logger().Info("fib-kernel: stale AF_MPLS in-label taken over by another kernel protocol; leaving untouched",
					"in-label", label)
				delete(f.staleMPLS, label)
				pass3Buckets[labelOwnerBucket(label)] = struct{}{}
				continue
			}
			failed++
			if firstErr == nil {
				firstLabel, firstErr = label, err
			}
			logger().Warn("fib-kernel: sweep AF_MPLS del failed",
				"in-label", label, "error", err, "fix", mplsRouteDelFix(label), "code", reportCodeFIBSweepIncomplete)
			continue
		}
		delete(f.staleMPLS, label)
		pass3Buckets[labelOwnerBucket(label)] = struct{}{}
	}

	f.flushLabelBucketsLocked(pass3Buckets, false)

	if failed > 0 {
		fix := mplsRouteDelFix(firstLabel)
		var msg textbuf.Buffer
		msg.Str("FIB startup sweep left stale protocol-250 AF_MPLS labels in the kernel: ").
			Int(int64(failed)).Str(" of ").Int(int64(len(attributed))).
			Str(" attributed in-labels could not be deleted, first ").Uint(uint64(firstLabel)).
			Str(": ").Str(firstErr.Error())
		report.RaiseErrorFix(reportSourceFIB, reportCodeFIBSweepIncomplete, mplsSweepSubject,
			report.FitMessage(msg.String()), fix,
			map[string]any{
				keyOperation:    "mpls-sweep",
				"stale":         len(attributed),
				keyFailed:       failed,
				"first-failure": firstLabel,
				keyFirstError:   firstErr.Error(),
			})
	}

	if m := fibMetricsPtr.Load(); m != nil {
		m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
	}
}

// emitPostSweepLabelReplay calls emitLabelReplayRequest once outside f.mu when
// a live add was refused over a leftover attributed in-label before the sweep
// cleared it. Safe for concurrent use.
func (f *fibKernel) emitPostSweepLabelReplay(eb ze.EventBus) {
	if eb == nil {
		return
	}
	f.mu.Lock()
	owed := f.mplsReplayOwed
	f.mplsReplayOwed = false
	stopped := f.stopped.Load()
	f.mu.Unlock()
	if !owed {
		return
	}
	if stopped {
		return
	}
	f.emitLabelReplayRequest(eb)
}

// flushMPLSLocked removes every live AF_MPLS swap/pop entry and every
// attributed stale in-label when flush-on-stop is true, forgets removed
// entries in the state store in Pass 3, and leaves unattributed stale
// in-labels untouched while counting them in the outcome. Caller MUST hold f.mu.
func (f *fibKernel) flushMPLSLocked() mplsFlushOutcome {
	ownedSet := make(map[uint32]struct{}, len(f.mplsSwaps)+len(f.staleMPLS))
	for label := range f.mplsSwaps {
		ownedSet[label] = struct{}{}
	}
	var unattributed []uint32
	for label, st := range f.staleMPLS {
		if st.attributed {
			ownedSet[label] = struct{}{}
			continue
		}
		unattributed = append(unattributed, label)
	}
	slices.Sort(unattributed)

	owned := make([]uint32, 0, len(ownedSet))
	for label := range ownedSet {
		owned = append(owned, label)
	}
	slices.Sort(owned)

	mb := f.asMPLSBackend()
	pass3Buckets := make(map[uint32]struct{})
	outcome := mplsFlushOutcome{
		owned:        len(owned),
		unattributed: unattributed,
	}

	for _, label := range owned {
		var err error
		if mb == nil {
			err = errors.New("mpls-fib: no AF_MPLS backend")
		} else {
			err = mb.delMPLSSwap(label)
		}
		if err != nil {
			if errors.Is(err, syscall.EEXIST) {
				delete(f.mplsSwaps, label)
				delete(f.staleMPLS, label)
				pass3Buckets[labelOwnerBucket(label)] = struct{}{}
				continue
			}
			outcome.failed++
			if outcome.firstErr == nil {
				outcome.firstFailLabel, outcome.firstErr = label, err
			}
			continue
		}
		delete(f.mplsSwaps, label)
		delete(f.staleMPLS, label)
		pass3Buckets[labelOwnerBucket(label)] = struct{}{}
	}

	f.flushLabelBucketsLocked(pass3Buckets, false)

	// Clear in-memory live and attributed stale maps once Pass 3 has persisted
	// surviving entries; unattributed stale entries remain recorded and untouched.
	clear(f.mplsSwaps)
	for label, st := range f.staleMPLS {
		if st.attributed {
			delete(f.staleMPLS, label)
		}
	}

	return outcome
}
