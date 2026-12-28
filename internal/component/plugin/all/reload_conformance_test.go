// Design: docs/architecture/plugin/plugin-system.md -- registration fields
// Related: ../registry/reload_conformance.go -- ReloadConformanceFixture, RegisterReloadConformance

package all

import (
	"context"
	"net"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

const reloadConformanceTimeout = 10 * time.Second

func isVPPGatedParticipant(name string) bool {
	tags, gated := registry.GatedPluginTags(name)
	return gated && slices.Contains(tags, "ze_vpp")
}

func collectConformanceParticipants(logf func(string, ...any)) (tested, exempt, missing []string) {
	for _, reg := range registry.All() {
		if len(reg.ConfigRoots) == 0 {
			continue
		}
		if isVPPGatedParticipant(reg.Name) {
			if logf != nil {
				tags, _ := registry.GatedPluginTags(reg.Name)
				logf("exempt VPP-gated participant %s (tags=%v: post-release)", reg.Name, tags)
			}
			exempt = append(exempt, reg.Name)
			continue
		}
		if _, ok := registry.ReloadConformanceFor(reg.Name); !ok {
			missing = append(missing, reg.Name)
			continue
		}
		tested = append(tested, reg.Name)
	}
	slices.Sort(tested)
	slices.Sort(exempt)
	slices.Sort(missing)
	return tested, exempt, missing
}

func isEmptyObservedState(obs any) bool {
	if obs == nil {
		return true
	}
	v := reflect.ValueOf(obs)
	switch v.Kind() {
	case reflect.Map, reflect.Slice, reflect.Array, reflect.String:
		return v.Len() == 0
	case reflect.Pointer, reflect.Interface:
		return v.IsNil()
	default:
		return false
	}
}

func runSingleStepFresh(t *testing.T, fix registry.ReloadConformanceFixture, tree map[string]any) any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), reloadConformanceTimeout)
	defer cancel()

	h, err := fix.NewHarness()
	if err != nil {
		t.Fatalf("NewHarness: %v", err)
	}
	defer func() {
		if cerr := h.Close(); cerr != nil {
			t.Errorf("harness Close: %v", cerr)
		}
	}()
	if err := h.Apply(ctx, tree); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	obs, err := h.Observe(ctx)
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	return obs
}

func runParticipantRoundTrip(t *testing.T, name string, fix registry.ReloadConformanceFixture) {
	t.Helper()
	baseTreeA, _ := fix.Trees()
	_, baseTreeB := fix.Trees()
	if len(baseTreeA) == 0 || len(baseTreeB) == 0 {
		t.Fatalf("%s: conformance fixture returned empty config tree(s)", name)
	}
	baseA := runSingleStepFresh(t, fix, baseTreeA)
	baseB := runSingleStepFresh(t, fix, baseTreeB)
	if isEmptyObservedState(baseA) || isEmptyObservedState(baseB) {
		t.Fatalf("%s: baseline observed state is empty (A=%#v, B=%#v)", name, baseA, baseB)
	}
	if reflect.DeepEqual(baseA, baseB) {
		t.Fatalf("%s: baseline A equals baseline B (%#v): fixture must distinguish two configurations", name, baseA)
	}

	ctx, cancel := context.WithTimeout(context.Background(), reloadConformanceTimeout)
	defer cancel()

	h, err := fix.NewHarness()
	if err != nil {
		t.Fatalf("NewHarness (round-trip): %v", err)
	}
	treeA1, treeB1 := fix.Trees()
	treeA2, _ := fix.Trees()

	if err := h.Apply(ctx, treeA1); err != nil {
		_ = h.Close()
		t.Fatalf("apply A: %v", err)
	}
	gotA1, err := h.Observe(ctx)
	if err != nil {
		_ = h.Close()
		t.Fatalf("observe after apply A: %v", err)
	}
	if !reflect.DeepEqual(gotA1, baseA) {
		_ = h.Close()
		t.Fatalf("after apply A:\n got %#v\nwant %#v", gotA1, baseA)
	}

	if err := h.Apply(ctx, treeB1); err != nil {
		_ = h.Close()
		t.Fatalf("apply B: %v", err)
	}
	gotB1, err := h.Observe(ctx)
	if err != nil {
		_ = h.Close()
		t.Fatalf("observe after apply B: %v", err)
	}
	if !reflect.DeepEqual(gotB1, baseB) {
		_ = h.Close()
		t.Fatalf("after apply B:\n got %#v\nwant %#v", gotB1, baseB)
	}

	if err := h.Apply(ctx, treeA2); err != nil {
		_ = h.Close()
		t.Fatalf("rollback to A: %v", err)
	}
	gotRollback, err := h.Observe(ctx)
	if err != nil {
		_ = h.Close()
		t.Fatalf("observe after rollback to A: %v", err)
	}
	if !reflect.DeepEqual(gotRollback, baseA) {
		_ = h.Close()
		t.Fatalf("after rollback to A:\n got %#v\nwant %#v", gotRollback, baseA)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("close before restart: %v", err)
	}

	restartTreeA, _ := fix.Trees()
	gotRestart := runSingleStepFresh(t, fix, restartTreeA)
	if !reflect.DeepEqual(gotRestart, baseA) {
		t.Fatalf("after restart with A:\n got %#v\nwant %#v", gotRestart, baseA)
	}
}

