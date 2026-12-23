//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- the priorities of the bypass rules
// Related: mplsrules_integration_linux_test.go -- a bypass that comes while an instance is there

package fibkernel

import (
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the bypass rules at 1010 and 1011 stay in
// their places when the first instance comes and when the last one goes. The marked packets
// take the private route all the time, and the same bypass is taken out afterwards. Its
// selector rule goes, and the guard at 1011 stays, as mplsContextState says.
// Method: the test writes the rules of an instance in the order of the interface component,
// and after each write it reads the two rules and a marked lookup back from the kernel.
// PREVENTS: a bypass that is lost with the last instance, and one whose rules nobody can find
// again because the rules in front of them changed.
//
// MUTATION: give the selector rule the priority 1000, and the l3mdev rule is behind it: the
// check of 1010 is red. Let the withdrawal keep the selector, and the check after it is red.
func TestMPLSIntegration_BypassStaysWithoutTheLastInstance(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	loadMPLSModules(t)
	withNetNS(t, func() {
		h, err := netlink.NewHandle()
		if err != nil {
			t.Fatal(err)
		}
		defer h.Close()
		enableNetnsMPLS(t)
		setupDummyLink(t, h)
		backend := &netlinkBackend{handle: h}
		defer func() {
			if err := backend.close(); err != nil {
				t.Error(err)
			}
		}()
		bus := newMPLSApplyBus(t, newFIBKernel(backend))
		entry := contextPush(0x5a000001, 300)
		if err := mplsfibevents.Apply(bus, []mplsfibevents.Entry{entry}); err != nil {
			t.Fatal(err)
		}
		holds := func(when string) {
			t.Helper()
			requireContextForwarding(t, h, &entry)
			if rules := contextRules(t, h, entry.TableID); len(rules) != 1 || rules[0].Priority != 1010 {
				t.Errorf("%s: selector rules = %+v, want one at 1010", when, rules)
			}
			if rules := contextRules(t, h, 0x5a000000); len(rules) != 1 || rules[0].Priority != 1011 {
				t.Errorf("%s: guard rules = %+v, want one at 1011", when, rules)
			}
		}
		holds("with no instance")

		l3mdev := iprule.L3mdev{Family: unix.AF_INET}
		atStart, behind := iprule.Local{Family: unix.AF_INET}, iprule.Local{Family: unix.AF_INET, WithInstance: true}
		for _, step := range []struct {
			when string
			do   func() error
		}{
			{"the first instance: the l3mdev rule comes", l3mdev.Add},
			{"the first instance: the local rule comes at 1001", behind.Add},
			{"the first instance: the local rule at 0 goes", atStart.Delete},
			{"the last instance: the local rule comes at 0", atStart.Add},
			{"the last instance: the local rule at 1001 goes", behind.Delete},
			{"the last instance: the l3mdev rule goes", l3mdev.Delete},
		} {
			if err := step.do(); err != nil {
				t.Fatalf("%s: %v", step.when, err)
			}
			holds(step.when)
		}

		entry.Action = mplsfibevents.ActionRemove
		if err := mplsfibevents.Apply(bus, []mplsfibevents.Entry{entry}); err != nil {
			t.Fatalf("take the bypass out: %v", err)
		}
		if rules := contextRules(t, h, entry.TableID); len(rules) != 0 {
			t.Errorf("after the bypass went, its selector rules are %+v, want none", rules)
		}
		if rules := contextRules(t, h, 0x5a000000); len(rules) != 1 || rules[0].Priority != 1011 {
			t.Errorf("after the bypass went, the guard rules are %+v, want the one at 1011", rules)
		}
	})
}
