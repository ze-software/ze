// Design: docs/research/vpp-deployment-reference.md -- VPP link hold release, parent ordering, and deny-ACL hooks
// Related: link_hold.go -- LinkHold state machine and per-process lease tracking
// Related: startup_feature.go -- StartupLinkHold declarations on startup features

package vpp

import (
	"context"
	"errors"
	"maps"
	"slices"

	"go.fd.io/govpp/core"
)

var (
	errLinkHoldNoRaiser        = errors.New("vpp: no link raiser registered for waiting link owner")
	errLinkHoldOutcomeUnset    = errors.New("vpp: link raiser returned unspecified outcome")
	errLinkHoldUnexpectedState = errors.New("vpp: link raiser returned unknown outcome")
)

// ReleaseWaiting raises waiting links eligible to go admin up over conn. When
// onlyMarked is true, only filtered links outside open commits are eligible;
// when onlyMarked is false (hold turned off), every waiting link outside open
// commits is eligible. Parents are always attempted before VLAN sub-interfaces,
// and every deny-ACL removal, RaiseFunc, and terminal-down callback runs
// outside h.mu. Safe for concurrent use.
func (h *LinkHold) ReleaseWaiting(conn *Connector, onlyMarked bool) ReleaseReport {
	h.mu.Lock()
	processSeq := h.processSeq
	candidates := make([]WaitingLink, 0, len(h.waiting))
	stillWaiting := make(map[uint32]bool, len(h.waiting))
	for idx, link := range h.waiting {
		stillWaiting[idx] = true
		if h.openCommitLinks[idx] {
			continue
		}
		if onlyMarked && !h.filtered[idx] {
			continue
		}
		candidates = append(candidates, link)
	}
	raisers := maps.Clone(h.raisers)
	hooksFn := h.startupHooks
	h.mu.Unlock()

	if len(candidates) == 0 {
		return ReleaseReport{}
	}

	sortReleaseCandidates(candidates)

	var hooks []StartupLinkHold
	if hooksFn != nil {
		hooks = hooksFn()
	}

	var report ReleaseReport
	failedOutcome := make(map[uint32]RaiseOutcome)
	var newlyTerminal []WaitingLink

	for _, link := range candidates {
		if link.HasParent {
			parentOutcome, parentFailed := failedOutcome[link.ParentSwIfIndex]
			if parentFailed {
				if parentOutcome == RaiseRefused {
					if marked, ok := h.markTerminalDownIfWaiting(processSeq, link.SwIfIndex); ok {
						newlyTerminal = append(newlyTerminal, marked)
					}
				}
				continue
			}
			if stillWaiting[link.ParentSwIfIndex] {
				continue
			}
		}

		if !h.isStillWaiting(processSeq, link.SwIfIndex) {
			continue
		}

		res := raiseOneWaitingLink(conn, link, raisers, hooks)
		terminalLink, raised, failed := h.recordRaiseResult(processSeq, link, res)
		if raised {
			delete(stillWaiting, link.SwIfIndex)
			report.Raised = append(report.Raised, link)
		}
		if failed {
			failedOutcome[link.SwIfIndex] = normalizedFailureOutcome(res.Outcome)
			report.Failures = append(report.Failures, LinkReleaseFailure{Link: link, Result: res})
		}
		if terminalLink != nil {
			newlyTerminal = append(newlyTerminal, *terminalLink)
		}
	}

	h.notifyTerminalDown(newlyTerminal)
	return report
}

func sortReleaseCandidates(candidates []WaitingLink) {
	slices.SortFunc(candidates, func(a, b WaitingLink) int {
		if a.HasParent != b.HasParent {
			if !a.HasParent {
				return -1
			}
			return 1
		}
		if a.SwIfIndex < b.SwIfIndex {
			return -1
		}
		if a.SwIfIndex > b.SwIfIndex {
			return 1
		}
		return 0
	})
}

