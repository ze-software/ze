// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- the IPv6 tunnel-source guard
// Related: source_guard.go -- kernelGuard.publish, the call under test
// Related: register_firewall_observer_test.go -- observerBackendSeq names each test backend

package engine

import (
	"errors"
	"strconv"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

var errGuardTableRefused = errors.New("test: the kernel refuses the guard table")

// guardRefusingBackend refuses every set that holds the guard's table.
type guardRefusingBackend struct {
	active []firewall.Table
}

func (b *guardRefusingBackend) Apply(desired []firewall.Table) error {
	for i := range desired {
		if desired[i].Name == sourceGuardTableName {
			return errGuardTableRefused
		}
	}
	b.active = append([]firewall.Table{}, desired...)
	return nil
}

func (b *guardRefusingBackend) ListTables() ([]firewall.Table, error) { return b.active, nil }

func (b *guardRefusingBackend) GetCounters(string) ([]firewall.ChainCounters, error) {
	return nil, nil
}

func (b *guardRefusingBackend) Close() error { return nil }

// VALIDATES: a guard table that the firewall refuses is reported and not kept.
// PREVENTS: that table staying registered, so that every later firewall change of
// every other owner is refused with it.
func TestRefusedSourceGuardDoesNotBlockTheFirewall(t *testing.T) {
	const otherOwner = "ike-source-guard-test-other"
	backend := &guardRefusingBackend{}
	name := "ike-guard-test-" + strconv.FormatUint(observerBackendSeq.Add(1), 10)
	if err := firewall.RegisterBackend(name, func() (firewall.Backend, error) { return backend, nil }); err != nil {
		t.Fatalf("firewall.RegisterBackend: %v", err)
	}
	if err := firewall.LoadBackend(name); err != nil {
		t.Fatalf("firewall.LoadBackend: %v", err)
	}
	t.Cleanup(func() {
		for _, owner := range []string{sourceGuardOwner, otherOwner} {
			if err := firewall.RegisterTables(owner, nil); err != nil {
				t.Errorf("withdraw the tables of %s: %v", owner, err)
			}
		}
		if err := firewall.CloseBackend(); err != nil {
			t.Errorf("close the firewall backend: %v", err)
		}
	})

	if err := (kernelGuard{}).publish([]firewall.Table{sourceGuardTable(nil)}); !errors.Is(err, errGuardTableRefused) {
		t.Fatalf("publish = %v, want the refusal of the kernel", err)
	}

	other := firewall.Table{Name: "ze_ike_guard_test_other", Family: firewall.FamilyInet}
	if _, err := firewall.ApplyTables(otherOwner, []firewall.Table{other}); err != nil {
		t.Fatalf("another owner is refused after the guard was: %v", err)
	}
	if len(backend.active) != 1 || backend.active[0].Name != other.Name {
		t.Fatalf("kernel holds %v, want only %s", backend.active, other.Name)
	}
}
