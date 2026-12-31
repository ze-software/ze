// Design: docs/architecture/l2tp/README.md -- when the l2tp health row exists
// Related: health.go -- checkHealth, the check this gate admits
// Related: register.go -- health.RegisterWhen wiring, and l2tpDataPlaneInUse, which shares l2tpHasListener

package l2tp

import (
	"github.com/ze-software/ze/internal/component/plugin/runningconfig"
	"github.com/ze-software/ze/internal/core/configvalue"
)

// healthApplies reports whether the router has L2TP to measure: the
// configuration asks for it, or it runs. The first keeps the row of an L2TP
// that is configured and down. The second keeps the row of one that a reload
// took out of the configuration, because it serves its sessions until ze
// restarts.
func healthApplies() bool {
	if runningconfig.Asks(l2tpConfigured) {
		return true
	}
	return LookupService() != nil
}

// l2tpConfigured reports whether tree asks for L2TP: an `l2tp` block or a
// listener, and no `l2tp enabled false`. Either one alone counts, although L2TP
// starts only with both: the operator asked for a service that does not run.
//
// Beside a `pppoe` block, an `l2tp` block with no listener holds the
// authentication and the address pool that PPPoE shares, and asks for no L2TP.
// It does ask when it relays: Start registers the relay sink, and it does that
// only with a listener.
func l2tpConfigured(tree map[string]any) bool {
	if l2tpDisabled(tree) {
		return false
	}
	if l2tpHasListener(tree) {
		return true
	}
	block := configvalue.Section(SubsystemName, tree)
	if block == nil {
		return false
	}
	if configvalue.Section("pppoe", tree) == nil {
		return true
	}
	relays := len(configvalue.ListEntries(block["relay"])) + len(configvalue.ListEntries(block["relay-realm"]))
	return relays > 0
}

// l2tpHasListener reports whether tree holds an `environment l2tp server` entry.
func l2tpHasListener(tree map[string]any) bool {
	listeners := configvalue.Section("environment/l2tp", tree)
	return len(configvalue.ListEntries(listeners["server"])) > 0
}

// l2tpDisabled reports whether tree says `l2tp enabled false`. A value that
// reads as no boolean does not.
func l2tpDisabled(tree map[string]any) bool {
	enabled, ok := configvalue.Bool(configvalue.Section(SubsystemName, tree)["enabled"])
	return ok && !enabled
}
