// Design: docs/architecture/rsvpte/mpls-rsvp-te.md -- MPLS forwarding-entry programming
// Related: fibkernel.go -- run() subscribes handleMPLSEntry to (mpls-fib, entry)
// Related: richroute.go -- private push contexts reuse the rich-route IP+label path
//
// fib-kernel is the single owner of kernel forwarding state. It receives MPLS
// label-switching entries from label-distribution sources (RSVP-TE, LDP, OSPF
// SR, BGP EPE) on the (mpls-fib, entry) topic and programs them: private-table
// bypass pushes (TableID != 0) install mark-selected IP routes through
// mplsContextBackend, and swap/pop use AF_MPLS routes keyed by the incoming
// label. Table-0 IP pushes flow through sysrib rather than (mpls-fib, entry).
// The AF_MPLS programming lives in mplsentry_linux.go. Unsupported backends
// reject entries through the synchronous acknowledgment.
// The entry rules it shares with every other label writer come from
// mplsfib.ValidateEntry; it adds only the private-table namespace its packet-mark
// contexts use. fib-kernel draws a targeted replay token on creation, asks the
// label sources for a replay on open and after another FIB writer stops,
// consumes batches tagged with its own token, and leaves batches tagged with
// another writer's token alone, unprogrammed and unacknowledged.
package fibkernel

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"syscall"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// mplsBackend programs AF_MPLS swap/pop entries (in-label keyed). Implemented by
// the kernel backend on Linux; stubbed elsewhere.
type mplsBackend interface {
	// addMPLSSwap installs an AF_MPLS route: packets arriving with inLabel are
	// forwarded to nextHop with outLabels imposed (a single-element stack is a
	// swap; an empty stack is a pop / disposition). When nextHop is invalid on a
	// pop, popTableID selects the target routing table (0 or DefaultTableID uses
	// loopback; 1000..1999 resolves the owning VRF master device). replace is
	// true only when this producer already owns the incoming label.
	addMPLSSwap(inLabel uint32, outLabels []uint32, nextHop netip.Addr, popTableID, pathMTU uint32, replace bool) error
	// delMPLSSwap removes the AF_MPLS route for inLabel.
	delMPLSSwap(inLabel uint32) error
}

// asMPLSBackend returns the mplsBackend if the active backend supports it.
func (f *fibKernel) asMPLSBackend() mplsBackend {
	if mb, ok := f.backend.(mplsBackend); ok {
		return mb
	}
	return nil
}

// mplsCountLocked returns the total MPLS forwarding entries (push + swap/pop)
// for the gauge. Caller holds f.mu.
func (f *fibKernel) mplsCountLocked() int {
	count := len(f.mplsInstalled) + len(f.mplsSwaps)
	if backend, ok := f.backend.(mplsContextBackend); ok {
		count += backend.mplsContextCount()
	}
	return count
}

