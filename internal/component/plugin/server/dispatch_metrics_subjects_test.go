// Design: docs/plugin-development/metrics.md -- subjects of a forked plugin
// Related: dispatch_metrics_subjects.go -- the engine side under test
package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const probeBlock = "probe-plugin"

// probeServer is a server whose registry shows the subjects, and a function that
// sends one message as a process of a plugin sends it.
func probeServer(t *testing.T) (*metrics.PrometheusRegistry, func(*process.Process, string) rpc.MetricsPublishOutput) {
	t.Helper()
	reg := metrics.NewPrometheusRegistry()
	reg.RegisterSubjects()
	s := metricsTestServer(t, reg)
	t.Cleanup(func() { metrics.RemoveSentObjects(probeBlock) })
	return reg, func(proc *process.Process, message string) rpc.MetricsPublishOutput {
		t.Helper()
		answer, err := s.opMetricsPublish(t.Context(), proc, json.RawMessage(message))
		require.NoError(t, err)
		out, ok := answer.(rpc.MetricsPublishOutput)
		require.True(t, ok)
		return out
	}
}

func probeProcess() *process.Process {
	return process.NewProcess(plugin.PluginConfig{Name: probeBlock, Run: "a program"})
}

const declareProbes = `"declare":[
	{"name":"ze_probe_state","about":"reach","help":"The state.","kind":"state-vec","labels":["probe"],"states":["up","down","unreadable"]},
	{"name":"ze_probe_runs_total","about":"reach","help":"The runs.","kind":"counter-vec","labels":["probe","result"]}]`

// VALIDATES: AC-17 and AC-30 over the message itself: a process declares a
// subject that Ze does not have, a second process of the plugin takes it over,
// and "complete" removes what it did not send. A subject with no object is
// accepted in "complete".
// PREVENTS: a field of the message that the daemon decodes and does not use.
//
// MUTATION: leave Complete out of publishSubjects, or give each process the sender
// of the first one in senderOf.
func TestCompleteRemovesWhatWasNotSent(t *testing.T) {
	reg, send := probeServer(t)
	first := probeProcess()
	out := send(first, `{`+declareProbes+`,"update":[
		{"name":"ze_probe_state","about":"reach","values":["paris"],"value":0},
		{"name":"ze_probe_runs_total","about":"reach","values":["paris","ok"],"value":4},
		{"name":"ze_probe_state","about":"reach","values":["lyon"],"value":1}]}`)
	require.Empty(t, out.Refused)
	assert.Equal(t, []string{
		`# TYPE ze_probe_state gauge`,
		`ze_probe_state{about="reach",probe="lyon",state="down"} 1`,
		`ze_probe_state{about="reach",probe="lyon",state="unreadable"} 0`,
		`ze_probe_state{about="reach",probe="lyon",state="up"} 0`,
		`ze_probe_state{about="reach",probe="paris",state="down"} 0`,
		`ze_probe_state{about="reach",probe="paris",state="unreadable"} 0`,
		`ze_probe_state{about="reach",probe="paris",state="up"} 1`,
	}, exposition(t, reg, "ze_probe_state"))

	metrics.MarkSentObjectsUnreadable(probeBlock)
	second := probeProcess()
	out = send(second, `{`+declareProbes+`,"update":[
		{"name":"ze_probe_state","about":"reach","values":["paris"],"value":0},
		{"name":"ze_probe_runs_total","about":"reach","values":["paris","ok"],"value":2}],
		"complete":[{"target":"probe","about":"reach"}]}`)
	require.Empty(t, out.Refused)
	assert.Equal(t, []string{
		`# TYPE ze_probe_state gauge`,
		`ze_probe_state{about="reach",probe="paris",state="down"} 0`,
		`ze_probe_state{about="reach",probe="paris",state="unreadable"} 0`,
		`ze_probe_state{about="reach",probe="paris",state="up"} 1`,
	}, exposition(t, reg, "ze_probe_state"))
	assert.Contains(t, exposition(t, reg, "ze_probe_runs_total"), `ze_probe_runs_total{about="reach",probe="paris",result="ok"} 6`)

	out = send(second, `{"delete":[{"name":"ze_probe_state","about":"reach","values":["paris"]}],"complete":[{"target":"probe","about":"reach"}]}`)
	require.Empty(t, out.Refused)
	assert.Empty(t, exposition(t, reg, "ze_probe_"))
}

