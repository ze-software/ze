//go:build ze_ssh

// Design: docs/architecture/doctor-and-health-checks.md -- monitor session failures the session cannot show.
// Related: register_ssh_monitor_diagnostic.go -- the event code and its raise.
package hub

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// TestMonitorSessionUnshownErrorRaisesDoctorEvent validates that an error a
// stopped monitor session cannot show its operator reaches ze doctor.
// VALIDATES: report on a canceled session raises doctor-monitor-session-failed
// from ssh-server, once per window, with the log command as its fix.
// PREVENTS: a failed `| save` after the operator stopped the monitor leaving
// only a log line no doctor check declares, and the raise copying the
// username or the error value into the event.
func TestMonitorSessionUnshownErrorRaisesDoctorEvent(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// No reader and no buffer: the stopped session's only ready case is its
	// context, as when the model no longer polls.
	session := &handlerMonitorSession{ctx: ctx, username: "private-user", events: make(chan string)}

	session.report(errors.New("private-error-value"))
	session.report(errors.New("private-error-value"))

	events := report.Errors(0)
	require.Len(t, events, 1, "repeated failures in one window raise one event")
	event := events[0]
	require.Equal(t, "ssh-server", event.Source)
	require.Equal(t, "monitor-session", event.Subject)
	require.Equal(t, "doctor-monitor-session-failed", event.Code)
	require.Equal(t, report.SeverityError, event.Severity)
	require.Equal(t, "ze show log recent | limit level warn | limit component hub.ssh", event.Fix)
	require.NotContains(t, event.Message, "private-user")
	require.NotContains(t, event.Message, "private-error-value")
	require.LessOrEqual(t, len(event.Message), report.MessageMax)
	require.NotNil(t, diagnostic.Lookup(event.Code), "ze show diagnostic must describe the code")
	require.True(t, slices.Contains(diagnostic.EventCodes(), event.Code), "the recent-events check must declare the code")
}
