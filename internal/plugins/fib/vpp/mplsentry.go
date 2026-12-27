// Design: docs/architecture/mpls/mpls-kernel.md -- label-switching entries on the VPP data plane
// Related: mpls.go -- the GoVPP label routes and MPLS table 0
// Related: register.go -- the plugin-lifetime (mpls-fib, entry) subscription
//
// fib-vpp is the label writer of the vpp data plane, as fib-kernel is of the
// kernel one. It consumes (mpls-fib, entry) with the same validation and the
// same per-source ownership of incoming labels, and acknowledges every batch it
// consumes, so a producer never advertises a label VPP does not forward.
package fibvpp

import (
	"errors"
	"fmt"
	"net/netip"
	"syscall"

	"github.com/ze-software/ze/internal/core/mplsfib"
)

// handleMPLSEntry programs one batch of label entries and acknowledges it. A
// batch answering another writer's replay request is neither programmed nor
// acknowledged. Caller holds the plugin lifecycle lock.
func (f *fibVPP) handleMPLSEntry(batch *mplsfib.EntryBatch) {
	if batch == nil {
		return
	}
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
	if f.retired {
		result = errors.New("mpls-fib: the fib-vpp writer was replaced; retry once VPP reconnects")
		return
	}
	if f.mplsBackend == nil {
		result = errors.New("mpls-fib: fib-vpp holds no MPLS backend")
		return
	}
	for i := range batch.Entries {
		err := f.applyLabelEntryLocked(&batch.Entries[i])
		result = errors.Join(result, err)
		if errors.Is(err, errConnectionLost) {
			// The producer learns from the result that its batch failed, and
			// the writer that opens on the next connection asks for a replay.
			if rest := len(batch.Entries) - i - 1; rest > 0 {
				result = errors.Join(result, fmt.Errorf("mpls-fib: %d more label entries were not sent: %w",
					rest, errConnectionLost))
			}
			return
		}
	}
}

// applyLabelEntryLocked judges and programs one entry. Caller holds f.mu.
func (f *fibVPP) applyLabelEntryLocked(e *mplsfib.Entry) error {
	if err := mplsfib.ValidateEntry(e); err != nil {
		return err
	}
	// ValidateEntry already refused table-0 OpPush, so any OpPush reaching here
	// selects a nonzero private table.
	if e.Op == mplsfib.OpPush {
		return fmt.Errorf("mpls-fib: push for %s selects private table %#x, an RSVP-TE facility-backup "+
			"context chosen by packet mark, and VPP has no packet-mark forwarding context", e.FEC, e.TableID)
	}
	switch e.Action {
	case mplsfib.ActionAdd:
		return f.addLabelEntryLocked(e)
	case mplsfib.ActionRemove:
		return f.delLabelEntryLocked(e)
	case mplsfib.ActionRemoveLabelSource:
		return f.delLabelSourceLocked(e.Source)
	case mplsfib.ActionUnspecified:
		return fmt.Errorf("mpls-fib: unsupported entry action %d", e.Action)
	default:
		// Entry actions are open inputs from MPLS forwarding producers.
		return fmt.Errorf("mpls-fib: unsupported entry action %d", e.Action)
	}
}

func (f *fibVPP) addLabelEntryLocked(e *mplsfib.Entry) error {
	switch e.Op {
	case mplsfib.OpPush:
		return fmt.Errorf("mpls-fib: fib-vpp refuses push for %s (table %#x)", e.FEC, e.TableID)
	case mplsfib.OpSwap, mplsfib.OpPop:
		owner, installed := f.labelOwners[e.InLabel]
		if installed && owner != e.Source {
			return fmt.Errorf("mpls-fib: in-label %d belongs to source %d, not %d: %w",
				e.InLabel, owner, e.Source, syscall.EEXIST)
		}
		var ipTableID uint32
		var hasIPTable bool
		if e.TableID != 0 {
			if e.Op != mplsfib.OpPop {
				return fmt.Errorf("mpls-fib: swap for in-label %d requires table zero, got %d",
					e.InLabel, e.TableID)
			}
			mapped, err := vppTableOf(e.TableID, f.srv6TableID)
			if err != nil {
				return err
			}
			ipTableID = mapped
			hasIPTable = true
		}
		if err := f.ensureMPLSTableLocked(); err != nil {
			return err
		}
		f.warnPathMTULocked(e.PathMTU, e.InLabel, e.FEC)
		route := labelRoute{
			inLabel:    e.InLabel,
			outLabels:  e.OutLabels,
			nextHop:    e.NextHop,
			fec:        e.FEC,
			ipTableID:  ipTableID,
			hasIPTable: hasIPTable,
		}
		// RFC 3032 Section 2.1
		if err := f.mplsBackend.addLabelRoutes(route); err != nil {
			logger().Error("fib-vpp: mpls swap/pop install failed", "in-label", e.InLabel, "error", err,
				"code", mplsfib.CodeDoctorNoWriter)
			return err
		}
		f.labelOwners[e.InLabel] = e.Source
		f.reclaimStaleLabelLocked(e.InLabel)
	case mplsfib.OpUnspecified:
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	default:
		// Label operations are open inputs from MPLS forwarding producers.
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	}
	f.countLabelInstallLocked()
	return nil
}

