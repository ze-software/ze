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

	hold := b.linkHold()
	hold.MarkFiltered(linkTicket, bound, isConfigApply)
	report := hold.ReleaseWaiting(conn, true)

	if conn != nil {
		keepWaiting := waitingIndexSet(hold.WaitingLinks(false))
		if err := sweepWaitingTunnelDenyACLs(conn, keepWaiting); err != nil {
			logger().Warn("firewall-vpp: sweep orphaned waiting-tunnel deny ACLs",
				"code", firewall.CodeDoctorFirewallPending, "fix", linkHoldPendingFix, "error", err)
		}
	}

	var noAnswerErrs []error
	var refused []vppcomp.LinkReleaseFailure
	for _, failure := range report.Failures {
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

// OnLinkHoldApplyOutcome notifies LinkHold when a pass ended in a refusal so
// non-open-commit waiting links publish terminal interface/down once. Missing
// answers, disconnected states, and broken sockets leave waiting links silent
// because another try is still to come.
func (b *backend) OnLinkHoldApplyOutcome(err error, reachedApply, isConfigApply, hasPriorAcceptedConfig bool) {
	if !isRulesRefusal(err) {
		return
	}
	if !reachedApply {
		if !isConfigApply {
			if !hasPriorAcceptedConfig {
				// Another owner's verifier refusal before the firewall engine
				// registered any configuration: the engine's apply is still to come.
				return
			}
		}
	}
	b.linkHold().NotifyRulesRefused()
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
	if errors.Is(err, firewall.ErrKernelTimeout) {
		return true
	}
	if errors.Is(err, firewall.ErrApplyUnconfirmed) {
		return true
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

func isConnectionError(err error) bool {
	if errors.Is(err, errVPPNotReachable) {
		return true
	}
	if errors.Is(err, errVPPConnectionLost) {
		return true
	}
	if errors.Is(err, errVppComponentNotInitialized) {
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

func isRulesRefusal(err error) bool {
	if err == nil {
		return false
	}
	if isMissingAnswerError(err) {
		return false
	}
	return !isConnectionError(err)
}