// VALIDATES: a message without the new fields does what it did, also beside a
// subject in the same message, and one refused item leaves the others applied.
// PREVENTS: a third-party plugin of today whose metrics change.
//
// MUTATION: judge an item without an about in publishSubjects.
func TestOldPublishKeepsItsMeaning(t *testing.T) {
	reg, send := probeServer(t)
	proc := probeProcess()
	out := send(proc, `{"declare":[
		{"name":"ze_oldprobe_runs_total","help":"The runs.","kind":"counter-vec","labels":["probe"]},
		{"name":"ze_oldprobe_state","help":"A number.","kind":"gauge"}],
		"update":[{"name":"ze_oldprobe_runs_total","values":["paris"],"value":3},{"name":"ze_oldprobe_state","value":7}]}`)
	require.Empty(t, out.Refused)
	assert.Equal(t, []string{
		`# TYPE ze_oldprobe_runs_total counter`, `ze_oldprobe_runs_total{probe="paris"} 3`,
		`# TYPE ze_oldprobe_state gauge`, `ze_oldprobe_state 7`,
	}, exposition(t, reg, "ze_oldprobe_"))

	out = send(proc, `{`+declareProbes+`,
		"delete":[{"name":"ze_oldprobe_runs_total","values":["paris"]}],
		"update":[{"name":"ze_oldprobe_state","value":8},
			{"name":"ze_probe_state","about":"reach","values":["paris"],"value":3},
			{"name":"ze_probe_state","about":"reach","values":["lyon"],"value":2}]}`)
	require.Len(t, out.Refused, 1)
	assert.Equal(t, "ze_probe_state", out.Refused[0].Name)
	assert.Equal(t, "reach", out.Refused[0].About)
	assert.Equal(t, []string{"paris"}, out.Refused[0].Values)
	assert.Equal(t, []string{`# TYPE ze_oldprobe_state gauge`, `ze_oldprobe_state 8`}, exposition(t, reg, "ze_oldprobe_"))
	assert.Contains(t, exposition(t, reg, "ze_probe_state"), `ze_probe_state{about="reach",probe="lyon",state="unreadable"} 1`)
}

// VALIDATES: an older process of a plugin can no longer publish once another one
// has its place.
// PREVENTS: a message that was on its way when its process was replaced.
//
// MUTATION: drop refuseMetricsOf from opMetricsPublish.
func TestReplacedProcessCannotPublish(t *testing.T) {
	s := metricsTestServer(t, metrics.NewPrometheusRegistry())
	pm := process.NewProcessManager([]plugin.PluginConfig{{Name: probeBlock, Run: "a program"}})
	s.procManager.Store(pm)
	t.Cleanup(func() { metrics.RemoveSentObjects(probeBlock) })
	old, live := probeProcess(), probeProcess()
	message := json.RawMessage(`{` + declareProbes + `}`)

	require.NoError(t, pm.Add(probeBlock, old))
	_, err := s.opMetricsPublish(t.Context(), old, message)
	require.NoError(t, err)
	require.NoError(t, pm.Add(probeBlock, live))
	_, err = s.opMetricsPublish(t.Context(), old, message)
	require.ErrorContains(t, err, "another process")
	_, err = s.opMetricsPublish(t.Context(), live, message)
	require.NoError(t, err)
	require.NoError(t, pm.Remove(probeBlock))
	_, err = s.opMetricsPublish(t.Context(), live, message)
	require.ErrorContains(t, err, "stopped")
}

