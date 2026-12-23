//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- the priorities of the bypass rules and their conflict check
// Related: mplscontext_linux.go -- ensureMPLSGuard, ensureMPLSSelector, checkMPLSSelectorRules

package fibkernel

import (
	"errors"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/rtproto"
)

const mplsRulesTestMark = uint32(0x5a000001)

// fakeRuleHandle keeps the rules a backend adds, in the order it adds them.
type fakeRuleHandle struct {
	netlinkHandle
	rules []iprule.Installed
}

func (f *fakeRuleHandle) RuleAdd(rule *netlink.Rule) error {
	for i := range f.rules {
		if sameMPLSRule(&f.rules[i].Rule, rule) {
			return unix.EEXIST
		}
	}
	f.rules = append(f.rules, iprule.Installed{Rule: *rule})
	return nil
}

func installedRule(priority, table int, protocol uint8) iprule.Installed {
	rule := netlink.NewRule()
	rule.Family, rule.Priority, rule.Table, rule.Protocol = netlink.FAMILY_V4, priority, table, protocol
	rule.Type = unix.FR_ACT_TO_TBL
	return iprule.Installed{Rule: *rule}
}

func markedRule(priority int, mark uint32) iprule.Installed {
	rule := installedRule(priority, 123, unix.RTPROT_STATIC)
	mask := ^uint32(0)
	rule.Mark, rule.Mask = mark, &mask
	return rule
}