func raiseOneWaitingLink(conn *Connector, link WaitingLink, raisers map[LinkOwner]RaiseFunc, hooks []StartupLinkHold) RaiseResult {
	if link.NeedsDenyACL && conn != nil {
		for _, hook := range hooks {
			if err := hook.RemoveDenyACL(conn, link.SwIfIndex); err != nil {
				return RaiseResult{Outcome: classifyDenyACLError(err), Err: err}
			}
		}
	}
	raiseFn, ok := raisers[link.Owner]
	if !ok {
		return RaiseResult{Outcome: RaiseRefused, Err: errLinkHoldNoRaiser}
	}
	res := raiseFn(conn, link)
	switch res.Outcome {
	case RaiseUp, RaiseRefused, RaiseNoAnswer, RaiseNotConnected:
		return res
	case RaiseUnspecified:
		err := res.Err
		if err == nil {
			err = errLinkHoldOutcomeUnset
		}
		return RaiseResult{Outcome: RaiseRefused, Err: err}
	default:
		// Open fallback: registered owners outside this package supply RaiseResult.
		err := res.Err
		if err == nil {
			err = errLinkHoldUnexpectedState
		}
		return RaiseResult{Outcome: RaiseRefused, Err: err}
	}
}

func classifyDenyACLError(err error) RaiseOutcome {
	if errors.Is(err, core.ErrReplyTimeout) {
		return RaiseNoAnswer
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return RaiseNoAnswer
	}
	if errors.Is(err, core.ErrNotConnected) {
		return RaiseNotConnected
	}
	if errors.Is(err, errVppNotConnected) {
		return RaiseNotConnected
	}
	if errors.Is(err, errVppGenerationChanged) {
		return RaiseNotConnected
	}
	return RaiseRefused
}

func normalizedFailureOutcome(outcome RaiseOutcome) RaiseOutcome {
	switch outcome {
	case RaiseNoAnswer, RaiseNotConnected:
		return outcome
	case RaiseUnspecified, RaiseUp, RaiseRefused:
		return RaiseRefused
	default:
		// Open fallback for external RaiseResult values.
		return RaiseRefused
	}
}

func (h *LinkHold) isStillWaiting(processSeq uint64, swIfIndex uint32) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.processSeq != processSeq {
		return false
	}
	_, waiting := h.waiting[swIfIndex]
	return waiting
}

func (h *LinkHold) markTerminalDownIfWaiting(processSeq uint64, swIfIndex uint32) (WaitingLink, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.processSeq != processSeq {
		return WaitingLink{}, false
	}
	link, waiting := h.waiting[swIfIndex]
	if !waiting {
		return WaitingLink{}, false
	}
	if h.terminalDown[swIfIndex] {
		return WaitingLink{}, false
	}
	h.terminalDown[swIfIndex] = true
	return link, true
}

func (h *LinkHold) recordRaiseResult(processSeq uint64, link WaitingLink, res RaiseResult) (terminal *WaitingLink, raised, failed bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.processSeq != processSeq {
		return nil, false, false
	}
	if _, waiting := h.waiting[link.SwIfIndex]; !waiting {
		return nil, false, false
	}
	switch res.Outcome {
	case RaiseUp:
		delete(h.waiting, link.SwIfIndex)
		delete(h.terminalDown, link.SwIfIndex)
		h.raised[link.SwIfIndex] = true
		return nil, true, false
	case RaiseNoAnswer, RaiseNotConnected:
		return nil, false, true
	case RaiseUnspecified, RaiseRefused:
		if !h.terminalDown[link.SwIfIndex] {
			h.terminalDown[link.SwIfIndex] = true
			copied := link
			return &copied, false, true
		}
		return nil, false, true
	default:
		// Open fallback for external RaiseResult values.
		if !h.terminalDown[link.SwIfIndex] {
			h.terminalDown[link.SwIfIndex] = true
			copied := link
			return &copied, false, true
		}
		return nil, false, true
	}
}

