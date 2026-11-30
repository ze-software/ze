// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- an idle timer that cannot read its receive counter
// Related: session_timeout.go -- idleCounter.sample reads the counter and calls these
// Related: register_hidden_diagnostic.go -- another L2TP event code, registered the same way
package l2tp

import (
	"context"
	"log/slog"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	codeL2TPIdleCounterUnread = "doctor-l2tp-idle-counter-unread"
	idleCounterUnreadProblem  = "The idle timer cannot read the session's receive counter"
	idleCounterUnreadWhy      = "Ze cannot tell whether the session is idle, so it keeps the session up and does not enforce its RADIUS Idle-Timeout until the counter reads again"
	idleCounterUnreadFix      = "ze show warnings"
	// idleCounterRecoveredMessage is the Info line of the first good read
	// after a run of failed reads.
	idleCounterRecoveredMessage = "The idle timer reads the session's receive counter again"
)

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codeL2TPIdleCounterUnread,
		Title: "Idle timer cannot read a session's receive counter",
		Description: "A session whose Access-Accept carries Idle-Timeout (RFC 2865 Section 5.28) is ended as idle when its " +
			"interface receive byte counter, read from /sys/class/net/<interface>/statistics/rx_bytes, stops moving. " +
			"Ze could not read that counter. " + idleCounterUnreadWhy + ". A failed read is never counted as idle time. " +
			"The warning names the session, the interface and the read error. It is raised once for a run of failed reads, " +
			"and it is cleared at the next good read or when the session ends. The usual causes are an interface removed " +
			"outside Ze, or /sys not mounted. Check that the interface exists with `ip link show <interface>`.",
		Examples: []string{idleCounterUnreadFix, "ze show diagnostic " + codeL2TPIdleCounterUnread},
	}); err != nil {
		panic("BUG: l2tp: idle counter diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeL2TPIdleCounterUnread}); err != nil {
		panic("BUG: l2tp: idle counter event registration failed: " + err.Error())
	}
}

// reportUnread logs and raises the first failed read of a run, with the read
// error cause. It acts only while the timer is live, under the lock the
// transport stops the timer with: a timer whose session ended raises nothing,
// because the session's end already cleared its warning.
func (c *idleCounter) reportUnread(cause error) {
	c.lock.Lock()
	defer c.lock.Unlock()
	if c.timer.Err() != nil {
		return
	}
	failure := opererr.Wrap(cause, idleCounterUnreadProblem, idleCounterUnreadWhy, idleCounterUnreadFix)
	c.logger.LogAttrs(context.Background(), slog.LevelWarn, failure.Problem(),
		failure.LogAttrs(slog.String("code", codeL2TPIdleCounterUnread),
			slog.String(reportFieldSubscriberID, c.subject), slog.String("interface", c.iface))...)
	var message textbuf.Buffer
	message.Str("Session ").Str(c.subject).Str(" on ").Str(c.iface).Str(": ").Str(idleCounterUnreadProblem).
		Str(": ").Err(cause).Str(". ").Str(idleCounterUnreadWhy).Byte('.')
	report.RaiseWarningFix(SubsystemName, codeL2TPIdleCounterUnread, c.subject,
		report.FitMessage(message.String()), idleCounterUnreadFix,
		map[string]any{"interface": c.iface, reportFieldError: cause.Error()})
}

// reportReadable logs the first good read after a run of failed reads and
// clears the run's warning. Like reportUnread it acts only while the timer
// is live, so it cannot clear the warning of a later timer of the session.
func (c *idleCounter) reportReadable() {
	c.lock.Lock()
	defer c.lock.Unlock()
	if c.timer.Err() != nil {
		return
	}
	c.logger.Info(idleCounterRecoveredMessage, reportFieldSubscriberID, c.subject, "interface", c.iface)
	clearIdleCounterUnread(c.subject)
}

// clearIdleCounterUnread clears the idle counter warning of the session
// subscriberID. The transport MUST call it, under the lock its idleCounter
// holds, when it stops the session's idle timer. Safe for concurrent use.
func clearIdleCounterUnread(subscriberID string) {
	report.ClearWarning(SubsystemName, codeL2TPIdleCounterUnread, subscriberID)
}
