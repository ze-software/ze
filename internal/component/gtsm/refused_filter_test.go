// Design: docs/architecture/gtsm.md -- what a refused ze_gtsm table leaves
// Related: gtsm.go -- publishFilter, the call under test

package gtsm

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

var errFilterTableRefused = errors.New("test: the kernel refuses the GTSM table")

// filterRefusingBackend refuses every set that holds the GTSM table.
type filterRefusingBackend struct {
	active []firewall.Table
}

func (b *filterRefusingBackend) Apply(desired []firewall.Table) error {
	for i := range desired {
		if desired[i].Name == filterTableName {
			return errFilterTableRefused
		}
	}
	b.active = append([]firewall.Table{}, desired...)
	return nil
}

func (b *filterRefusingBackend) ListTables() ([]firewall.Table, error) { return b.active, nil }

func (b *filterRefusingBackend) GetCounters(string) ([]firewall.ChainCounters, error) {
	return nil, nil
}

func (b *filterRefusingBackend) Close() error { return nil }

// VALIDATES: a GTSM table that the firewall refuses is reported and not kept.
// PREVENTS: that table staying registered, so that every later firewall change of
// every other owner is refused with it.
func TestRefusedFilterDoesNotBlockTheFirewall(t *testing.T) {
	const (
		backendName = "gtsm-refused"
		otherOwner  = "gtsm-test-other"
	)
	backend := &filterRefusingBackend{}
	if err := firewall.RegisterBackend(backendName, func() (firewall.Backend, error) { return backend, nil }); err != nil {
		t.Fatal(err)
	}
	if err := firewall.LoadBackend(backendName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, owner := range []string{filterOwner, otherOwner} {
			if err := firewall.RegisterTables(owner, nil); err != nil {
				t.Error(err)
			}
		}
		if err := firewall.CloseBackend(); err != nil {
			t.Error(err)
		}
		if err := firewall.UnregisterBackendForTest(backendName); err != nil {
			t.Error(err)
		}
		firewall.StoreLastApplied(nil)
	})

	table := firewall.Table{Name: filterTableName, Family: firewall.FamilyInet}
	if err := publishFilter([]firewall.Table{table}); !errors.Is(err, errFilterTableRefused) {
		t.Fatalf("publishFilter = %v, want the refusal of the kernel", err)
	}

	other := firewall.Table{Name: "ze_gtsm_test_other", Family: firewall.FamilyInet}
	if _, err := firewall.ApplyTables(otherOwner, []firewall.Table{other}); err != nil {
		t.Fatalf("another owner is refused after GTSM was: %v", err)
	}
	if len(backend.active) != 1 || backend.active[0].Name != other.Name {
		t.Fatalf("kernel holds %v, want only %s", backend.active, other.Name)
	}
}
