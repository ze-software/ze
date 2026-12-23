//go:build linux

// Design: docs/architecture/policyroute/policy-routing.md -- Linux netns integration proof for standalone routing rule reconciler
//
// VALIDATES: AC-4 (spec-tproxy-intercept-2) -- routingRuleReconciler installs
// IPv4 and IPv6 fwmark rules (with mark, mark-mask, optional input-interface,
// and named table ID) into the Linux kernel via iprule.Mark.Add, reads them
// back via listMarkRules (netlink.RuleList), reconciles live reload changes (update, add,
// remove), removes all owned rules cleanly on shutdown, and never touches
// pre-existing foreign rules (such as an IPsec priority 30000 rule).
// PREVENTS: IPv6 rules installed in IPv4, missing iif or mask attributes on
// Linux netlink, stale kernel rules left behind on reload or shutdown, or
// shutdown deleting bystander IPsec/policyroute/kernel rules.

package routingtable

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/test/userns"
)

func withRoutingRuleNetNS(t *testing.T, fn func()) {
	t.Helper()
	runtime.LockOSThread()
	orig, err := netns.Get()
	if err != nil {
		t.Fatalf("read current network namespace: %v", err)
	}
	const nsName = "zeroutingrule"
	ns, err := netns.NewNamed(nsName)
	if err != nil {
		orig.Close() //nolint:errcheck // best-effort cleanup
		t.Fatalf("create network namespace %s: %v", nsName, err)
	}
	t.Cleanup(func() {
		if rerr := netns.Set(orig); rerr != nil {
			t.Errorf("restore netns: %v", rerr)
		}
		orig.Close()              //nolint:errcheck // best-effort cleanup
		ns.Close()                //nolint:errcheck // best-effort cleanup
		netns.DeleteNamed(nsName) //nolint:errcheck // best-effort cleanup
		runtime.UnlockOSThread()
	})
	fn()
}

