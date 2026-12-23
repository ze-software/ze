//go:build linux

package firewallvpp

import (
	"slices"
	"testing"

	"go.fd.io/govpp/binapi/interface_types"

	"github.com/ze-software/ze/internal/component/firewall"
)

func foreignACLs(count int) []uint32 {
	acls := make([]uint32, count)
	for i := range acls {
		acls[i] = uint32(1000 + i)
	}
	return acls
}

// VALIDATES: 255 ACLs on one interface are bound, and one more is refused with
// the interface, both counts and the limit, before any interface is written.
// PREVENTS: a count that wraps in the VPP message, so 256 ACLs become none and
// the interface filters nothing.
func TestApplyRefusesMoreACLsThanVPPCounts(t *testing.T) {
	cases := []struct {
		name          string
		input, output int
		want          []string // Empty when the apply succeeds.
	}{
		{name: "255", input: 200, output: 54},
		{name: "256 with both directions", input: 200, output: 55, want: []string{`interface "eth1"`, "201 input", "55 output", "at most 255"}},
		{name: "256 input", input: 255, output: 0, want: []string{`interface "eth1"`, "256 input", "0 output", "at most 255"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 0, "eth1": 1})
			ops.ifaceLists[1] = ifaceACLList{nInput: uint8(tc.input), acls: foreignACLs(tc.input + tc.output)}
			err := applyWithOpsLocked(newOpsBackend(), ops, oneChainTable())
			if len(tc.want) != 0 {
				requireRefusal(t, err, append(tc.want, "fix: ")...)
				if wrote := ops.countPrefix("bind:"); wrote != 0 {
					t.Errorf("%d interfaces were written before the refusal: %v", wrote, ops.calls)
				}
				return
			}
			if err != nil {
				t.Fatalf("apply: %v", err)
			}
			if got := ops.ifaceLists[1]; len(got.acls) != 255 || got.nInput != 201 {
				t.Errorf("bound %d ACLs, %d of them input, want 255 and 201", len(got.acls), got.nInput)
			}
		})
	}
}

// VALIDATES: a limit that VPP cannot hold is refused before the first write.
// PREVENTS: an ACL that accepts the packets of the term, with no limit on them.
func TestApplyPlansLimitsBeforeTheFirstWrite(t *testing.T) {
	ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 0})
	tables := inputTable(sshTerm(1_000_000))
	tables[0].Chains[0].Policy = firewall.PolicyAccept
	requireRefusal(t, applyWithOpsLocked(newOpsBackend(), ops, tables), "without policy drop")
	for _, write := range []string{"addReplace:", "bind:", "nat44"} {
		if ops.countPrefix(write) != 0 {
			t.Errorf("wrote %s before the refusal: %v", write, ops.calls)
		}
	}
}

// VALIDATES: the apply sends VPP the rules of both address families.
// PREVENTS: a translation by family that the apply does not use.
func TestApplySendsRulesOfBothFamilies(t *testing.T) {
	ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 0})
	if err := applyWithOpsLocked(newOpsBackend(), ops, oneChainTable()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if len(ops.existingACL) != 1 {
		t.Fatalf("ACLs = %d, want 1", len(ops.existingACL))
	}
	want := []string{
		"permit ip4/0 ip4/0 proto 6", "permit ip6/0 ip6/0 proto 6",
		"deny ip4/0 ip4/0 proto 0", "deny ip6/0 ip6/0 proto 0",
	}
	if got := describeRules(ops.existingACL[0].Rules); !slices.Equal(got, want) {
		t.Errorf("rules = %v, want %v", got, want)
	}
}