func l3mdevRule(priority int, protocol uint8) iprule.Installed {
	rule := installedRule(priority, unix.RT_TABLE_UNSPEC, protocol)
	rule.L3mdev = true
	return rule
}

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the guard of the MPLS bypass is at
// 1011 and the selector of a context at 1010, on a router with an instance and on one
// without, and a second pass adds neither again.
// Method: run the two installers over a handle that keeps the rules, with the local
// rule at 0 and then with the l3mdev rule at 1000 and the local rule at 1001.
// PREVENTS: the MPLS rules in front of the l3mdev and local rules, and a rule that
// moves when the first instance appears.
func TestMPLSRulesStayInPlace(t *testing.T) {
	mainRules := []iprule.Installed{
		installedRule(32766, unix.RT_TABLE_MAIN, unix.RTPROT_KERNEL),
		installedRule(32767, unix.RT_TABLE_DEFAULT, unix.RTPROT_KERNEL),
	}
	for name, before := range map[string][]iprule.Installed{
		"no instance": {installedRule(0, unix.RT_TABLE_LOCAL, unix.RTPROT_KERNEL)},
		"an instance": {
			l3mdevRule(1000, unix.RTPROT_KERNEL),
			installedRule(1001, unix.RT_TABLE_LOCAL, uint8(rtproto.Iface)),
		},
	} {
		t.Run(name, func(t *testing.T) {
			present := append(append([]iprule.Installed{}, before...), mainRules...)
			fake := &fakeRuleHandle{rules: present}
			backend := &netlinkBackend{handle: fake, listRules: func(int) ([]iprule.Installed, error) { return fake.rules, nil }}
			key := mplsRuleKey{tableID: mplsRulesTestMark, family: netlink.FAMILY_V4}
			for pass := range 2 {
				if err := backend.ensureMPLSGuard(netlink.FAMILY_V4); err != nil {
					t.Fatalf("pass %d: guard: %v", pass, err)
				}
				if err := backend.ensureMPLSSelector(key); err != nil {
					t.Fatalf("pass %d: selector: %v", pass, err)
				}
			}
			added := fake.rules[len(present):]
			if len(added) != 2 {
				t.Fatalf("added %d rules, want the guard and the selector: %+v", len(added), added)
			}
			guard, selector := added[0], added[1]
			if guard.Priority != 1011 || guard.Type != unix.FR_ACT_UNREACHABLE || guard.Mark != 0x5a000000 || *guard.Mask != 0xffff0000 {
				t.Errorf("guard = %+v, want an unreachable rule at 1011 for 0x5a000000/0xffff0000", guard)
			}
			if selector.Priority != 1010 || selector.Table != int(mplsRulesTestMark) || selector.Mark != mplsRulesTestMark || *selector.Mask != ^uint32(0) {
				t.Errorf("selector = %+v, want a rule at 1010 from mark %#x to its table", selector, mplsRulesTestMark)
			}
		})
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the conflict check of the MPLS
// selector lets the rules of the layout pass and refuses every other rule that could
// take a bypass packet first, with the priority of that rule in the error.
// Method: put one rule in front of the check at a time, on both sides of each limit.
// PREVENTS: every bypass refused as soon as an instance exists, and a foreign rule
// that takes the packets of a bypass without a word.
//
// MUTATION: compare the protocol of the local rule at 0 in layoutRuleBeforeMPLS, or the
// table and the priority alone in place of iprule.Local.Is.
func TestMPLSConflictCheckPassesLayoutRules(t *testing.T) {
	local := func(priority int, protocol uint8) iprule.Installed {
		return installedRule(priority, unix.RT_TABLE_LOCAL, protocol)
	}
	forOneInterface := func(rule iprule.Installed) iprule.Installed {
		rule.IifName = "eth0"
		return rule
	}
	inverted := markedRule(500, 7)
	inverted.Invert = true
	for _, tc := range []struct {
		name string
		rule iprule.Installed
		// want is a part of the refusal, empty when the rule passes.
		want string
	}{
		{"local rule of the kernel at 0", local(0, unix.RTPROT_KERNEL), ""},
		{"local rule of another program at 0", local(0, unix.RTPROT_STATIC), ""},
		{"local rule of another program at 1001", local(1001, unix.RTPROT_STATIC), ""},
		{"local rule of Ze at 1001", local(1001, uint8(rtproto.Iface)), ""},
		{"l3mdev rule of the kernel", l3mdevRule(1000, unix.RTPROT_KERNEL), ""},
		{"l3mdev rule of another program", l3mdevRule(1000, unix.RTPROT_STATIC), ""},
		{"unmarked rule behind the guard", installedRule(1012, 123, unix.RTPROT_STATIC), ""},
		{"rule with an operator's mark", markedRule(1100, 0x20001), ""},
		{"rule with another mark in front", markedRule(500, 0x20001), ""},

		{"local rule for one interface at 0", forOneInterface(local(0, unix.RTPROT_KERNEL)), "at priority 0"},
		{"local rule for one interface at 1001", forOneInterface(local(1001, uint8(rtproto.Iface))), "at priority 1001"},
		{"local rule at another priority", local(500, unix.RTPROT_KERNEL), "at priority 500"},
		{"l3mdev rule at another priority", l3mdevRule(500, unix.RTPROT_KERNEL), "at priority 500"},
		{"unmarked rule at 3", installedRule(3, 123, unix.RTPROT_STATIC), "at priority 3"},
		{"unmarked rule at 500", installedRule(500, 123, unix.RTPROT_STATIC), "at priority 500"},
		{"unmarked rule at 1011", installedRule(1011, 123, unix.RTPROT_STATIC), "at priority 1011"},
		{"the bypass mark in front", markedRule(500, mplsRulesTestMark), "at priority 500"},
		{"the bypass mark behind the guard", markedRule(1100, mplsRulesTestMark), "at priority 1100"},
		{"every mark but one", inverted, "at priority 500"},
		{"a rule to the private table", installedRule(5000, int(mplsRulesTestMark), unix.RTPROT_STATIC), "has a foreign selector"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := checkMPLSSelectorRules([]iprule.Installed{tc.rule}, mplsRulesTestMark, nil, nil)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if !errors.Is(err, unix.EEXIST) {
				t.Fatalf("error = %v, want EEXIST", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not say %q", err, tc.want)
			}
		})
	}

	_, err := checkMPLSSelectorRules([]iprule.Installed{installedRule(500, 123, unix.RTPROT_STATIC)}, mplsRulesTestMark, nil, nil)
	const want = "mpls context mark 0x5a000001 conflicts with existing rule at priority 500: file exists"
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q, which the guide shows", err, want)
	}
}
