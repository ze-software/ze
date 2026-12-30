// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- SPD dispositions
// Related: spd_policy.go -- removeReplacedSPDPolicies, which takes a deleted entry out
// Related: rfc4301_spd_install_failure_test.go -- the reload that is refused, and the helpers used here
// RFC: standards/rfc/short/rfc4301.md -- the SPD management interface (Section 4.4.1)

package engine

import (
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
)

// forwardingSPDDP is refusingSPDDP on a backend that checks forwarded traffic against
// policies of its own, as Linux XFRM does.
type forwardingSPDDP struct {
	refusingSPDDP
}

func (d *forwardingSPDDP) RequiresForwardPolicy() bool { return true }

// policiesNaming reads out of the recorded database every policy that has prefix on
// either side, whichever part of the engine wrote it.
func (d *forwardingSPDDP) policiesNaming(prefix string) map[spKey]dataplane.SPParams {
	found := make(map[spKey]dataplane.SPParams)
	for key := range d.live {
		if key.src == prefix || key.dst == prefix {
			found[key] = d.live[key]
		}
	}
	return found
}

// wantBypassEachWay fails unless policies holds a policy for outbound, inbound and
// forwarded traffic, and every one of them is a BYPASS.
func wantBypassEachWay(t *testing.T, name string, policies map[spKey]dataplane.SPParams) {
	t.Helper()
	held := make(map[dataplane.SADir]bool)
	for key := range policies {
		held[key.dir] = true
		if action := policies[key].Action; action != dataplane.SPActionBypass {
			t.Fatalf("the start installed %s's %s policy as action %d, want bypass", name, dirLabel(key.dir), action)
		}
	}
	for _, dir := range []dataplane.SADir{dataplane.SADirOut, dataplane.SADirIn, dataplane.SADirFwd} {
		if !held[dir] {
			t.Fatalf("the start installed no %s policy for %s", dirLabel(dir), name)
		}
	}
}

// VALIDATES: a reload whose configuration no longer holds an operator SPD entry takes
// every policy of that entry out of the dataplane, the ones for forwarded traffic
// included, and leaves the entry beside it whole: the same policies, each with the
// disposition and the order it had.
// METHOD: start with two bypass entries on a backend that records the database, and
// read there every policy that names each entry's own prefix; reload the same
// configuration without the first, and read both sets again.
// PREVENTS: a deleted bypass entry that stays installed, so the traffic it named still
// crosses the boundary in clear after the operator removed it.
//
// RFC requirement: RFC4301-4.4.1-7 positive -- an operator bypass entry deleted from the configuration leaves the dataplane on the reload with every policy it had installed, and the entry that stays configured keeps every one of its own.
func TestRFC4301DeletedOperatorEntryLeavesTheDataplane(t *testing.T) {
	const deletedPrefix, keptPrefix = "192.0.2.0/24", "203.0.113.0/24"
	resetSPDLeft(t)
	dp := &forwardingSPDDP{}
	loadFailClosedBackend(t, dp)
	state := applyTestState(t)
	deleted := failClosedBypassEntry(t, "gone", deletedPrefix)
	kept := failClosedBypassEntry(t, "keep", keptPrefix)
	cfg := withPolicies(lifecycleConfig(t), map[string]ipsec.SPDPolicy{"gone": deleted, "keep": kept})
	if err := state.applyConfig(cfg, applyStartup); err != nil {
		t.Fatalf("start: %v", err)
	}
	wantBypassEachWay(t, "gone", dp.policiesNaming(deletedPrefix))
	before := dp.policiesNaming(keptPrefix)
	wantBypassEachWay(t, "keep", before)

	if err := state.applyConfig(withPolicies(cfg, map[string]ipsec.SPDPolicy{"keep": kept}), applyReload); err != nil {
		t.Fatalf("the reload without the entry was refused: %v", err)
	}
	for key := range dp.policiesNaming(deletedPrefix) {
		t.Errorf("the deleted entry's %s policy %s -> %s is still installed", dirLabel(key.dir), key.src, key.dst)
	}
	after := dp.policiesNaming(keptPrefix)
	for key := range before {
		was := before[key]
		now, held := after[key]
		if !held {
			t.Errorf("the reload removed the %s policy %s -> %s of the entry that stays configured", dirLabel(key.dir), key.src, key.dst)
			continue
		}
		if now.Action != was.Action || now.Priority != was.Priority {
			t.Errorf("the reload changed the %s policy %s -> %s of the entry that stays configured: action %d priority %d, was action %d priority %d",
				dirLabel(key.dir), key.src, key.dst, now.Action, now.Priority, was.Action, was.Priority)
		}
	}
}