// handleMPLSEntry programs a batch of MPLS forwarding entries from a label
// distribution source.
func (f *fibKernel) handleMPLSEntry(batch *mplsfibevents.EntryBatch) {
	if batch == nil {
		return
	}
	// A batch tagged with a replay token answers one writer's replay request.
	// fib-kernel consumes batches tagged with its own token (live, broadcast,
	// or its targeted replay) and leaves batches tagged with another writer's
	// token alone: Apply's answer belongs to the writer that asked.
	if !batch.Addresses(f.labelReplayToken) {
		return
	}
	f.mu.Lock()
	var result error
	defer func() {
		f.mu.Unlock()
		if batch.Acknowledge != nil {
			batch.Acknowledge(result)
		}
	}()
	if f.stopped.Load() {
		result = errors.New("mpls-fib: forwarding owner stopped")
		return
	}

	mb := f.asMPLSBackend()

	// Pass 1: persist ownership buckets for fresh AF_MPLS swap/pop adds before
	// writing to the kernel (at most one write per touched bucket).
	plannedAdds, pass1Buckets := f.planMPLSBatchAddsLocked(batch.Entries, mb)
	storeFailed := f.writeLabelBucketsLocked(pass1Buckets, plannedAdds) != nil

	// Pass 2: apply kernel writes in batch order.
	pass3Buckets := make(map[uint32]struct{})
	for i := range batch.Entries {
		e := &batch.Entries[i]
		if err := mplsfibevents.ValidateEntry(e); err != nil {
			// The refusal reaches the label source through the acknowledgement,
			// and its own doctor check (ldp-label-entries, rsvp-te-label-entries,
			// ospf-sr-label-entries, bgp-epe-label-entries) reports the entry.
			logger().Error("fib-kernel: refused an MPLS label entry that fails validation, so the kernel did not apply it; the label source keeps it as not carried out, run `ze show doctor` to see the entry and the cause",
				"action", e.Action, "op", e.Op, "in-label", e.InLabel, "fec", e.FEC, "source", e.Source, "error", err,
				"code", mplsfibevents.CodeDoctorNoWriter)
			if e.Action == mplsfibevents.ActionAdd {
				f.recordMPLSAddErrorLocked()
			}
			result = errors.Join(result, err)
			continue
		}
		// ValidateEntry already refused a swap carrying a table, a pop with a
		// next-hop and a table, and a push at table zero. Private packet-mark
		// push contexts are restricted to the bypass mark namespace; VRF pops
		// require a valid route table (254 or 1000..1999).
		if e.Op == mplsfibevents.OpPush && e.TableID != 0 {
			if e.TableID&mplsContextMask != mplsContextMark {
				result = errors.Join(result, fmt.Errorf("mpls-fib: private table %#x is outside the bypass namespace", e.TableID))
				continue
			}
		}
		if e.Op == mplsfibevents.OpPop && e.TableID != 0 {
			if err := networkinstance.ValidateRouteTable(e.TableID); err != nil {
				result = errors.Join(result, fmt.Errorf("mpls-fib: pop table %d invalid: %w", e.TableID, err))
				continue
			}
		}
		switch e.Action {
		case mplsfibevents.ActionAdd:
			result = errors.Join(result, f.addMPLSEntryLocked(e, mb, plannedAdds, pass3Buckets))
		case mplsfibevents.ActionRemove:
			removed, err := f.delMPLSEntryLocked(e, mb)
			if removed {
				if e.Op == mplsfibevents.OpSwap || e.Op == mplsfibevents.OpPop {
					pass3Buckets[labelOwnerBucket(e.InLabel)] = struct{}{}
				}
			}
			result = errors.Join(result, err)
		case mplsfibevents.ActionRemoveLabelSource:
			result = errors.Join(result, f.delMPLSSourceLocked(e.Source, mb, pass3Buckets))
		case mplsfibevents.ActionUnspecified:
			result = errors.Join(result, fmt.Errorf("mpls-fib: unsupported entry action %d", e.Action))
		default:
			// Entry actions are open inputs from MPLS forwarding producers.
			result = errors.Join(result, fmt.Errorf("mpls-fib: unsupported entry action %d", e.Action))
		}
	}

	// Pass 3: write once each bucket whose recorded ownership changed after
	// Pass 2 (removing refused adds and successful deletes) plus any dirty
	// buckets from an earlier store failure.
	f.flushLabelBucketsLocked(pass3Buckets, storeFailed)
}

// isMPLSSwapOrPop reports whether op programs an AF_MPLS in-label entry.
func isMPLSSwapOrPop(op mplsfibevents.Op) bool {
	return op == mplsfibevents.OpSwap || op == mplsfibevents.OpPop
}

// planMPLSBatchAddsLocked collects the fresh AF_MPLS swap/pop adds that Pass 1
// must save before Pass 2 writes to the kernel. Already-owned entries and
// stale entries are already accounted for (or will be refused without a kernel
// write) and need no Pass 1 overlay. Caller MUST hold f.mu.
func (f *fibKernel) planMPLSBatchAddsLocked(
	entries []mplsfibevents.Entry, mb mplsBackend,
) (map[uint32]uint16, map[uint32]struct{}) {
	if f.labelStore == nil {
		return nil, nil
	}
	if mb == nil {
		return nil, nil
	}
	var planned map[uint32]uint16
	var buckets map[uint32]struct{}
	for i := range entries {
		e := &entries[i]
		if e.Action != mplsfibevents.ActionAdd {
			continue
		}
		if !isMPLSSwapOrPop(e.Op) {
			continue
		}
		if e.Source == 0 {
			continue
		}
		if mplsfibevents.ValidateEntry(e) != nil {
			continue
		}
		if _, owned := f.mplsSwaps[e.InLabel]; owned {
			continue
		}
		if _, stale := f.staleMPLS[e.InLabel]; stale {
			continue
		}
		if _, dup := planned[e.InLabel]; dup {
			continue
		}
		if planned == nil {
			planned = make(map[uint32]uint16)
			buckets = make(map[uint32]struct{})
		}
		planned[e.InLabel] = e.Source
		buckets[labelOwnerBucket(e.InLabel)] = struct{}{}
	}
	return planned, buckets
}

