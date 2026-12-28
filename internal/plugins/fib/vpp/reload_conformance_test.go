// Design: docs/architecture/plugin/plugin-system.md -- fib-vpp reload conformance and table-id transition tests

package fibvpp_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/test/vppstub"
)

const testFibVPPConformanceTimeout = 10 * time.Second

func wireFibVPPConformanceEmulator(t *testing.T, initialIPTables ...uint32) **vppstub.Server {
	t.Helper()
	var current *vppstub.Server
	restore := vppcomp.RegisterConformanceEmulatorStarter(func(ctx context.Context, extraTables ...uint32) (vppcomp.ConformanceEmulator, error) {
		tables := make([]uint32, 0, len(initialIPTables)+len(extraTables))
		tables = append(tables, initialIPTables...)
		tables = append(tables, extraTables...)
		srv, err := vppstub.Start(ctx, vppstub.Options{
			Strict:          true,
			InitialIPTables: tables,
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

func fibVPPTableTree(tableID string) map[string]any {
	return map[string]any{
		"fib": map[string]any{
			"vpp": map[string]any{
				"table-id":          tableID,
				"batch-size":        "32",
				"batch-interval-ms": "15",
			},
		},
	}
}

func TestFibVPPFixtureFailsClosedWithoutEmulatorStarter(t *testing.T) {
	restore := vppcomp.RegisterConformanceEmulatorStarter(nil)
	t.Cleanup(restore)

	fix, ok := registry.ReloadConformanceFor("fib-vpp")
	if !ok {
		t.Fatal("fib-vpp reload conformance fixture is not registered")
	}
	_, err := fix.NewHarness()
	if err == nil {
		t.Fatal("expected NewHarness to fail closed when no emulator starter is registered")
	}
	if !strings.Contains(err.Error(), "no conformance emulator starter") {
		t.Fatalf("unexpected error: %v", err)
	}
}

// TestFibVPPConformanceTableIDPendingThenRestart proves that committing a
// table-id change raises doctor-fib-vpp-table-id-pending at runtime, rolling
// back clears it, and restarting the plugin on the new table opens the writer
// on table 7 cleanly without diagnostics or GoVPP strict errors.
func TestFibVPPConformanceTableIDPendingThenRestart(t *testing.T) {
	srvPtr := wireFibVPPConformanceEmulator(t, 7)

	fix, ok := registry.ReloadConformanceFor("fib-vpp")
	if !ok {
		t.Fatal("fib-vpp reload conformance fixture is not registered")
	}

	treeZero := fibVPPTableTree("0")
	treeSeven := fibVPPTableTree("7")

	h, err := fix.NewHarness()
	if err != nil {
		if runtime.GOOS != "linux" {
			if errors.Is(err, registry.ErrReloadConformancePrerequisite) {
				t.Skip(err.Error())
			}
		}
		t.Fatalf("NewHarness: %v", err)
	}
	closed := false
	defer func() {
		if !closed {
			if cerr := h.Close(); cerr != nil {
				t.Errorf("harness Close: %v", cerr)
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), testFibVPPConformanceTimeout)
	defer cancel()

	if err := h.Apply(ctx, treeZero); err != nil {
		t.Fatalf("apply table 0: %v", err)
	}
	if _, err := h.Observe(ctx); err != nil {
		t.Fatalf("observe initial table 0: %v", err)
	}

	if err := h.Apply(ctx, treeSeven); err != nil {
		t.Fatalf("apply table 7: %v", err)
	}
	_, err = h.Observe(ctx)
	if err == nil {
		t.Fatal("expected Observe after hot-reloading table-id 0 -> 7 to report pending diagnostic")
	}
	if !strings.Contains(err.Error(), "doctor-fib-vpp-table-id-pending") {
		t.Fatalf("expected doctor-fib-vpp-table-id-pending error, got: %v", err)
	}

	// Rollback 7 -> 0 clears the pending doctor diagnostic immediately.
	if err := h.Apply(ctx, treeZero); err != nil {
		t.Fatalf("rollback table 7 -> 0: %v", err)
	}
	if _, err := h.Observe(ctx); err != nil {
		t.Fatalf("observe after rollback to table 0: %v", err)
	}

	// Re-apply table 7 and restart the harness cleanly on table 7.
	if err := h.Apply(ctx, treeSeven); err != nil {
		t.Fatalf("re-apply table 7: %v", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("first harness Close: %v", err)
	}
	closed = true

	h2, err := fix.NewHarness()
	if err != nil {
		t.Fatalf("restarted NewHarness: %v", err)
	}
	defer func() {
		if cerr := h2.Close(); cerr != nil {
			t.Errorf("restarted harness Close: %v", cerr)
		}
	}()

	if err := h2.Apply(ctx, treeSeven); err != nil {
		t.Fatalf("restarted apply table 7: %v", err)
	}
	if _, err := h2.Observe(ctx); err != nil {
		t.Fatalf("observe restarted table 7: %v", err)
	}
	if *srvPtr == nil {
		t.Fatal("expected restarted emulator handle to be recorded")
	}
	if strictErr := (*srvPtr).StrictError(); strictErr != nil {
		t.Fatalf("restarted emulator StrictError: %v", strictErr)
	}
}
