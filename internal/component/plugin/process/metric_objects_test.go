// Design: docs/plugin-development/metrics.md -- the objects of a plugin that died or was removed
// Related: metric_objects.go -- the steps under test
package process

import (
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	objectsOwner = "test-metric-objects"
	objectsAbout = "manager-test"

	objectUp            metrics.State = 0
	objectNotConfigured metrics.State = 1
	objectUnreadable    metrics.State = 2
)

var objectStates = []string{objectUp: "up", objectNotConfigured: "not-configured", objectUnreadable: "unreadable"}

var objectSubject = metrics.MustDeclareSubject(metrics.SubjectDeclaration{
	Target: "fixture", About: objectsAbout, Labels: []string{"fixture"}, States: objectStates,
	Numbers: []metrics.NumberDeclaration{{Type: "events_total", Kind: metrics.NumberCounter}},
	Owner:   objectsOwner,
})

// objectsPlugin is a plugin with a subject, in the daemon or in its own process.
type objectsPlugin struct {
	config plugin.PluginConfig
	about  string
	// start makes a process that can write, and write gives its objects "one",
	// which is on, and "two", which is off.
	start func(t *testing.T) (write func(t *testing.T, events float64, complete bool))
}

// objectsPlugins answers one of each kind. The name of each block is not that of
// the registration.
func objectsPlugins(t *testing.T) map[string]objectsPlugin {
	t.Helper()
	report.ResetForTest()
	t.Cleanup(func() {
		report.ResetForTest()
		metrics.RemoveSubjectObjects(objectsOwner)
		metrics.RemoveSentObjects("forked-block")
	})
	one, two := metrics.ObjectName{"one"}, metrics.ObjectName{"two"}
	return map[string]objectsPlugin{
		"in the daemon": {
			about:  objectsAbout,
			config: plugin.PluginConfig{Name: "daemon-block", Internal: true, Run: "ze." + objectsOwner},
			start: func(*testing.T) func(*testing.T, float64, bool) {
				return func(t *testing.T, events float64, complete bool) {
					t.Helper()
					objects := []metrics.ObjectUse{{Name: one, Use: metrics.UseOn}, {Name: two, Use: metrics.UseOff}}
					objectSubject.Extend(objects)
					if complete {
						objectSubject.Reconcile(objects)
					}
					require.True(t, objectSubject.SetState(one, objectUp))
					counter, ok := objectSubject.CounterOf(one, "events_total")
					require.True(t, ok)
					counter.Add(events)
				}
			},
		},
		"in its own process": {
			about:  "forked-test",
			config: plugin.PluginConfig{Name: "forked-block", Run: "a program"},
			start: func(*testing.T) func(*testing.T, float64, bool) {
				sender := metrics.NewSubjectSender("forked-block", "")
				return func(t *testing.T, events float64, complete bool) {
					t.Helper()
					batch, err := sender.Begin(metrics.SeriesRoom{Names: 10, Series: 10, Octets: 1000})
					require.NoError(t, err)
					defer batch.End()
					const states, number, about = "ze_fixture_state", "ze_fixture_events_total", "forked-test"
					require.NoError(t, batch.DeclareStates(states, about, []string{"fixture"}, objectStates))
					require.NoError(t, batch.DeclareNumber(number, about, metrics.NumberCounter, []string{"fixture"}))
					require.NoError(t, batch.Update(states, about, []string{"one"}, float64(objectUp)))
					require.NoError(t, batch.Update(states, about, []string{"two"}, float64(objectNotConfigured)))
					require.NoError(t, batch.Update(number, about, []string{"one"}, events))
					if complete {
						require.NoError(t, batch.Complete("fixture", about))
					}
				}
			},
		},
	}
}

// shown answers the state at 1 of each object of a subject, and its events.
func shown(t *testing.T, about string) map[string]string {
	t.Helper()
	reg := metrics.NewPrometheusRegistry()
	reg.RegisterSubjects()
	result := make(map[string]string)
	for line := range strings.Lines(scrapeMetrics(t, reg)) {
		line = strings.TrimSpace(line)
		if state, ok := strings.CutPrefix(line, `ze_fixture_state{about="`+about+`",fixture="`); ok {
			name, state, _ := strings.Cut(state, `",state="`)
			if state, holds := strings.CutSuffix(state, `"} 1`); holds {
				assert.Empty(t, result[name], "two states of %s hold", name)
				result[name] = state
			}
		}
		if events, ok := strings.CutPrefix(line, `ze_fixture_events_total{about="`+about+`",fixture="one"} `); ok {
			result["events"] = events
		}
	}
	return result
}

// VALIDATES: AC-16 for a plugin in the daemon and one in its own process, each
// under a block whose name is not that of its registration: the crash makes what
// is on unreadable, and keeps the numbers and what is off. A plugin that leaves
// the configuration takes its objects with it.
// PREVENTS: a state of a dead plugin that looks healthy.
//
// MUTATION: drop markUnreadable from RecordCrash, or remove from Unconfigure, or
// take the name of the block for the registration in metricObjectsOf.
func TestPluginDeathMarksItsSubjects(t *testing.T) {
	for kind, p := range objectsPlugins(t) {
		t.Run(kind, func(t *testing.T) {
			pm := NewProcessManager([]plugin.PluginConfig{p.config})
			p.start(t)(t, 3, true)
			require.Equal(t, map[string]string{"one": "up", "two": "not-configured", "events": "3"}, shown(t, p.about))

			require.NoError(t, pm.RecordCrash(p.config.Name, ExitedWith("signal: killed"), "ignore"))
			assert.Equal(t, map[string]string{"one": "unreadable", "two": "not-configured", "events": "3"}, shown(t, p.about))

			require.NoError(t, pm.Unconfigure(p.config.Name))
			assert.Empty(t, shown(t, p.about))
		})
	}
}

