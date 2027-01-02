package iface

import "testing"

const appliesStartedLine = `ze_daemon_applies_total{about="interfaces",result="started"}`

// VALIDATES: ze_daemon_applies_total has the line of the interfaces under that exact
// name, at 0 before the first apply, and countConfigApply increments it. No raw
// counter of the old name is registered beside it.
//
// PREVENTS: the instrument gap that made a red functional test cost three QEMU
// boots on 2026-09-03. Nothing in this component published whether a config
// apply had happened, so "the reload no longer holds the lock" could be
// believed for hours without anything able to contradict it. A counter that is
// shown under a different name, or that no call site increments, is the
// same gap with a metric-shaped hole in it.
//
// MUTATION: drop applies.Inc from countConfigApply, and it stays at 0.
func TestConfigAppliesCounterIsRegisteredAndCounts(t *testing.T) {
	isolateMetricObjects(t)
	reg := bindCapturingMetrics(t)
	if _, old := reg.counters["ze_iface_config_apply_started_total"]; old {
		t.Fatalf("the old counter is registered too; registry has %v", counterNames(reg))
	}
	startDaemonMetrics()

	if got := scrapeSubjects(t).number(t, appliesStartedLine); got != 0 {
		t.Fatalf("a fresh counter reads %v, want 0", got)
	}

	countConfigApply()
	countConfigApply()

	if got := scrapeSubjects(t).number(t, appliesStartedLine); got != 2 {
		t.Errorf("after two applies the counter reads %v, want 2", got)
	}
}

// VALIDATES: countConfigApply is safe before the plugin said that it runs, and
// with no registry, and that count brings no line.
//
// A handle that is used without the answer of CounterOf would count where
// nothing shows it, or die here on a nil handle.
//
// MUTATION: call startDaemonMetrics in countConfigApply, and the line is there.
func TestConfigAppliesCounterSurvivesAnUnboundRegistry(t *testing.T) {
	isolateMetricObjects(t)
	ifaceMetricsPtr.Store(nil)
	countConfigApply()
	if _, shown := scrapeSubjects(t)[appliesStartedLine]; shown {
		t.Error("an apply before the start of the plugin gave Ze its object")
	}
}

func counterNames(reg *capturingGaugeRegistry) []string {
	names := make([]string, 0, len(reg.counters))
	for name := range reg.counters {
		names = append(names, name)
	}
	return names
}
