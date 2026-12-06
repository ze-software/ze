// Design: docs/architecture/plugin/plugin-system.md -- narrow value accessors avoid YANG cloning.
// Related: registry.go -- ExitConfirmsCleanup, RunsInProcessOnly, InternalRunnerHooks, ConfigReadsOf, ConfigRootsOf, ConfigSectionRootsOf, StartupDepsOf.

package registry

import (
	"net"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/ze"
)

// TestNarrowAccessorsAvoidFullHandouts verifies that the boot-path value
// accessors return accurate, detached metadata without incrementing
// FullHandouts (no YANG module deep clone).
//
// VALIDATES: ExitConfirmsCleanup, RunsInProcessOnly, InternalRunnerHooks,
// ConfigReadsOf, ConfigRootsOf, ConfigSectionRootsOf, and StartupDepsOf return
// the registered fields, detach slices from registry storage, handle unknown
// names safely, and never increment FullHandouts.
// PREVENTS: Boot-path callers falling back to full-YANG Lookup/All reflection
// clones or exposing mutable registry slices.
func TestNarrowAccessorsAvoidFullHandouts(t *testing.T) {
	saved := Snapshot()
	t.Cleanup(func() { Restore(saved) })
	Reset()

	const (
		sampleName = "narrow-sample"
		absentName = "absent"
		mutatedVal = "mutated"
		rootOwned  = "narrow/root"
		rootRead   = "pki"
		depHard    = "dep-hard"
		depOpt     = "dep-opt"
		afterPeer  = "after-peer"
	)

	var engineCalled, loggerCalled, metricsCalled, busCalled, serverCalled bool
	reg := validReg(sampleName)
	reg.YANG = &model.Module{Name: "ze-narrow-sample"}
	reg.ExitConfirmsCleanup = true
	reg.RunsInProcessOnly = true
	reg.ConfigRoots = []string{rootOwned}
	reg.ConfigReads = []string{rootRead}
	reg.Dependencies = []string{depHard}
	reg.OptionalDependencies = []string{depOpt}
	reg.StartAfter = []string{afterPeer}
	reg.ConfigNeeds = []ConfigNeed{{
		Path:      []string{"narrow", "enable"},
		Value:     "true",
		Providers: []string{depOpt},
	}}
	reg.RunEngine = func(net.Conn) int {
		engineCalled = true
		return 0
	}
	reg.ConfigureEngineLogger = func(string) { loggerCalled = true }
	reg.ConfigureMetrics = func(metrics.Registry) { metricsCalled = true }
	reg.ConfigureEventBus = func(ze.EventBus) { busCalled = true }
	reg.ConfigurePluginServer = func(PluginServerAccessor) { serverCalled = true }

	if err := Register(reg); err != nil {
		t.Fatalf("Register: %v", err)
	}

	before := FullHandouts()

	if !ExitConfirmsCleanup(sampleName) {
		t.Fatal("ExitConfirmsCleanup(sample) = false, want true")
	}
	if ExitConfirmsCleanup(absentName) {
		t.Fatal("ExitConfirmsCleanup(absent) = true, want false")
	}

	inProcessOnly, registered := RunsInProcessOnly(sampleName)
	if !registered || !inProcessOnly {
		t.Fatalf("RunsInProcessOnly(sample) = (%v, %v), want (true, true)", inProcessOnly, registered)
	}
	inProcessOnly, registered = RunsInProcessOnly(absentName)
	if registered || inProcessOnly {
		t.Fatalf("RunsInProcessOnly(absent) = (%v, %v), want (false, false)", inProcessOnly, registered)
	}

	hooks, ok := InternalRunnerHooks(sampleName)
	if !ok {
		t.Fatal("InternalRunnerHooks(sample) ok = false, want true")
	}
	hooks.ConfigureEngineLogger("narrow.sample")
	hooks.ConfigureMetrics(nil)
	hooks.ConfigureEventBus(nil)
	hooks.ConfigurePluginServer(nil)
	if code := hooks.RunEngine(nil); code != 0 {
		t.Fatalf("RunEngine returned %d, want 0", code)
	}
	if !engineCalled || !loggerCalled || !metricsCalled || !busCalled || !serverCalled {
		t.Fatalf("callbacks not invoked: engine=%v logger=%v metrics=%v bus=%v server=%v",
			engineCalled, loggerCalled, metricsCalled, busCalled, serverCalled)
	}
	if _, ok := InternalRunnerHooks(absentName); ok {
		t.Fatal("InternalRunnerHooks(absent) ok = true, want false")
	}

	reads := ConfigReadsOf(sampleName)
	if !slices.Equal(reads, []string{rootRead}) {
		t.Fatalf("ConfigReadsOf = %v, want [%s]", reads, rootRead)
	}
	reads[0] = mutatedVal
	if !slices.Equal(ConfigReadsOf(sampleName), []string{rootRead}) {
		t.Fatal("mutating ConfigReadsOf result affected registry state")
	}
	if got := ConfigReadsOf(absentName); got != nil {
		t.Fatalf("ConfigReadsOf(absent) = %v, want nil", got)
	}

	roots := ConfigRootsOf(sampleName)
	if !slices.Equal(roots, []string{rootOwned}) {
		t.Fatalf("ConfigRootsOf = %v, want [%s]", roots, rootOwned)
	}
	roots[0] = mutatedVal
	if !slices.Equal(ConfigRootsOf(sampleName), []string{rootOwned}) {
		t.Fatal("mutating ConfigRootsOf result affected registry state")
	}
	if got := ConfigRootsOf(absentName); got != nil {
		t.Fatalf("ConfigRootsOf(absent) = %v, want nil", got)
	}

	sectionRoots := ConfigSectionRootsOf(sampleName)
	if !slices.Equal(sectionRoots, []string{rootOwned, rootRead}) {
		t.Fatalf("ConfigSectionRootsOf = %v, want [%s %s]", sectionRoots, rootOwned, rootRead)
	}
	if got := ConfigSectionRootsOf(absentName); got != nil {
		t.Fatalf("ConfigSectionRootsOf(absent) = %v, want nil", got)
	}

	deps, ok := StartupDepsOf(sampleName)
	if !ok {
		t.Fatal("StartupDepsOf(sample) ok = false, want true")
	}
	if deps.Name != sampleName {
		t.Fatalf("StartupDeps.Name = %q, want %s", deps.Name, sampleName)
	}
	if !slices.Equal(deps.Dependencies, []string{depHard}) {
		t.Fatalf("StartupDeps.Dependencies = %v, want [%s]", deps.Dependencies, depHard)
	}
	if !slices.Equal(deps.OptionalDependencies, []string{depOpt}) {
		t.Fatalf("StartupDeps.OptionalDependencies = %v, want [%s]", deps.OptionalDependencies, depOpt)
	}
	if !slices.Equal(deps.StartAfter, []string{afterPeer}) {
		t.Fatalf("StartupDeps.StartAfter = %v, want [%s]", deps.StartAfter, afterPeer)
	}
	if len(deps.ConfigNeeds) != 1 || !slices.Equal(deps.ConfigNeeds[0].Providers, []string{depOpt}) {
		t.Fatalf("StartupDeps.ConfigNeeds = %+v", deps.ConfigNeeds)
	}
	// Mutate returned slices and confirm stored slices stay intact.
	deps.Dependencies[0] = mutatedVal
	deps.OptionalDependencies[0] = mutatedVal
	deps.StartAfter[0] = mutatedVal
	deps.ConfigNeeds[0].Path[0] = mutatedVal
	deps.ConfigNeeds[0].Providers[0] = mutatedVal

	fresh, ok := StartupDepsOf(sampleName)
	if !ok {
		t.Fatal("second StartupDepsOf(sample) ok = false, want true")
	}
	if fresh.Dependencies[0] != depHard || fresh.OptionalDependencies[0] != depOpt ||
		fresh.StartAfter[0] != afterPeer || fresh.ConfigNeeds[0].Path[0] != "narrow" ||
		fresh.ConfigNeeds[0].Providers[0] != depOpt {
		t.Fatalf("mutating StartupDeps affected registry state: %+v", fresh)
	}
	if _, ok := StartupDepsOf(absentName); ok {
		t.Fatal("StartupDepsOf(absent) ok = true, want false")
	}

	if after := FullHandouts(); after != before {
		t.Fatalf("narrow accessors incremented FullHandouts by %d (before=%d after=%d), want 0",
			after-before, before, after)
	}
}
