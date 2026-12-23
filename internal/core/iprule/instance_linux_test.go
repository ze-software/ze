// Design: docs/architecture/policyroute/policy-routing.md -- the l3mdev and local rules

package iprule

import (
	"slices"
	"testing"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/internal/test/vrftest"
)

var bothFamilies = map[string]int{"IPv4": unix.AF_INET, "IPv6": unix.AF_INET6}

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the encoder of the l3mdev rule and the
// decoder of the listing agree: priority 1000, the l3mdev attribute, no table, the
// action "to table" and the protocol of the kernel's own rule. A delete names that
// protocol too, and another family is refused.
// Method: decode the bytes of the request, with no kernel.
// PREVENTS: a rule the kernel takes for another than its own, and a listing that reads
// an l3mdev rule as a rule with no table, and a delete that takes the l3mdev
// rule of another program.
//
// MUTATION: name the protocol in L3mdev.request for an add only.
func TestL3mdevRuleRoundTrip(t *testing.T) {
	for name, family := range bothFamilies {
		for _, command := range []int{unix.RTM_NEWRULE, unix.RTM_DELRULE} {
			request, err := L3mdev{Family: family}.request(command, 0)
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			rule, err := decodeRule(request.Serialize()[unix.SizeofNlMsghdr:])
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if !rule.L3mdev || rule.Priority != 1000 || rule.Family != family {
				t.Errorf("%s: l3mdev %v, priority %d, family %d; want true, 1000, %d", name, rule.L3mdev, rule.Priority, rule.Family, family)
			}
			if table := netlink.NewRule().Table; rule.Table != table {
				t.Errorf("%s: table %d, want none (%d)", name, rule.Table, table)
			}
			if rule.Type != unix.FR_ACT_TO_TBL || rule.Protocol != unix.RTPROT_KERNEL {
				t.Errorf("%s command %d: action %d, protocol %d; want %d, %d", name, command, rule.Type, rule.Protocol, unix.FR_ACT_TO_TBL, unix.RTPROT_KERNEL)
			}
		}
	}
	if _, err := (L3mdev{Family: unix.AF_UNSPEC}).request(unix.RTM_NEWRULE, 0); err == nil {
		t.Error("an l3mdev rule of no family was encoded")
	}
	if _, err := (Local{Family: unix.AF_UNSPEC}).Rule(); err == nil {
		t.Error("a local rule of no family was encoded")
	}
}

