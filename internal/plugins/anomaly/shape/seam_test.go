package shape

import "github.com/ze-software/ze/internal/component/firewall"

// productionApplyTables is the firewall call that rules.go declares. Go sets package
// variables before any init runs, so a test over it checks the production wiring.
var productionApplyTables = applyTables

// init routes applyTables through registerTables and applyAll, so a test that
// replaces those two answers for the whole firewall. A test about what a failed
// change leaves registered puts productionApplyTables back (useFirewall, rules_test.go).
func init() {
	applyTables = func(owner string, tables []firewall.Table) (firewall.ReconcileResult, error) {
		if err := registerTables(owner, tables); err != nil {
			return firewall.ReconcileUnspecified, err
		}
		if err := applyAll(); err != nil {
			return firewall.ReconcileUnspecified, err
		}
		return firewall.ReconcileApplied, nil
	}
}