// VALIDATES: once a plugin is unconfigured, delayed metrics-publish RPCs are
// refused without re-inserting zombie series or retaining pluginMetricSet maps.
// PREVENTS: TOCTOU after Unconfigure returning nil and leaking zombie metrics.
func TestUnconfiguredProcessCannotPublishOrLeak(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	reg.RegisterSubjects()
	s := metricsTestServer(t, reg)
	pm := process.NewProcessManager([]plugin.PluginConfig{{Name: probeBlock, Run: "a program"}})
	s.procManager.Store(pm)
	t.Cleanup(func() { metrics.RemoveSentObjects(probeBlock) })

	proc := probeProcess()
	require.NoError(t, pm.Add(probeBlock, proc))
	_, err := s.opMetricsPublish(t.Context(), proc, json.RawMessage(`{`+declareProbes+`,"update":[
		{"name":"ze_probe_state","about":"reach","values":["paris"],"value":0}]}`))
	require.NoError(t, err)
	require.NotEmpty(t, exposition(t, reg, "ze_probe_"))

	require.NoError(t, pm.Remove(probeBlock))
	s.unconfigurePlugin(pm, probeBlock)
	assert.Empty(t, exposition(t, reg, "ze_probe_"))

	_, err = s.opMetricsPublish(t.Context(), proc, json.RawMessage(`{`+declareProbes+`,"update":[
		{"name":"ze_probe_state","about":"reach","values":["paris"],"value":0}]}`))
	require.ErrorContains(t, err, "no longer configured")
	assert.Empty(t, exposition(t, reg, "ze_probe_"))

	s.pluginMetrics.mu.Lock()
	_, hasSender := s.pluginMetrics.senders[probeBlock]
	_, hasNames := s.pluginMetrics.names[probeBlock]
	_, hasSeries := s.pluginMetrics.series[probeBlock]
	_, hasOctets := s.pluginMetrics.octets[probeBlock]
	s.pluginMetrics.mu.Unlock()
	assert.False(t, hasSender)
	assert.False(t, hasNames)
	assert.False(t, hasSeries)
	assert.False(t, hasOctets)
}

// VALIDATES: a delayed publish from a replaced process is rejected before it
// can overwrite set.senders[name], keeping the replacement process's sender and
// Complete tracking intact.
// PREVENTS: old-process publish clobbering the new process's SubjectSender.
func TestDelayedOldProcessDoesNotOverwriteReplacementSender(t *testing.T) {
	reg := metrics.NewPrometheusRegistry()
	reg.RegisterSubjects()
	s := metricsTestServer(t, reg)
	pm := process.NewProcessManager([]plugin.PluginConfig{{Name: probeBlock, Run: "a program"}})
	s.procManager.Store(pm)
	t.Cleanup(func() { metrics.RemoveSentObjects(probeBlock) })

	oldProc, liveProc := probeProcess(), probeProcess()
	require.NoError(t, pm.Add(probeBlock, oldProc))
	_, err := s.opMetricsPublish(t.Context(), oldProc, json.RawMessage(`{`+declareProbes+`,"update":[
		{"name":"ze_probe_state","about":"reach","values":["lyon"],"value":0}]}`))
	require.NoError(t, err)

	require.NoError(t, pm.Add(probeBlock, liveProc))
	_, err = s.opMetricsPublish(t.Context(), liveProc, json.RawMessage(`{`+declareProbes+`,"update":[
		{"name":"ze_probe_state","about":"reach","values":["paris"],"value":0}]}`))
	require.NoError(t, err)

	_, err = s.opMetricsPublish(t.Context(), oldProc, json.RawMessage(`{`+declareProbes+`,"update":[
		{"name":"ze_probe_state","about":"reach","values":["lyon"],"value":0}]}`))
	require.ErrorContains(t, err, "another process")

	s.pluginMetrics.mu.Lock()
	kept := s.pluginMetrics.senders[probeBlock].proc
	s.pluginMetrics.mu.Unlock()
	require.Same(t, liveProc, kept)

	_, err = s.opMetricsPublish(t.Context(), liveProc, json.RawMessage(`{"complete":[{"target":"probe","about":"reach"}]}`))
	require.NoError(t, err)
	assert.Contains(t, exposition(t, reg, "ze_probe_state"), `ze_probe_state{about="reach",probe="paris",state="up"} 1`)
	assert.NotContains(t, exposition(t, reg, "ze_probe_state"), `probe="lyon"`)
}

