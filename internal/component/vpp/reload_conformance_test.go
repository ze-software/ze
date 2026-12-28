// Design: docs/architecture/plugin/plugin-system.md -- VPP reload conformance and stats hot-reload tests

package vpp_test

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/test/vppstub"
)

const testVPPConformanceTimeout = 10 * time.Second

func wireVPPConformanceEmulator(t *testing.T) **vppstub.Server {
	t.Helper()
	var current *vppstub.Server
	restore := vppcomp.RegisterConformanceEmulatorStarter(func(ctx context.Context, initialIPTables ...uint32) (vppcomp.ConformanceEmulator, error) {
		srv, err := vppstub.Start(ctx, vppstub.Options{
			Strict:          true,
			InitialIPTables: initialIPTables,
		})
		if err != nil {
			return nil, err
		}
		current = srv
		return srv, nil
	})
	t.Cleanup(restore)
	return &current
}

func vppStatsOnlyTree(pollInterval string, groups []any) map[string]any {
	return map[string]any{
		"vpp": map[string]any{
			"enabled":  "true",
			"external": "true",
			"lcp": map[string]any{
				"netns": "ze-stats-same",
			},
			"stats": map[string]any{
				"poll-interval": pollInterval,
				"groups":        groups,
			},
		},
	}
}

func TestVPPFixtureFailsClosedWithoutEmulatorStarter(t *testing.T) {
	restore := vppcomp.RegisterConformanceEmulatorStarter(nil)
	t.Cleanup(restore)

	fix, ok := registry.ReloadConformanceFor("vpp")
	if !ok {
		t.Fatal("vpp reload conformance fixture is not registered")
	}
	_, err := fix.NewHarness()
	if err == nil {
		t.Fatal("expected NewHarness to fail closed when no emulator starter is registered")
	}
	if !strings.Contains(err.Error(), "no conformance emulator starter") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestVPPConformanceHotReloadStatsInPlace(t *testing.T) {
	srvPtr := wireVPPConformanceEmulator(t)

	fix, ok := registry.ReloadConformanceFor("vpp")
	if !ok {
		t.Fatal("vpp reload conformance fixture is not registered")
	}

	treeA := vppStatsOnlyTree("15", []any{vppcomp.StatGroupInterfaces, vppcomp.StatGroupErrors})
	treeB := vppStatsOnlyTree("45", []any{vppcomp.StatGroupInterfaces, vppcomp.StatGroupNodes, vppcomp.StatGroupSystem})

	h, err := fix.NewHarness()
	if err != nil {
		if runtime.GOOS != "linux" {
			if errors.Is(err, registry.ErrReloadConformancePrerequisite) {
				t.Skip(err.Error())
			}
		}
		t.Fatalf("NewHarness: %v", err)
	}
	defer func() {
		if cerr := h.Close(); cerr != nil {
			t.Errorf("harness Close: %v", cerr)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), testVPPConformanceTimeout)
	defer cancel()

	if err := h.Apply(ctx, treeA); err != nil {
		t.Fatalf("apply initial stats tree A: %v", err)
	}
	obsA1, err := h.Observe(ctx)
	if err != nil {
		t.Fatalf("observe stats tree A: %v", err)
	}
	conn := vppcomp.GetActiveConnector()
	if conn == nil {
		t.Fatal("active connector is nil after initial apply")
	}
	initialGen, err := conn.ConnectionGeneration()
	if err != nil {
		t.Fatalf("initial ConnectionGeneration: %v", err)
	}
	if (*srvPtr).SockclntCreateCount() != 1 {
		t.Fatalf("initial sockclnt_create count = %d, want 1", (*srvPtr).SockclntCreateCount())
	}

	if err := h.Apply(ctx, treeB); err != nil {
		t.Fatalf("hot-reload stats tree B: %v", err)
	}
	obsB, err := h.Observe(ctx)
	if err != nil {
		t.Fatalf("observe stats tree B: %v", err)
	}
	if reflect.DeepEqual(obsA1, obsB) {
		t.Fatalf("stats hot-reload did not change observed state: %#v", obsB)
	}
	genAfterB, err := conn.ConnectionGeneration()
	if err != nil {
		t.Fatalf("ConnectionGeneration after B: %v", err)
	}
	if genAfterB != initialGen {
		t.Fatalf("stats hot-reload replaced VPP connection: gen %d -> %d, want %d", initialGen, genAfterB, initialGen)
	}
	if (*srvPtr).SockclntCreateCount() != 1 {
		t.Fatalf("sockclnt_create count after stats hot-reload = %d, want 1", (*srvPtr).SockclntCreateCount())
	}

	if err := h.Apply(ctx, treeA); err != nil {
		t.Fatalf("rollback stats tree A: %v", err)
	}
	obsRollback, err := h.Observe(ctx)
	if err != nil {
		t.Fatalf("observe after rollback to A: %v", err)
	}
	if !reflect.DeepEqual(obsRollback, obsA1) {
		t.Fatalf("after stats rollback:\n got %#v\nwant %#v", obsRollback, obsA1)
	}
	genAfterRollback, err := conn.ConnectionGeneration()
	if err != nil {
		t.Fatalf("ConnectionGeneration after rollback: %v", err)
	}
	if genAfterRollback != initialGen {
		t.Fatalf("stats rollback replaced VPP connection: gen %d -> %d, want %d", initialGen, genAfterRollback, initialGen)
	}
	if (*srvPtr).SockclntCreateCount() != 1 {
		t.Fatalf("sockclnt_create count after stats rollback = %d, want 1", (*srvPtr).SockclntCreateCount())
	}
}
