// Design: docs/architecture/config/apply-ordering.md -- isolated registry fixtures

package transaction

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// A restored registry retains earlier components, removes fixture closures and
// remains reusable after subsequent registrations. This test must not parallelize.
func TestOperationRegistrySnapshot(t *testing.T) {
	original := SnapshotOperationRegistry()
	t.Cleanup(func() { RestoreOperationRegistry(original) })
	RestoreOperationRegistry(OperationRegistrySnapshot{})
	registerSnapshotFixtures(t, "retained")
	saved := SnapshotOperationRegistry()
	for range 2 {
		registerSnapshotFixtures(t, "temporary")
		RestoreOperationRegistry(saved)
		if _, ok := OperationDecomposerFor("temporary"); ok {
			t.Fatal("fixture decomposer survived restore")
		}
		fn, ok := OperationDecomposerFor("retained")
		if !ok {
			t.Fatal("earlier decomposer disappeared")
		}
		ops, err := fn(context.Background(), DecomposeRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if len(ops) != 1 {
			t.Fatalf("retained callback returned %v", ops)
		}
		if ops[0].ID != "retained" {
			t.Fatalf("wrong retained callback: %v", ops)
		}
		current := SnapshotOperationRegistry()
		if !reflect.DeepEqual(current.rules, saved.rules) {
			t.Fatal("constraint rules were not restored")
		}
		if !reflect.DeepEqual(current.settlement, saved.settlement) {
			t.Fatal("settlement rules were not restored")
		}
	}
}

// VALIDATES: a snapshot keeps the further roots of each decomposer it holds, and
// a restore removes those a fixture named.
// PREVENTS: a test that leaves a component's decomposer asked for its own root
// alone, or a fixture's further root behind. This test must not parallelize.
func TestOperationRegistrySnapshotKeepsFurtherRoots(t *testing.T) {
	original := SnapshotOperationRegistry()
	t.Cleanup(func() { RestoreOperationRegistry(original) })
	RestoreOperationRegistry(OperationRegistrySnapshot{})
	fn := func(context.Context, DecomposeRequest) ([]ConfigOperation, error) { return nil, nil }
	if err := RegisterOperationDecomposer("retained", fn, "zone"); err != nil {
		t.Fatal(err)
	}
	saved := SnapshotOperationRegistry()
	if err := RegisterOperationDecomposer("temporary", fn, "area"); err != nil {
		t.Fatal(err)
	}
	RestoreOperationRegistry(saved)
	want := map[string][]string{"retained": {"zone"}}
	if got := OperationDecomposerFurtherRoots(); !reflect.DeepEqual(got, want) {
		t.Fatalf("further roots after restore = %v, want %v", got, want)
	}
}

func registerSnapshotFixtures(t *testing.T, id string) {
	t.Helper()
	if err := RegisterOperationDecomposer(id, func(context.Context, DecomposeRequest) ([]ConfigOperation, error) {
		return []ConfigOperation{{ID: id}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	selector := OperationSelector{Type: testOpAddInterface}
	if err := RegisterConstraintRule(ConstraintRule{ID: id, Before: selector, After: selector}); err != nil {
		t.Fatal(err)
	}
	if err := RegisterSettlementRule(SettlementRule{
		ID: id, Operation: selector, Timeout: time.Second,
		Readiness: ConfigOperationReadiness{Namespace: id, EventType: "ready"},
	}); err != nil {
		t.Fatal(err)
	}
}
