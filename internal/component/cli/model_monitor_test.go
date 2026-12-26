// Design: docs/architecture/api/commands.md -- a monitor typed in the interactive session runs its own streaming handler.

package cli

import (
	"context"
	"errors"
	"io"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// TestMonitorBGPDashboardIsTheBareCommandOnly asks which `monitor bgp` lines
// the live-view registry hands the dashboard: the bare command alone, however
// it is spaced. A line with a pipe operation, the one word of the default
// selector or a retired filter spelling names a narrowed or refused stream,
// which the dashboard cannot show, so it must fall through to the stream route.
//
// VALIDATES: resolveView selects the dashboard for `monitor bgp` and for no
// longer line.
// PREVENTS: `monitor bgp | limit peer 10.0.0.1` opening the unfiltered
// dashboard with its `| limit` dropped.
// MUTATION: restore the `strings.HasPrefix(trimmed, "monitor bgp ")` arm of
// isDashboardCommand; every line after the first three selects the dashboard.
func TestMonitorBGPDashboardIsTheBareCommandOnly(t *testing.T) {
	cases := []struct {
		input     string
		dashboard bool
	}{
		{"monitor bgp", true},
		{"  monitor bgp  ", true},
		{"monitor   bgp", true},
		{"monitor bgp | limit peer 10.0.0.1", false},
		{"monitor bgp | limit event !update", false},
		{"monitor bgp | limit direction received", false},
		{"monitor bgp | json", false},
		{"monitor bgp 10.0.0.1", false},
		{"monitor bgp peer 10.0.0.1", false},
		{"monitor bgpx", false},
	}
	for _, tc := range cases {
		spec, found := resolveView(tc.input)
		if got := found && spec.key == ViewKeyDashboard; got != tc.dashboard {
			t.Errorf("%q selects the dashboard = %v, want %v", tc.input, got, tc.dashboard)
		}
	}
}

// registerFixtureMonitors registers a do-nothing streaming handler at each
// path, so the model knows the path as a streaming command, and removes them
// when the test ends. Not safe for parallel tests: the streaming registry is
// process-wide.
func registerFixtureMonitors(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		plugindispatch.RegisterStreamingHandler(path, plugindispatch.OneShotStreamingOnly,
			func(context.Context, plugindispatch.Runtime, io.Writer, string, command.ValidatedArgs) error {
				return nil
			})
		t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(path) })
	}
}

// TestMonitorLineReachesTheFactoryAsTyped asks whether a monitor line typed
// with Enter in the interactive model reaches the monitor factory whole, as
// typed, its pipe chain included, so the daemon runs the typed command's own
// streaming handler with that line's arguments and declared operations,
// rather than the model reducing the line to a list of `| limit` values that
// the daemon then applies to one fixed monitor.
//
// Method: `monitor bgp` and `monitor system netlink` are registered streaming
// commands; the model holds a dashboard factory and a monitor factory, each
// recording that it was called. Each line goes through Update as a key press,
// the route an SSH session and the `ze cli` TUI drive.
//
// VALIDATES: handleEnter hands each streaming line, chain included, to the
// monitor factory unchanged, and a `monitor bgp` line with a pipe opens no
// dashboard.
// PREVENTS: `monitor bgp | limit direction received` and `monitor system
// netlink` both starting the all-namespace event-bus monitor, because the
// factory was handed only the `| limit` values and never the command.
// MUTATION: hand the factory the command part alone (the text before the
// first pipe); the `monitor bgp` lines fail. Restore the
// `strings.HasPrefix(trimmed, "monitor bgp ")` arm of isDashboardCommand; the
// dashboard factory runs and the monitor factory never does.
func TestMonitorLineReachesTheFactoryAsTyped(t *testing.T) {
	registerFixtureMonitors(t, "monitor bgp", "monitor system netlink")
	lines := []string{
		"monitor bgp | limit direction received",
		"monitor bgp | limit peer 10.0.0.1 | limit event !update",
		"monitor system netlink",
		"monitor system netlink route",
	}
	for _, line := range lines {
		t.Run(line, func(t *testing.T) {
			m := NewCommandModel(FilesystemAuthorityOperatorLocal)
			dashboardOpened := false
			m.SetViewFactory(ViewKeyDashboard, DashboardFactory(func() (func() (string, error), error) {
				dashboardOpened = true
				return func() (string, error) { return "{}", nil }, nil
			}))
			var handed []string
			m.SetMonitorFactory(func(_ context.Context, typed string) (*contract.MonitorSession, error) {
				handed = append(handed, typed)
				return &contract.MonitorSession{EventChan: make(chan string), Cancel: func() {}}, nil
			})

			m.textInput.SetValue(line)
			next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
			m = mustModel(t, next)
			t.Cleanup(m.stopMonitorSession)

			if dashboardOpened {
				t.Fatalf("%q opened the dashboard", line)
			}
			if len(handed) != 1 {
				t.Fatalf("monitor sessions started = %d, want 1 (status %q)", len(handed), m.statusMessage)
			}
			if handed[0] != line {
				t.Errorf("the factory was handed %q, want the line as typed %q", handed[0], line)
			}
			if !m.IsMonitoring() {
				t.Error("the model holds no monitor session after the factory answered one")
			}
		})
	}
}

// TestMonitorRefusedLineStartsNoSession asks whether a line the monitor
// factory refuses (the daemon's read, authorization or lookup refused it)
// leaves the model without a session and shows the refusal.
//
// VALIDATES: startMonitorSession shows the factory's error and holds no
// session.
// PREVENTS: a refused monitor leaving a session the model polls forever, or
// the refusal vanishing with no message.
// MUTATION: drop the setError call; m.err stays nil.
func TestMonitorRefusedLineStartsNoSession(t *testing.T) {
	registerFixtureMonitors(t, "monitor system netlink")
	refusal := errors.New("monitor system netlink: the word bogus is not a netlink group")
	m := NewCommandModel(FilesystemAuthorityOperatorLocal)
	m.SetMonitorFactory(func(context.Context, string) (*contract.MonitorSession, error) {
		return nil, refusal
	})

	m.textInput.SetValue("monitor system netlink bogus")
	next, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	m = mustModel(t, next)

	if m.IsMonitoring() {
		t.Fatal("a refused monitor line left a monitor session")
	}
	if !errors.Is(m.err, refusal) {
		t.Errorf("model error = %v, want the factory's refusal", m.err)
	}
}