// publishItems gives one message to the set and answers what it refused. It does
// not apply the values, which the registry of a test does not need.
func publishItems(t *testing.T, set *pluginMetricSet, sender *metrics.SubjectSender, in *rpc.MetricsPublishInput) []rpc.MetricRefusal {
	t.Helper()
	out, _, err := set.publish(probeBlock, sender, in)
	require.NoError(t, err)
	require.False(t, out.Unavailable)
	return out.Refused
}

func limitedSet(t *testing.T) (*pluginMetricSet, *metrics.SubjectSender) {
	t.Helper()
	set := &pluginMetricSet{}
	set.setRegistry(metrics.NewPrometheusRegistry())
	t.Cleanup(func() { metrics.RemoveSentObjects(probeBlock) })
	sender := set.senderOf(probeProcess())
	require.Empty(t, publishItems(t, set, sender, &rpc.MetricsPublishInput{Declare: []rpc.MetricDeclaration{
		{Name: "ze_probe_state", About: "reach", Help: "The state.", Kind: rpc.MetricStateVec, Labels: []string{"probe"}, States: []string{"up", "unreadable"}},
		{Name: "ze_oldprobe_runs_total", Help: "The runs.", Kind: rpc.MetricCounterVec, Labels: []string{"probe"}},
	}}))
	return set, sender
}

func oldProbe(name string) rpc.MetricUpdate {
	return rpc.MetricUpdate{Name: "ze_oldprobe_runs_total", Values: []string{name}, Value: 1}
}

func stateProbe(name string) rpc.MetricUpdate {
	return rpc.MetricUpdate{Name: "ze_probe_state", About: "reach", Values: []string{name}}
}

// VALIDATES: AC-18: a plugin holds 262,144 series, its subjects and its other
// metrics counted together. The next one of either is refused, and what it holds
// can still change.
// PREVENTS: a second limit beside the first, which would double the memory.
//
// MUTATION: leave the use of the subjects out of pluginMetricSet.update, or the
// series of the plugin out of the room in publishSubjects.
func TestSeriesLimitOfOnePlugin(t *testing.T) {
	require.Equal(t, 262_144, rpc.MetricsSeriesMax)
	set, sender := limitedSet(t)
	in := &rpc.MetricsPublishInput{Update: []rpc.MetricUpdate{stateProbe("paris")}}
	for i := range rpc.MetricsSeriesMax - 1 {
		in.Update = append(in.Update, oldProbe(fmt.Sprint(i)))
	}
	require.Empty(t, publishItems(t, set, sender, in), "the last series that fits")

	refused := publishItems(t, set, sender, &rpc.MetricsPublishInput{Update: []rpc.MetricUpdate{
		oldProbe("one more"), stateProbe("lyon"), oldProbe("0"), stateProbe("paris"),
	}})
	require.Len(t, refused, 2)
	assert.ElementsMatch(t, []string{"one more", "lyon"}, []string{refused[0].Values[0], refused[1].Values[0]})
}

// VALIDATES: the label values of one plugin have at most 16,777,216 octets.
// PREVENTS: 262,144 series with 16 values of 256 octets each, a gibibyte.
//
// MUTATION: leave octets out of pluginMetricSet.update or of the room in
// publishSubjects.
func TestOctetLimitOfOnePlugin(t *testing.T) {
	require.Equal(t, 16_777_216, rpc.MetricsOctetsMax)
	set, sender := limitedSet(t)
	in := &rpc.MetricsPublishInput{}
	for i := range rpc.MetricsOctetsMax / rpc.MetricLabelValueMax {
		name := fmt.Sprint(i)
		in.Update = append(in.Update, oldProbe(name+strings.Repeat("x", rpc.MetricLabelValueMax-len(name))))
	}
	require.Empty(t, publishItems(t, set, sender, in), "the last octet that fits")
	refused := publishItems(t, set, sender, &rpc.MetricsPublishInput{Update: []rpc.MetricUpdate{oldProbe("a"), stateProbe("b")}})
	require.Len(t, refused, 2)

	// A series that goes makes room again.
	first := in.Update[0]
	require.Empty(t, publishItems(t, set, sender, &rpc.MetricsPublishInput{
		Delete: []rpc.MetricSeries{{Name: first.Name, Values: first.Values}}, Update: []rpc.MetricUpdate{oldProbe("a")},
	}))
}
