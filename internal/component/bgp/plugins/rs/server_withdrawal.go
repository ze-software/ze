// Design: docs/architecture/core-design.md — withdrawal tracking for route server
// Overview: server.go — route server plugin orchestration
// Related: server_forward.go — forward target selection and batching

package rs

import (
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
)

// processForward handles a forwarding work item in a worker goroutine.
// Reads source peer and payload directly from the work item (no sync.Map lookup).
//
// Extract-then-forward design (buffer lifetime safety):
//  1. Extract families and compact NLRI records BEFORE forwarding (wire buffer
//     may be freed by cache eviction after ForwardCached).
//  2. Forward the UPDATE via batchForwardUpdate.
//  3. Update the withdrawal map AFTER forwarding using the pre-extracted records,
//     keeping per-prefix string-keyed map maintenance off the forward critical path.
func (rs *routeServer) processForward(key workerKey, item workItem) {
	if item.barrier != nil {
		rs.flushWorkerBatch(key)
		rs.releaseParkedValidations(key)
		close(item.barrier)
		return
	}
	if item.validation.Prefix.IsValid() || item.validation.NLRI != "" {
		rs.processValidation(key, item.validation)
		return
	}
	// Deferred first, so it runs last: a FlowSpec relay parked for this UPDATE
	// leaves after the UPDATE is batched (parkValidation).
	defer rs.finishSourceUpdate(key)
	defer rs.markProcessed(key, item.msgID)
	// Guard: release cache entry on any early return or panic.
	// forwardUpdate handles the entry when reached (forward or release),
	// so the flag prevents double-release on the normal path.
	forwarded := false
	defer func() {
		if !forwarded {
			rs.releaseCache(item.msgID)
		}
	}()

	rs.mu.RLock()
	nonClient := rs.peers[key].nonRSClient()
	rs.mu.RUnlock()
	if nonClient {
		return
	}

	// Extract families for forward target selection.
	// Structured path (DirectBridge): read directly from wire, no text parsing.
	// Text path (fork-mode): parse from text payload.
	var families map[family.Family]bool
	if item.msg != nil {
		families = extractWireFamilies(item.msg)
	} else {
		families = parseTextUpdateFamilies(item.textPayload)
	}
	if len(families) == 0 {
		return
	}

	// Extract compact NLRI records BEFORE forwarding. For wire UPDATEs, uses
	// netip.PrefixFrom (zero string allocation per prefix). String keys are
	// deferred to the withdrawal map update after forwarding.
	var wireRecords *nlriRecords
	var recordsErr error
	var hasWithdraw bool
	if item.msg != nil {
		hasWithdraw = wireHasWithdrawal(item.msg)
		wireRecords, recordsErr = extractWireNLRIRecords(item.msg)
		if wireRecords != nil {
			if wireRecords.msgID == 0 {
				wireRecords.msgID = item.msgID
			}
		}
	} else {
		hasWithdraw = textHasWithdrawal(item.textPayload)
	}

	// Both transports carry the same owned delivery receipt. The reactor
	// already served the decided targets; this rail carries only handed-back
	// and later-established targets under the ordinary peer-up replay cut.
	// The withdrawal map is still updated for peer-down correctness.
	forwarded = true
	if item.reactorForwarded {
		rs.batchForwardUpdateSkipped(key, item.msgID, families, item.fastPathSkipped)
	} else {
		rs.forwardUpdate(key, item.sourcePeer, updateFacts{msgID: item.msgID, taken: item.taken,
			families: families, withdraws: hasWithdraw, endOfRIB: wireIsEndOfRIB(item.msg)})
	}

	// Update withdrawal map AFTER forwarding using pre-extracted data.
	// String keys are produced here, off the forward critical path.
	// A wire UPDATE whose records could not be read has no text to fall back
	// on: the inventory misses its routes, so the refusal is logged with the
	// message it lost, and the text path is never run over an empty payload.
	if recordsErr != nil {
		rs.reportWithdrawalUntracked(item.sourcePeer, family.Family{}, recordsErr.Error(), item.msgID)
		return
	}
	if wireRecords != nil {
		for _, sf := range wireRecords.splitFailures {
			rs.recordNLRISplitFailure(key, sf.fam, sf.reason)
		}
		if len(wireRecords.withdrawalFailures) > 0 {
			first := wireRecords.withdrawalFailures[0]
			rs.reportWithdrawalUntracked(item.sourcePeer, first.fam, first.reason, item.msgID)
		}
	}
	var textOps map[string][]FamilyOperation
	var textAnnouncement withdrawalEntry
	if wireRecords == nil {
		textAnnouncement = withdrawalEntry{msgID: item.msgID, noLLGR: textNoLLGR(item.textPayload),
			sourcePolicyEpoch: item.sourcePolicyEpoch, sourceReceipt: item.sourceReceipt,
			owner: item.sourceOwner, connectionID: key.connectionID}
		textOps = parseTextNLRIOps(item.textPayload)
	}
	rs.withdrawalMu.Lock()
	if wireRecords != nil {
		rs.applyNLRIRecords(item.sourcePeer, wireRecords)
	} else {
		rs.updateWithdrawalMapText(item.sourcePeer, textOps, textAnnouncement)
	}
	// Current source progress is recorded only after every parsed route mutation,
	// including withdrawals. Another source's larger MessageID proves nothing.
	rs.mu.RLock()
	if actor := rs.peers[key]; actor != nil {
		actor.inventoryRevision++
		if item.msgID >= actor.processedMsgID {
			actor.processedMsgID = item.msgID
			actor.processedReceipt = item.sourceReceipt
			actor.processedPolicyEpoch = item.sourcePolicyEpoch
		}
	}
	rs.mu.RUnlock()
	rs.withdrawalMu.Unlock()

	returnNLRIRecords(wireRecords)
}

