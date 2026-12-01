// Design: docs/architecture/firewall/firewall-domain-group.md -- DNS history access diagnostics.
// Related: unsaved_issue.go -- bounded SDK reporting through the daemon's report bus.

package domain

import (
	"context"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const changeLogFix = "ze show diagnostic " + codeDomainGroupChangeLog

type changeLogIssueState uint8

const (
	changeLogIssueAbsent changeLogIssueState = iota
	// An unacknowledged raise or clear may already have reached the daemon.
	changeLogIssueUnconfirmed
	changeLogIssueActive
)

// setIssuePublisher attaches the daemon's report bus after the startup handshake.
func (l *changeLog) setIssuePublisher(issues unsavedIssues) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.issues = issues
}

// reportAccessLocked orders the warning with the log operation, so a later
// failure cannot be cleared by an earlier success. The caller holds l.mu.
func (l *changeLog) reportAccessLocked(operation string, failure error) {
	if failure != nil {
		var messageText textbuf.Buffer
		message := messageText.Str("Ze could not ").Str(operation).Str(" its DNS change history at ").Quoted(l.path).
			Str(". The DNS change history may be incomplete. ").Err(failure).String()
		logger().Warn(message, "code", codeDomainGroupChangeLog, "fix", changeLogFix)
		if l.issues == nil {
			return
		}
		if l.issueState == changeLogIssueActive {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), unsavedIssueTimeout)
		defer cancel()
		l.issueState = changeLogIssueUnconfirmed
		if err := l.issues.RaiseIssue(ctx, sdk.Issue{
			Severity: rpc.ReportWarning,
			Code:     codeDomainGroupChangeLog,
			Subject:  changeLogFileName,
			Message:  cutAtRune(message, rpc.ReportMessageMax),
			Fix:      changeLogFix,
		}); err != nil {
			logger().Warn("The daemon did not acknowledge the DNS history warning", "code", codeDomainGroupChangeLog, "fix", changeLogFix, "error", err)
			return
		}
		l.issueState = changeLogIssueActive
		return
	}
	if l.issueState == changeLogIssueAbsent {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), unsavedIssueTimeout)
	defer cancel()
	l.issueState = changeLogIssueUnconfirmed
	if err := l.issues.ClearIssue(ctx, codeDomainGroupChangeLog, changeLogFileName); err != nil {
		logger().Warn("The daemon did not acknowledge clearing the DNS history warning", "code", codeDomainGroupChangeLog, "fix", changeLogFix, "error", err)
		return
	}
	l.issueState = changeLogIssueAbsent
}
