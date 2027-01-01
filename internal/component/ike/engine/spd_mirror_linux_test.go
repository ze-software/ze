//go:build linux

// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- One selector and several entries
// Related: spd_policy.go -- removeReplacedSPDPolicies and undoSPDInstall, which tell a gate from an entry on one selector
// Related: spd_left.go -- spdSelector, the identity they compare
// Related: ../dataplane/policy_final.go -- the ledger that keeps both, which no fake dataplane has

package engine

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/userns"
)

// mirrorOne is the network that every case has on one side.
const mirrorOne = "10.1.0.0/24"

// mirrorHeld answers each policy the kernel holds between the two networks of the test, as
// "dir source target rank".
func mirrorHeld(t *testing.T, other string) []string {
	t.Helper()
	policies, err := dataplane.Get().ListPolicies()
	if err != nil {
		t.Fatalf("list the SPD: %v", err)
	}
	var held []string
	for i := range policies {
		p := &policies[i]
		if p.Src == nil || p.Dst == nil {
			continue
		}
		pair := [2]string{p.Src.String(), p.Dst.String()}
		if pair == [2]string{mirrorOne, other} || pair == [2]string{other, mirrorOne} {
			held = append(held, dirLabel(p.Dir)+" "+pair[0]+" "+pair[1]+" "+strconv.Itoa(p.Priority))
		}
	}
	slices.Sort(held)
	return held
}

// VALIDATES: a commit that swaps the local and the remote side of a bypass, or replaces it by
// its mirror, leaves the kernel with exactly the policies of the new form: no old half stays
// at the operator's order. A commit that is refused after such a swap leaves those of the old
// form, and the removal of the entry leaves none.
// Method: reconcileSPDPolicies over the real XFRM backend, in a network namespace of the
// test's own, and a dump of the kernel's SPD after each step. The ledger keeps an entry and
// the gate of its mirror as two records on one selector, which no fake dataplane does.
// PREVENTS: an old bypass that stays before the tunnels after the commit that removed it,
// and after the exit, so the traffic of a tunnel leaves in the clear.
// MUTATION: dropping the gate field from what selectorOf answers (spd_left.go) keeps the old
// halves at 1000 in each case.
func TestMirroredBypassLeavesNoOldHalf(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	resetSPDLeft(t)
	if err := dataplane.Load("kernel"); err != nil {
		t.Fatalf("load the xfrm backend: %v", err)
	}
	t.Cleanup(func() {
		if err := dataplane.CloseBackend(); err != nil {
			t.Errorf("close the xfrm backend: %v", err)
		}
	})
	dp, log := dataplane.Get(), slogutil.DiscardLogger()
	const one, other = mirrorOne, "10.2.0.0/24"
	bypass := func(dir ipsec.SPDDirection, local, remote string) ipsec.SPDPolicy {
		return holdCommitEntry(t, dataplane.SPActionBypass, dir, local, remote, 1000)
	}
	type entries = map[string]ipsec.SPDPolicy
	for _, tc := range []struct {
		name     string
		old, new entries
	}{
		{"both, sides swapped", entries{"hole": bypass(ipsec.SPDDirBoth, one, other)}, entries{"hole": bypass(ipsec.SPDDirBoth, other, one)}},
		{"out becomes in, sides swapped", entries{"hole": bypass(ipsec.SPDDirOut, one, other)}, entries{"hole": bypass(ipsec.SPDDirIn, other, one)}},
		{"in becomes out, sides swapped", entries{"hole": bypass(ipsec.SPDDirIn, one, other)}, entries{"hole": bypass(ipsec.SPDDirOut, other, one)}},
		{"another entry with the sides swapped", entries{"hole": bypass(ipsec.SPDDirBoth, one, other)}, entries{"mirror": bypass(ipsec.SPDDirBoth, other, one)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			step := func(what string, previous, next entries) {
				t.Helper()
				if _, err := reconcileSPDPolicies(dp, previous, next, log); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
			}
			// What the kernel holds for each form alone is the reference.
			step("install the new form alone", nil, tc.new)
			wantNew := mirrorHeld(t, other)
			step("remove it", tc.new, nil)
			step("install the old form", nil, tc.old)
			wantOld := mirrorHeld(t, other)
			if len(wantNew) == 0 || slices.Equal(wantOld, wantNew) {
				t.Fatalf("the two forms do not differ in the kernel: %q and %q", wantOld, wantNew)
			}

			// A hold of a peer on the selector of a second entry refuses the commit after the
			// first entry went in, because that one has the lower order.
			blocker := dataplane.SPParams{
				Src: mustCIDR(t, "10.8.0.0/24"), Dst: mustCIDR(t, "10.9.0.0/24"), Dir: dataplane.SADirOut,
				Action: dataplane.SPActionDiscard, Role: dataplane.PolicyRoleTunnelHold, Owner: "branch", Priority: dataplane.PriorityTunnelHold,
			}
			if err := dp.InstallPolicy(blocker); err != nil {
				t.Fatalf("install the hold that refuses the commit: %v", err)
			}
			refused := entries{"refused": holdCommitEntry(t, dataplane.SPActionBypass, ipsec.SPDDirOut, "10.8.0.0/24", "10.9.0.0/24", 3000)}
			for name := range tc.new {
				refused[name] = tc.new[name]
			}
			_, err := reconcileSPDPolicies(dp, tc.old, refused, log)
			if _, owned := errors.AsType[*dataplane.PolicyOwnedError](err); !owned {
				t.Fatalf("the commit answered %v, want the refusal of the second entry", err)
			}
			if got := mirrorHeld(t, other); !slices.Equal(got, wantOld) {
				t.Errorf("after the refused commit the kernel holds\n got %q\nwant %q", got, wantOld)
			}
			if err := dp.RemovePolicyParams(blocker); err != nil {
				t.Fatalf("remove the hold: %v", err)
			}

			step("commit the new form", tc.old, tc.new)
			if got := mirrorHeld(t, other); !slices.Equal(got, wantNew) {
				t.Errorf("after the commit the kernel holds\n got %q\nwant %q", got, wantNew)
			}
			removeSPDPolicies(dp, tc.new, log)
			if got := mirrorHeld(t, other); len(got) != 0 {
				t.Errorf("after the exit the kernel still holds %q", got)
			}
		})
	}
}