func TestRoutingRuleNetNS(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	withRoutingRuleNetNS(t, func() {
		// Create a dummy ingress device for testing input-interface (iif).
		const dumName = "dum0"
		if err := netlink.LinkAdd(&netlink.Dummy{Name: dumName}); err != nil {
			t.Fatalf("create dummy %s: %v", dumName, err)
		}
		dum, err := netlink.LinkByName(dumName)
		if err != nil {
			t.Fatalf("lookup %s: %v", dumName, err)
		}
		if err := netlink.LinkSetUp(dum); err != nil {
			t.Fatalf("set %s up: %v", dumName, err)
		}

		// Pre-install a bystander rule at priority 30000 (IPsecSourceGuardPriority)
		// to prove reload and shutdown never touch foreign rules.
		bystanderV4 := iprule.Mark{
			Priority: iprule.IPsecSourceGuardPriority,
			Mark:     0x777,
			Mask:     math.MaxUint32,
			Table:    3000,
			Family:   unix.AF_INET,
		}
		if err := bystanderV4.Add(); err != nil {
			t.Fatalf("install bystander rule: %v", err)
		}

		rec := newRoutingRuleReconciler()

		// Step 1: Apply IPv4 (with mask + iif) and IPv6 (default mask, no iif) rules.
		initial := []routingRule{
			{
				Name:           "tproxy-v4",
				Priority:       1100,
				Family:         RuleFamilyIPv4,
				Mark:           0x1,
				MarkMask:       0x1,
				InputInterface: dumName,
				Table:          "tproxy",
				TableID:        100,
			},
			{
				Name:     "tproxy-v6",
				Priority: 1100,
				Family:   RuleFamilyIPv6,
				Mark:     0x2,
				MarkMask: math.MaxUint32,
				Table:    "tproxy",
				TableID:  100,
			},
		}
		if err := rec.reconcile(initial); err != nil {
			t.Fatalf("initial reconcile: %v", err)
		}

		v4Marks, err := listMarkRules(unix.AF_INET)
		if err != nil {
			t.Fatalf("listMarkRules(AF_INET): %v", err)
		}
		assertContainsMark(t, "initial IPv4", v4Marks, iprule.Mark{
			Priority: 1100,
			Mark:     0x1,
			Mask:     0x1,
			Table:    100,
			Family:   unix.AF_INET,
			IifName:  dumName,
		})
		assertContainsMark(t, "initial bystander IPv4", v4Marks, bystanderV4)

		v6Marks, err := listMarkRules(unix.AF_INET6)
		if err != nil {
			t.Fatalf("listMarkRules(AF_INET6): %v", err)
		}
		assertContainsMark(t, "initial IPv6", v6Marks, iprule.Mark{
			Priority: 1100,
			Mark:     0x2,
			Mask:     math.MaxUint32,
			Table:    100,
			Family:   unix.AF_INET6,
		})

		// Step 2: Reload -- update IPv4 rule priority/mark, add second IPv4 rule, remove IPv6 rule.
		reloaded := []routingRule{
			{
				Name:           "tproxy-v4",
				Priority:       1110,
				Family:         RuleFamilyIPv4,
				Mark:           0x3,
				MarkMask:       0x3,
				InputInterface: dumName,
				Table:          "tproxy",
				TableID:        100,
			},
			{
				Name:     "extra-v4",
				Priority: 1120,
				Family:   RuleFamilyIPv4,
				Mark:     0x4,
				MarkMask: math.MaxUint32,
				Table:    "tproxy",
				TableID:  100,
			},
		}
		if err := rec.reconcile(reloaded); err != nil {
			t.Fatalf("reload reconcile: %v", err)
		}

		v4Marks, err = listMarkRules(unix.AF_INET)
		if err != nil {
			t.Fatalf("listMarkRules(AF_INET) after reload: %v", err)
		}
		assertNotContainsMark(t, "reload old IPv4 removed", v4Marks, iprule.Mark{
			Priority: 1100,
			Mark:     0x1,
			Mask:     0x1,
			Table:    100,
			Family:   unix.AF_INET,
			IifName:  dumName,
		})
		assertContainsMark(t, "reload updated IPv4", v4Marks, iprule.Mark{
			Priority: 1110,
			Mark:     0x3,
			Mask:     0x3,
			Table:    100,
			Family:   unix.AF_INET,
			IifName:  dumName,
		})
		assertContainsMark(t, "reload added IPv4", v4Marks, iprule.Mark{
			Priority: 1120,
			Mark:     0x4,
			Mask:     math.MaxUint32,
			Table:    100,
			Family:   unix.AF_INET,
		})
		assertContainsMark(t, "reload bystander preserved", v4Marks, bystanderV4)

		v6Marks, err = listMarkRules(unix.AF_INET6)
		if err != nil {
			t.Fatalf("listMarkRules(AF_INET6) after reload: %v", err)
		}
		if len(v6Marks) != 0 {
			t.Errorf("IPv6 mark rules after reload = %+v, want empty", v6Marks)
		}

		// Step 3: Shutdown removes all owned rules while keeping bystander 30000 intact.
		rec.shutdown()

		v4Marks, err = listMarkRules(unix.AF_INET)
		if err != nil {
			t.Fatalf("listMarkRules(AF_INET) after shutdown: %v", err)
		}
		if len(v4Marks) != 1 || v4Marks[0] != bystanderV4 {
			t.Errorf("IPv4 mark rules after shutdown = %+v, want only bystander %+v", v4Marks, bystanderV4)
		}

		v6Marks, err = listMarkRules(unix.AF_INET6)
		if err != nil {
			t.Fatalf("listMarkRules(AF_INET6) after shutdown: %v", err)
		}
		if len(v6Marks) != 0 {
			t.Errorf("IPv6 mark rules after shutdown = %+v, want empty", v6Marks)
		}
	})
}

func listMarkRules(family int) ([]iprule.Mark, error) {
	if family != unix.AF_INET {
		if family != unix.AF_INET6 {
			return nil, fmt.Errorf("ip rule list: unsupported address family %d", family)
		}
	}
	rules, err := netlink.RuleList(family)
	if err != nil {
		return nil, fmt.Errorf("ip rule list family %d: %w", family, err)
	}
	out := make([]iprule.Mark, 0, len(rules))
	for i := range rules {
		r := &rules[i]
		if r.Mark == 0 && r.Mask == nil {
			continue
		}
		mask := uint32(math.MaxUint32)
		if r.Mask != nil {
			mask = *r.Mask
		}
		ruleFamily := r.Family
		if ruleFamily == 0 {
			ruleFamily = family
		}
		if r.Table < 0 {
			continue
		}
		out = append(out, iprule.Mark{
			Priority: r.Priority,
			Mark:     r.Mark,
			Mask:     mask,
			Table:    uint32(r.Table),
			Family:   ruleFamily,
			IifName:  r.IifName,
		})
	}
	return out, nil
}

func assertContainsMark(t *testing.T, label string, got []iprule.Mark, want iprule.Mark) {
	t.Helper()
	if !slices.Contains(got, want) {
		t.Errorf("%s: rule %+v not found in %+v", label, want, got)
	}
}

func assertNotContainsMark(t *testing.T, label string, got []iprule.Mark, unwanted iprule.Mark) {
	t.Helper()
	if slices.Contains(got, unwanted) {
		t.Errorf("%s: stale rule %+v still present in %+v", label, unwanted, got)
	}
}