// TestEveryParticipantRoundTripsApplyRollbackRestart verifies AC-1, AC-2, and
// AC-5: every registered plugin declaring non-empty ConfigRoots (except
// ze_vpp-gated participants exempt for post-release) registers a reload
// conformance fixture and round-trips apply A, apply B, rollback to A, and
// restart with A matching fresh baselines.
func TestEveryParticipantRoundTripsApplyRollbackRestart(t *testing.T) {
	tested, _, missing := collectConformanceParticipants(t.Logf)
	if len(missing) > 0 {
		t.Errorf("registered ConfigRoots participants missing reload conformance fixture (%d): %v", len(missing), missing)
	}
	for _, name := range tested {
		fix, ok := registry.ReloadConformanceFor(name)
		if !ok {
			t.Fatalf("participant %s disappeared from reload conformance registry", name)
		}
		t.Run(name, func(t *testing.T) {
			runParticipantRoundTrip(t, name, fix)
		})
	}
}

// TestConformanceTestFailsNamingUnregisteredParticipant verifies AC-1: a
// registered plugin with ConfigRoots and no reload conformance fixture is
// reported by name as missing.
func TestConformanceTestFailsNamingUnregisteredParticipant(t *testing.T) {
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })
	registry.Reset()

	const syntheticName = "test-unregistered-conformance-participant"
	if err := registry.Register(registry.Registration{
		Name:        syntheticName,
		Description: "synthetic test plugin without conformance fixture",
		ConfigRoots: []string{"test-unregistered-root"},
		CLIHandler:  func([]string) int { return 0 },
		RunEngine:   func(net.Conn) int { return 0 },
	}); err != nil {
		t.Fatalf("Register synthetic plugin: %v", err)
	}

	_, _, missing := collectConformanceParticipants(nil)
	if !slices.Contains(missing, syntheticName) {
		t.Fatalf("missing = %v, want %q named as missing fixture", missing, syntheticName)
	}
}

// TestConformanceExemptsOnlyVPPGatedParticipants verifies AC-5: only
// participants whose registry.GatedPluginTags carry ze_vpp are exempt from
// reload conformance in this release.
func TestConformanceExemptsOnlyVPPGatedParticipants(t *testing.T) {
	_, exempt, _ := collectConformanceParticipants(nil)

	var wantExempt []string
	for _, reg := range registry.All() {
		if len(reg.ConfigRoots) == 0 {
			continue
		}
		if tags, gated := registry.GatedPluginTags(reg.Name); gated && slices.Contains(tags, "ze_vpp") {
			wantExempt = append(wantExempt, reg.Name)
		}
	}
	slices.Sort(wantExempt)
	if !slices.Equal(exempt, wantExempt) {
		t.Fatalf("exempt participants = %v, want exact ze_vpp-gated ConfigRoots set %v", exempt, wantExempt)
	}
}