// wireIsEndOfRIB reports whether msg is an End-of-RIB marker. The text encoding
// needs no such question, so msg is nil for it: a marker is written there with
// no family, and processForward returns before it forwards anything.
func wireIsEndOfRIB(msg *bgptypes.RawMessage) bool {
	if msg == nil {
		return false
	}
	if msg.WireUpdate == nil {
		return false
	}
	_, marker := msg.WireUpdate.IsEOR()
	return marker
}

// wireHasWithdrawal reports whether msg carries classic Withdrawn Routes or
// MP_UNREACH_NLRI. O(1), zero allocation on the wire path.
func wireHasWithdrawal(msg *bgptypes.RawMessage) bool {
	if msg == nil {
		return false
	}
	wu := msg.WireUpdate
	if wu == nil {
		return false
	}
	if mp, err := wu.MPUnreach(); err == nil && mp != nil {
		return true
	}
	if wd, err := wu.Withdrawn(); err == nil && len(wd) > 0 {
		return true
	}
	return false
}

// textHasWithdrawal reports whether a text-encoded UPDATE payload contains any
// withdrawal (del) operation.
func textHasWithdrawal(payload string) bool {
	ops := parseTextNLRIOps(payload)
	for _, familyOps := range ops {
		for _, op := range familyOps {
			if op.Action == actionDel {
				return true
			}
		}
	}
	return false
}

// extractWireFamilies extracts address families from a raw UPDATE message.
// Uses MPReachWire.Family() and MPUnreachWire.Family() (3-byte reads each),
// and checks for IPv4 body NLRIs. No NLRI parsing needed.
func extractWireFamilies(msg *bgptypes.RawMessage) map[family.Family]bool {
	families := make(map[family.Family]bool, 2)
	wu := msg.WireUpdate
	if wu == nil {
		return families
	}

	if mp, err := wu.MPReach(); err == nil && mp != nil {
		families[mp.Family()] = true
	}
	if mp, err := wu.MPUnreach(); err == nil && mp != nil {
		families[mp.Family()] = true
	}
	// Check IPv4 body NLRIs (only present for IPv4 unicast).
	if body, err := wu.NLRI(); err == nil && len(body) > 0 {
		families[family.IPv4Unicast] = true
	}
	if wd, err := wu.Withdrawn(); err == nil && len(wd) > 0 {
		families[family.IPv4Unicast] = true
	}

	return families
}

// isUnicast returns true for IPv4/IPv6 unicast families where NLRIIterator
// prefix bytes can be converted to netip.Prefix directly (zero-alloc path).
func isUnicast(f family.Family) bool {
	return f == (family.IPv4Unicast) || f == (family.IPv6Unicast)
}

// updateWithdrawalMapText updates the withdrawal store from text-parsed NLRI operations.
// RFC 4271 Section 4.3 applies withdrawals before announcements so a prefix named
// in both sections stays announced. Caller must hold rs.withdrawalMu.
func (rs *routeServer) updateWithdrawalMapText(sourcePeer string, ops map[string][]FamilyOperation, announcement withdrawalEntry) {
	var cache rsMetaCache
	for _, action := range [2]string{actionDel, actionAdd} {
		for famName, operations := range ops {
			fam, known := family.LookupFamily(famName)
			if !known {
				continue
			}
			for _, operation := range operations {
				if operation.Action != action {
					continue
				}
				for _, value := range operation.NLRIs {
					text, ok := value.(string)
					if !ok {
						continue
					}
					native, entry, err := textInventoryEntry(fam, text, operation.PathID, operation.AddPath, action == actionDel, announcement)
					if err != nil {
						rs.warnLifecycle("original text NLRI inventory refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
						continue
					}
					if action == actionAdd {
						rs.setWithdrawalCachedLocked(sourcePeer, native, entry, &cache)
					} else if old, exists := rs.withdrawals.Get(sourcePeer, native); exists {
						if old.connectionID == announcement.connectionID {
							rs.deleteWithdrawalLocked(sourcePeer, native)
						}
					}
				}
			}
		}
	}
}