// VALIDATES: the listing keeps the fields of an ordinary rule, gives priority 0 to a
// rule that names none, and refuses a message that is cut short.
// Method: build messages by hand and decode them.
// PREVENTS: a listing that sees the l3mdev rule and loses the mark or the table of the
// rules beside it, and a read past the end of a short attribute.
func TestDecodeRule(t *testing.T) {
	message := func(attributes ...*nl.RtAttr) []byte {
		header := &nl.RtMsg{RtMsg: unix.RtMsg{Family: unix.AF_INET, Src_len: 24, Type: unix.FR_ACT_UNREACHABLE}}
		out := append([]byte(nil), header.Serialize()...)
		for _, attribute := range attributes {
			out = append(out, attribute.Serialize()...)
		}
		return out
	}
	rule, err := decodeRule(message(
		nl.NewRtAttr(nl.FRA_PRIORITY, nl.Uint32Attr(1011)),
		nl.NewRtAttr(nl.FRA_TABLE, nl.Uint32Attr(2001)),
		nl.NewRtAttr(nl.FRA_FWMARK, nl.Uint32Attr(0x5a000000)),
		nl.NewRtAttr(nl.FRA_FWMASK, nl.Uint32Attr(0xffff0000)),
		nl.NewRtAttr(nl.FRA_IIFNAME, nl.ZeroTerminated("eth0")),
		nl.NewRtAttr(nl.FRA_SRC, []byte{192, 0, 2, 0}),
		nl.NewRtAttr(nl.FRA_SUPPRESS_PREFIXLEN, nl.Uint32Attr(^uint32(0))),
	))
	if err != nil {
		t.Fatal(err)
	}
	if rule.L3mdev || rule.Priority != 1011 || rule.Table != 2001 || rule.Type != unix.FR_ACT_UNREACHABLE {
		t.Errorf("decoded rule = %+v", rule)
	}
	if rule.Mark != 0x5a000000 || rule.Mask == nil || *rule.Mask != 0xffff0000 {
		t.Errorf("mark %#x, mask %v", rule.Mark, rule.Mask)
	}
	if rule.IifName != "eth0" || rule.Src == nil || rule.Src.String() != "192.0.2.0/24" || rule.SuppressPrefixlen != -1 {
		t.Errorf("input interface %q, source %v, suppress %d", rule.IifName, rule.Src, rule.SuppressPrefixlen)
	}

	local, err := decodeRule(message(nl.NewRtAttr(nl.FRA_TABLE, nl.Uint32Attr(unix.RT_TABLE_LOCAL))))
	if err != nil {
		t.Fatal(err)
	}
	if local.Priority != 0 {
		t.Errorf("a rule that names no priority has %d, want 0", local.Priority)
	}
	if _, err := decodeRule(message()[:unix.SizeofRtMsg-1]); err == nil {
		t.Error("a message shorter than its header was accepted")
	}
	if _, err := decodeRule(message(nl.NewRtAttr(nl.FRA_TABLE, []byte{1, 2}))); err == nil {
		t.Error("a table of two bytes was accepted")
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the l3mdev rule and the local rule in each
// place are known by their priority, table and action, whoever added them. A rule at the
// same place that names a selector, that has an attribute the listing does not know, or
// that belongs to the other family is another rule.
// Method: decode messages built by hand, with no kernel.
// PREVENTS: the rule of somebody else deleted in the place of Ze's, and a second local
// rule beside one that another program added.
//
// MUTATION: leave the test of Unread out of isBare, or compare the priority alone.
func TestInstanceRulesAreKnownByWhatTheyDo(t *testing.T) {
	decode := func(attributes ...*nl.RtAttr) *Installed {
		t.Helper()
		header := &nl.RtMsg{RtMsg: unix.RtMsg{Family: unix.AF_INET, Type: unix.FR_ACT_TO_TBL}}
		message := append([]byte(nil), header.Serialize()...)
		for _, attribute := range attributes {
			message = append(message, attribute.Serialize()...)
		}
		rule, err := decodeRule(message)
		if err != nil {
			t.Fatal(err)
		}
		return &rule
	}
	local, moved := Local{Family: unix.AF_INET}, Local{Family: unix.AF_INET, WithInstance: true}
	l3mdev := L3mdev{Family: unix.AF_INET}
	table := nl.NewRtAttr(nl.FRA_TABLE, nl.Uint32Attr(unix.RT_TABLE_LOCAL))
	at := func(priority uint32) *nl.RtAttr { return nl.NewRtAttr(nl.FRA_PRIORITY, nl.Uint32Attr(priority)) }
	device := nl.NewRtAttr(nl.FRA_L3MDEV, nl.Uint8Attr(1))
	// A number no kernel uses: it stands for a selector newer than this listing.
	const newer = 200
	cases := []struct {
		name                 string
		rule                 *Installed
		local, moved, l3mdev bool
	}{
		{"the kernel's local rule", decode(table, nl.NewRtAttr(nl.FRA_PROTOCOL, nl.Uint8Attr(unix.RTPROT_KERNEL))), true, false, false},
		{"a local rule added by hand", decode(table, nl.NewRtAttr(nl.FRA_PROTOCOL, nl.Uint8Attr(unix.RTPROT_BOOT))), true, false, false},
		{"the local rule with an instance", decode(table, at(1001)), false, true, false},
		{"the l3mdev rule", decode(device, at(1000)), false, false, true},
		{"an l3mdev rule elsewhere", decode(device, at(999)), false, false, false},
		{"a local rule for a mark", decode(table, at(1001), nl.NewRtAttr(nl.FRA_FWMARK, nl.Uint32Attr(1))), false, false, false},
		{"a local rule for an interface", decode(table, at(1001), nl.NewRtAttr(nl.FRA_IIFNAME, nl.ZeroTerminated("eth0"))), false, false, false},
		{"a local rule for a newer selector", decode(table, at(1001), nl.NewRtAttr(newer, nl.Uint32Attr(1))), false, false, false},
		{"another table", decode(nl.NewRtAttr(nl.FRA_TABLE, nl.Uint32Attr(1002)), at(1001)), false, false, false},
	}
	for _, tc := range cases {
		if got := local.Is(tc.rule); got != tc.local {
			t.Errorf("%s: the local rule at 0: %v, want %v", tc.name, got, tc.local)
		}
		if got := moved.Is(tc.rule); got != tc.moved {
			t.Errorf("%s: the local rule at 1001: %v, want %v", tc.name, got, tc.moved)
		}
		if got := l3mdev.Is(tc.rule); got != tc.l3mdev {
			t.Errorf("%s: the l3mdev rule: %v, want %v", tc.name, got, tc.l3mdev)
		}
	}
	if (Local{Family: unix.AF_INET6}).Is(decode(table)) {
		t.Error("an IPv4 rule was taken for the IPv6 local rule")
	}
}

// localRules answers the rules of the local table in a listing.
func localRules(rules []Installed) []Installed {
	var out []Installed
	for i := range rules {
		if rules[i].Table == unix.RT_TABLE_LOCAL {
			out = append(out, rules[i])
		}
	}
	return out
}

func mustList(t *testing.T, family int) []Installed {
	t.Helper()
	rules, err := List(family)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the local rule moves from 0 to 1001 and
// back in a real kernel. At 0 it has the protocol of the kernel's own rule, and at 1001
// that of the interface component. An Add of a rule that is there and a Delete of one
// that is not both answer nil.
// PREVENTS: a router left with two local rules or with none, and a restored rule that
// the MPLS conflict check does not take for the kernel's own.
func TestLocalRuleMovesInTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for name, family := range bothFamilies {
		kernel, moved := Local{Family: family}, Local{Family: family, WithInstance: true}
		expect := func(step string, priority int, protocol uint8) {
			t.Helper()
			local := localRules(mustList(t, family))
			if len(local) != 1 {
				t.Fatalf("%s %s: %d local rules, want 1: %+v", name, step, len(local), local)
			}
			if local[0].Priority != priority || local[0].Protocol != protocol || local[0].Type != unix.FR_ACT_TO_TBL {
				t.Errorf("%s %s: priority %d, protocol %d, action %d; want %d, %d, %d", name, step,
					local[0].Priority, local[0].Protocol, local[0].Type, priority, protocol, unix.FR_ACT_TO_TBL)
			}
		}
		move := func(to, from Local) {
			t.Helper()
			for range 2 {
				if err := to.Add(); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if err := from.Delete(); err != nil {
					t.Fatal(err)
				}
			}
		}
		expect("at the start", 0, unix.RTPROT_KERNEL)
		if err := kernel.Add(); err != nil {
			t.Fatal(err)
		}
		expect("after an add of the kernel's own rule", 0, unix.RTPROT_KERNEL)
		move(moved, kernel)
		expect("with an instance", 1001, uint8(rtproto.Iface))
		move(kernel, moved)
		expect("after the last instance", 0, unix.RTPROT_KERNEL)
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-3 -- the listing sees the l3mdev rule the
// kernel adds with the first VRF device. Add leaves that one rule alone, Delete removes
// it, and Add puts back a rule that lists the same.
// PREVENTS: a second l3mdev rule beside the kernel's, and an instance made after the
// rule was lost whose packets follow the main table.
func TestL3mdevRuleInTheKernel(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	vrftest.AddDevice(t, "red", 1000, "")
	for name, family := range bothFamilies {
		rule := L3mdev{Family: family}
		expect := func(step string, count int) {
			t.Helper()
			found := 0
			rules := mustList(t, family)
			for i := range rules {
				if !rules[i].L3mdev {
					continue
				}
				found++
				if rules[i].Priority != 1000 || rules[i].Protocol != unix.RTPROT_KERNEL || rules[i].Type != unix.FR_ACT_TO_TBL {
					t.Errorf("%s %s: priority %d, protocol %d, action %d", name, step, rules[i].Priority, rules[i].Protocol, rules[i].Type)
				}
			}
			if found != count {
				t.Fatalf("%s %s: %d l3mdev rules, want %d: %+v", name, step, found, count, rules)
			}
		}
		steps := []struct {
			name  string
			run   func() error
			count int
		}{
			{"with the kernel's own rule", func() error { return nil }, 1},
			{"after an add beside it", rule.Add, 1},
			{"after a delete", rule.Delete, 0},
			{"after a second delete", rule.Delete, 0},
			{"after an add", rule.Add, 1},
		}
		for _, step := range steps {
			if err := step.run(); err != nil {
				t.Fatalf("%s %s: %v", name, step.name, err)
			}
			expect(step.name, step.count)
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-25 -- DeleteFits says which rules the kernel can
// take for the one a delete names: at 0 a local rule of any protocol, at 1001 only one of
// Ze's, at 1000 only an l3mdev rule of the kernel's, each with a selector or without.
// Method: compare rules built by hand, with no kernel.
// PREVENTS: a delete sent while a rule of somebody else is the first that fits.
//
// MUTATION: answer RTPROT_UNSPEC from Local.deleteProtocol for both places, or compare a
// protocol of RTPROT_UNSPEC in fitsDelete.
func TestDeleteFits(t *testing.T) {
	build := func(priority, table int, protocol uint8, l3mdev bool, inputInterface string) *Installed {
		rule := netlink.NewRule()
		rule.Family, rule.Priority, rule.Table, rule.Protocol = unix.AF_INET, priority, table, protocol
		rule.Type, rule.IifName = unix.FR_ACT_TO_TBL, inputInterface
		return &Installed{Rule: *rule, L3mdev: l3mdev}
	}
	local, moved := Local{Family: unix.AF_INET}, Local{Family: unix.AF_INET, WithInstance: true}
	l3mdev := L3mdev{Family: unix.AF_INET}
	const ze = uint8(rtproto.Iface)
	none := netlink.NewRule().Table
	for _, tc := range []struct {
		name                 string
		rule                 *Installed
		local, moved, l3mdev bool
	}{
		{"the kernel's local rule", build(0, unix.RT_TABLE_LOCAL, unix.RTPROT_KERNEL, false, ""), true, false, false},
		{"a local rule added by hand at 0", build(0, unix.RT_TABLE_LOCAL, unix.RTPROT_BOOT, false, ""), true, false, false},
		{"a local rule for an interface at 0", build(0, unix.RT_TABLE_LOCAL, unix.RTPROT_BOOT, false, "eth0"), true, false, false},
		{"Ze's local rule at 1001", build(1001, unix.RT_TABLE_LOCAL, ze, false, ""), false, true, false},
		{"a local rule added by hand at 1001", build(1001, unix.RT_TABLE_LOCAL, unix.RTPROT_BOOT, false, ""), false, false, false},
		{"a local rule for an interface with Ze's protocol", build(1001, unix.RT_TABLE_LOCAL, ze, false, "eth0"), false, true, false},
		{"another table", build(1001, unix.RT_TABLE_MAIN, ze, false, ""), false, false, false},
		{"the kernel's l3mdev rule", build(1000, none, unix.RTPROT_KERNEL, true, ""), false, false, true},
		{"an l3mdev rule added by hand", build(1000, none, unix.RTPROT_BOOT, true, ""), false, false, false},
		{"no l3mdev rule at 1000", build(1000, unix.RT_TABLE_MAIN, unix.RTPROT_KERNEL, false, ""), false, false, false},
	} {
		if got := local.DeleteFits(tc.rule); got != tc.local {
			t.Errorf("%s: a delete at 0 fits: %v, want %v", tc.name, got, tc.local)
		}
		if got := moved.DeleteFits(tc.rule); got != tc.moved {
			t.Errorf("%s: a delete at 1001 fits: %v, want %v", tc.name, got, tc.moved)
		}
		if got := l3mdev.DeleteFits(tc.rule); got != tc.l3mdev {
			t.Errorf("%s: a delete of the l3mdev rule fits: %v, want %v", tc.name, got, tc.l3mdev)
		}
	}
	if (Local{Family: unix.AF_INET6}).DeleteFits(build(0, unix.RT_TABLE_LOCAL, unix.RTPROT_KERNEL, false, "")) {
		t.Error("a delete of the IPv6 local rule fits an IPv4 rule")
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-25 -- in a real kernel an equal rule of another
// protocol stands beside Ze's local rule at 1001 and beside the kernel's l3mdev rule. A
// delete takes only the one with the protocol it names, although the other comes first, and
// a second delete takes nothing.
// PREVENTS: the rule of another program deleted in place of Ze's.
//
// MUTATION: leave the protocol out of the request of Local.Delete or of L3mdev.Delete.
func TestDeleteKeepsTheRuleOfAnotherProgram(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// The kernel here has no VRF device, so it has not added its own l3mdev rule.
	for name, family := range bothFamilies {
		moved, l3mdev := Local{Family: family, WithInstance: true}, L3mdev{Family: family}
		foreign, err := moved.Rule()
		if err != nil {
			t.Fatal(err)
		}
		foreign.Protocol = unix.RTPROT_BOOT
		if err := netlink.RuleAdd(foreign); err != nil {
			t.Fatal(err)
		}
		request, err := l3mdev.request(unix.RTM_NEWRULE, unix.NLM_F_CREATE|unix.NLM_F_EXCL)
		if err != nil {
			t.Fatal(err)
		}
		// The kernel reads the last of two equal attributes.
		request.AddData(nl.NewRtAttr(nl.FRA_PROTOCOL, nl.Uint8Attr(unix.RTPROT_BOOT)))
		if _, err := request.Execute(unix.NETLINK_ROUTE, 0); err != nil {
			t.Fatal(err)
		}
		for what, rule := range map[string]struct {
			add, remove func() error
			is          func(*Installed) bool
			protocol    uint8
		}{
			"local":  {moved.Add, moved.Delete, moved.Is, uint8(rtproto.Iface)},
			"l3mdev": {l3mdev.Add, l3mdev.Delete, l3mdev.Is, unix.RTPROT_KERNEL},
		} {
			expect := func(step string, want ...uint8) {
				t.Helper()
				var got []uint8
				rules := mustList(t, family)
				for i := range rules {
					if rule.is(&rules[i]) {
						got = append(got, rules[i].Protocol)
					}
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s %s %s: protocols %v, want %v", name, what, step, got, want)
				}
			}
			if err := rule.add(); err != nil {
				t.Fatal(err)
			}
			expect("after an add beside the other", unix.RTPROT_BOOT, rule.protocol)
			for _, step := range []string{"after a delete", "after a second delete"} {
				if err := rule.remove(); err != nil {
					t.Fatal(err)
				}
				expect(step, unix.RTPROT_BOOT)
			}
		}
	}
}