// RegisterTerminalDownListener registers a callback invoked outside h.mu once
// per waiting link when Ze has no further try to raise it (rules refused or
// raise refused). Callers MUST invoke the returned unsubscribe function when
// stopping. Safe for concurrent use.
func (h *LinkHold) RegisterTerminalDownListener(fn func(WaitingLink)) (unsubscribe func()) {
	if fn == nil {
		panic("BUG: vpp: RegisterTerminalDownListener called with nil listener")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.downNextID++
	id := h.downNextID
	h.downSubs[id] = fn
	return func() {
		h.mu.Lock()
		delete(h.downSubs, id)
		h.mu.Unlock()
	}
}

// NotifyRulesRefused marks every non-open-commit waiting link that is not yet
// terminal-down as terminal-down and notifies registered listeners outside
// h.mu. Safe for concurrent use.
func (h *LinkHold) NotifyRulesRefused() {
	h.mu.Lock()
	var newlyTerminal []WaitingLink
	for idx, link := range h.waiting {
		if h.openCommitLinks[idx] {
			continue
		}
		if h.terminalDown[idx] {
			continue
		}
		h.terminalDown[idx] = true
		newlyTerminal = append(newlyTerminal, link)
	}
	h.mu.Unlock()
	if len(newlyTerminal) == 0 {
		return
	}
	slices.SortFunc(newlyTerminal, func(a, b WaitingLink) int {
		if a.SwIfIndex < b.SwIfIndex {
			return -1
		}
		if a.SwIfIndex > b.SwIfIndex {
			return 1
		}
		return 0
	})
	h.notifyTerminalDown(newlyTerminal)
}

func (h *LinkHold) notifyTerminalDown(links []WaitingLink) {
	if len(links) == 0 {
		return
	}
	h.mu.Lock()
	if len(h.downSubs) == 0 {
		h.mu.Unlock()
		return
	}
	ids := make([]uint64, 0, len(h.downSubs))
	for id := range h.downSubs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	listeners := make([]func(WaitingLink), 0, len(ids))
	for _, id := range ids {
		listeners = append(listeners, h.downSubs[id])
	}
	h.mu.Unlock()

	for _, link := range links {
		for _, fn := range listeners {
			fn(link)
		}
	}
}

// BindDenyACL runs every registered StartupLinkHold.BindDenyACL callback for
// swIfIndex on conn, stopping at the first error. Safe for concurrent use.
func (h *LinkHold) BindDenyACL(conn *Connector, swIfIndex uint32) error {
	hooks, err := h.hooks()
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if err := hook.BindDenyACL(conn, swIfIndex); err != nil {
			return err
		}
	}
	return nil
}

// RemoveDenyACL runs every registered StartupLinkHold.RemoveDenyACL callback
// for swIfIndex on conn, stopping at the first error. Safe for concurrent use.
func (h *LinkHold) RemoveDenyACL(conn *Connector, swIfIndex uint32) error {
	hooks, err := h.hooks()
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if err := hook.RemoveDenyACL(conn, swIfIndex); err != nil {
			return err
		}
	}
	return nil
}

// SweepDenyACLs runs every registered StartupLinkHold.SweepDenyACLs callback on
// conn, keeping deny ACLs only for waiting interfaces in keepWaiting. Safe for
// concurrent use.
func (h *LinkHold) SweepDenyACLs(conn *Connector, keepWaiting map[uint32]bool) error {
	hooks, err := h.hooks()
	if err != nil {
		return err
	}
	for _, hook := range hooks {
		if err := hook.SweepDenyACLs(conn, keepWaiting); err != nil {
			return err
		}
	}
	return nil
}

func (h *LinkHold) hooks() ([]StartupLinkHold, error) {
	h.mu.Lock()
	fn := h.startupHooks
	h.mu.Unlock()
	if fn == nil {
		return nil, errors.New("vpp: uninitialized LinkHold has no startup-feature hooks")
	}
	return fn(), nil
}