func (f *fibVPP) delLabelEntryLocked(e *mplsfib.Entry) error {
	switch e.Op {
	case mplsfib.OpPush:
		return fmt.Errorf("mpls-fib: fib-vpp refuses push for %s (table %#x)", e.FEC, e.TableID)
	case mplsfib.OpSwap, mplsfib.OpPop:
		owner, installed := f.labelOwners[e.InLabel]
		if !installed {
			return nil
		}
		if owner != e.Source {
			return fmt.Errorf("mpls-fib: in-label %d belongs to source %d, not %d: %w",
				e.InLabel, owner, e.Source, syscall.EEXIST)
		}
		if err := f.mplsBackend.delLabelRoutes(e.InLabel); err != nil {
			logger().Warn("fib-vpp: mpls swap/pop remove failed", "in-label", e.InLabel, "error", err,
				"code", mplsfib.CodeDoctorNoWriter)
			return err
		}
		delete(f.labelOwners, e.InLabel)
		return nil
	case mplsfib.OpUnspecified:
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	default:
		// Label operations are open inputs from MPLS forwarding producers.
		return fmt.Errorf("mpls-fib: unsupported label operation %d", e.Op)
	}
}

// delLabelSourceLocked retires every label source owns, from the retained
// owner map rather than the producer's view. A failed deletion stays owned
// for the next call. It ends when the connection to VPP is gone.
func (f *fibVPP) delLabelSourceLocked(source uint16) error {
	var result error
	for label, owner := range f.labelOwners {
		if owner != source {
			continue
		}
		entry := mplsfib.Entry{Op: mplsfib.OpPop, InLabel: label, Source: source}
		if err := f.delLabelEntryLocked(&entry); err != nil {
			result = errors.Join(result, fmt.Errorf("remove MPLS source %d label %d: %w", source, label, err))
			if errors.Is(err, errConnectionLost) {
				return result
			}
		}
	}
	return result
}

// ensureMPLSTableLocked creates MPLS table 0 once per writer, which is one
// connection: VPP refuses a label route until the table exists
// (fib_api_table_id_decode answers VNET_API_ERROR_NO_SUCH_FIB).
func (f *fibVPP) ensureMPLSTableLocked() error {
	if f.labelTableReady {
		return nil
	}
	if err := f.mplsBackend.createMPLSTable(); err != nil {
		return err
	}
	f.labelTableReady = true
	return nil
}

// warnPathMTULocked logs once per writer that VPP has no per-route MTU, so a
// label entry's or labeled ingress route's path MTU is not installed: labeled
// frames are bounded by the interface MTU alone, as on a kernel without the
// MPLS MTU patch. Shared across (mpls-fib, entry) and (system-rib,
// best-change). Caller holds f.mu.
func (f *fibVPP) warnPathMTULocked(pathMTU, inLabel uint32, fec netip.Prefix) {
	if pathMTU == 0 {
		return
	}
	if f.pathMTUWarned {
		return
	}
	f.pathMTUWarned = true
	logger().Warn("fib-vpp: VPP has no per-route MTU, so label entries and labeled ingress routes are "+
		"installed without their path MTU and labeled frames are bounded by the interface MTU alone; set "+
		"the MTU of each MPLS interface to the smallest path MTU the LSPs need",
		"in-label", inLabel, "fec", fec, "path-mtu", pathMTU, "code", codePathMTUUnenforced)
}

func (f *fibVPP) countLabelInstallLocked() {
	if m := fibVPPMetricsPtr.Load(); m != nil {
		m.routeInstalls.Inc()
	}
}

// flushLabelRoutesLocked removes every label route this writer installed.
// Caller holds f.mu.
func (f *fibVPP) flushLabelRoutesLocked() {
	if f.mplsBackend == nil {
		return
	}
	for label := range f.labelOwners {
		if err := f.mplsBackend.delLabelRoutes(label); err != nil {
			logger().Warn("fib-vpp: flush MPLS label failed; the next start removes it", "in-label", label,
				"error", err, "code", codeStaleLabel)
			continue
		}
		delete(f.labelOwners, label)
	}
}
