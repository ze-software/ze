//go:build linux

// Design: docs/architecture/mpls/mpls-kernel.md -- the priorities of the bypass rules
// Related: mplsrules_linux_test.go -- the same rules over a fake handle, and the conflict check

package fibkernel

import (
	"errors"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/test/userns"
)

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- a bypass is accepted, and its marked
// packets take the private route, while the kernel holds the l3mdev rule at 1000 and
// the local rule at 1001. A foreign rule with no mark at 500 refuses the next bypass,
// and the one that is up keeps forwarding.
// Method: put the rules of an instance in a network namespace, apply a bypass through
// the bus, and read the rules and a marked lookup back from the kernel.
// PREVENTS: a conflict check that passes over a fake and refuses what the kernel lists.
func TestMPLSIntegration_BypassBesideInstanceRules(t *testing.T) {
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
		for _, step := range []func() error{
			iprule.L3mdev{Family: unix.AF_INET}.Add,
			iprule.Local{Family: unix.AF_INET, WithInstance: true}.Add,
			iprule.Local{Family: unix.AF_INET}.Delete,
		} {
			if err := step(); err != nil {
				t.Fatal(err)
			}
		}
		backend := &netlinkBackend{handle: h}
		defer func() {
			if closeErr := backend.close(); closeErr != nil {
				t.Error(closeErr)
			}
		}()
		bus := newMPLSApplyBus(t, newFIBKernel(backend))
		entry := contextPush(0x5a000001, 300)
		if err := mplsfibevents.Apply(bus, []mplsfibevents.Entry{entry}); err != nil {
			t.Fatalf("a bypass beside the rules of an instance: %v", err)
		}
		requireContextForwarding(t, h, &entry)
		if rules := contextRules(t, h, entry.TableID); len(rules) != 1 || rules[0].Priority != 1010 {
			t.Errorf("selector rules = %+v, want one at 1010", rules)
		}
		if rules := contextRules(t, h, 0x5a000000); len(rules) != 1 || rules[0].Priority != 1011 {
			t.Errorf("guard rules = %+v, want one at 1011", rules)
		}

		foreign := netlink.NewRule()
		foreign.Family, foreign.Priority, foreign.Table, foreign.Protocol = netlink.FAMILY_V4, 500, 123, unix.RTPROT_STATIC
		if err := h.RuleAdd(foreign); err != nil {
			t.Fatal(err)
		}
		if err := mplsfibevents.Apply(bus, []mplsfibevents.Entry{contextPush(0x5a000002, 301)}); !errors.Is(err, unix.EEXIST) {
			t.Fatalf("a bypass behind an unmarked rule at 500: error = %v, want EEXIST", err)
		}
		requireContextForwarding(t, h, &entry)
	})
}
