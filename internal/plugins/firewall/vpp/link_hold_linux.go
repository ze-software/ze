// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Links wait for their ACLs
// Related: backend_linux.go -- Apply and reconcileWithOps capture lastBoundIndexes
// Related: deny_acl_linux.go -- waiting-tunnel deny-ACL callbacks and aclMu

//go:build linux

package firewallvpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"

	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	linkHoldReportSource   = "firewall-vpp"
	linkHoldPendingSubject = "vpp-link-raise"
	linkHoldPendingFix     = "ze show diagnostic " + firewall.CodeDoctorFirewallPending
)

var (
	errVPPNotReachable   = errors.New("vpp not reachable")
	errVPPConnectionLost = errors.New("vpp connection lost during apply")
)

var _ firewall.LinkHoldBackend = (*backend)(nil)

func (b *backend) linkHold() *vppcomp.LinkHold {
	if b.hold != nil {
		return b.hold
	}
	return vppcomp.ActiveLinkHold()
}

// PrepareLinkHoldApply captures a LinkHold ticket before Backend.Apply lists
// VPP interfaces so MarkFiltered skips any index created or deleted mid-pass.
func (b *backend) PrepareLinkHoldApply() any {
	return b.linkHold().TakeTicket()
}

// CompleteLinkHoldApply marks the VPP interfaces bound by the just-completed
// pass when mayMark is true, releases eligible waiting links, sweeps orphaned
// waiting-tunnel deny ACLs, and classifies any release failures.
//
// An unanswered raise returns an error wrapping firewall.ErrKernelTimeout so
// the retry worker tries again. Refused raises are recorded for diagnostics
// while returning nil so the pass still answers ReconcileApplied (VPP holds
// the rules, and ReleaseWaiting has already published terminal interface/down
// for the refused links).
func (b *backend) CompleteLinkHoldApply(ticket any, mayMark, isConfigApply bool) error {
	if !mayMark {
		return nil
	}
	linkTicket, ok := ticket.(vppcomp.LinkTicket)
	if !ok {
		return fmt.Errorf("firewall-vpp: invalid link-hold ticket %T", ticket)
	}
	bound, conn := b.takeLinkHoldReleaseInputs()

	var startGen uint64
	var genErr error
	if conn != nil {
		startGen, genErr = conn.ConnectionGeneration()
	}

	hold := b.linkHold()
	hold.MarkFiltered(linkTicket, bound, isConfigApply)
	releaseReport := hold.ReleaseWaiting(conn, true)

	if conn != nil {
		keepWaiting := waitingIndexSet(hold.WaitingLinks(false))
		if err := sweepWaitingTunnelDenyACLs(conn, keepWaiting); err != nil {
			logger().Warn("firewall-vpp: sweep orphaned waiting-tunnel deny ACLs",
				"code", firewall.CodeDoctorFirewallPending, "fix", linkHoldPendingFix, "error", err)
		}
	}

	var noAnswerErrs []error
	var refused []vppcomp.LinkReleaseFailure
	for _, failure := range releaseReport.Failures {
		switch failure.Result.Outcome {
		case vppcomp.RaiseNoAnswer:
			cause := failure.Result.Err
			if cause == nil {
				cause = errors.New("vpp did not answer link raise")
			}
			noAnswerErrs = append(noAnswerErrs, fmt.Errorf("link %q (index %d): %w",
				failure.Link.Name, failure.Link.SwIfIndex, cause))
		case vppcomp.RaiseRefused, vppcomp.RaiseUnspecified:
			refused = append(refused, failure)
		case vppcomp.RaiseNotConnected:
			// Connection dropped during release; reconnect brings the next apply.
		case vppcomp.RaiseUp:
			// Successful raises do not appear in report.Failures.
		default:
			// Open fallback for unexpected RaiseOutcome values.
			refused = append(refused, failure)
		}
	}

	b.recordRefusedRaiseFailures(refused)
	if len(refused) > 0 {
		var tb textbuf.Buffer
		tb.Str("VPP holds the firewall rules, but refused to set filtered link(s) admin up: ")
		for i, failure := range b.refusedRaiseFailuresSnapshot() {
			if i > 0 {
				tb.Str("; ")
			}
			tb.Str(failure.Link.Name).Str(": ")
			if failure.Result.Err != nil {
				tb.Str(failure.Result.Err.Error())
			} else {
				tb.Str(failure.Result.Outcome.String())
			}
			logger().Warn("firewall-vpp: VPP refused to set a filtered link admin up; link stays waiting",
				"code", firewall.CodeDoctorFirewallPending, "fix", linkHoldPendingFix,
				"link", failure.Link.Name, "sw_if_index", failure.Link.SwIfIndex, "error", failure.Result.Err)
		}
		report.RaiseWarningFix(linkHoldReportSource, firewall.CodeDoctorFirewallPending,
			linkHoldPendingSubject, tb.String(), linkHoldPendingFix, nil)
	} else {
		report.ClearWarning(linkHoldReportSource, firewall.CodeDoctorFirewallPending, linkHoldPendingSubject)
	}

	if len(noAnswerErrs) > 0 {
		if conn != nil {
			if genErr == nil {
				curGen, curErr := conn.ConnectionGeneration()
				if curErr != nil {
					return fmt.Errorf("%w: %w", errVPPConnectionLost, errors.Join(noAnswerErrs...))
				}
				if curGen != startGen {
					return fmt.Errorf("%w: %w", errVPPConnectionLost, errors.Join(noAnswerErrs...))
				}
			}
		}
		return fmt.Errorf("firewall-vpp: %w: %w", firewall.ErrKernelTimeout, errors.Join(noAnswerErrs...))
	}
	return nil
}

