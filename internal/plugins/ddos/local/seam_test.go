package local

import (
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
)

// The firewall calls that drop.go declares. Go sets package variables before any init
// runs, so these keep the production values, and a test over them checks that wiring.
var (
	productionApplyTables     = applyTables
	productionReconcileAll    = reconcileAll
	productionFirewallBackend = firewallBackend
)

// applyAll answers for a reconcile of the whole firewall in a test that does not call
// useRealFirewall.
var applyAll = firewall.ApplyAll

// init answers applyTables and reconcileAll through registerTables and applyAll, and
// says that a backend is loaded, so a test that replaces those two answers for the
// whole firewall. A test over the real registry calls useRealFirewall.
func init() {
	applyTables = func(owner string, tables []firewall.Table) (firewall.ReconcileResult, error) {
		if err := registerTables(owner, tables); err != nil {
			return firewall.ReconcileUnspecified, err
		}
		return reconcileAll()
	}
	reconcileAll = func() (firewall.ReconcileResult, error) {
		if err := applyAll(); err != nil {
			return firewall.ReconcileUnspecified, err
		}
		return firewall.ReconcileApplied, nil
	}
	loaded := &sweepBackend{} // One backend for all calls: withdrawDrop compares them.
	firewallBackend = func() firewall.Backend { return loaded }
}

// useRealFirewall gives the test the firewall calls of production. A test MAY replace
// one of them afterwards: the cleanup puts all three back.
func useRealFirewall(t *testing.T) {
	t.Helper()
	apply, reconcile, backend := applyTables, reconcileAll, firewallBackend
	t.Cleanup(func() { applyTables, reconcileAll, firewallBackend = apply, reconcile, backend })
	applyTables, reconcileAll, firewallBackend = productionApplyTables, productionReconcileAll, productionFirewallBackend
}
