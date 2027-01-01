// Design: docs/plugin-development/metrics.md -- an object that exists has all its series, whatever fails
// Related: monitor_metrics.go -- monitorSeries.follow, the code under test
// Related: monitor_series_test.go -- the helpers that read the series

package drift

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
)

// pluginSide stands for the plugin server: it lists the dataplanes of plugins that
// run apart from those of plugins that are configured.
type pluginSide struct {
	mu         sync.Mutex
	running    []string
	configured []string
	answer     Report
}

// newPluginSide registers the three seams of the plugin server. answer is what each
// running plugin answers to a check.
func newPluginSide(t *testing.T, answer Report) *pluginSide {
	t.Helper()
	p := &pluginSide{answer: answer}
	t.Cleanup(RegisterRemoteLister(func() []string {
		p.mu.Lock()
		defer p.mu.Unlock()
		return slices.Clone(p.running)
	}))
	t.Cleanup(RegisterConfiguredLister(func() []string {
		p.mu.Lock()
		defer p.mu.Unlock()
		return slices.Clone(p.configured)
	}))
	t.Cleanup(RegisterRemoteCollector(func(context.Context, string) []Report {
		p.mu.Lock()
		defer p.mu.Unlock()
		reports := make([]Report, 0, len(p.running))
		for _, name := range p.running {
			report := p.answer
			report.Subsystem = name
			reports = append(reports, report)
		}
		return reports
	}))
	return p
}

// set changes both lists at once and tells the monitor, as the server does.
func (p *pluginSide) set(running, configured []string) {
	p.mu.Lock()
	p.running, p.configured = running, configured
	p.mu.Unlock()
	DeclarationsChanged()
}

// awaitOnlyState waits until want is the one state of dataplane that holds. The
// worker writes the series one by one, so the last write has to be waited for.
func awaitOnlyState(t *testing.T, reg *metrics.PrometheusRegistry, dataplane, want string) {
	t.Helper()
	awaitCondition(t, dataplane+" is "+want+" and nothing else", func() bool {
		body := scrape(t, reg)
		for _, word := range stateWords {
			value := " 0\n"
			if word == want {
				value = " 1\n"
			}
			if !strings.Contains(body, stateSeries(dataplane, word)+value) {
				return false
			}
		}
		return true
	})
}

// VALIDATES: a dataplane whose plugin failed for good is unreadable before the next
// sweep, and keeps every series and its numbers for 20 minutes, which is longer than
// the 15 that the alert DataplaneNotRead waits. Its series go at once when the plugin
// is configured no more.
// PREVENTS: an alert that never fires because its series went first. Red when follow
// lets a configured dataplane go after absenceGrace, waits for a sweep to change the
// state, or keeps a removed one for the grace.
func TestDriftSeriesOutliveAPluginThatFailedForGood(t *testing.T) {
	const name = "cfg-failed"
	plugins := newPluginSide(t, Report{Status: StatusDrifted, Drifted: 2})
	plugins.set([]string{name}, []string{name})
	_, clk, timer, reg := startMonitor(t)
	timer = clk.sweep(t, timer)
	requireState(t, reg, "running", name, "drifted")

	// No timer fires here: the wake-up alone changes the state.
	plugins.set(nil, []string{name})
	awaitOnlyState(t, reg, name, "unreadable")

	for range 4 {
		timer = clk.sweep(t, timer)
		requireState(t, reg, "failed for good", name, "unreadable")
		requireSeries(t, reg, "failed for good", differencesSeries(name)+" 2")
		requireChecks(t, reg, "failed for good", name, "0", "1", "0", "0")
	}

	plugins.set(nil, nil)
	awaitCondition(t, "the series of a removed plugin go", func() bool {
		return !strings.Contains(scrape(t, reg), `"`+name+`"`)
	})
}

// VALIDATES: a plugin that restarts is unreadable while it is away and not-checked
// when it is back, both without a sweep, and keeps its numbers all the time.
// PREVENTS: a gap in the graphs, a clean shown for a dataplane that nobody checks,
// and a false DataplaneNotRead for a plugin that is back while the interval is long.
// Red when setAnsweringLocked changes nothing in either direction.
func TestDriftSeriesOfARestartingPluginHaveNoGap(t *testing.T) {
	const name = "cfg-restart"
	plugins := newPluginSide(t, Report{Status: StatusClean})
	plugins.set([]string{name}, []string{name})
	_, clk, timer, reg := startMonitor(t)
	timer = clk.sweep(t, timer)
	requireState(t, reg, "running", name, "clean")

	plugins.set(nil, []string{name})
	awaitOnlyState(t, reg, name, "unreadable")
	requireSeries(t, reg, "away", differencesSeries(name)+" 0")
	requireChecks(t, reg, "away", name, "1", "0", "0", "0")

	plugins.set([]string{name}, []string{name})
	awaitOnlyState(t, reg, name, "not-checked")
	requireChecks(t, reg, "back", name, "1", "0", "0", "0")

	clk.sweep(t, timer)
	requireState(t, reg, "checked again", name, "clean")
	requireChecks(t, reg, "checked again", name, "2", "0", "0", "0")
}

// VALIDATES: a configured dataplane that nobody answers for has its series from its
// declaration on, not-checked until a sweep finds no answer. Checks that are turned
// off and on while its plugin is down leave it unreadable.
// PREVENTS: a plugin that failed while it started and that no metric shows. Red when
// follow reads the running plugins alone.
func TestDriftSeriesOfAPluginThatNeverAnswered(t *testing.T) {
	const name = "cfg-never"
	plugins := newPluginSide(t, Report{Status: StatusClean})
	plugins.set(nil, []string{name})
	m, clk, timer, reg := startMonitor(t)
	requireState(t, reg, "declared", name, "not-checked")
	requireChecks(t, reg, "declared", name, "0", "0", "0", "0")

	clk.sweep(t, timer)
	requireState(t, reg, "after a sweep", name, "unreadable")
	requireChecks(t, reg, "after a sweep", name, "0", "0", "0", "0")

	m.setInterval(0)
	awaitOnlyState(t, reg, name, "not-configured")
	m.setInterval(120 * time.Second)
	clk.await(t, 120*time.Second)
	requireState(t, reg, "checks on again", name, "unreadable")
}
