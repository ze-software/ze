// Design: docs/architecture/api/commands.md -- monitor streaming in BubbleTea
// Overview: model.go -- editor model and update loop
// Related: model_mode.go -- mode switching (monitor enters from command mode)

package cli

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
)

// MonitorSession represents an active monitor streaming session inside the TUI.
// The model holds at most one active session. Events arrive on EventChan;
// the model polls with a ticker and appends them to the viewport.
// Type alias of contract.MonitorSession so ssh, web, and hub use the same type.
type MonitorSession = contract.MonitorSession

// MonitorFactory starts the monitor a typed streaming line names, chain
// included, running that command's own streaming handler. The context
// controls the session lifetime; cancel stops delivery.
// Type alias of contract.MonitorFactory so ssh, web, and hub use the same type.
type MonitorFactory = contract.MonitorFactory

// monitorPollInterval is how often the model drains monitor events.
const monitorPollInterval = 50 * time.Millisecond

// monitorPollMsg triggers a poll of the monitor event channel.
type monitorPollMsg struct{}

// isMonitorCommand returns true if the input is a monitor streaming command.
// Uses the registry-based prefix matching from the plugin server.
func isMonitorCommand(input string) bool {
	return plugindispatch.IsStreamingCommand(input)
}

// SetLineResolver sets the resolver of the daemon dispatcher this model's
// lines go to (pluginserver.Dispatcher.LineResolver, through the SSH server).
// The formatter judges a line with it.
func (m *Model) SetLineResolver(resolve command.CommandResolver) {
	m.lineResolver = resolve
}

// SetRefusalReporter installs the observer callback used when the model
// refuses an operational or monitor line before handing it to the daemon.
func (m *Model) SetRefusalReporter(fn plugin.RefusedLineReporter) {
	m.refusalReporter = fn
}

func (m Model) reportRefusal(line string, kind plugin.RefusalKind) {
	if m.refusalReporter == nil {
		return
	}
	surface := m.auditSurface
	if surface == "" {
		surface = audit.CLI
	}
	m.refusalReporter(m.dispatch.ctx, plugin.CallerIdentity{
		Username:   m.auditUsername,
		RemoteAddr: m.auditRemoteAddr,
		Surface:    surface,
	}, line, kind)
}

// startMonitorSession hands the typed streaming line, its pipe chain
// included, to the monitor factory, which runs the typed command's own
// streaming handler under the session's identity (contract.MonitorFactory).
// A session with a RenderFunc is shown full-screen; any other appends each
// line it delivers to the scrollback (log mode). A line the factory refuses
// starts no session and its error is shown.
func (m *Model) startMonitorSession(input string) tea.Cmd {
	if m.monitorFactory == nil {
		m.reportRefusal(input, plugin.RefusalKindEndpoint)
		m.statusMessage = "monitor not available (no daemon connection)"
		return nil
	}

	ctx, cancel := context.WithCancel(m.dispatch.ctx)
	session, err := m.monitorFactory(ctx, input)
	// refuse-by-default: guards Model.Update -- the error is shown by setError; a nil tea.Cmd asks Bubble Tea for no follow-up, it is not an answer.
	if err != nil {
		cancel()
		m.setError(err)
		return nil
	}

	m.monitorSession = session
	origCancel := session.Cancel
	session.Cancel = func() {
		origCancel()
		cancel()
	}

	if session.RenderFunc == nil {
		m.outputBuf.WriteString("--- monitor active (Esc to stop) ---\n")
		m.setViewportText(m.outputBuf.String())
		m.viewport.GotoBottom()
	}
	m.statusMessage = "monitoring (Esc to stop)"

	return m.tick(monitorPollInterval, monitorPollMsg{})
}

// stopMonitorSession cancels the active monitor and cleans up.
func (m *Model) stopMonitorSession() {
	if m.monitorSession == nil {
		return
	}
	m.monitorSession.Cancel()
	m.monitorSession = nil
	m.statusMessage = "monitor stopped"
}

// drainMonitorEvents reads all immediately available events from the channel.
// Returns the events and whether the channel was closed.
func drainMonitorEvents(ch <-chan string) (events []string, closed bool) {
	for {
		select {
		case event, ok := <-ch:
			if !ok {
				return events, true
			}
			events = append(events, event)
		default: //nolint:staticcheck // non-blocking drain requires default
			return events, false
		}
	}
}

// handleMonitorPoll drains available events from the monitor channel
// and appends them to the viewport (log mode) or just drains them
// (full-screen mode where RenderFunc drives View). Reschedules the next poll.
func (m Model) handleMonitorPoll() (tea.Model, tea.Cmd) {
	if m.monitorSession == nil {
		return m, nil
	}

	fullScreen := m.monitorSession.RenderFunc != nil
	events, closed := drainMonitorEvents(m.monitorSession.EventChan)

	if !fullScreen {
		for _, event := range events {
			if m.outputBuf.Len() > 0 {
				m.outputBuf.WriteString("\n")
			}
			m.outputBuf.WriteString(event)
		}
	}

	if closed {
		m.monitorSession.Cancel()
		m.monitorSession = nil
		m.statusMessage = "monitor ended"
		if !fullScreen && len(events) > 0 {
			m.setViewportText(m.outputBuf.String())
			m.viewport.GotoBottom()
		}
		return m, nil
	}

	if !fullScreen && len(events) > 0 {
		m.setViewportText(m.outputBuf.String())
		m.viewport.GotoBottom()
	}

	return m, m.tick(monitorPollInterval, monitorPollMsg{})
}

// SetMonitorFactory sets the factory used to create monitor sessions.
// When set, a streaming command typed in the interactive TUI (`monitor event`,
// `monitor bgp | limit peer 10.0.0.1`, `monitor system netlink`) runs its own
// streaming handler in a monitor session. When nil, a streaming command
// starts nothing and the model reports that no monitor is available.
func (m *Model) SetMonitorFactory(f MonitorFactory) {
	m.monitorFactory = f
}

// IsMonitoring returns true if a monitor session is active.
func (m Model) IsMonitoring() bool {
	return m.monitorSession != nil
}