// OnLinkHoldFlush drops every filtered mark in LinkHold when the firewall
// engine flushes its tables, leaving already-up links and waiting links
// untouched.
func (b *backend) OnLinkHoldFlush() {
	b.linkHold().FlushMarks()
}

// WaitingLinkNames returns the sorted names of links currently waiting in
// LinkHold, excluding links that belong to an open configuration commit.
func (b *backend) WaitingLinkNames() []string {
	links := b.linkHold().WaitingLinks(true)
	if len(links) == 0 {
		return nil
	}
	names := make([]string, 0, len(links))
	for _, link := range links {
		names = append(names, link.Name)
	}
	slices.Sort(names)
	return names
}

// IsLinkHoldDisconnected reports whether err indicates that VPP is not
// connected or that its connection broke during the pass.
func (b *backend) IsLinkHoldDisconnected(err error) bool {
	return isConnectionError(err)
}

// OnLinkHoldApplyOutcome drives the 30-second retry worker and terminal
// interface/down notification for every non-flush pass:
//   - Clean pass (or queued pass): stops any armed retry timer.
//   - Broken socket or absent connection: stops any armed retry timer and
//     stays silent (reconnect brings the next apply).
//   - Missing answer (including ErrRunningConfigLost wrapping a timeout or an
//     unanswered raise): arms the 30-second retry when non-open-commit links
//     wait and VPP stays connected; never publishes interface/down.
//   - Answered refusal (or fallback dropping the only unconfirmed config with
//     no prior accepted config): stops any armed retry timer and publishes
//     terminal interface/down once for non-open-commit waiting links.
func (b *backend) OnLinkHoldApplyOutcome(outcome firewall.LinkHoldPassOutcome) {
	if outcome.ConfigRefusedWithoutPrior {
		b.setUnansweredApply(false)
		b.notifyRestoredOutcome(false)
		if !isConnectionError(outcome.Err) {
			b.linkHold().NotifyRulesRefused()
		}
		return
	}

	cause := outcome.Err
	if cause == nil {
		cause = outcome.RaiseErr
	}
	if cause == nil {
		b.setUnansweredApply(false)
		b.notifyRestoredOutcome(false)
		return
	}
	if isConnectionError(cause) {
		b.setUnansweredApply(false)
		b.notifyRestoredOutcome(false)
		return
	}
	if firewall.IsMissingAnswer(cause) {
		b.setUnansweredApply(true)
		shouldRetry := b.linkHold().HasWaitingLinks(true) && b.isConnected()
		b.notifyRestoredOutcome(shouldRetry)
		return
	}
	if isMissingAnswerError(cause) {
		b.setUnansweredApply(true)
		b.notifyRestoredOutcome(false)
		return
	}

	b.setUnansweredApply(false)
	b.notifyRestoredOutcome(false)
	if !outcome.ReachedApply {
		if !outcome.IsConfigApply {
			if !outcome.HasPriorAcceptedConfig {
				// Another owner's verifier refusal before the firewall engine
				// registered any configuration: the engine's apply is still to come.
				return
			}
		}
	}
	b.linkHold().NotifyRulesRefused()
}

func (b *backend) notifyRestoredOutcome(shouldRetry bool) {
	if b.restored != nil {
		b.restored.notifyOutcome(shouldRetry)
	}
}

func (b *backend) takeLinkHoldReleaseInputs() ([]uint32, *vppcomp.Connector) {
	b.mu.Lock()
	bound := slices.Clone(b.lastBoundIndexes)
	connectorFn := b.connector
	b.mu.Unlock()

	var conn *vppcomp.Connector
	if connectorFn != nil {
		conn = connectorFn()
	}
	return bound, conn
}

func (b *backend) recordRefusedRaiseFailures(failures []vppcomp.LinkReleaseFailure) {
	b.refusedRaiseMu.Lock()
	defer b.refusedRaiseMu.Unlock()
	if len(failures) == 0 {
		b.refusedRaiseFailures = nil
		return
	}
	b.refusedRaiseFailures = slices.Clone(failures)
}

func (b *backend) refusedRaiseFailuresSnapshot() []vppcomp.LinkReleaseFailure {
	b.refusedRaiseMu.Lock()
	defer b.refusedRaiseMu.Unlock()
	return slices.Clone(b.refusedRaiseFailures)
}

func waitingIndexSet(links []vppcomp.WaitingLink) map[uint32]bool {
	if len(links) == 0 {
		return nil
	}
	out := make(map[uint32]bool, len(links))
	for _, link := range links {
		out[link.SwIfIndex] = true
	}
	return out
}

func isMissingAnswerError(err error) bool {
	if firewall.IsMissingAnswer(err) {
		return true
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

func isConnectionError(err error) bool {
	if errors.Is(err, firewall.ErrBackendNotReady) {
		return true
	}
	if errors.Is(err, errVPPNotReachable) {
		return true
	}
	if errors.Is(err, errVPPConnectionLost) {
		return true
	}
	if errors.Is(err, core.ErrNotConnected) {
		return true
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	if errors.Is(err, io.EOF) {
		return true
	}
	_, isNetOp := errors.AsType[*net.OpError](err)
	return isNetOp
}