func (f *fibKernel) addMPLSEntryLocked(
	e *mplsfibevents.Entry, mb mplsBackend, plannedAdds map[uint32]uint16, pass3Buckets map[uint32]struct{},
) error {
	switch e.Op {
	case mplsfibevents.OpPush:
		// RFC 3032 Section 2.1: Implicit NULL is a label "which never actually
		// appears in the encapsulation". An empty private-context push stack
		// installs the FEC as a plain IP route in its private table.
		// handleMPLSEntry judged the table and any non-empty stack with
		// mplsfib.ValidateEntry.
		if !e.FEC.IsValid() {
			logger().Warn("fib-kernel: cannot program mpls push (invalid FEC)", "fec", e.FEC, "code", mplsfibevents.CodeDoctorNoWriter)
			return fmt.Errorf("mpls-fib: cannot program push: invalid FEC %s", e.FEC)
		}
		if err := f.addMPLSPushLocked(e); err != nil {
			logger().Error("fib-kernel: mpls push install failed", "fec", e.FEC, "table", e.TableID, "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
			f.recordMPLSAddErrorLocked()
			return err
		}
	case mplsfibevents.OpSwap, mplsfibevents.OpPop:
		// handleMPLSEntry judged the in-label and the stack with
		// mplsfib.ValidateEntry.
		if mb == nil {
			logger().Warn("fib-kernel: cannot program mpls swap/pop (no AF_MPLS backend)", "in-label", e.InLabel, "code", mplsfibevents.CodeDoctorNoWriter)
			return errors.New("mpls-fib: no AF_MPLS backend")
		}
		if err := f.addMPLSSwapOrPopLocked(e, mb, plannedAdds, pass3Buckets); err != nil {
			return err
		}
	case mplsfibevents.OpUnspecified:
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	default:
		// Label operations are open inputs from MPLS forwarding producers.
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	}
	if m := fibMetricsPtr.Load(); m != nil {
		m.mplsInstalls.Inc()
		m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
	}
	return nil
}

func (f *fibKernel) addMPLSSwapOrPopLocked(
	e *mplsfibevents.Entry, mb mplsBackend, plannedAdds map[uint32]uint16, pass3Buckets map[uint32]struct{},
) error {
	if swap, installed := f.mplsSwaps[e.InLabel]; installed {
		if swap.source != e.Source {
			return fmt.Errorf("mpls-fib: in-label %d belongs to source %d, not %d: %w",
				e.InLabel, swap.source, e.Source, syscall.EEXIST)
		}
		if err := mb.addMPLSSwap(e.InLabel, e.OutLabels, e.NextHop, e.TableID, e.PathMTU, true); err != nil {
			logger().Error("fib-kernel: mpls swap/pop install failed", "in-label", e.InLabel, "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
			f.recordMPLSAddErrorLocked()
			return err
		}
		f.recordMPLSSwapLocked(e)
		return nil
	}

	if staleEntry, isStale := f.staleMPLS[e.InLabel]; isStale {
		if !staleEntry.attributed {
			return fmt.Errorf("mpls-fib: in-label %d was left in the kernel with no saved owner (see %s report): %w",
				e.InLabel, reportCodeFIBSweepIncomplete, syscall.EEXIST)
		}
		if staleEntry.source != e.Source {
			f.mplsReplayOwed = true
			return fmt.Errorf("mpls-fib: in-label %d belongs to previous-run source %d, not %d: %w",
				e.InLabel, staleEntry.source, e.Source, syscall.EEXIST)
		}
		if err := mb.addMPLSSwap(e.InLabel, e.OutLabels, e.NextHop, e.TableID, e.PathMTU, true); err != nil {
			logger().Error("fib-kernel: mpls swap/pop reclaim failed", "in-label", e.InLabel, "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
			f.recordMPLSAddErrorLocked()
			return err
		}
		delete(f.staleMPLS, e.InLabel)
		f.recordMPLSSwapLocked(e)
		return nil
	}

	if err := mb.addMPLSSwap(e.InLabel, e.OutLabels, e.NextHop, e.TableID, e.PathMTU, false); err != nil {
		if _, planned := plannedAdds[e.InLabel]; planned {
			pass3Buckets[labelOwnerBucket(e.InLabel)] = struct{}{}
		}
		logger().Error("fib-kernel: mpls swap/pop install failed", "in-label", e.InLabel, "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
		f.recordMPLSAddErrorLocked()
		return err
	}
	f.recordMPLSSwapLocked(e)
	if e.Source != 0 {
		plannedSource, planned := plannedAdds[e.InLabel]
		if !planned || plannedSource != e.Source {
			pass3Buckets[labelOwnerBucket(e.InLabel)] = struct{}{}
		}
	}
	return nil
}

func (f *fibKernel) delMPLSEntryLocked(e *mplsfibevents.Entry, mb mplsBackend) (bool, error) {
	removed := false
	switch e.Op {
	case mplsfibevents.OpPush:
		if e.TableID == 0 {
			return false, errTableZeroPushRefused
		}
		backend, ok := f.backend.(mplsContextBackend)
		if !ok {
			return false, errors.New("mpls-fib: backend cannot remove private push contexts")
		}
		if !e.FEC.IsValid() {
			return false, errors.New("mpls-fib: cannot remove push without valid FEC")
		}
		if err := backend.delMPLSContext(e.FEC.Masked(), e.TableID); err != nil {
			return false, err
		}
		removed = true
	case mplsfibevents.OpSwap, mplsfibevents.OpPop:
		if swap, installed := f.mplsSwaps[e.InLabel]; installed {
			if swap.source != e.Source {
				return false, fmt.Errorf("mpls-fib: in-label %d belongs to source %d, not %d: %w",
					e.InLabel, swap.source, e.Source, syscall.EEXIST)
			}
			if mb == nil {
				return false, errors.New("mpls-fib: cannot remove label without AF_MPLS backend")
			}
			if err := mb.delMPLSSwap(e.InLabel); err != nil {
				logger().Warn("fib-kernel: mpls swap/pop remove failed", "in-label", e.InLabel, "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
				return false, err
			}
			delete(f.mplsSwaps, e.InLabel)
			removed = true
			break
		}
		staleEntry, isStale := f.staleMPLS[e.InLabel]
		if !isStale {
			break
		}
		if !staleEntry.attributed {
			return false, fmt.Errorf("mpls-fib: in-label %d was left in the kernel with no saved owner (see %s report): %w",
				e.InLabel, reportCodeFIBSweepIncomplete, syscall.EEXIST)
		}
		if staleEntry.source != e.Source {
			return false, fmt.Errorf("mpls-fib: in-label %d belongs to previous-run source %d, not %d: %w",
				e.InLabel, staleEntry.source, e.Source, syscall.EEXIST)
		}
		if mb == nil {
			return false, errors.New("mpls-fib: cannot remove label without AF_MPLS backend")
		}
		if err := mb.delMPLSSwap(e.InLabel); err != nil {
			logger().Warn("fib-kernel: mpls swap/pop remove failed", "in-label", e.InLabel, "error", err, "code", mplsfibevents.CodeDoctorNoWriter)
			return false, err
		}
		delete(f.staleMPLS, e.InLabel)
		removed = true
	case mplsfibevents.OpUnspecified:
		return false, fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	default:
		// Label operations are open inputs from MPLS forwarding producers.
		return false, fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	}
	if m := fibMetricsPtr.Load(); m != nil {
		m.mplsRoutesInstalled.Set(float64(f.mplsCountLocked()))
	}
	return removed, nil
}

// delMPLSSourceLocked uses the retained owner map and attributed stale record,
// not the producer's current local view: a replacement producer may have no
// record of failed withdrawals. Successful removals release their claims; each
// failed one remains for retry.
func (f *fibKernel) delMPLSSourceLocked(source uint16, mb mplsBackend, changedBuckets map[uint32]struct{}) error {
	var labels []uint32
	for label := range f.mplsSwaps {
		if f.mplsSwaps[label].source == source {
			labels = append(labels, label)
		}
	}
	for label, st := range f.staleMPLS {
		if st.attributed && st.source == source {
			labels = append(labels, label)
		}
	}
	slices.Sort(labels)

	var result error
	for _, label := range labels {
		entry := mplsfibevents.Entry{Op: mplsfibevents.OpPop, InLabel: label, Source: source}
		removed, err := f.delMPLSEntryLocked(&entry, mb)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("remove MPLS source %d label %d: %w", source, label, err))
			continue
		}
		if removed {
			changedBuckets[labelOwnerBucket(label)] = struct{}{}
		}
	}
	return result
}

// recordMPLSAddErrorLocked bumps the backend-error counter for a failed MPLS
// installation. Deletion failures propagate to the producer and retain ownership.
func (f *fibKernel) recordMPLSAddErrorLocked() {
	if m := fibMetricsPtr.Load(); m != nil {
		m.errors.With("add").Inc()
	}
}