// VALIDATES: a healthy plugin that an operator starts again is unreadable until
// the new process speaks, and unreadable again when that process sets its states
// and then fails before it runs.
// PREVENTS: a state from before a restart, or from a start that failed, that
// looks healthy. Nothing records a crash in either case.
//
// MUTATION: drop markUnreadable from ProcessManager.restart, or from
// recordStoppedLocked.
func TestFailedRestartMarksItsSubjects(t *testing.T) {
	p := objectsPlugins(t)["in the daemon"]
	registerRunEngine(t, objectsOwner, func(conn net.Conn) int {
		drainUntilClosed(conn)
		return 0
	})
	config := plugin.PluginConfig{Name: objectsOwner, Internal: true, Encoder: "json"}
	pm := NewProcessManager([]plugin.PluginConfig{config})
	require.NoError(t, pm.Start())
	t.Cleanup(pm.Stop)
	p.start(t)(t, 3, true)

	_, err := pm.RestartReenabled(objectsOwner)
	require.NoError(t, err)
	assert.Equal(t, "unreadable", shown(t, p.about)["one"])

	p.start(t)(t, 1, true)
	require.Equal(t, "up", shown(t, p.about)["one"])
	require.NoError(t, pm.RecordStop(objectsOwner, PluginStop{Cause: StopHandshakeFailed}))
	assert.Equal(t, map[string]string{"one": "unreadable", "two": "not-configured", "events": "4"}, shown(t, p.about))
}

// VALIDATES: AC-25: a reload starts a plugin that was down, and is refused. Its
// objects, states and numbers are those of before, and so is "complete".
// PREVENTS: a plugin that is down and whose metrics are gone, or say what the
// process of the refused reload said.
//
// MUTATION: drop PutBack from RestoreStopped, call it before recordStoppedLocked
// with a hold of a plugin that was up, or drop hold from HeldDownOf.
func TestHeldDownPluginGetsItsObjectsBack(t *testing.T) {
	for _, complete := range []bool{true, false} {
		for kind, p := range objectsPlugins(t) {
			t.Run(kind, func(t *testing.T) {
				pm := NewProcessManager([]plugin.PluginConfig{p.config})
				p.start(t)(t, 3, complete)
				require.NoError(t, pm.RecordStop(p.config.Name, PluginStop{Cause: StopHandshakeFailed}))
				before := shown(t, p.about)
				require.Equal(t, "unreadable", before["one"])
				held, down := pm.HeldDownOf(p.config.Name)
				require.True(t, down)

				// The reload starts it, the process speaks, and the reload is refused.
				require.NoError(t, pm.ClearStop(p.config.Name))
				p.start(t)(t, 8, true)
				require.Equal(t, "up", shown(t, p.about)["one"])
				require.NoError(t, pm.Unconfigure(p.config.Name))
				require.Empty(t, shown(t, p.about))

				pm.RestoreStopped(&held)
				assert.Equal(t, before, shown(t, p.about))
				if p.config.Internal {
					assert.Equal(t, complete, objectSubject.Complete())
				}
				metrics.RemoveSubjectObjects(objectsOwner)
			})
		}
	}
}

// VALIDATES: two blocks of the daemon that run one registration share its
// objects: they go with the last of the two, and the objects of a live one are
// not replaced by those that were held for the other.
// PREVENTS: a block that is removed and takes the metrics of its neighbor away.
//
// MUTATION: drop configuredElsewhereLocked from Unconfigure, or runsElsewhereLocked
// from RestoreStopped.
func TestBlocksOfOneRegistrationShareItsObjects(t *testing.T) {
	p := objectsPlugins(t)["in the daemon"]
	neighbor := p.config
	neighbor.Name = "neighbor-block"
	pm := NewProcessManager([]plugin.PluginConfig{p.config, neighbor})
	p.start(t)(t, 3, true)
	require.NoError(t, pm.RecordStop(p.config.Name, PluginStop{Cause: StopHandshakeFailed}))
	held, down := pm.HeldDownOf(p.config.Name)
	require.True(t, down)

	require.NoError(t, pm.Unconfigure(p.config.Name))
	require.Equal(t, "unreadable", shown(t, p.about)["one"], "the neighbor still has it")
	require.NoError(t, pm.Add(neighbor.Name, NewProcess(neighbor)))
	p.start(t)(t, 2, true) // The neighbor writes.
	pm.RestoreStopped(&held)
	// The record of the stop marks the objects of both, and puts no number back.
	assert.Equal(t, map[string]string{"one": "unreadable", "two": "not-configured", "events": "5"}, shown(t, p.about))

	require.NoError(t, pm.Unconfigure(p.config.Name))
	require.NoError(t, pm.Remove(neighbor.Name))
	require.NoError(t, pm.Unconfigure(neighbor.Name))
	assert.Empty(t, shown(t, p.about))
}
