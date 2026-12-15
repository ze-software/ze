//go:build linux

package firewallnft

import (
	"bytes"
	"io"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/nftables"
	"github.com/google/nftables/expr"
	"github.com/mdlayher/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// VALIDATES: Category A -- lowerFamily rejects unknown values.
// PREVENTS: silent default to inet when an invalid family reaches the backend.
func TestLowerFamilyUnknownRejects(t *testing.T) {
	if _, err := lowerFamily(firewall.TableFamily(0)); err == nil {
		t.Fatal("lowerFamily(0) must reject")
	}
	if _, err := lowerFamily(firewall.TableFamily(99)); err == nil {
		t.Fatal("lowerFamily(99) must reject")
	}
	got, err := lowerFamily(firewall.FamilyInet)
	if err != nil {
		t.Fatalf("lowerFamily(Inet): %v", err)
	}
	if got != nftables.TableFamilyINet {
		t.Errorf("lowerFamily(Inet) = %v, want %v", got, nftables.TableFamilyINet)
	}
}

func TestShouldDeleteTableScopesToDesiredOrApplied(t *testing.T) {
	b := &backend{applied: map[string]struct{}{"ze_old": {}}}
	desired := tableNameSet([]firewall.Table{{Name: "ze_new", Family: firewall.FamilyInet}})

	if !b.shouldDeleteTable(&nftables.Table{Name: "ze_new"}, desired) {
		t.Fatal("desired ze table should be replaced")
	}
	if !b.shouldDeleteTable(&nftables.Table{Name: "ze_old"}, desired) {
		t.Fatal("previously applied ze table should be removed as orphan")
	}
	if b.shouldDeleteTable(&nftables.Table{Name: "ze_other"}, desired) {
		t.Fatal("unknown ze table must not be swept by prefix")
	}
	if b.shouldDeleteTable(&nftables.Table{Name: "external"}, desired) {
		t.Fatal("non-ze table must not be touched")
	}
}

// The name/family/chain decision this file used to test in
// TestLegacyTableIsSweptOnlyInTheFamilyZeWroteIt now lives where it is decided,
// firewall.IsLegacyTable, and is tested there with the chain cases this file
// could not reach (internal/component/firewall/legacy_tables_test.go). The
// kernel-reading half of the wrapper is driven end to end against a real kernel
// by TestApplyRemovesTheLegacyUnprefixedTableOnce and
// TestApplyLeavesAnotherToolsTableAlone in integration_linux_test.go. What
// neither of those reaches is the wrapper's three REFUSALS, which return before
// any netlink call, so the test below keeps them covered here.

// VALIDATES: (*backend).isLegacyTable answers no, without touching the kernel,
// for each input that cannot be a table an older ze build wrote.
// PREVENTS: two regressions the integration tests cannot see. They drive the
// wrapper against a live connection, so they exercise only the path that gets
// as far as reading chains. These three returns happen BEFORE that, and the nil
// guard is the one that would turn a defensive check into a panic inside the
// sweep loop if it were dropped. The receiver carries a nil conn on purpose: a
// case that reached the netlink socket would panic here rather than pass quietly.
func TestIsLegacyTableRefusesBeforeItReadsTheKernel(t *testing.T) {
	b := &backend{}

	if b.isLegacyTable(nil) {
		t.Fatal("a nil table must not be swept")
	}
	if b.isLegacyTable(&nftables.Table{Name: "flowspec", Family: nftables.TableFamilyUnspecified}) {
		t.Fatal("a family raiseFamily cannot name must not be swept")
	}
	if b.isLegacyTable(&nftables.Table{Name: "operator-table", Family: nftables.TableFamilyINet}) {
		t.Fatal("a name ze never wrote bare must not be swept")
	}
	if b.isLegacyTable(&nftables.Table{Name: "flowspec", Family: nftables.TableFamilyIPv4}) {
		t.Fatal("a legacy name in another family must not be swept")
	}
	if b.isLegacyTable(&nftables.Table{Name: "ze_flowspec", Family: nftables.TableFamilyINet}) {
		t.Fatal("the renamed table is owned by its prefix, not by the legacy list")
	}
}

// VALIDATES: fw-10 AC-13 -- an element `timeout` leaf reaches the kernel:
// lowerSet maps SetFlagTimeout to nftables.Set.HasTimeout and converts each
// element's uint32 seconds to time.Duration. The vendored library emits
// NFTA_SET_ELEM_TIMEOUT only when the parent set has HasTimeout
// (vendor/github.com/google/nftables/set.go SetAddElements), so a set
// without the flag silently drops every element timeout.
// PREVENTS: regression of the firewall firewall-set-element-timeout failure where
// applySet never set HasTimeout and elements were programmed timeout-less.
func TestLowerSetTimeoutFlagAndElementTimeouts(t *testing.T) {
	table := &nftables.Table{Name: "ze_t", Family: nftables.TableFamilyINet}
	s := &firewall.Set{
		Name:  "transient",
		Type:  firewall.SetTypeIPv4,
		Flags: firewall.SetFlagTimeout,
		Elements: []firewall.SetElement{
			{Value: "10.0.0.1", Timeout: 3600},
			{Value: "10.0.0.2"},
		},
	}
	nftSet, elements, err := lowerSet(table, s)
	if err != nil {
		t.Fatalf("lowerSet: %v", err)
	}
	if !nftSet.HasTimeout {
		t.Error("SetFlagTimeout must lower to nftables.Set.HasTimeout=true; without it the library drops every element timeout")
	}
	if len(elements) != 2 {
		t.Fatalf("lowerSet elements = %d, want 2", len(elements))
	}
	if got, want := elements[0].Timeout, time.Hour; got != want {
		t.Errorf("element[0].Timeout = %v, want %v", got, want)
	}
	if elements[1].Timeout != 0 {
		t.Errorf("element[1].Timeout = %v, want 0 (unset stays no-timeout)", elements[1].Timeout)
	}

	s.Flags = firewall.SetFlagInterval
	nftSet, _, err = lowerSet(table, s)
	if err != nil {
		t.Fatalf("lowerSet(interval): %v", err)
	}
	if nftSet.HasTimeout {
		t.Error("HasTimeout must be false without SetFlagTimeout")
	}
	if !nftSet.Interval {
		t.Error("SetFlagInterval must still lower to Interval=true")
	}
}

// VALIDATES: Category A -- lowerHook rejects unknown hooks.
// PREVENTS: silent fall-back to ingress for an arbitrary hook value.
func TestLowerHookUnknownRejects(t *testing.T) {
	if _, err := lowerHook(nftables.TableFamilyINet, firewall.ChainHook(0)); err == nil {
		t.Fatal("lowerHook(0) must reject")
	}
	if _, err := lowerHook(nftables.TableFamilyINet, firewall.ChainHook(99)); err == nil {
		t.Fatal("lowerHook(99) must reject")
	}
}

// VALIDATES: Category A -- lowerFlowtableHook rejects any non-ingress hook.
// PREVENTS: operator asking for an input/output/forward flowtable and getting an ingress
// flowtable programmed instead.
func TestLowerFlowtableHookRejectsNonIngress(t *testing.T) {
	for _, h := range []firewall.ChainHook{
		firewall.HookInput, firewall.HookOutput, firewall.HookForward,
		firewall.HookPrerouting, firewall.HookPostrouting, firewall.HookEgress,
	} {
		if _, err := lowerFlowtableHook(h); err == nil {
			t.Errorf("lowerFlowtableHook(%q) must reject", h)
		}
	}
	if _, err := lowerFlowtableHook(firewall.HookIngress); err != nil {
		t.Errorf("lowerFlowtableHook(Ingress): %v", err)
	}
}

// VALIDATES: Category A -- lowerChainType / lowerPolicy / lowerSetType reject
// unknown values instead of defaulting.
// PREVENTS: a corrupt or zero-valued chain type, policy, or set type becoming
// filter / accept / ipv4 at Apply.
func TestLowerEnumsRejectUnknown(t *testing.T) {
	if _, err := lowerChainType(firewall.ChainType(0)); err == nil {
		t.Error("lowerChainType(0) must reject")
	}
	if _, err := lowerPolicy(firewall.Policy(0)); err == nil {
		t.Error("lowerPolicy(0) must reject")
	}
	if _, err := lowerSetType(firewall.SetType(0)); err == nil {
		t.Error("lowerSetType(0) must reject")
	}
}

// An unvalidated owner set must be rejected before its elements reach the
// encoder's closed, already-validated type dispatch.
func TestLowerSetRejectsUnknownTypeBeforeEncoding(t *testing.T) {
	for _, tc := range []struct {
		typ  firewall.SetType
		want string
	}{
		{0, "unknown set type 0"},
		{99, "unknown set type 99"},
	} {
		table := &nftables.Table{Name: "ze_t", Family: nftables.TableFamilyINet}
		set := &firewall.Set{
			Name:     "unvalidated",
			Type:     tc.typ,
			Elements: []firewall.SetElement{{Value: "192.0.2.1"}},
		}
		got, elements, err := lowerSet(table, set)
		if err == nil || err.Error() != tc.want {
			t.Fatalf("type %d: got error %v, want %q", tc.typ, err, tc.want)
		}
		if got != nil || elements != nil {
			t.Fatalf("type %d: rejection returned a set or elements", tc.typ)
		}
	}
}

// VALIDATES: Category A -- Counter.Name with a non-empty value is rejected.
// PREVENTS: a named counter silently collapsing to an anonymous one.
func TestLowerCounterRejectsName(t *testing.T) {
	if _, err := lowerCounter(firewall.Counter{}); err != nil {
		t.Fatalf("anonymous counter: %v", err)
	}
	_, err := lowerCounter(firewall.Counter{Name: "allow-ssh"})
	if err == nil || !strings.Contains(err.Error(), "named counter") {
		t.Fatalf("lowerCounter(Name=allow-ssh) err = %v, want \"named counter\" rejection", err)
	}
}

// VALIDATES: Category A -- every Log field the operator set reaches the
// kernel: a prefix is emitted only when NFTA_LOG_PREFIX is present in Key;
// the previous code set Key=0 which dropped every attribute including the
// prefix.
// PREVENTS: silent drop of Level / Group / Snaplen / Prefix.
func TestLowerLogEmitsAllFields(t *testing.T) {
	level := uint32(expr.LogLevelWarning)
	group := uint16(7)
	snap := uint32(128)
	exprs, err := lowerLog(firewall.Log{
		Prefix:  "drop: ",
		Level:   &level,
		Group:   &group,
		Snaplen: &snap,
	})
	if err != nil {
		t.Fatalf("lowerLog: %v", err)
	}
	if len(exprs) != 1 {
		t.Fatalf("lowerLog produced %d exprs, want 1", len(exprs))
	}
	got, ok := exprs[0].(*expr.Log)
	if !ok {
		t.Fatalf("lowerLog produced %T, want *expr.Log", exprs[0])
	}
	if string(got.Data) != "drop: " {
		t.Errorf("Data = %q, want %q", got.Data, "drop: ")
	}
	wantKey := uint32(1<<unix.NFTA_LOG_PREFIX | 1<<unix.NFTA_LOG_LEVEL | 1<<unix.NFTA_LOG_GROUP | 1<<unix.NFTA_LOG_SNAPLEN)
	if got.Key != wantKey {
		t.Errorf("Key = %#x, want %#x", got.Key, wantKey)
	}
	if got.Level != expr.LogLevelWarning {
		t.Errorf("Level = %d, want %d", got.Level, expr.LogLevelWarning)
	}
	if got.Group != 7 {
		t.Errorf("Group = %d, want 7", got.Group)
	}
	if got.Snaplen != 128 {
		t.Errorf("Snaplen = %d, want 128", got.Snaplen)
	}
}

// VALIDATES: Category A -- an empty Log still programs nothing silently;
// prefix-only emits only the prefix bit.
func TestLowerLogPrefixOnly(t *testing.T) {
	exprs, err := lowerLog(firewall.Log{Prefix: "x"})
	if err != nil {
		t.Fatalf("lowerLog: %v", err)
	}
	got, _ := exprs[0].(*expr.Log)
	if got.Key != 1<<unix.NFTA_LOG_PREFIX {
		t.Errorf("Key = %#x, want prefix-only %#x", got.Key, uint32(1<<unix.NFTA_LOG_PREFIX))
	}
}

// VALIDATES: Category A -- an explicit `level 0` (syslog emerg) reaches
// the kernel with the NFTA_LOG_LEVEL bit set, rather than being silently
// remapped to the kernel default (warning) because 0 looked like
// "unset".
// PREVENTS: operator writes `log level 0` and the kernel logs at warning.
func TestLowerLogExplicitLevelZero(t *testing.T) {
	zero := uint32(0)
	exprs, err := lowerLog(firewall.Log{Level: &zero})
	if err != nil {
		t.Fatalf("lowerLog: %v", err)
	}
	got, _ := exprs[0].(*expr.Log)
	if got.Key&(1<<unix.NFTA_LOG_LEVEL) == 0 {
		t.Errorf("NFTA_LOG_LEVEL bit missing for explicit level 0: Key = %#x", got.Key)
	}
	if got.Level != expr.LogLevelEmerg {
		t.Errorf("Level = %d, want LogLevelEmerg (%d)", got.Level, expr.LogLevelEmerg)
	}
}

// VALIDATES: Category A -- an unset Level / Group / Snaplen does NOT set
// its Key bit, leaving the kernel defaults in force.
func TestLowerLogUnsetLeavesDefaults(t *testing.T) {
	exprs, err := lowerLog(firewall.Log{Prefix: "x"})
	if err != nil {
		t.Fatalf("lowerLog: %v", err)
	}
	got, _ := exprs[0].(*expr.Log)
	if got.Key&(1<<unix.NFTA_LOG_LEVEL) != 0 {
		t.Error("NFTA_LOG_LEVEL set when Level was nil")
	}
	if got.Key&(1<<unix.NFTA_LOG_GROUP) != 0 {
		t.Error("NFTA_LOG_GROUP set when Group was nil")
	}
	if got.Key&(1<<unix.NFTA_LOG_SNAPLEN) != 0 {
		t.Error("NFTA_LOG_SNAPLEN set when Snaplen was nil")
	}
}

// VALIDATES: a masquerade port-range end without a start port is rejected --
// the only unsupported masquerade shape after port mapping and flags support
// landed. Port, Port+PortEnd, and the random/fully-random/persistent flags are
// now programmed by lowerMasquerade and covered by
// TestLowerMasqueradeWith{Ports,PortsSingle,Flags} and test/firewall/015,016.
func TestLowerMasqueradeRejectsPortEndWithoutStartPort(t *testing.T) {
	if _, err := lowerMasquerade(firewall.Masquerade{}); err != nil {
		t.Fatalf("plain masquerade: %v", err)
	}
	if _, err := lowerMasquerade(firewall.Masquerade{PortEnd: 2048}); err == nil {
		t.Error("masquerade with port-range end but no start port must reject")
	}
}

// VALIDATES: Category A -- lowerNAT honors PortEnd via RegProtoMax and
// rejects Flags until they are wired through.
// PREVENTS: an addr:lo-hi SNAT/DNAT silently collapsing to addr:lo.
func TestLowerNATPortRange(t *testing.T) {
	addr := netip.MustParseAddr("198.51.100.10")
	exprs, err := lowerNAT(addr, netip.Addr{}, 1024, 2048, 0, expr.NATTypeSourceNAT)
	if err != nil {
		t.Fatalf("lowerNAT(range): %v", err)
	}
	var nat *expr.NAT
	for _, e := range exprs {
		if n, ok := e.(*expr.NAT); ok {
			nat = n
		}
	}
	if nat == nil {
		t.Fatal("lowerNAT produced no *expr.NAT")
	}
	if nat.RegProtoMin != 2 {
		t.Errorf("RegProtoMin = %d, want 2", nat.RegProtoMin)
	}
	if nat.RegProtoMax != 3 {
		t.Errorf("RegProtoMax = %d, want 3", nat.RegProtoMax)
	}
}

// VALIDATES: Category A -- NAT flags reject until the backend can program them.
func TestLowerNATRejectsFlags(t *testing.T) {
	addr := netip.MustParseAddr("198.51.100.10")
	_, err := lowerNAT(addr, netip.Addr{}, 1024, 0, 1, expr.NATTypeSourceNAT)
	if err == nil {
		t.Error("lowerNAT with flags must reject")
	}
}

// VALIDATES: Category A -- inverted NAT port ranges reject instead of
// being programmed as a backwards range.
func TestLowerNATRejectsInvertedRange(t *testing.T) {
	addr := netip.MustParseAddr("198.51.100.10")
	if _, err := lowerNAT(addr, netip.Addr{}, 2048, 1024, 0, expr.NATTypeSourceNAT); err == nil {
		t.Error("lowerNAT(2048-1024) must reject inverted range")
	}
	if _, err := lowerNAT(addr, netip.Addr{}, 0, 2048, 0, expr.NATTypeSourceNAT); err == nil {
		t.Error("lowerNAT(0-2048) must reject range without lower bound")
	}
}

// VALIDATES: happy-path -- every TableFamily the model exposes round-trips
// through lowerFamily to the expected nftables family.
// PREVENTS: dropping a case from the switch and silently emitting a
// different family at Apply.
func TestLowerFamilyAllValid(t *testing.T) {
	tests := []struct {
		in   firewall.TableFamily
		want nftables.TableFamily
	}{
		{firewall.FamilyInet, nftables.TableFamilyINet},
		{firewall.FamilyIP, nftables.TableFamilyIPv4},
		{firewall.FamilyIP6, nftables.TableFamilyIPv6},
		{firewall.FamilyARP, nftables.TableFamilyARP},
		{firewall.FamilyBridge, nftables.TableFamilyBridge},
		{firewall.FamilyNetdev, nftables.TableFamilyNetdev},
	}
	for _, tt := range tests {
		t.Run(tt.in.String(), func(t *testing.T) {
			got, err := lowerFamily(tt.in)
			if err != nil {
				t.Fatalf("lowerFamily(%v): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("lowerFamily(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

// VALIDATES: happy-path -- every ChainHook round-trips to its nftables
// equivalent pointer.
// PREVENTS: dropping a case and silently remapping prerouting to ingress.
func TestLowerHookAllValid(t *testing.T) {
	tests := []struct {
		in   firewall.ChainHook
		want *nftables.ChainHook
	}{
		{firewall.HookInput, nftables.ChainHookInput},
		{firewall.HookOutput, nftables.ChainHookOutput},
		{firewall.HookForward, nftables.ChainHookForward},
		{firewall.HookPrerouting, nftables.ChainHookPrerouting},
		{firewall.HookPostrouting, nftables.ChainHookPostrouting},
		{firewall.HookIngress, nftables.ChainHookIngress},
		{firewall.HookEgress, nftables.ChainHookEgress},
	}
	for _, tt := range tests {
		t.Run(tt.in.String(), func(t *testing.T) {
			got, err := lowerHook(nftables.TableFamilyINet, tt.in)
			if err != nil {
				t.Fatalf("lowerHook(%v): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("lowerHook(%v) = %p, want %p", tt.in, got, tt.want)
			}
		})
	}
}

// VALIDATES: happy-path -- every ChainType round-trips; rejection already
// covered in TestLowerEnumsRejectUnknown.
func TestLowerChainTypeAllValid(t *testing.T) {
	tests := []struct {
		in   firewall.ChainType
		want nftables.ChainType
	}{
		{firewall.ChainFilter, nftables.ChainTypeFilter},
		{firewall.ChainNAT, nftables.ChainTypeNAT},
		{firewall.ChainRoute, nftables.ChainTypeRoute},
	}
	for _, tt := range tests {
		t.Run(tt.in.String(), func(t *testing.T) {
			got, err := lowerChainType(tt.in)
			if err != nil {
				t.Fatalf("lowerChainType(%v): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("lowerChainType(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

// VALIDATES: happy-path -- every Policy round-trips.
func TestLowerPolicyAllValid(t *testing.T) {
	tests := []struct {
		in   firewall.Policy
		want nftables.ChainPolicy
	}{
		{firewall.PolicyAccept, nftables.ChainPolicyAccept},
		{firewall.PolicyDrop, nftables.ChainPolicyDrop},
	}
	for _, tt := range tests {
		t.Run(tt.in.String(), func(t *testing.T) {
			got, err := lowerPolicy(tt.in)
			if err != nil {
				t.Fatalf("lowerPolicy(%v): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("lowerPolicy(%v) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

// VALIDATES: happy-path -- every SetType round-trips to the right
// nftables SetDatatype struct. Comparing by Name is enough; the
// underlying values (NFT_DATA_*) are what google/nftables encodes on
// the wire.
func TestLowerSetTypeAllValid(t *testing.T) {
	tests := []struct {
		in       firewall.SetType
		wantName string
	}{
		{firewall.SetTypeIPv4, nftables.TypeIPAddr.Name},
		{firewall.SetTypeIPv6, nftables.TypeIP6Addr.Name},
		{firewall.SetTypeEther, nftables.TypeEtherAddr.Name},
		{firewall.SetTypeInetService, nftables.TypeInetService.Name},
		{firewall.SetTypeMark, nftables.TypeMark.Name},
		{firewall.SetTypeIfname, nftables.TypeIFName.Name},
	}
	for _, tt := range tests {
		t.Run(tt.wantName, func(t *testing.T) {
			got, err := lowerSetType(tt.in)
			if err != nil {
				t.Fatalf("lowerSetType(%v): %v", tt.in, err)
			}
			if got.Name != tt.wantName {
				t.Errorf("lowerSetType(%v).Name = %q, want %q", tt.in, got.Name, tt.wantName)
			}
		})
	}
}

// VALIDATES: regression -- plain SNAT (no port, no range, no flags)
// still produces address-only NAT after the signature refactor that
// added PortEnd + Flags parameters.
// PREVENTS: the simple `snat to 1.2.3.4` config silently breaking.
func TestLowerSNATAddressOnly(t *testing.T) {
	exprs, err := lowerSNAT(firewall.SNAT{Address: netip.MustParseAddr("203.0.113.5")})
	if err != nil {
		t.Fatalf("lowerSNAT: %v", err)
	}
	var nat *expr.NAT
	var imms int
	for _, e := range exprs {
		switch ex := e.(type) {
		case *expr.NAT:
			nat = ex
		case *expr.Immediate:
			imms++
		}
	}
	if nat == nil {
		t.Fatal("no *expr.NAT emitted")
	}
	if nat.Type != expr.NATTypeSourceNAT {
		t.Errorf("Type = %v, want SourceNAT", nat.Type)
	}
	if nat.RegProtoMin != 0 || nat.RegProtoMax != 0 {
		t.Errorf("address-only SNAT set port registers: RegProtoMin=%d RegProtoMax=%d", nat.RegProtoMin, nat.RegProtoMax)
	}
	if imms != 1 {
		t.Errorf("immediates = %d, want 1 (address only)", imms)
	}
}

// VALIDATES: regression -- plain DNAT with a single port sets only the
// lo-port register, not the hi-port register.
func TestLowerDNATSinglePort(t *testing.T) {
	exprs, err := lowerDNAT(firewall.DNAT{
		Address: netip.MustParseAddr("203.0.113.5"),
		Port:    8080,
	})
	if err != nil {
		t.Fatalf("lowerDNAT: %v", err)
	}
	var nat *expr.NAT
	for _, e := range exprs {
		if n, ok := e.(*expr.NAT); ok {
			nat = n
		}
	}
	if nat == nil {
		t.Fatal("no *expr.NAT emitted")
	}
	if nat.Type != expr.NATTypeDestNAT {
		t.Errorf("Type = %v, want DestNAT", nat.Type)
	}
	if nat.RegProtoMin != 2 {
		t.Errorf("RegProtoMin = %d, want 2", nat.RegProtoMin)
	}
	if nat.RegProtoMax != 0 {
		t.Errorf("RegProtoMax = %d, want 0 (single port, no range)", nat.RegProtoMax)
	}
}

// VALIDATES: lowerNAT with an IPv6 address uses AF_INET6 (=10) rather
// than AF_INET. Covers the `addr.Is4()` false branch that no other
// test exercises.
func TestLowerNATIPv6(t *testing.T) {
	addr := netip.MustParseAddr("2001:db8::1")
	exprs, err := lowerNAT(addr, netip.Addr{}, 0, 0, 0, expr.NATTypeDestNAT)
	if err != nil {
		t.Fatalf("lowerNAT(ipv6): %v", err)
	}
	var nat *expr.NAT
	var imm *expr.Immediate
	for _, e := range exprs {
		switch ex := e.(type) {
		case *expr.NAT:
			nat = ex
		case *expr.Immediate:
			imm = ex
		}
	}
	if nat == nil || imm == nil {
		t.Fatalf("expected 1 Immediate + 1 NAT, got %d exprs", len(exprs))
	}
	const AFInet6 = 10
	if nat.Family != AFInet6 {
		t.Errorf("Family = %d, want %d (AF_INET6)", nat.Family, AFInet6)
	}
	if len(imm.Data) != 16 {
		t.Errorf("address bytes = %d, want 16 for IPv6", len(imm.Data))
	}
}

// VALIDATES: anonymous Counter still works after the name-rejection fix.
// PREVENTS: Counter{} stopped producing a counter expression.
func TestLowerCounterAnonymous(t *testing.T) {
	exprs, err := lowerCounter(firewall.Counter{})
	if err != nil {
		t.Fatalf("lowerCounter({}): %v", err)
	}
	if len(exprs) != 1 {
		t.Fatalf("len = %d, want 1", len(exprs))
	}
	if _, ok := exprs[0].(*expr.Counter); !ok {
		t.Errorf("type = %T, want *expr.Counter", exprs[0])
	}
}

// VALIDATES: plain Masquerade{} still produces an expr.Masq; the
// new rejection logic only fires on non-zero fields.
func TestLowerMasqueradePlain(t *testing.T) {
	exprs, err := lowerMasquerade(firewall.Masquerade{})
	if err != nil {
		t.Fatalf("lowerMasquerade({}): %v", err)
	}
	if len(exprs) != 1 {
		t.Fatalf("len = %d, want 1", len(exprs))
	}
	if _, ok := exprs[0].(*expr.Masq); !ok {
		t.Errorf("type = %T, want *expr.Masq", exprs[0])
	}
}

func TestLowerMasqueradeWithPorts(t *testing.T) {
	m := firewall.Masquerade{Port: 1024, PortEnd: 65535}
	exprs, err := lowerMasquerade(m)
	if err != nil {
		t.Fatalf("lowerMasquerade: %v", err)
	}
	// Expect: Immediate(reg1, port_min) + Immediate(reg2, port_max) + Masq{ToPorts: true, ...}
	if len(exprs) < 2 {
		t.Fatalf("len = %d, want >= 2", len(exprs))
	}
	masq, ok := exprs[len(exprs)-1].(*expr.Masq)
	if !ok {
		t.Fatalf("last expr = %T, want *expr.Masq", exprs[len(exprs)-1])
	}
	if !masq.ToPorts {
		t.Error("ToPorts = false, want true")
	}
	if masq.RegProtoMin == 0 {
		t.Error("RegProtoMin = 0, want non-zero")
	}
}

func TestLowerMasqueradeWithPortsSingle(t *testing.T) {
	m := firewall.Masquerade{Port: 8080}
	exprs, err := lowerMasquerade(m)
	if err != nil {
		t.Fatalf("lowerMasquerade: %v", err)
	}
	masq, ok := exprs[len(exprs)-1].(*expr.Masq)
	if !ok {
		t.Fatalf("last expr = %T, want *expr.Masq", exprs[len(exprs)-1])
	}
	if !masq.ToPorts {
		t.Error("ToPorts = false, want true")
	}
	if masq.RegProtoMax != 0 {
		t.Errorf("RegProtoMax = %d, want 0 (single port)", masq.RegProtoMax)
	}
}

func TestLowerMasqueradeWithFlags(t *testing.T) {
	tests := []struct {
		name string
		flag uint32
		want func(*expr.Masq) bool
	}{
		{"random", firewall.MasqFlagRandom, func(m *expr.Masq) bool { return m.Random }},
		{"random full", firewall.MasqFlagFullyRandom, func(m *expr.Masq) bool { return m.FullyRandom }},
		{"persistent", firewall.MasqFlagPersistent, func(m *expr.Masq) bool { return m.Persistent }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := firewall.Masquerade{Flags: tt.flag}
			exprs, err := lowerMasquerade(m)
			if err != nil {
				t.Fatalf("lowerMasquerade: %v", err)
			}
			if len(exprs) != 1 {
				t.Fatalf("len = %d, want 1", len(exprs))
			}
			masq, ok := exprs[0].(*expr.Masq)
			if !ok {
				t.Fatalf("type = %T, want *expr.Masq", exprs[0])
			}
			if !tt.want(masq) {
				t.Errorf("flag %s not set on expr.Masq", tt.name)
			}
			if masq.ToPorts {
				t.Error("ToPorts = true, want false (flags path)")
			}
		})
	}
}

// VALIDATES: Category B -- MatchConnMark lowers via Ct(MARK) rather
// than Meta(MARK), and carries the mask through to the Bitwise step.
// PREVENTS: the parser accepting `connection-mark 0x10/0xff` and
// Apply returning "unsupported match type" (the pre-P0 behavior).
func TestLowerMatchConnMark(t *testing.T) {
	exprs, err := lowerConnMarkMatch(0x10, 0xFF)
	if err != nil {
		t.Fatalf("lowerConnMarkMatch: %v", err)
	}
	if len(exprs) != 3 {
		t.Fatalf("len = %d, want 3 (Ct + Bitwise + Cmp)", len(exprs))
	}
	ct, ok := exprs[0].(*expr.Ct)
	if !ok {
		t.Fatalf("exprs[0] = %T, want *expr.Ct", exprs[0])
	}
	if ct.Key != expr.CtKeyMARK {
		t.Errorf("Ct.Key = %v, want CtKeyMARK", ct.Key)
	}
	if ct.SourceRegister {
		t.Error("Ct.SourceRegister = true; read should have dest register")
	}
}

// VALIDATES: Category B -- SetConnMark writes through Ct(MARK) with
// SourceRegister=true. Full-mask path is immediate+ct, masked path
// reads-clears-ors-writes.
func TestLowerSetConnMarkFullMask(t *testing.T) {
	exprs, err := lowerSetConnMark(0x10, 0xFFFFFFFF)
	if err != nil {
		t.Fatalf("lowerSetConnMark(fullmask): %v", err)
	}
	if len(exprs) != 2 {
		t.Fatalf("len = %d, want 2 (Immediate + Ct write)", len(exprs))
	}
	ct, ok := exprs[1].(*expr.Ct)
	if !ok {
		t.Fatalf("exprs[1] = %T, want *expr.Ct", exprs[1])
	}
	if !ct.SourceRegister {
		t.Error("Ct.SourceRegister = false; write needs source register")
	}
	if ct.Key != expr.CtKeyMARK {
		t.Errorf("Ct.Key = %v, want CtKeyMARK", ct.Key)
	}
}

func TestLowerSetConnMarkMasked(t *testing.T) {
	exprs, err := lowerSetConnMark(0x10, 0xFF)
	if err != nil {
		t.Fatalf("lowerSetConnMark(masked): %v", err)
	}
	if len(exprs) != 3 {
		t.Fatalf("len = %d, want 3 (Ct read + Bitwise + Ct write)", len(exprs))
	}
	first, ok := exprs[0].(*expr.Ct)
	if !ok || first.SourceRegister {
		t.Error("first expr must be Ct read (SourceRegister=false)")
	}
	last, ok := exprs[2].(*expr.Ct)
	if !ok || !last.SourceRegister {
		t.Error("last expr must be Ct write (SourceRegister=true)")
	}
}

// VALIDATES: Category B -- SetDSCP lowers to payload-read + bitwise +
// payload-write with IPv4 header checksum recomputation.
// PREVENTS: the parser accepting `dscp-set ef` and Apply rejecting it.
func TestLowerSetDSCP(t *testing.T) {
	exprs, err := lowerSetDSCP(unix.NFPROTO_IPV4, 46) // EF
	if err != nil {
		t.Fatalf("lowerSetDSCP: %v", err)
	}
	if len(exprs) != 3 {
		t.Fatalf("len = %d, want 3 (Payload read + Bitwise + Payload write)", len(exprs))
	}
	read, ok := exprs[0].(*expr.Payload)
	if !ok || read.OperationType != expr.PayloadLoad {
		t.Error("exprs[0] must be a Payload Load")
	}
	if read.Offset != 1 || read.Len != 1 {
		t.Errorf("Payload read offset=%d len=%d, want 1/1 (TOS byte)", read.Offset, read.Len)
	}
	bw, ok := exprs[1].(*expr.Bitwise)
	if !ok {
		t.Fatalf("exprs[1] = %T, want *expr.Bitwise", exprs[1])
	}
	if bw.Mask[0] != 0x03 {
		t.Errorf("Bitwise.Mask = %#x, want 0x03 (preserve ECN)", bw.Mask[0])
	}
	if bw.Xor[0] != 46<<2 {
		t.Errorf("Bitwise.Xor = %#x, want %#x (dscp<<2)", bw.Xor[0], uint8(46<<2))
	}
	write, ok := exprs[2].(*expr.Payload)
	if !ok || write.OperationType != expr.PayloadWrite {
		t.Error("exprs[2] must be a Payload Write")
	}
	if write.CsumType != expr.CsumTypeInet || write.CsumOffset != 10 {
		t.Errorf("checksum = %v/%d, want Inet/10", write.CsumType, write.CsumOffset)
	}
}

// VALIDATES: SetTCPMSS lowers to Immediate(r1, mss) + Exthdr(write,
// tcp option 2, offset 2, len 2). This is the nftables equivalent of
// `tcp option maxseg size set <mss>`.
func TestLowerSetTCPMSS(t *testing.T) {
	exprs, err := lowerSetTCPMSS(1400)
	if err != nil {
		t.Fatalf("lowerSetTCPMSS: %v", err)
	}
	if len(exprs) != 2 {
		t.Fatalf("len = %d, want 2 (Immediate + Exthdr)", len(exprs))
	}
	imm, ok := exprs[0].(*expr.Immediate)
	if !ok {
		t.Fatalf("exprs[0] = %T, want *expr.Immediate", exprs[0])
	}
	if imm.Register != 1 {
		t.Errorf("Immediate.Register = %d, want 1", imm.Register)
	}
	if len(imm.Data) != 2 || imm.Data[0] != 0x05 || imm.Data[1] != 0x78 {
		t.Errorf("Immediate.Data = %v, want [0x05 0x78] for MSS 1400", imm.Data)
	}
	exthdr, ok := exprs[1].(*expr.Exthdr)
	if !ok {
		t.Fatalf("exprs[1] = %T, want *expr.Exthdr", exprs[1])
	}
	if exthdr.SourceRegister != 1 {
		t.Errorf("Exthdr.SourceRegister = %d, want 1", exthdr.SourceRegister)
	}
	if exthdr.Type != 2 {
		t.Errorf("Exthdr.Type = %d, want 2 (TCP MSS option kind)", exthdr.Type)
	}
	if exthdr.Offset != 2 {
		t.Errorf("Exthdr.Offset = %d, want 2 (past kind+length)", exthdr.Offset)
	}
	if exthdr.Len != 2 {
		t.Errorf("Exthdr.Len = %d, want 2 (MSS is uint16)", exthdr.Len)
	}
	if exthdr.Op != expr.ExthdrOpTcpopt {
		t.Errorf("Exthdr.Op = %v, want ExthdrOpTcpopt", exthdr.Op)
	}
}

// VALIDATES: ClampTCPMSSToPMTU, reached through lowerAction, lowers to
// Rt(r1, TCPMSS), Byteorder(r1 = hton(r1, 2, 2)), then the same two-byte
// Exthdr write lowerSetTCPMSS emits: the nftables equivalent of
// `tcp option maxseg size set rt mtu`.
// PREVENTS: a missing byteorder, which leaves the host-order route MSS in the
// register the write reads as network order (nft_reg_store16 in nft_rt.c,
// nft_reg_load16 into a __be16 in nft_exthdr.c), so the kernel guard sees a
// byte-swapped value and never clamps; and a write that is not two bytes at
// offset 2, which loses the guard that never raises a smaller MSS.
func TestLowerClampToPMTU(t *testing.T) {
	exprs, err := lowerAction(nil, firewall.ClampTCPMSSToPMTU{}, unix.NFPROTO_INET)
	if err != nil {
		t.Fatalf("lowerAction: %v", err)
	}
	if len(exprs) != 3 {
		t.Fatalf("len = %d, want 3 (Rt + Byteorder + Exthdr)", len(exprs))
	}
	rt, ok := exprs[0].(*expr.Rt)
	if !ok {
		t.Fatalf("exprs[0] = %T, want *expr.Rt", exprs[0])
	}
	if rt.Register != 1 || rt.Key != expr.RtTCPMSS {
		t.Errorf("Rt = %+v, want register 1, key RtTCPMSS", rt)
	}
	order, ok := exprs[1].(*expr.Byteorder)
	if !ok {
		t.Fatalf("exprs[1] = %T, want *expr.Byteorder", exprs[1])
	}
	if order.SourceRegister != 1 || order.DestRegister != 1 {
		t.Errorf("Byteorder registers = %d -> %d, want 1 -> 1", order.SourceRegister, order.DestRegister)
	}
	if order.Op != expr.ByteorderHton || order.Len != 2 || order.Size != 2 {
		t.Errorf("Byteorder = %+v, want hton, len 2, size 2", order)
	}
	exthdr, ok := exprs[2].(*expr.Exthdr)
	if !ok {
		t.Fatalf("exprs[2] = %T, want *expr.Exthdr", exprs[2])
	}
	fixed, err := lowerSetTCPMSS(1400)
	if err != nil {
		t.Fatalf("lowerSetTCPMSS: %v", err)
	}
	want, ok := fixed[1].(*expr.Exthdr)
	if !ok {
		t.Fatalf("lowerSetTCPMSS write = %T, want *expr.Exthdr", fixed[1])
	}
	if *exthdr != *want {
		t.Errorf("Exthdr = %+v, want the tcp-mss-set write %+v", *exthdr, *want)
	}
	if exthdr.SourceRegister != 1 || exthdr.Type != 2 || exthdr.Offset != 2 || exthdr.Len != 2 || exthdr.Op != expr.ExthdrOpTcpopt {
		t.Errorf("Exthdr = %+v, want write of r1 into tcp option 2 at offset 2, len 2", *exthdr)
	}
}

// VALIDATES: SetTCPMSS rejects zero MSS.
func TestLowerSetTCPMSSZeroRejects(t *testing.T) {
	if _, err := lowerSetTCPMSS(0); err == nil {
		t.Error("lowerSetTCPMSS(0) must reject")
	}
}

// VALIDATES: Category B -- SetDSCP rejects out-of-range values rather
// than truncating. 64 occupies bit 6 which would spill into the ECN
// field once shifted.
func TestLowerSetDSCPOutOfRange(t *testing.T) {
	if _, err := lowerSetDSCP(unix.NFPROTO_IPV4, 64); err == nil {
		t.Error("lowerSetDSCP(64) must reject")
	}
	if _, err := lowerSetDSCP(unix.NFPROTO_IPV4, 255); err == nil {
		t.Error("lowerSetDSCP(255) must reject")
	}
	if _, err := lowerSetDSCP(unix.NFPROTO_IPV6, 64); err == nil {
		t.Error("lowerSetDSCP(ipv6, 64) must reject")
	}
}

// VALIDATES: Category B -- Redirect with a port loads it into a
// register and hands it to the Redir expression.
// PREVENTS: the parser accepting `redirect to 8080` and Apply rejecting.
func TestLowerRedirectPort(t *testing.T) {
	exprs, err := lowerRedirect(firewall.Redirect{Port: 8080})
	if err != nil {
		t.Fatalf("lowerRedirect: %v", err)
	}
	if len(exprs) != 2 {
		t.Fatalf("len = %d, want 2 (Immediate + Redir)", len(exprs))
	}
	imm, ok := exprs[0].(*expr.Immediate)
	if !ok {
		t.Fatalf("exprs[0] = %T, want *expr.Immediate", exprs[0])
	}
	if len(imm.Data) != 2 {
		t.Errorf("Immediate.Data len = %d, want 2 (port bytes)", len(imm.Data))
	}
	// port 8080 big-endian = 0x1f 0x90
	if imm.Data[0] != 0x1f || imm.Data[1] != 0x90 {
		t.Errorf("Immediate.Data = %v, want [0x1f 0x90] for port 8080", imm.Data)
	}
	red, ok := exprs[1].(*expr.Redir)
	if !ok {
		t.Fatalf("exprs[1] = %T, want *expr.Redir", exprs[1])
	}
	if red.RegisterProtoMin == 0 {
		t.Error("Redir.RegisterProtoMin = 0; must reference the port register")
	}
}

// VALIDATES: Category B -- Redirect without a port produces a bare
// Redir expression (redirects to the same port on localhost). This is
// uncommon but valid at the nftables layer.
func TestLowerRedirectNoPort(t *testing.T) {
	exprs, err := lowerRedirect(firewall.Redirect{})
	if err != nil {
		t.Fatalf("lowerRedirect({}): %v", err)
	}
	if len(exprs) != 1 {
		t.Fatalf("len = %d, want 1 (Redir only)", len(exprs))
	}
	red, ok := exprs[0].(*expr.Redir)
	if !ok {
		t.Fatalf("exprs[0] = %T, want *expr.Redir", exprs[0])
	}
	if red.RegisterProtoMin != 0 {
		t.Errorf("RegisterProtoMin = %d, want 0 (no port load)", red.RegisterProtoMin)
	}
}

// VALIDATES: Category B -- Redirect rejects unsupported flags rather
// than silently dropping them.
func TestLowerRedirectRejectsFlags(t *testing.T) {
	_, err := lowerRedirect(firewall.Redirect{Port: 8080, Flags: 1})
	if err == nil {
		t.Error("lowerRedirect with flags must reject")
	}
}

// VALIDATES: spec-fw-8 AC-1 -- MatchICMPType lowers to a transport
// header payload read + Cmp against a single byte, which is what the
// nftables `icmp type <n>` rule compiles to.
// PREVENTS: LNS rule 40 (icmp type-name echo-request) lowering wrong.
func TestLowerICMPTypeMatch(t *testing.T) {
	exprs, err := lowerICMPTypeMatch(unix.IPPROTO_ICMP, 8)
	if err != nil {
		t.Fatalf("lowerICMPTypeMatch: %v", err)
	}
	if len(exprs) != 4 {
		t.Fatalf("len = %d, want 4 (l4proto dependency + Payload load + Cmp)", len(exprs))
	}
	rest := l4protoDepRest(t, exprs, unix.IPPROTO_ICMP)
	p, ok := rest[0].(*expr.Payload)
	if !ok {
		t.Fatalf("expression after the dependency = %T, want *expr.Payload", rest[0])
	}
	if p.OperationType != expr.PayloadLoad {
		t.Errorf("OperationType = %v, want PayloadLoad", p.OperationType)
	}
	if p.Base != expr.PayloadBaseTransportHeader {
		t.Errorf("Base = %v, want PayloadBaseTransportHeader", p.Base)
	}
	if p.Offset != 0 || p.Len != 1 {
		t.Errorf("offset/len = %d/%d, want 0/1 (ICMP type byte)", p.Offset, p.Len)
	}
	c, ok := rest[1].(*expr.Cmp)
	if !ok {
		t.Fatalf("expression after the payload = %T, want *expr.Cmp", rest[1])
	}
	if len(c.Data) != 1 || c.Data[0] != 8 {
		t.Errorf("Cmp.Data = %v, want [8]", c.Data)
	}
}

// VALIDATES: spec-fw-8 AC-5 / AC-6 -- exact interface match compares
// all 16 IFNAMSIZ bytes (the NUL-padding enforces no-prefix leak);
// wildcard match compares only len(name) bytes so the kernel does a
// prefix comparison.
// PREVENTS: `l2tp*` failing to match `l2tp1` because we compared 16
// bytes with a name that only has 4.
func TestLowerIfaceMatchExactVsWildcard(t *testing.T) {
	exact, err := lowerIfaceMatch(expr.MetaKeyIIFNAME, "eth0", false)
	if err != nil {
		t.Fatalf("lowerIfaceMatch(exact): %v", err)
	}
	cExact, _ := exact[1].(*expr.Cmp)
	if len(cExact.Data) != 16 {
		t.Errorf("exact Cmp.Data len = %d, want 16 (IFNAMSIZ)", len(cExact.Data))
	}
	if cExact.Data[0] != 'e' || cExact.Data[1] != 't' || cExact.Data[2] != 'h' || cExact.Data[3] != '0' || cExact.Data[4] != 0 {
		t.Errorf("exact Cmp.Data prefix = %v, want \"eth0\\x00\"", cExact.Data[:5])
	}

	wild, err := lowerIfaceMatch(expr.MetaKeyIIFNAME, "l2tp", true)
	if err != nil {
		t.Fatalf("lowerIfaceMatch(wildcard): %v", err)
	}
	cWild, _ := wild[1].(*expr.Cmp)
	if len(cWild.Data) != 4 {
		t.Errorf("wildcard Cmp.Data len = %d, want 4 (prefix only)", len(cWild.Data))
	}
	if string(cWild.Data) != "l2tp" {
		t.Errorf("wildcard Cmp.Data = %q, want %q", cWild.Data, "l2tp")
	}
}

// VALIDATES: empty interface name rejects rather than producing a
// zero-length Cmp that matches every packet.
func TestLowerIfaceMatchEmptyRejects(t *testing.T) {
	if _, err := lowerIfaceMatch(expr.MetaKeyIIFNAME, "", false); err == nil {
		t.Error("empty interface name must reject")
	}
	if _, err := lowerIfaceMatch(expr.MetaKeyIIFNAME, "", true); err == nil {
		t.Error("empty wildcard interface name must reject")
	}
}

// VALIDATES: the unix NFTA_LOG_* constants we pack into expr.Log.Key
// are non-zero and distinct. A silent rename or constant reshuffle in
// VALIDATES: gap-8 -- lowerNAT with AddressEnd emits a second
// Immediate on register 4 and sets RegAddrMax on the NAT expression
// so the kernel programs a pool range rather than collapsing to the
// lower address.
// PREVENTS: `snat to 10.0.0.1-10.0.0.10` silently mapping every
// packet to 10.0.0.1.
func TestLowerNATAddressRange(t *testing.T) {
	lo := netip.MustParseAddr("10.0.0.1")
	hi := netip.MustParseAddr("10.0.0.10")
	exprs, err := lowerNAT(lo, hi, 0, 0, 0, expr.NATTypeSourceNAT)
	if err != nil {
		t.Fatalf("lowerNAT: %v", err)
	}
	var nat *expr.NAT
	var immRegs []uint32
	for _, e := range exprs {
		switch ex := e.(type) {
		case *expr.NAT:
			nat = ex
		case *expr.Immediate:
			immRegs = append(immRegs, ex.Register)
		}
	}
	if nat == nil {
		t.Fatal("no NAT expression emitted")
	}
	if nat.RegAddrMin != 1 || nat.RegAddrMax != 4 {
		t.Errorf("RegAddr{Min,Max} = %d/%d, want 1/4", nat.RegAddrMin, nat.RegAddrMax)
	}
	// The two address immediates must land on r1 and r4, in that order.
	if len(immRegs) != 2 || immRegs[0] != 1 || immRegs[1] != 4 {
		t.Errorf("Immediate registers = %v, want [1 4]", immRegs)
	}
}

// VALIDATES: gap-8 -- inverted address range rejects with a clear
// message. Same posture as the port-range inversion check.
func TestLowerNATRejectsInvertedAddressRange(t *testing.T) {
	lo := netip.MustParseAddr("10.0.0.10")
	hi := netip.MustParseAddr("10.0.0.1")
	if _, err := lowerNAT(lo, hi, 0, 0, 0, expr.NATTypeSourceNAT); err == nil {
		t.Error("expected inverted-range rejection")
	}
}

// VALIDATES: gap-7 -- packet-rate Limit lowers to LimitTypePkts;
// byte-rate Limit lowers to LimitTypePktBytes with the caller-scaled
// Rate flowing into expr.Limit.Rate unchanged. Zero Dimension rejects
// so a Limit built outside parseRateSpec cannot silently produce a
// packet rule.
// PREVENTS: `limit-rate 1mbytes/second` being emitted as a packet
// rate and silently dropping traffic at 1 packet/sec.
func TestLowerLimitDimension(t *testing.T) {
	tests := []struct {
		name    string
		in      firewall.Limit
		wantLim expr.LimitType
	}{
		{"packets", firewall.Limit{Rate: 10, Unit: "second", Dimension: firewall.RateDimensionPackets}, expr.LimitTypePkts},
		{"bytes", firewall.Limit{Rate: 1024 * 1024, Unit: "second", Dimension: firewall.RateDimensionBytes}, expr.LimitTypePktBytes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exprs, err := lowerLimit(tt.in)
			if err != nil {
				t.Fatalf("lowerLimit: %v", err)
			}
			if len(exprs) != 1 {
				t.Fatalf("expected 1 expression, got %d", len(exprs))
			}
			lim, ok := exprs[0].(*expr.Limit)
			if !ok {
				t.Fatalf("expr[0] type = %T, want *expr.Limit", exprs[0])
			}
			if lim.Type != tt.wantLim {
				t.Errorf("Type = %v, want %v", lim.Type, tt.wantLim)
			}
			if lim.Rate != tt.in.Rate {
				t.Errorf("Rate = %d, want %d", lim.Rate, tt.in.Rate)
			}
		})
	}
}

// VALIDATES: gap-7 -- Limit with no Dimension rejects. parseRateSpec
// always sets the field; a zero value means a programmatic caller
// bypassed the parser.
func TestLowerLimitRejectsUnspecifiedDimension(t *testing.T) {
	_, err := lowerLimit(firewall.Limit{Rate: 10, Unit: "second"})
	if err == nil {
		t.Fatal("expected error for unspecified dimension")
	}
}

// inetCtx builds a lowering context whose parent table is an inet table
// holding the named sets. The family is stated rather than defaulted, so a
// test reads as an assertion about inet tables specifically.
func inetCtx(sets map[string]*nftables.Set) *lowerCtx {
	return &lowerCtx{
		table: &nftables.Table{Name: "t", Family: nftables.TableFamilyINet},
		sets:  sets,
	}
}

// lowerTermOneRule asserts that a term lowers to exactly ONE rule and returns
// its expressions. Most terms do; a term that lowers to two is a family split
// and its test says so by reading both rules.
func lowerTermOneRule(t *testing.T, ctx *lowerCtx, term *firewall.Term) []expr.Any {
	t.Helper()
	rules, err := lowerTerm(ctx, term)
	if err != nil {
		t.Fatalf("lowerTerm: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("lowerTerm produced %d rules, want 1", len(rules))
	}
	return rules[0].exprs
}

// l4protoDepRest asserts that exprs opens with the `meta l4proto <want>`
// dependency pair, and returns the expressions that follow it. want is an IANA
// protocol number, e.g. unix.IPPROTO_ICMP or unix.IPPROTO_ICMPV6.
func l4protoDepRest(t *testing.T, exprs []expr.Any, want byte) []expr.Any {
	t.Helper()
	if len(exprs) < 2 {
		t.Fatalf("expected at least the 2-expression l4proto dependency, got %d", len(exprs))
	}
	meta, ok := exprs[0].(*expr.Meta)
	if !ok {
		t.Fatalf("expr[0] type = %T, want *expr.Meta carrying l4proto", exprs[0])
	}
	if meta.Key != expr.MetaKeyL4PROTO {
		t.Fatalf("expr[0] meta key = %v, want MetaKeyL4PROTO", meta.Key)
	}
	if meta.Register != 1 {
		t.Errorf("expr[0] meta register = %d, want 1", meta.Register)
	}
	cmp, ok := exprs[1].(*expr.Cmp)
	if !ok {
		t.Fatalf("expr[1] type = %T, want *expr.Cmp", exprs[1])
	}
	if cmp.Op != expr.CmpOpEq {
		t.Errorf("expr[1] cmp op = %v, want CmpOpEq", cmp.Op)
	}
	if cmp.Register != 1 {
		t.Errorf("expr[1] cmp register = %d, want 1", cmp.Register)
	}
	if len(cmp.Data) != 1 || cmp.Data[0] != want {
		t.Fatalf("expr[1] cmp data = %v, want [%d]", cmp.Data, want)
	}
	return exprs[2:]
}

// nfprotoGuardRest asserts that exprs opens with the `meta nfproto <want>`
// guard pair, and returns the expressions that follow it. want is
// unix.NFPROTO_IPV4 or unix.NFPROTO_IPV6.
func nfprotoGuardRest(t *testing.T, exprs []expr.Any, want byte) []expr.Any {
	t.Helper()
	if len(exprs) < 2 {
		t.Fatalf("expected at least the 2-expression nfproto guard, got %d", len(exprs))
	}
	meta, ok := exprs[0].(*expr.Meta)
	if !ok {
		t.Fatalf("expr[0] type = %T, want *expr.Meta carrying nfproto", exprs[0])
	}
	if meta.Key != expr.MetaKeyNFPROTO {
		t.Fatalf("expr[0] meta key = %v, want MetaKeyNFPROTO", meta.Key)
	}
	if meta.Register != 1 {
		t.Errorf("expr[0] meta register = %d, want 1", meta.Register)
	}
	cmp, ok := exprs[1].(*expr.Cmp)
	if !ok {
		t.Fatalf("expr[1] type = %T, want *expr.Cmp", exprs[1])
	}
	if cmp.Op != expr.CmpOpEq {
		t.Errorf("expr[1] cmp op = %v, want CmpOpEq", cmp.Op)
	}
	if cmp.Register != 1 {
		t.Errorf("expr[1] cmp register = %d, want 1", cmp.Register)
	}
	if len(cmp.Data) != 1 {
		t.Fatalf("expr[1] cmp data = %v, want one byte", cmp.Data)
	}
	if cmp.Data[0] != want {
		t.Errorf("expr[1] cmp data = %d, want %d", cmp.Data[0], want)
	}
	return exprs[2:]
}

// VALIDATES: gap-1 -- MatchInSet on a source-address named set lowers to
// Payload(Network, 12, 4) + Lookup against the set. Before this, the
// lowerMatch switch had no case for MatchInSet and the rule silently
// fell through to "unsupported match type".
// PREVENTS: an operator writing `when { source-address "@blocked"; }`
// and discovering at Apply that ze rejects the configured rule.
func TestLowerMatchInSet_SourceAddr_IPv4(t *testing.T) {
	set := &nftables.Set{Name: "blocked", ID: 1, KeyType: nftables.TypeIPAddr}
	ctx := inetCtx(map[string]*nftables.Set{"blocked": set})
	exprs, err := lowerMatch(ctx, firewall.MatchInSet{
		SetName:    "blocked",
		MatchField: firewall.SetFieldSourceAddr,
	})
	if err != nil {
		t.Fatalf("lowerMatch: %v", err)
	}
	exprs = nfprotoGuardRest(t, exprs, unix.NFPROTO_IPV4)
	if len(exprs) != 2 {
		t.Fatalf("expected 2 expressions after the guard, got %d", len(exprs))
	}
	payload, ok := exprs[0].(*expr.Payload)
	if !ok {
		t.Fatalf("expr[0] type = %T, want *expr.Payload", exprs[0])
	}
	if payload.Base != expr.PayloadBaseNetworkHeader || payload.Offset != 12 || payload.Len != 4 {
		t.Errorf("payload = {Base:%v Offset:%d Len:%d}, want {Network 12 4}",
			payload.Base, payload.Offset, payload.Len)
	}
	lookup, ok := exprs[1].(*expr.Lookup)
	if !ok {
		t.Fatalf("expr[1] type = %T, want *expr.Lookup", exprs[1])
	}
	if lookup.SetID != 1 || lookup.SetName != "blocked" {
		t.Errorf("lookup = {SetID:%d SetName:%q}, want {1 blocked}", lookup.SetID, lookup.SetName)
	}
}

// VALIDATES: gap-1 -- MatchInSet on a destination-address named set uses
// the IPv4 destination offset (16) not the source offset (12).
func TestLowerMatchInSet_DestAddr_IPv4(t *testing.T) {
	set := &nftables.Set{Name: "targets", ID: 2, KeyType: nftables.TypeIPAddr}
	ctx := inetCtx(map[string]*nftables.Set{"targets": set})
	exprs, err := lowerMatch(ctx, firewall.MatchInSet{
		SetName:    "targets",
		MatchField: firewall.SetFieldDestAddr,
	})
	if err != nil {
		t.Fatalf("lowerMatch: %v", err)
	}
	exprs = nfprotoGuardRest(t, exprs, unix.NFPROTO_IPV4)
	payload, ok := exprs[0].(*expr.Payload)
	if !ok {
		t.Fatalf("expr[0] type = %T, want *expr.Payload", exprs[0])
	}
	if payload.Offset != 16 || payload.Len != 4 {
		t.Errorf("payload offset/len = %d/%d, want 16/4", payload.Offset, payload.Len)
	}
}

// VALIDATES: gap-1 -- IPv6 address sets use 16-byte reads at the IPv6
// header offsets (8 for source, 24 for destination), not the IPv4 ones.
func TestLowerMatchInSet_Addr_IPv6(t *testing.T) {
	tests := []struct {
		name       string
		field      firewall.SetFieldType
		wantOffset uint32
	}{
		{"source", firewall.SetFieldSourceAddr, 8},
		{"dest", firewall.SetFieldDestAddr, 24},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := &nftables.Set{Name: "peers", ID: 3, KeyType: nftables.TypeIP6Addr}
			ctx := inetCtx(map[string]*nftables.Set{"peers": set})
			exprs, err := lowerMatch(ctx, firewall.MatchInSet{
				SetName:    "peers",
				MatchField: tt.field,
			})
			if err != nil {
				t.Fatalf("lowerMatch: %v", err)
			}
			exprs = nfprotoGuardRest(t, exprs, unix.NFPROTO_IPV6)
			payload, ok := exprs[0].(*expr.Payload)
			if !ok {
				t.Fatalf("expr[0] type = %T, want *expr.Payload", exprs[0])
			}
			if payload.Offset != tt.wantOffset || payload.Len != 16 {
				t.Errorf("payload offset/len = %d/%d, want %d/16",
					payload.Offset, payload.Len, tt.wantOffset)
			}
		})
	}
}

// VALIDATES: gap-1 -- MatchInSet referencing a set name that was not
// registered on the table rejects with a clear error instead of
// emitting a Lookup against a zero-valued Set that the kernel would
// refuse at Flush.
func TestLowerMatchInSet_UnknownSet(t *testing.T) {
	ctx := &lowerCtx{sets: map[string]*nftables.Set{}}
	_, err := lowerMatch(ctx, firewall.MatchInSet{
		SetName:    "missing",
		MatchField: firewall.SetFieldSourceAddr,
	})
	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected error naming the missing set, got %v", err)
	}
}

// VALIDATES: gap-1 -- SetFieldSourceAddr with an inet-service (port) set
// rejects: the field and the set's datatype disagree, so emitting a
// rule against it would compare 4 header bytes against 2-byte entries.
func TestLowerMatchInSet_FieldTypeMismatch(t *testing.T) {
	set := &nftables.Set{Name: "ports", ID: 4, KeyType: nftables.TypeInetService}
	ctx := &lowerCtx{sets: map[string]*nftables.Set{"ports": set}}
	_, err := lowerMatch(ctx, firewall.MatchInSet{
		SetName:    "ports",
		MatchField: firewall.SetFieldSourceAddr,
	})
	if err == nil {
		t.Fatal("expected mismatch rejection, got nil")
	}
}

// golang.org/x/sys would otherwise collapse multiple fields onto the
// same bit without any test catching it.
func TestLogKeyBitsDistinct(t *testing.T) {
	bits := []struct {
		name string
		bit  uint32
	}{
		{"prefix", 1 << unix.NFTA_LOG_PREFIX},
		{"level", 1 << unix.NFTA_LOG_LEVEL},
		{"group", 1 << unix.NFTA_LOG_GROUP},
		{"snaplen", 1 << unix.NFTA_LOG_SNAPLEN},
	}
	seen := make(map[uint32]string)
	for _, b := range bits {
		if b.bit == 0 {
			t.Errorf("%s bit is zero", b.name)
		}
		if other, dup := seen[b.bit]; dup {
			t.Errorf("%s shares bit %#x with %s", b.name, b.bit, other)
		}
		seen[b.bit] = b.name
	}
}

// TestLowerProtoMatchAcceptsEveryCanonicalName is the wiring row for the term
// the FlowSpec bridge now produces: whatever name translation emits, this
// backend must lower.
//
// VALIDATES: every name firewall.ProtocolNames returns lowers to an L4PROTO
// comparison against its IANA number, and a spelling outside the table is
// refused rather than programmed as protocol 0.
// PREVENTS: a producer and this backend disagreeing about the accepted names.
// That disagreement is not rule-local: Apply returns a lowering error before
// its single Flush, so one unlowerable term leaves every owner's ruleset
// unapplied in the kernel.
func TestLowerProtoMatchAcceptsEveryCanonicalName(t *testing.T) {
	for _, name := range firewall.ProtocolNames() {
		exprs, err := lowerProtoMatch(name)
		if err != nil {
			t.Fatalf("canonical protocol %q must lower: %v", name, err)
		}
		if len(exprs) != 2 {
			t.Fatalf("protocol %q lowered to %d expressions, want 2", name, len(exprs))
		}
		meta, ok := exprs[0].(*expr.Meta)
		if !ok || meta.Key != expr.MetaKeyL4PROTO {
			t.Fatalf("protocol %q did not load the L4PROTO meta key, got %#v", name, exprs[0])
		}
		cmp, ok := exprs[1].(*expr.Cmp)
		if !ok {
			t.Fatalf("protocol %q did not compare, got %#v", name, exprs[1])
		}
		num, _ := firewall.ProtocolNumber(name)
		if len(cmp.Data) != 1 || cmp.Data[0] != num {
			t.Errorf("protocol %q compared against %v, want the IANA number %d", name, cmp.Data, num)
		}
	}

	for _, name := range []string{"", "132", "TCP", "bogus"} {
		if _, err := lowerProtoMatch(name); err == nil {
			t.Errorf("lowerProtoMatch(%q) must refuse a name outside the canonical table", name)
		}
	}
}

// --- nfproto guard on family-specific network-header reads ---
//
// An inet table's chains see IPv4 and IPv6 packets alike, and an address
// match reads the network header raw. Without a leading `meta nfproto`
// guard the IPv4 destination offset (16) lands inside the IPv6 SOURCE
// address (IPv6 src spans bytes 8..23), so an IPv4 rule matches IPv6
// traffic the operator never named. nftables' own compiler emits the guard for
// an inet table and omits it for ip / ip6, where nfproto is constant.

// VALIDATES: a literal address match in an inet table emits
// `meta nfproto ipv4|ipv6` BEFORE the network-header payload load, driven
// through lowerTerm, the entry point addChainRules calls.
// PREVENTS: an IPv4 FlowSpec or firewall rule for 10.1.0.0/24 also
// dropping IPv6 traffic whose source address carries those bytes, and the
// uncooked `@nh,128,32 & 0xffffff00 == 0xa010000` rendering that goes with
// it.
func TestLowerTermInetAddrMatchGuardsOnNFProto(t *testing.T) {
	tests := []struct {
		name       string
		match      firewall.Match
		wantProto  byte
		wantOffset uint32
		wantLen    uint32
	}{
		{
			name:       "ipv4 source",
			match:      firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.1.0.0/24")}},
			wantProto:  unix.NFPROTO_IPV4,
			wantOffset: 12,
			wantLen:    4,
		},
		{
			name:       "ipv4 destination",
			match:      firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.1.0.0/24")}},
			wantProto:  unix.NFPROTO_IPV4,
			wantOffset: 16,
			wantLen:    4,
		},
		{
			name:       "ipv6 source",
			match:      firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}},
			wantProto:  unix.NFPROTO_IPV6,
			wantOffset: 8,
			wantLen:    16,
		},
		{
			name:       "ipv6 destination",
			match:      firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}},
			wantProto:  unix.NFPROTO_IPV6,
			wantOffset: 24,
			wantLen:    16,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			term := &firewall.Term{
				Name:    "t",
				Matches: []firewall.Match{tt.match},
				Actions: []firewall.Action{firewall.Drop{}},
			}
			exprs := lowerTermOneRule(t, inetCtx(nil), term)
			rest := nfprotoGuardRest(t, exprs, tt.wantProto)
			payload, ok := rest[0].(*expr.Payload)
			if !ok {
				t.Fatalf("expression after the guard = %T, want *expr.Payload", rest[0])
			}
			if payload.Base != expr.PayloadBaseNetworkHeader {
				t.Errorf("payload base = %v, want PayloadBaseNetworkHeader", payload.Base)
			}
			if payload.Offset != tt.wantOffset {
				t.Errorf("payload offset = %d, want %d", payload.Offset, tt.wantOffset)
			}
			if payload.Len != tt.wantLen {
				t.Errorf("payload len = %d, want %d", payload.Len, tt.wantLen)
			}
		})
	}
}

// VALIDATES: an ip or ip6 table emits NO nfproto guard, so a rule in a
// single-family table keeps the shape it had. nfproto is constant for the
// whole ruleset there, and every ze producer of such a table splits its
// prefixes by address family at the source (buildTables in
// internal/plugins/anomaly/shape/match.go, familyFromPrefix in
// internal/plugins/ddos/local/responder.go).
// PREVENTS: charging the DDoS and anomaly mitigation tables, the highest
// rule counts ze programs, two extra per-packet expressions per rule.
func TestLowerTermSingleFamilyTableOmitsNFProtoGuard(t *testing.T) {
	tests := []struct {
		name   string
		family nftables.TableFamily
		prefix string
	}{
		{"ip table, ipv4 prefix", nftables.TableFamilyIPv4, "10.1.0.0/24"},
		{"ip6 table, ipv6 prefix", nftables.TableFamilyIPv6, "2001:db8::/32"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &lowerCtx{table: &nftables.Table{Name: "t", Family: tt.family}}
			term := &firewall.Term{
				Name:    "t",
				Matches: []firewall.Match{firewall.MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix(tt.prefix)}}},
			}
			exprs := lowerTermOneRule(t, ctx, term)
			if len(exprs) != 3 {
				t.Fatalf("expected Payload+Bitwise+Cmp only, got %d expressions", len(exprs))
			}
			if _, ok := exprs[0].(*expr.Payload); !ok {
				t.Fatalf("expr[0] = %T, want *expr.Payload with no guard in front", exprs[0])
			}
		})
	}
}

// VALIDATES: a named-set address match carries the same guard as a literal
// prefix match. matchInSetPayloadLayout reads the same raw network-header
// offsets, so it owes the same guard.
// PREVENTS: `when { source-address "@blocked"; }` matching IPv6 traffic in
// an inet table while the literal form is guarded.
func TestLowerMatchInSetInetAddrGuardsOnNFProto(t *testing.T) {
	tests := []struct {
		name      string
		keyType   nftables.SetDatatype
		field     firewall.SetFieldType
		wantProto byte
	}{
		{"ipv4 source set", nftables.TypeIPAddr, firewall.SetFieldSourceAddr, unix.NFPROTO_IPV4},
		{"ipv4 dest set", nftables.TypeIPAddr, firewall.SetFieldDestAddr, unix.NFPROTO_IPV4},
		{"ipv6 source set", nftables.TypeIP6Addr, firewall.SetFieldSourceAddr, unix.NFPROTO_IPV6},
		{"ipv6 dest set", nftables.TypeIP6Addr, firewall.SetFieldDestAddr, unix.NFPROTO_IPV6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := &nftables.Set{Name: "s", ID: 7, KeyType: tt.keyType}
			ctx := inetCtx(map[string]*nftables.Set{"s": set})
			term := &firewall.Term{
				Name:    "t",
				Matches: []firewall.Match{firewall.MatchInSet{SetName: "s", MatchField: tt.field}},
			}
			exprs := lowerTermOneRule(t, ctx, term)
			rest := nfprotoGuardRest(t, exprs, tt.wantProto)
			if _, ok := rest[0].(*expr.Payload); !ok {
				t.Fatalf("expression after the guard = %T, want *expr.Payload", rest[0])
			}
			if _, ok := rest[1].(*expr.Lookup); !ok {
				t.Fatalf("expression after the payload = %T, want *expr.Lookup", rest[1])
			}
		})
	}
}

// VALIDATES: a port set match emits no nfproto guard. A transport-header
// port sits at the same offset whichever network header precedes it, so
// the read is valid for both families and a guard would only narrow it.
// PREVENTS: an inet port rule silently losing its IPv6 half.
func TestLowerMatchInSetPortNeedsNoNFProtoGuard(t *testing.T) {
	set := &nftables.Set{Name: "ports", ID: 8, KeyType: nftables.TypeInetService}
	ctx := inetCtx(map[string]*nftables.Set{"ports": set})
	exprs, err := lowerMatch(ctx, firewall.MatchInSet{
		SetName:    "ports",
		MatchField: firewall.SetFieldDestPort,
	})
	if err != nil {
		t.Fatalf("lowerMatch: %v", err)
	}
	if len(exprs) != 2 {
		t.Fatalf("expected Payload+Lookup only, got %d expressions", len(exprs))
	}
	payload, ok := exprs[0].(*expr.Payload)
	if !ok {
		t.Fatalf("expr[0] = %T, want *expr.Payload with no guard in front", exprs[0])
	}
	if payload.Base != expr.PayloadBaseTransportHeader {
		t.Errorf("payload base = %v, want PayloadBaseTransportHeader", payload.Base)
	}
}

// VALIDATES: a DSCP match in an inet table is guarded to IPv4. The
// lowering reads the IPv4 TOS byte at network-header offset 1, and
// validateMatch already declares the match IPv4-only.
// PREVENTS: `dscp 46` matching an IPv6 packet on offset 1, which holds the
// traffic-class low nibble and the flow-label high nibble.
func TestLowerDSCPMatchInetGuardsOnNFProto(t *testing.T) {
	exprs, err := lowerMatch(inetCtx(nil), firewall.MatchDSCP{Value: 46})
	if err != nil {
		t.Fatalf("lowerMatch: %v", err)
	}
	rest := nfprotoGuardRest(t, exprs, unix.NFPROTO_IPV4)
	payload, ok := rest[0].(*expr.Payload)
	if !ok {
		t.Fatalf("expression after the guard = %T, want *expr.Payload", rest[0])
	}
	if payload.Base != expr.PayloadBaseNetworkHeader {
		t.Errorf("payload base = %v, want PayloadBaseNetworkHeader", payload.Base)
	}
	if payload.Offset != 1 {
		t.Errorf("payload offset = %d, want 1 (IPv4 TOS byte)", payload.Offset)
	}
}

// VALIDATES: a lowering context that carries no table answers inet, so an
// address match through it is guarded rather than left as a bare raw read.
// PREVENTS: a future call site that forgets the table silently reopening
// the unguarded path, which is the shape of the original defect.
func TestLowerCtxTableFamilyFailsClosedToInet(t *testing.T) {
	var absent *lowerCtx
	if got := absent.tableFamily(); got != nftables.TableFamilyINet {
		t.Errorf("nil ctx family = %v, want TableFamilyINet", got)
	}
	if got := (&lowerCtx{}).tableFamily(); got != nftables.TableFamilyINet {
		t.Errorf("ctx with no table family = %v, want TableFamilyINet", got)
	}
	if got := (&lowerCtx{table: &nftables.Table{Family: nftables.TableFamilyIPv6}}).tableFamily(); got != nftables.TableFamilyIPv6 {
		t.Errorf("ip6 table family = %v, want TableFamilyIPv6", got)
	}
}

// --- family split on a network-header write ---

// VALIDATES: `then { dscp-set 46; accept; }` in an inet table lowers to TWO
// rules, one guarded `meta nfproto ipv4` carrying the IPv4 TOS-byte write with
// its header-checksum fixup, one guarded `meta nfproto ipv6` carrying the IPv6
// traffic-class write with NO checksum, and each rule repeating the term's own
// matches and its accept verdict. Driven through lowerTerm, the entry point
// addChainRules calls.
// PREVENTS: the IPv4 write reaching an IPv6 packet, where offset 1 holds the
// traffic-class low nibble and the flow-label high nibble and the checksum
// fixup at offset 10 lands inside the IPv6 source address. Measured in a
// network namespace on 2026-08-19: with the IPv4 write applied to IPv6, all 6
// packets of an ICMPv6 exchange arrived with DSCP 2 rather than the 46 asked
// for, ECN forced to CE, and a polluted flow label.
// PREVENTS ALSO: the single-rule repair, a `meta nfproto ipv4` guard inline in
// one rule, which gates the accept as well as the write and so drops IPv6
// traffic the term was written to accept.
func TestLowerTermInetDSCPSetSplitsPerFamily(t *testing.T) {
	term := &firewall.Term{
		Name:    "voip",
		Matches: []firewall.Match{firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 5060, Hi: 5060}}}},
		Actions: []firewall.Action{firewall.SetDSCP{Value: 46}, firewall.Accept{}},
	}

	rules, err := lowerTerm(inetCtx(nil), term)
	if err != nil {
		t.Fatalf("lowerTerm: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("lowerTerm produced %d rules, want 2 (one per address family)", len(rules))
	}

	tests := []struct {
		name       string
		rule       []expr.Any
		wantProto  byte
		wantOffset uint32
		wantLen    uint32
		wantMask   []byte
		wantXor    []byte
		wantCsum   expr.PayloadCsumType
		wantCsumAt uint32
	}{
		{
			name:       "ipv4 rule writes the TOS byte and fixes the header checksum",
			rule:       rules[0].exprs,
			wantProto:  unix.NFPROTO_IPV4,
			wantOffset: 1,
			wantLen:    1,
			wantMask:   []byte{0x03},
			wantXor:    []byte{46 << 2},
			wantCsum:   expr.CsumTypeInet,
			wantCsumAt: 10,
		},
		{
			// nftables v1.0.9 compiles `ip6 dscp set 46` to exactly this:
			// payload load 2b @ nh+0, bitwise & 0x3ff0 ^ 0x800b (little
			// endian: mask f0 3f, xor 0b 80), payload write 2b @ nh+0
			// csum_type 0.
			name:       "ipv6 rule writes the traffic class and fixes no checksum",
			rule:       rules[1].exprs,
			wantProto:  unix.NFPROTO_IPV6,
			wantOffset: 0,
			wantLen:    2,
			wantMask:   []byte{0xF0, 0x3F},
			wantXor:    []byte{46 >> 2, (46 & 0x03) << 6},
			wantCsum:   expr.CsumTypeNone,
			wantCsumAt: 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rest := nfprotoGuardRest(t, tt.rule, tt.wantProto)

			// The term's own match is repeated in both rules, so neither
			// family loses the destination port the operator wrote.
			port, ok := rest[0].(*expr.Payload)
			if !ok {
				t.Fatalf("expression after the guard = %T, want the term's port match", rest[0])
			}
			if port.Base != expr.PayloadBaseTransportHeader || port.Offset != 2 {
				t.Errorf("port match = {Base:%v Offset:%d}, want {Transport 2}", port.Base, port.Offset)
			}

			read, ok := rest[2].(*expr.Payload)
			if !ok {
				t.Fatalf("dscp read = %T, want *expr.Payload", rest[2])
			}
			if read.OperationType != expr.PayloadLoad {
				t.Errorf("dscp read op = %v, want PayloadLoad", read.OperationType)
			}
			if read.Base != expr.PayloadBaseNetworkHeader {
				t.Errorf("dscp read base = %v, want PayloadBaseNetworkHeader", read.Base)
			}
			if read.Offset != tt.wantOffset || read.Len != tt.wantLen {
				t.Errorf("dscp read offset/len = %d/%d, want %d/%d",
					read.Offset, read.Len, tt.wantOffset, tt.wantLen)
			}

			bw, ok := rest[3].(*expr.Bitwise)
			if !ok {
				t.Fatalf("dscp rewrite = %T, want *expr.Bitwise", rest[3])
			}
			if !bytes.Equal(bw.Mask, tt.wantMask) {
				t.Errorf("dscp mask = %#v, want %#v", bw.Mask, tt.wantMask)
			}
			if !bytes.Equal(bw.Xor, tt.wantXor) {
				t.Errorf("dscp xor = %#v, want %#v", bw.Xor, tt.wantXor)
			}

			write, ok := rest[4].(*expr.Payload)
			if !ok {
				t.Fatalf("dscp write = %T, want *expr.Payload", rest[4])
			}
			if write.OperationType != expr.PayloadWrite {
				t.Errorf("dscp write op = %v, want PayloadWrite", write.OperationType)
			}
			if write.Offset != tt.wantOffset || write.Len != tt.wantLen {
				t.Errorf("dscp write offset/len = %d/%d, want %d/%d",
					write.Offset, write.Len, tt.wantOffset, tt.wantLen)
			}
			if write.CsumType != tt.wantCsum || write.CsumOffset != tt.wantCsumAt {
				t.Errorf("dscp write checksum = %v/%d, want %v/%d",
					write.CsumType, write.CsumOffset, tt.wantCsum, tt.wantCsumAt)
			}

			// The verdict survives the split, so neither family is quietly
			// dropped from the term the operator wrote.
			verdict, ok := rest[5].(*expr.Verdict)
			if !ok {
				t.Fatalf("last expression = %T, want *expr.Verdict", rest[5])
			}
			if verdict.Kind != expr.VerdictAccept {
				t.Errorf("verdict = %v, want VerdictAccept", verdict.Kind)
			}
		})
	}
}

// VALIDATES: a term with no network-header write stays ONE rule, in an inet
// table as in an ip one, and a dscp-set in a single-family table stays one rule
// carrying that family's write.
// PREVENTS: charging every rule in every inet table a second copy of itself,
// and splitting a term whose actions have no address family to split on.
func TestLowerTermSplitsOnlyWhereAFamilyIsWritten(t *testing.T) {
	tests := []struct {
		name       string
		family     nftables.TableFamily
		actions    []firewall.Action
		wantOffset uint32
		wantLen    uint32
	}{
		{
			name:    "inet table, no network-header write",
			family:  nftables.TableFamilyINet,
			actions: []firewall.Action{firewall.Accept{}},
		},
		{
			name:       "ip table, dscp-set writes the IPv4 TOS byte",
			family:     nftables.TableFamilyIPv4,
			actions:    []firewall.Action{firewall.SetDSCP{Value: 46}},
			wantOffset: 1,
			wantLen:    1,
		},
		{
			name:       "ip6 table, dscp-set writes the IPv6 traffic class",
			family:     nftables.TableFamilyIPv6,
			actions:    []firewall.Action{firewall.SetDSCP{Value: 46}},
			wantOffset: 0,
			wantLen:    2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := &lowerCtx{table: &nftables.Table{Name: "t", Family: tt.family}}
			term := &firewall.Term{Name: "t", Actions: tt.actions}

			exprs := lowerTermOneRule(t, ctx, term)
			if _, ok := exprs[0].(*expr.Meta); ok {
				t.Fatalf("rule opens with a meta guard; a single-rule term owes none")
			}
			if tt.wantLen == 0 {
				return
			}
			write, ok := exprs[2].(*expr.Payload)
			if !ok {
				t.Fatalf("dscp write = %T, want *expr.Payload", exprs[2])
			}
			if write.Offset != tt.wantOffset || write.Len != tt.wantLen {
				t.Errorf("dscp write offset/len = %d/%d, want %d/%d",
					write.Offset, write.Len, tt.wantOffset, tt.wantLen)
			}
		})
	}
}

// VALIDATES: a family-neutral rule refuses to write the DSCP rather than
// guessing a header layout. arp, bridge and netdev tables carry no IP header,
// so tableNFProto answers NFPROTO_UNSPEC for them.
// PREVENTS: the guard failing open, which is what a silent default to IPv4
// would be: a write at the wrong offset in a header nobody checked.
func TestLowerSetDSCPRejectsWithoutAFamily(t *testing.T) {
	if _, err := lowerSetDSCP(unix.NFPROTO_UNSPEC, 46); err == nil {
		t.Fatal("lowerSetDSCP with no address family must reject")
	}
	for _, family := range []nftables.TableFamily{
		nftables.TableFamilyARP,
		nftables.TableFamilyBridge,
		nftables.TableFamilyNetdev,
	} {
		if got := tableNFProto(family); got != unix.NFPROTO_UNSPEC {
			t.Errorf("tableNFProto(%v) = %d, want NFPROTO_UNSPEC", family, got)
		}
	}
}

// --- l4proto dependency on an ICMP type match ---

// VALIDATES: `icmp-type` and `icmpv6-type` each lower behind their own
// `meta l4proto` dependency, so the type byte at transport-header offset 0 is
// read only for the protocol whose numbering the operator wrote. Driven
// through lowerTerm, the entry point addChainRules calls.
// PREVENTS: `icmp-type echo-request` (ICMPv4 type 8) also matching an ICMPv6
// packet whose type byte is 8, which is `unassigned` in ICMPv6, and
// `icmpv6-type echo-request` (128) matching an ICMPv4 packet.
func TestLowerTermICMPTypeCarriesL4ProtoDependency(t *testing.T) {
	tests := []struct {
		name      string
		match     firewall.Match
		wantProto byte
		wantType  byte
	}{
		{"icmpv4 echo-request", firewall.MatchICMPType{Type: 8}, unix.IPPROTO_ICMP, 8},
		{"icmpv6 echo-request", firewall.MatchICMPv6Type{Type: 128}, unix.IPPROTO_ICMPV6, 128},
		{"icmpv4 type 128 is not icmpv6", firewall.MatchICMPType{Type: 128}, unix.IPPROTO_ICMP, 128},
		{"icmpv6 type 8 is not icmpv4", firewall.MatchICMPv6Type{Type: 8}, unix.IPPROTO_ICMPV6, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			term := &firewall.Term{
				Name:    "t",
				Matches: []firewall.Match{tt.match},
				Actions: []firewall.Action{firewall.Accept{}},
			}
			exprs := lowerTermOneRule(t, inetCtx(nil), term)
			rest := l4protoDepRest(t, exprs, tt.wantProto)

			payload, ok := rest[0].(*expr.Payload)
			if !ok {
				t.Fatalf("expression after the dependency = %T, want *expr.Payload", rest[0])
			}
			if payload.Base != expr.PayloadBaseTransportHeader {
				t.Errorf("payload base = %v, want PayloadBaseTransportHeader", payload.Base)
			}
			if payload.Offset != 0 || payload.Len != 1 {
				t.Errorf("payload offset/len = %d/%d, want 0/1", payload.Offset, payload.Len)
			}
			cmp, ok := rest[1].(*expr.Cmp)
			if !ok {
				t.Fatalf("expression after the payload = %T, want *expr.Cmp", rest[1])
			}
			if len(cmp.Data) != 1 || cmp.Data[0] != tt.wantType {
				t.Errorf("type compare = %v, want [%d]", cmp.Data, tt.wantType)
			}
		})
	}
}

// VALIDATES: the rules of one term are summed into a single TermCounter, in
// rule order, and a rule ze did not program keeps a row of its own.
// PREVENTS: a term split across two rules reporting one family's packets as
// its total. Every caller keys the result by term name
// (handleShowFirewallRuleset, the web firewall page), so a second row for the
// same term replaces the first instead of adding to it.
func TestMergeRuleCountersSumsTheRulesOfOneTerm(t *testing.T) {
	rule := func(name string, packets, octets uint64) *nftables.Rule {
		return &nftables.Rule{
			UserData: []byte(name),
			Exprs:    []expr.Any{&expr.Counter{Packets: packets, Bytes: octets}},
		}
	}

	got := mergeRuleCounters([]*nftables.Rule{
		rule("voip", 3, 300), // the term's IPv4 rule
		rule("voip", 4, 400), // the term's IPv6 rule
		rule("", 9, 900),     // programmed outside ze
		rule("web", 5, 500),  //
		rule("", 1, 100),     // programmed outside ze
	})

	want := []firewall.TermCounter{
		{Name: "voip", Packets: 7, Bytes: 700},
		{Name: "", Packets: 9, Bytes: 900},
		{Name: "web", Packets: 5, Bytes: 500},
		{Name: "", Packets: 1, Bytes: 100},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d counters, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("counter %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// VALIDATES: every set flag the config can express reaches the kernel, not just
// the two that had a test.
// PREVENTS: an operator writing `flags-constant` or `flags-dynamic`, seeing it
// parsed by parseSet and rendered back by the web page, while lowerSet sent
// neither to the kernel. readback_linux.go recognizes both on a set the kernel
// already holds, so ze could display a flag it was unable to apply itself and
// the operator had no way to learn the difference.
func TestLowerSetCarriesConstantAndDynamic(t *testing.T) {
	table := &nftables.Table{Name: "ze_t", Family: nftables.TableFamilyINet}

	for name, tc := range map[string]struct {
		flags        firewall.SetFlags
		wantConstant bool
		wantDynamic  bool
	}{
		"constant": {firewall.SetFlagConstant, true, false},
		"dynamic":  {firewall.SetFlagDynamic, false, true},
		"both":     {firewall.SetFlagConstant | firewall.SetFlagDynamic, true, true},
		"neither":  {firewall.SetFlagInterval, false, false},
	} {
		s := &firewall.Set{Name: "s", Type: firewall.SetTypeIPv4, Flags: tc.flags}

		nftSet, _, err := lowerSet(table, s)
		if err != nil {
			t.Fatalf("%s: lowerSet: %v", name, err)
		}
		if nftSet.Constant != tc.wantConstant {
			t.Errorf("%s: Constant = %v, want %v", name, nftSet.Constant, tc.wantConstant)
		}
		if nftSet.Dynamic != tc.wantDynamic {
			t.Errorf("%s: Dynamic = %v, want %v", name, nftSet.Dynamic, tc.wantDynamic)
		}
	}
}

// TestLowerICMPErrorQuotedDestinationReadsTheQuotedAddressUnderAnNfprotoGuard
// proves the quoted-destination match reads the right bytes in the right
// order. The nfproto guard comes first. The quoted version and IHL byte at
// transport offset 8 is then compared against 0x45. A 4-octet read at
// transport offset 24 (8 octets of ICMP header, then 16 into the quoted IPv4
// header) is then compared against the address's 4 bytes. An ICMP error is generated by whichever
// router met the problem, so no outer-source read appears anywhere in the
// expression list.
//
// The expected expression list is asserted whole so that a reordering, a
// dropped guard, or an added outer-source read each fail the test.
func TestLowerICMPErrorQuotedDestinationReadsTheQuotedAddressUnderAnNfprotoGuard(t *testing.T) {
	exprs, err := lowerMatch(inetCtx(nil), firewall.MatchICMPErrorQuotedDestination{
		Addr: netip.MustParseAddr("192.0.2.2"),
	})
	if err != nil {
		t.Fatalf("lowerMatch: %v", err)
	}
	rest := nfprotoGuardRest(t, exprs, unix.NFPROTO_IPV4)

	want := []expr.Any{
		&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_ICMP}},
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 8, Len: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{0x45}},
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 24, Len: 4},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{192, 0, 2, 2}},
	}
	if len(rest) != len(want) {
		t.Fatalf("expected %d expressions after the guard, got %d: %#v", len(want), len(rest), rest)
	}
	for i := range want {
		if !reflect.DeepEqual(rest[i], want[i]) {
			t.Errorf("expr[%d] = %#v, want %#v", i, rest[i], want[i])
		}
	}
	for _, e := range exprs {
		p, ok := e.(*expr.Payload)
		if !ok {
			continue
		}
		if p.Base == expr.PayloadBaseNetworkHeader {
			t.Errorf("the match reads the outer network header at offset %d; it must read only the quoted header", p.Offset)
		}
	}
}

// TestLowerICMPErrorQuotedDestinationRefusesAnAddressItCannotRead is the
// fail-closed half. A zero address and an IPv6 address have no 4-octet form
// at quoted offset 24. The lowering refuses them, and emits no compare against
// bytes that name nothing.
func TestLowerICMPErrorQuotedDestinationRefusesAnAddressItCannotRead(t *testing.T) {
	for _, addr := range []netip.Addr{{}, netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("0.0.0.0")} {
		if _, err := lowerMatch(inetCtx(nil), firewall.MatchICMPErrorQuotedDestination{Addr: addr}); err == nil {
			t.Errorf("lowerMatch accepted quoted destination %v, want a refusal", addr)
		}
	}
}

// exprTypeNames renders an expression list as its Go type names, so a test can
// state the order the kernel will evaluate in one readable line.
func exprTypeNames(exprs []expr.Any) []string {
	names := make([]string, 0, len(exprs))
	for _, e := range exprs {
		names = append(names, reflect.TypeOf(e).String())
	}
	return names
}

// VALIDATES: the anonymous counter addChainRules adds sits AFTER the term's
// matches and BEFORE its actions, so it counts the packets the term selected.
// Driven through lowerTerm and withCounter, the pair addChainRules composes.
// PREVENTS: the counter returning to the front of the rule. nftables evaluates
// a rule from left to right and abandons it at the first expression that does
// not match, so a leading counter counts every packet the chain offered the
// rule. Measured in a QEMU guest on 2026-09-08: a policy naming lo and dummy0
// reported the same 3 packets on both rules, and the dummy0 row carried
// traffic only lo had seen (plan/journal/counter-counts-the-wrong-packets.md).
// PREVENTS ALSO: the counter moving behind the verdict, where it would never
// increment at all, because accept, drop and jump each end the rule when they
// run.
func TestLowerTermCounterSitsBetweenTheMatchesAndTheActions(t *testing.T) {
	tests := []struct {
		name string
		term *firewall.Term
		want []string
	}{
		{
			name: "an interface match precedes the counter and the verdict follows it",
			term: &firewall.Term{
				Name:    "loopback",
				Matches: []firewall.Match{firewall.MatchInputInterface{Name: "lo"}},
				Actions: []firewall.Action{firewall.Accept{}},
			},
			want: []string{"*expr.Meta", "*expr.Cmp", "*expr.Counter", "*expr.Verdict"},
		},
		{
			name: "two matches both precede the counter",
			term: &firewall.Term{
				Name: "loopback-marked",
				Matches: []firewall.Match{
					firewall.MatchInputInterface{Name: "lo"},
					firewall.MatchMark{Value: 7, Mask: 0xFFFFFFFF},
				},
				Actions: []firewall.Action{firewall.Drop{}},
			},
			want: []string{
				"*expr.Meta", "*expr.Cmp",
				"*expr.Meta", "*expr.Bitwise", "*expr.Cmp",
				"*expr.Counter", "*expr.Verdict",
			},
		},
		{
			name: "a term that selects nothing counts from the first expression",
			term: &firewall.Term{
				Name:    "catch-all",
				Actions: []firewall.Action{firewall.Accept{}},
			},
			want: []string{"*expr.Counter", "*expr.Verdict"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules, err := lowerTerm(inetCtx(nil), tt.term)
			if err != nil {
				t.Fatalf("lowerTerm: %v", err)
			}
			if len(rules) != 1 {
				t.Fatalf("lowerTerm produced %d rules, want 1", len(rules))
			}
			got := exprTypeNames(rules[0].withCounter())
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("expression order = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestLowerHookARPFamily checks that an arp chain gets the arp family's own
// hook numbers. NF_ARP_OUT is 1, which in the inet space is NF_INET_LOCAL_IN,
// so handing the inet number to an arp chain would attach it to no output
// hook at all. A hook the arp family does not have is refused.
func TestLowerHookARPFamily(t *testing.T) {
	in, err := lowerHook(nftables.TableFamilyARP, firewall.HookInput)
	if err != nil || *in != 0 {
		t.Fatalf("arp input = %v, %v; want NF_ARP_IN (0)", in, err)
	}
	out, err := lowerHook(nftables.TableFamilyARP, firewall.HookOutput)
	if err != nil || *out != 1 {
		t.Fatalf("arp output = %v, %v; want NF_ARP_OUT (1)", out, err)
	}
	if _, err := lowerHook(nftables.TableFamilyARP, firewall.HookForward); err == nil {
		t.Fatal("arp forward must be refused")
	}
	inet, err := lowerHook(nftables.TableFamilyINet, firewall.HookOutput)
	if err != nil || inet != nftables.ChainHookOutput {
		t.Fatalf("inet output = %v, %v; want NF_INET_LOCAL_OUT", inet, err)
	}
}

// TestLowerARPAndNDMatches checks the byte reads the three VRRP address-owner
// matches program: the ARP opcode at network offset 6, the Ethernet/IPv4
// layout guard ahead of the sender address at offset 14, and the ICMPv6
// l4proto compare ahead of the ND target at transport offset 8. Each lowering
// also refuses the value validation refuses, so a bypassed validation fails
// closed.
func TestLowerARPAndNDMatches(t *testing.T) {
	op, err := lowerARPOperationMatch(firewall.ARPOperationReply)
	if err != nil {
		t.Fatal(err)
	}
	assertPayloadCmp(t, op, 0, expr.PayloadBaseNetworkHeader, 6, []byte{0, 2})

	sender, err := lowerARPSenderAddressMatch(netip.MustParseAddr("192.0.2.254"))
	if err != nil {
		t.Fatal(err)
	}
	assertPayloadCmp(t, sender, 0, expr.PayloadBaseNetworkHeader, 0, []byte{0, 1, 8, 0, 6, 4})
	assertPayloadCmp(t, sender, 2, expr.PayloadBaseNetworkHeader, 14, []byte{192, 0, 2, 254})

	vip := netip.MustParseAddr("2001:db8::254")
	target, err := lowerNDTargetAddressMatch(nftables.TableFamilyINet, vip)
	if err != nil {
		t.Fatal(err)
	}
	// nfproto guard (2), l4proto compare (2), then the target read.
	if len(target) != 6 {
		t.Fatalf("inet nd-target lowered to %d expressions, want 6", len(target))
	}
	if cmp, ok := target[3].(*expr.Cmp); !ok || !bytes.Equal(cmp.Data, []byte{unix.IPPROTO_ICMPV6}) {
		t.Fatalf("nd-target l4proto compare = %#v", target[3])
	}
	want := vip.As16()
	assertPayloadCmp(t, target, 4, expr.PayloadBaseTransportHeader, 8, want[:])
	ip6, err := lowerNDTargetAddressMatch(nftables.TableFamilyIPv6, vip)
	if err != nil || len(ip6) != 4 {
		t.Fatalf("ip6 nd-target lowered to %d expressions (%v), want 4 with no nfproto guard", len(ip6), err)
	}

	if _, err := lowerARPOperationMatch(firewall.ARPOperationUnspecified); err == nil {
		t.Error("zero opcode must be refused")
	}
	if _, err := lowerARPSenderAddressMatch(netip.MustParseAddr("2001:db8::1")); err == nil {
		t.Error("IPv6 ARP sender must be refused")
	}
	if _, err := lowerNDTargetAddressMatch(nftables.TableFamilyIPv6, netip.MustParseAddr("192.0.2.1")); err == nil {
		t.Error("IPv4 ND target must be refused")
	}
}

// assertPayloadCmp checks that exprs[at] loads length(want) octets at offset
// from base and exprs[at+1] compares them for equality with want.
func assertPayloadCmp(t *testing.T, exprs []expr.Any, at int, base expr.PayloadBase, offset uint32, want []byte) {
	t.Helper()
	if len(exprs) < at+2 {
		t.Fatalf("only %d expressions, want a payload compare at %d", len(exprs), at)
	}
	load, ok := exprs[at].(*expr.Payload)
	if !ok || load.Base != base || load.Offset != offset || load.Len != uint32(len(want)) {
		t.Fatalf("expression %d = %#v, want payload base %d offset %d len %d", at, exprs[at], base, offset, len(want))
	}
	cmp, ok := exprs[at+1].(*expr.Cmp)
	if !ok || cmp.Op != expr.CmpOpEq || !bytes.Equal(cmp.Data, want) {
		t.Fatalf("expression %d = %#v, want equality with %x", at+1, exprs[at+1], want)
	}
}

// TestLowerIPv6HopLimitBelow proves the hop-limit floor GTSM puts on an IPv6
// peer's listen port lowers to `ip6 hoplimit < floor`: the IPv6 nfproto guard
// in an inet table, a one-byte read at network-header offset 7, and a
// strictly-less-than compare against the floor.
//
// VALIDATES: spec-bcp194-3-session A-4, through lowerMatch, the entry point
// lowerTerm calls; floor 0 refused rather than lowered to a rule that never
// fires.
// PREVENTS: the read landing on offset 8 (the IPv6 source address) or the
// compare admitting the floor itself, either of which drops a Trusted SYN or
// passes a Dangerous one.
func TestLowerIPv6HopLimitBelow(t *testing.T) {
	exprs, err := lowerMatch(inetCtx(nil), firewall.MatchIPv6HopLimitBelow{Floor: 253})
	if err != nil {
		t.Fatalf("lowerMatch: %v", err)
	}
	rest := nfprotoGuardRest(t, exprs, unix.NFPROTO_IPV6)
	if len(rest) != 2 {
		t.Fatalf("expressions after the guard = %d, want 2 (payload, cmp)", len(rest))
	}
	payload, ok := rest[0].(*expr.Payload)
	if !ok {
		t.Fatalf("expression after the guard = %T, want *expr.Payload", rest[0])
	}
	if payload.Base != expr.PayloadBaseNetworkHeader || payload.Offset != 7 || payload.Len != 1 {
		t.Errorf("payload = base %v offset %d len %d, want network header offset 7 len 1 (IPv6 Hop Limit)",
			payload.Base, payload.Offset, payload.Len)
	}
	cmp, ok := rest[1].(*expr.Cmp)
	if !ok {
		t.Fatalf("expression after the payload = %T, want *expr.Cmp", rest[1])
	}
	if cmp.Op != expr.CmpOpLt || len(cmp.Data) != 1 || cmp.Data[0] != 253 {
		t.Errorf("cmp = op %v data %v, want CmpOpLt [253]", cmp.Op, cmp.Data)
	}

	if _, err := lowerMatch(inetCtx(nil), firewall.MatchIPv6HopLimitBelow{Floor: 0}); err == nil {
		t.Error("floor 0 lowered; want a refusal")
	}
}

// VALIDATES: spec-firewall-dynamic-set-config-fidelity AC-1 -- operator-configured
// IPv4 and IPv6 flags-interval sets expand canonical CIDR prefixes and bare host
// addresses into numerically sorted, coalesced non-overlapping half-open
// [start, exclusiveEnd) nftables elements, omitting IntervalEnd at the top of
// the address space, placing Timeout only on start elements, preserving
// pre-expanded IRR and RawIntervals CoPP sets, and rejecting non-canonical or
// family-mismatched elements.
// PREVENTS: encodeSetElementKey discarding CIDR prefix lengths, wrapped 0.0.0.0/::
// IntervalEnd sentinels at top of address space, Timeout on IntervalEnd elements,
// and CoPP lone top-of-space 0.0.0.0/0 narrowed to /32.
func TestLowerSetIntervalCIDRExpansion(t *testing.T) {
	table := &nftables.Table{Name: "ze_t", Family: nftables.TableFamilyINet}

	addrBytes := func(s string) []byte {
		a := netip.MustParseAddr(s)
		if a.Is4() {
			b := a.As4()
			return b[:]
		}
		b := a.As16()
		return b[:]
	}

	assertElems := func(t *testing.T, got, want []nftables.SetElement) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %d elements, want %d:\n got: %+v\nwant: %+v", len(got), len(want), got, want)
		}
		for i := range want {
			if !bytes.Equal(got[i].Key, want[i].Key) ||
				got[i].IntervalEnd != want[i].IntervalEnd ||
				got[i].Timeout != want[i].Timeout {
				t.Errorf("elem[%d] = {Key:%x IntervalEnd:%v Timeout:%v}, want {Key:%x IntervalEnd:%v Timeout:%v}",
					i, got[i].Key, got[i].IntervalEnd, got[i].Timeout,
					want[i].Key, want[i].IntervalEnd, want[i].Timeout)
			}
		}
	}

	t.Run("ipv4 unsorted cidr and bare hosts sorted numerically", func(t *testing.T) {
		s := &firewall.Set{
			Name:  "nets_v4",
			Type:  firewall.SetTypeIPv4,
			Flags: firewall.SetFlagInterval,
			Elements: []firewall.SetElement{
				{Value: "198.51.100.1"},
				{Value: "10.0.0.10"},
				{Value: "10.0.0.2"},
				{Value: "192.0.2.0/24"},
			},
		}
		nftSet, elems, err := lowerSet(table, s)
		if err != nil {
			t.Fatalf("lowerSet: %v", err)
		}
		if !nftSet.Interval {
			t.Fatal("Interval must be true")
		}
		assertElems(t, elems, []nftables.SetElement{
			{Key: addrBytes("10.0.0.2")},
			{Key: addrBytes("10.0.0.3"), IntervalEnd: true},
			{Key: addrBytes("10.0.0.10")},
			{Key: addrBytes("10.0.0.11"), IntervalEnd: true},
			{Key: addrBytes("192.0.2.0")},
			{Key: addrBytes("192.0.3.0"), IntervalEnd: true},
			{Key: addrBytes("198.51.100.1")},
			{Key: addrBytes("198.51.100.2"), IntervalEnd: true},
		})
	})

	t.Run("ipv4 adjacent prefixes accepted without overlap", func(t *testing.T) {
		s := &firewall.Set{
			Name:  "adj_v4",
			Type:  firewall.SetTypeIPv4,
			Flags: firewall.SetFlagInterval,
			Elements: []firewall.SetElement{
				{Value: "192.0.2.128/25"},
				{Value: "192.0.2.0/25"},
			},
		}
		_, elems, err := lowerSet(table, s)
		if err != nil {
			t.Fatalf("lowerSet: %v", err)
		}
		assertElems(t, elems, []nftables.SetElement{
			{Key: addrBytes("192.0.2.0")},
			{Key: addrBytes("192.0.2.128"), IntervalEnd: true},
			{Key: addrBytes("192.0.2.128")},
			{Key: addrBytes("192.0.3.0"), IntervalEnd: true},
		})
	})

	t.Run("ipv4 top-of-space 255.255.255.0/24 and 0.0.0.0/0 omit IntervalEnd", func(t *testing.T) {
		s := &firewall.Set{
			Name:  "top_v4",
			Type:  firewall.SetTypeIPv4,
			Flags: firewall.SetFlagInterval | firewall.SetFlagTimeout,
			Elements: []firewall.SetElement{
				{Value: "255.255.255.0/24", Timeout: 600},
				{Value: "192.0.2.0/24", Timeout: 3600},
			},
		}
		nftSet, elems, err := lowerSet(table, s)
		if err != nil {
			t.Fatalf("lowerSet: %v", err)
		}
		if !nftSet.HasTimeout {
			t.Fatal("HasTimeout must be true")
		}
		assertElems(t, elems, []nftables.SetElement{
			{Key: addrBytes("192.0.2.0"), Timeout: time.Hour},
			{Key: addrBytes("192.0.3.0"), IntervalEnd: true},
			{Key: addrBytes("255.255.255.0"), Timeout: 10 * time.Minute},
		})

		defaultSet := &firewall.Set{
			Name:     "any_v4",
			Type:     firewall.SetTypeIPv4,
			Flags:    firewall.SetFlagInterval,
			Elements: []firewall.SetElement{{Value: "0.0.0.0/0"}},
		}
		_, defElems, err := lowerSet(table, defaultSet)
		if err != nil {
			t.Fatalf("lowerSet(0.0.0.0/0): %v", err)
		}
		assertElems(t, defElems, []nftables.SetElement{
			{Key: addrBytes("0.0.0.0")},
		})
	})

	t.Run("ipv6 cidr bare host and top-of-space ffff::/16", func(t *testing.T) {
		s := &firewall.Set{
			Name:  "nets_v6",
			Type:  firewall.SetTypeIPv6,
			Flags: firewall.SetFlagInterval,
			Elements: []firewall.SetElement{
				{Value: "ffff::/16"},
				{Value: "2001:db9::5"},
				{Value: "2001:db8::/32"},
			},
		}
		_, elems, err := lowerSet(table, s)
		if err != nil {
			t.Fatalf("lowerSet(v6): %v", err)
		}
		assertElems(t, elems, []nftables.SetElement{
			{Key: addrBytes("2001:db8::")},
			{Key: addrBytes("2001:db9::"), IntervalEnd: true},
			{Key: addrBytes("2001:db9::5")},
			{Key: addrBytes("2001:db9::6"), IntervalEnd: true},
			{Key: addrBytes("ffff::")},
		})
	})

	t.Run("pre-expanded IRR IntervalEnd set passes through verbatim", func(t *testing.T) {
		s := &firewall.Set{
			Name:  "irr_v4_as65001",
			Type:  firewall.SetTypeIPv4,
			Flags: firewall.SetFlagInterval,
			Elements: []firewall.SetElement{
				{Value: "192.0.2.0"},
				{Value: "192.0.3.0", IntervalEnd: true},
			},
		}
		_, elems, err := lowerSet(table, s)
		if err != nil {
			t.Fatalf("lowerSet(irr): %v", err)
		}
		assertElems(t, elems, []nftables.SetElement{
			{Key: addrBytes("192.0.2.0")},
			{Key: addrBytes("192.0.3.0"), IntervalEnd: true},
		})
	})

	t.Run("pre-expanded CoPP RawIntervals lone 0.0.0.0 passes through verbatim", func(t *testing.T) {
		s := &firewall.Set{
			Name:         "bgp-neighbor-ipv4",
			Type:         firewall.SetTypeIPv4,
			Flags:        firewall.SetFlagInterval,
			RawIntervals: true,
			Elements:     []firewall.SetElement{{Value: "0.0.0.0"}},
		}
		_, elems, err := lowerSet(table, s)
		if err != nil {
			t.Fatalf("lowerSet(copp): %v", err)
		}
		assertElems(t, elems, []nftables.SetElement{
			{Key: addrBytes("0.0.0.0")},
		})
	})

	t.Run("coalesces overlapping ipv4 and ipv6 interval elements", func(t *testing.T) {
		overlapSet := &firewall.Set{
			Name:  "overlap_v4",
			Type:  firewall.SetTypeIPv4,
			Flags: firewall.SetFlagInterval,
			Elements: []firewall.SetElement{
				{Value: "192.168.8.0/24"},
				{Value: "192.168.0.0/16"},
				{Value: "192.168.1.5"},
				{Value: "10.0.0.0/24"},
			},
		}
		_, elems, err := lowerSet(table, overlapSet)
		if err != nil {
			t.Fatalf("lowerSet(overlap_v4) failed: %v", err)
		}
		// Expect 2 non-overlapping intervals: 10.0.0.0/24 and 192.168.0.0/16.
		if len(elems) != 4 {
			t.Fatalf("lowered elements = %d, want 4 (2 intervals): %+v", len(elems), elems)
		}
		wantKeys := [][4]byte{
			{10, 0, 0, 0}, {10, 0, 1, 0},
			{192, 168, 0, 0}, {192, 169, 0, 0},
		}
		wantEnds := []bool{false, true, false, true}
		for i := range wantKeys {
			if !bytes.Equal(elems[i].Key, wantKeys[i][:]) || elems[i].IntervalEnd != wantEnds[i] {
				t.Errorf("elem[%d] = (key=%v, end=%v), want (key=%v, end=%v)",
					i, elems[i].Key, elems[i].IntervalEnd, wantKeys[i], wantEnds[i])
			}
		}

		// Default route covering narrower prefix reaches top of space (no end).
		defaultSet := &firewall.Set{
			Name:  "overlap_default",
			Type:  firewall.SetTypeIPv4,
			Flags: firewall.SetFlagInterval,
			Elements: []firewall.SetElement{
				{Value: "0.0.0.0/0"},
				{Value: "10.0.0.0/8"},
			},
		}
		_, defElems, err := lowerSet(table, defaultSet)
		if err != nil {
			t.Fatalf("lowerSet(overlap_default) failed: %v", err)
		}
		if len(defElems) != 1 || !bytes.Equal(defElems[0].Key, []byte{0, 0, 0, 0}) || defElems[0].IntervalEnd {
			t.Fatalf("default coalesced = %+v, want single unclosed 0.0.0.0 start", defElems)
		}

		// Timeout merging: permanent (0) beats expiring; two expiring keep max.
		timeoutSet := &firewall.Set{
			Name:  "overlap_timeout",
			Type:  firewall.SetTypeIPv4,
			Flags: firewall.SetFlagInterval | firewall.SetFlagTimeout,
			Elements: []firewall.SetElement{
				{Value: "10.0.0.0/24", Timeout: 60},
				{Value: "10.0.0.0/25", Timeout: 120},
				{Value: "172.16.0.0/16", Timeout: 0},
				{Value: "172.16.1.0/24", Timeout: 30},
			},
		}
		_, toElems, err := lowerSet(table, timeoutSet)
		if err != nil {
			t.Fatalf("lowerSet(overlap_timeout) failed: %v", err)
		}
		if len(toElems) != 4 {
			t.Fatalf("timeout coalesced len = %d, want 4", len(toElems))
		}
		if toElems[0].Timeout != 120*time.Second {
			t.Errorf("10.0.0.0/24 merged timeout = %v, want 120s", toElems[0].Timeout)
		}
		if toElems[2].Timeout != 0 {
			t.Errorf("172.16.0.0/16 merged timeout = %v, want 0 (permanent)", toElems[2].Timeout)
		}

		// IPv6 overlap coalescing: 2001:db8::/32 absorbs 2001:db8:1::/48 and host.
		overlapV6 := &firewall.Set{
			Name:  "overlap_v6",
			Type:  firewall.SetTypeIPv6,
			Flags: firewall.SetFlagInterval,
			Elements: []firewall.SetElement{
				{Value: "2001:db8:1::/48"},
				{Value: "2001:db8::/32"},
				{Value: "2001:db8::1"},
			},
		}
		_, v6Elems, err := lowerSet(table, overlapV6)
		if err != nil {
			t.Fatalf("lowerSet(overlap_v6) failed: %v", err)
		}
		if len(v6Elems) != 2 {
			t.Fatalf("overlap_v6 elements = %d, want 2: %+v", len(v6Elems), v6Elems)
		}
		assertElems(t, v6Elems, []nftables.SetElement{
			{Key: addrBytes("2001:db8::")},
			{Key: addrBytes("2001:db9::"), IntervalEnd: true},
		})
	})

	t.Run("rejects non-canonical and wrong-family elements", func(t *testing.T) {
		badSets := []struct {
			name string
			set  *firewall.Set
		}{
			{
				name: "host bits set",
				set: &firewall.Set{
					Name:     "noncanon",
					Type:     firewall.SetTypeIPv4,
					Flags:    firewall.SetFlagInterval,
					Elements: []firewall.SetElement{{Value: "192.0.2.5/24"}},
				},
			},
			{
				name: "ipv6 prefix in ipv4 set",
				set: &firewall.Set{
					Name:     "wrongfam4",
					Type:     firewall.SetTypeIPv4,
					Flags:    firewall.SetFlagInterval,
					Elements: []firewall.SetElement{{Value: "2001:db8::/32"}},
				},
			},
			{
				name: "ipv4 prefix in ipv6 set",
				set: &firewall.Set{
					Name:     "wrongfam6",
					Type:     firewall.SetTypeIPv6,
					Flags:    firewall.SetFlagInterval,
					Elements: []firewall.SetElement{{Value: "192.0.2.0/24"}},
				},
			},
		}
		for _, tc := range badSets {
			if _, _, err := lowerSet(table, tc.set); err == nil {
				t.Errorf("%s: lowerSet succeeded, want error", tc.name)
			}
		}
	})
}

// VALIDATES: lowerMatch lowers MatchInSet with SetFieldInputIface/SetFieldOutputIface
// to Meta(IIFNAME|OIFNAME) + Lookup, and lowers MatchHopLimit to IPv6 network-header
// offset 7 equality with an nfproto guard in inet tables.
// PREVENTS: ifname set lookups reading IP payload bytes or hop-limit reading IPv4 bytes in inet.
func TestLowerIfnameSetAndHopLimit(t *testing.T) {
	ifSet := &nftables.Set{
		Name:    "lan-ifs",
		ID:      7,
		KeyType: nftables.TypeIFName,
	}
	v4Set := &nftables.Set{
		Name:    "hosts",
		ID:      8,
		KeyType: nftables.TypeIPAddr,
	}
	ctx := &lowerCtx{
		table: &nftables.Table{Family: nftables.TableFamilyINet},
		sets: map[string]*nftables.Set{
			"lan-ifs": ifSet,
			"hosts":   v4Set,
		},
	}

	inExprs, err := lowerMatch(ctx, firewall.MatchInSet{SetName: "lan-ifs", MatchField: firewall.SetFieldInputIface})
	if err != nil {
		t.Fatalf("lowerMatch(input ifname set): %v", err)
	}
	if len(inExprs) != 2 {
		t.Fatalf("input ifname set expr count = %d, want 2", len(inExprs))
	}
	metaIn, ok := inExprs[0].(*expr.Meta)
	if !ok || metaIn.Key != expr.MetaKeyIIFNAME {
		t.Errorf("expr[0] = %#v, want Meta{IIFNAME}", inExprs[0])
	}
	lookupIn, ok := inExprs[1].(*expr.Lookup)
	if !ok || lookupIn.SetName != "lan-ifs" || lookupIn.SetID != 7 {
		t.Errorf("expr[1] = %#v, want Lookup{lan-ifs, 7}", inExprs[1])
	}

	outExprs, err := lowerMatch(ctx, firewall.MatchInSet{SetName: "lan-ifs", MatchField: firewall.SetFieldOutputIface})
	if err != nil {
		t.Fatalf("lowerMatch(output ifname set): %v", err)
	}
	metaOut, ok := outExprs[0].(*expr.Meta)
	if !ok || metaOut.Key != expr.MetaKeyOIFNAME {
		t.Errorf("expr[0] = %#v, want Meta{OIFNAME}", outExprs[0])
	}

	if _, err := lowerMatch(ctx, firewall.MatchInSet{SetName: "hosts", MatchField: firewall.SetFieldInputIface}); err == nil {
		t.Error("input-interface match against ipv4 set succeeded, want error")
	}

	// hop-limit in inet emits nfproto IPv6 guard + Payload(Network, 7, 1) + CmpEq(255).
	hlInet, err := lowerMatch(ctx, firewall.MatchHopLimit{Value: 255})
	if err != nil {
		t.Fatalf("lowerMatch(hop-limit in inet): %v", err)
	}
	if len(hlInet) != 4 {
		t.Fatalf("inet hop-limit expr count = %d, want 4 (meta+cmp nfproto + payload+cmp)", len(hlInet))
	}
	payload, ok := hlInet[2].(*expr.Payload)
	if !ok || payload.Base != expr.PayloadBaseNetworkHeader || payload.Offset != 7 || payload.Len != 1 {
		t.Errorf("inet payload = %#v, want NetworkHeader offset 7 len 1", hlInet[2])
	}
	cmp, ok := hlInet[3].(*expr.Cmp)
	if !ok || cmp.Op != expr.CmpOpEq || len(cmp.Data) != 1 || cmp.Data[0] != 255 {
		t.Errorf("inet cmp = %#v, want CmpOpEq [255]", hlInet[3])
	}

	// hop-limit in ip6 omits the nfproto guard.
	ctxV6 := &lowerCtx{table: &nftables.Table{Family: nftables.TableFamilyIPv6}}
	hlV6, err := lowerMatch(ctxV6, firewall.MatchHopLimit{Value: 64})
	if err != nil {
		t.Fatalf("lowerMatch(hop-limit in ip6): %v", err)
	}
	if len(hlV6) != 2 {
		t.Fatalf("ip6 hop-limit expr count = %d, want 2", len(hlV6))
	}
}

// VALIDATES: spec-firewall-dynamic-set-config-fidelity AC-2 -- encodeSetElementKey
// refuses CIDR prefixes instead of stripping the mask and checks IPv4/IPv6 family
// before calling As4()/As16().
// PREVENTS: silent CIDR truncation on non-interval sets and netip.Addr.As4()/As16()
// panics on IPv4/IPv6 mismatches.
func TestEncodeSetElementKeyRejectsCIDRAndWrongFamily(t *testing.T) {
	rejectCases := []struct {
		name  string
		typ   firewall.SetType
		value string
	}{
		{"ipv4 cidr", firewall.SetTypeIPv4, "192.0.2.0/24"},
		{"ipv6 cidr", firewall.SetTypeIPv6, "2001:db8::/32"},
		{"ipv6 addr in ipv4 set", firewall.SetTypeIPv4, "2001:db8::1"},
		{"ipv4-in-ipv6 addr in ipv4 set", firewall.SetTypeIPv4, "::ffff:192.0.2.1"},
		{"ipv4 addr in ipv6 set", firewall.SetTypeIPv6, "192.0.2.1"},
		{"ipv4-in-ipv6 addr in ipv6 set", firewall.SetTypeIPv6, "::ffff:192.0.2.1"},
		{"zoned ipv6 addr in ipv6 set", firewall.SetTypeIPv6, "fe80::1%eth0"},
	}
	for _, tc := range rejectCases {
		if got, err := encodeSetElementKey(tc.typ, tc.value); err == nil {
			t.Errorf("%s: encodeSetElementKey(%v, %q) = %x, want error", tc.name, tc.typ, tc.value, got)
		}
	}

	gotV4, err := encodeSetElementKey(firewall.SetTypeIPv4, "192.0.2.1")
	if err != nil || !bytes.Equal(gotV4, []byte{192, 0, 2, 1}) {
		t.Fatalf("bare ipv4 encode = (%x, %v), want ([c0 00 02 01], nil)", gotV4, err)
	}
	wantV6 := netip.MustParseAddr("2001:db8::1").As16()
	gotV6, err := encodeSetElementKey(firewall.SetTypeIPv6, "2001:db8::1")
	if err != nil || !bytes.Equal(gotV6, wantV6[:]) {
		t.Fatalf("bare ipv6 encode = (%x, %v), want (%x, nil)", gotV6, err, wantV6)
	}
}

// VALIDATES: spec-firewall-dynamic-set-config-fidelity AC-4 -- lowerTCPFlagsMatch
// prepends a `meta l4proto tcp` dependency ahead of the transport-header byte-13
// masked comparison so a term omitting `protocol tcp` only inspects TCP headers.
// PREVENTS: a `when { tcp-flags syn; }` term reading byte 13 of UDP or ICMP
// payloads as TCP flags.
func TestLowerTCPFlagsMatchEmitsL4ProtoGuard(t *testing.T) {
	cases := []struct {
		name      string
		match     firewall.MatchTCPFlags
		wantFlags byte
		wantMask  byte
	}{
		{
			name:      "syn with explicit mask",
			match:     firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN, Mask: firewall.TCPFlagSYN | firewall.TCPFlagACK},
			wantFlags: byte(firewall.TCPFlagSYN),
			wantMask:  byte(firewall.TCPFlagSYN | firewall.TCPFlagACK),
		},
		{
			name:      "syn with zero mask defaults mask to flags",
			match:     firewall.MatchTCPFlags{Flags: firewall.TCPFlagSYN},
			wantFlags: byte(firewall.TCPFlagSYN),
			wantMask:  byte(firewall.TCPFlagSYN),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := lowerMatch(inetCtx(nil), tc.match)
			if err != nil {
				t.Fatalf("lowerMatch: %v", err)
			}
			want := []expr.Any{
				&expr.Meta{Key: expr.MetaKeyL4PROTO, Register: 1},
				&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{unix.IPPROTO_TCP}},
				&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: 13, Len: 1},
				&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 1, Mask: []byte{tc.wantMask}, Xor: []byte{0}},
				&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{tc.wantFlags}},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("lowerMatch(TCPFlags) =\n got: %#v\nwant: %#v", got, want)
			}
		})
	}
}

// VALIDATES: spec-firewall-dynamic-address-group AC-1, AC-7 -- lowerSet wires
// Size, Timeout, Dynamic, and HasTimeout onto nftables.Set; lowerAction lowers
// AddToGroup to the exact IPv4/IPv6 source/destination network-header payload
// load plus expr.Dynset with unix.NFT_DYNSET_OP_UPDATE, nfproto guard in inet
// tables, and single-family Term.NFProto suppression of dual-stack DSCP split.
// PREVENTS: missing Set.Size/Set.Timeout lowering, plain NFT_DYNSET_OP_ADD,
// wrong saddr/daddr header offsets, or missing family guards on inet tables.
func TestLowerActionDynset(t *testing.T) {
	table := &nftables.Table{Name: "ze_edge", Family: nftables.TableFamilyINet}

	t.Run("lowerSet wires Size, Timeout, Dynamic, HasTimeout", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			setType firewall.SetType
			wantKey string
		}{
			{name: "ipv4", setType: firewall.SetTypeIPv4, wantKey: nftables.TypeIPAddr.Name},
			{name: "ipv6", setType: firewall.SetTypeIPv6, wantKey: nftables.TypeIP6Addr.Name},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s := &firewall.Set{
					Name:    "pg_" + tc.name,
					Type:    tc.setType,
					Flags:   firewall.SetFlagDynamic | firewall.SetFlagTimeout,
					Size:    4096,
					Timeout: 60,
				}
				nftSet, elems, err := lowerSet(table, s)
				if err != nil {
					t.Fatalf("lowerSet: %v", err)
				}
				if !nftSet.Dynamic || !nftSet.HasTimeout {
					t.Fatalf("flags = (Dynamic:%v HasTimeout:%v), want both true", nftSet.Dynamic, nftSet.HasTimeout)
				}
				if nftSet.Interval || nftSet.Constant {
					t.Fatalf("flags = (Interval:%v Constant:%v), want both false", nftSet.Interval, nftSet.Constant)
				}
				if nftSet.KeyType.Name != tc.wantKey {
					t.Fatalf("KeyType = %q, want %q", nftSet.KeyType.Name, tc.wantKey)
				}
				if nftSet.Size != 4096 {
					t.Fatalf("Size = %d, want 4096", nftSet.Size)
				}
				if nftSet.Timeout != 60*time.Second {
					t.Fatalf("Timeout = %v, want 60s", nftSet.Timeout)
				}
				if len(elems) != 0 {
					t.Fatalf("len(elems) = %d, want 0", len(elems))
				}
			})
		}
	})

	setV4 := &nftables.Set{Name: "pg4_recent", ID: 11, Table: table, KeyType: nftables.TypeIPAddr, Dynamic: true, HasTimeout: true}
	setV6 := &nftables.Set{Name: "pg6_recent6", ID: 12, Table: table, KeyType: nftables.TypeIP6Addr, Dynamic: true, HasTimeout: true}
	ctx := &lowerCtx{
		table: table,
		sets: map[string]*nftables.Set{
			setV4.Name: setV4,
			setV6.Name: setV6,
		},
	}

	t.Run("saddr and daddr offsets for IPv4 and IPv6 with NFT_DYNSET_OP_UPDATE", func(t *testing.T) {
		cases := []struct {
			name        string
			action      firewall.AddToGroup
			wantNFProto byte
			wantOffset  uint32
			wantLen     uint32
			wantSetID   uint32
		}{
			{
				name:        "ipv4 source",
				action:      firewall.AddToGroup{Group: "recent", SetName: setV4.Name, Family: firewall.FamilyIP, Field: firewall.DynamicFieldSource, Timeout: 60},
				wantNFProto: unix.NFPROTO_IPV4,
				wantOffset:  12,
				wantLen:     4,
				wantSetID:   setV4.ID,
			},
			{
				name:        "ipv4 destination",
				action:      firewall.AddToGroup{Group: "recent", SetName: setV4.Name, Family: firewall.FamilyIP, Field: firewall.DynamicFieldDestination, Timeout: 90},
				wantNFProto: unix.NFPROTO_IPV4,
				wantOffset:  16,
				wantLen:     4,
				wantSetID:   setV4.ID,
			},
			{
				name:        "ipv6 source",
				action:      firewall.AddToGroup{Group: "recent6", SetName: setV6.Name, Family: firewall.FamilyIP6, Field: firewall.DynamicFieldSource, Timeout: 30},
				wantNFProto: unix.NFPROTO_IPV6,
				wantOffset:  8,
				wantLen:     16,
				wantSetID:   setV6.ID,
			},
			{
				name:        "ipv6 destination",
				action:      firewall.AddToGroup{Group: "recent6", SetName: setV6.Name, Family: firewall.FamilyIP6, Field: firewall.DynamicFieldDestination, Timeout: 45},
				wantNFProto: unix.NFPROTO_IPV6,
				wantOffset:  24,
				wantLen:     16,
				wantSetID:   setV6.ID,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				// Direct call with UNSPEC emits nfproto guard in inet table.
				exprs, err := lowerAction(ctx, tc.action, unix.NFPROTO_UNSPEC)
				if err != nil {
					t.Fatalf("lowerAction: %v", err)
				}
				want := []expr.Any{
					&expr.Meta{Key: expr.MetaKeyNFPROTO, Register: 1},
					&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{tc.wantNFProto}},
					&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: tc.wantOffset, Len: tc.wantLen},
					&expr.Dynset{
						SrcRegKey: 1,
						SetName:   tc.action.SetName,
						SetID:     tc.wantSetID,
						Operation: unix.NFT_DYNSET_OP_UPDATE,
						Timeout:   time.Duration(tc.action.Timeout) * time.Second,
					},
				}
				if !reflect.DeepEqual(exprs, want) {
					t.Fatalf("lowerAction =\n got: %#v\nwant: %#v", exprs, want)
				}

				// Via lowerTerm with Term.NFProto set: leading nfproto guard comes once from lowerTermForNFProto.
				rules, err := lowerTerm(ctx, &firewall.Term{
					Name:            "_add",
					Actions:         []firewall.Action{tc.action},
					SuppressCounter: true,
					NFProto:         tc.action.Family,
				})
				if err != nil {
					t.Fatalf("lowerTerm: %v", err)
				}
				if len(rules) != 1 {
					t.Fatalf("len(rules) = %d, want 1", len(rules))
				}
				if !reflect.DeepEqual(rules[0].exprs, want) {
					t.Fatalf("lowerTerm exprs =\n got: %#v\nwant: %#v", rules[0].exprs, want)
				}
			})
		}
	})

	t.Run("Term.NFProto prevents SetDSCP dual-family split in inet table", func(t *testing.T) {
		rules, err := lowerTerm(ctx, &firewall.Term{
			Name:    "mark-v4",
			NFProto: firewall.FamilyIP,
			Actions: []firewall.Action{firewall.SetDSCP{Value: 46}, firewall.Accept{}},
		})
		if err != nil {
			t.Fatalf("lowerTerm: %v", err)
		}
		if len(rules) != 1 {
			t.Fatalf("len(rules) = %d, want 1 (NFProto pins inet rule to IPv4)", len(rules))
		}
		meta, ok := rules[0].exprs[0].(*expr.Meta)
		if !ok || meta.Key != expr.MetaKeyNFPROTO {
			t.Fatalf("exprs[0] = %#v, want Meta(NFPROTO)", rules[0].exprs[0])
		}
		cmp, ok := rules[0].exprs[1].(*expr.Cmp)
		if !ok || !bytes.Equal(cmp.Data, []byte{unix.NFPROTO_IPV4}) {
			t.Fatalf("exprs[1] = %#v, want Cmp(NFPROTO_IPV4)", rules[0].exprs[1])
		}
	})

	t.Run("missing set rejects explicitly", func(t *testing.T) {
		_, err := lowerAction(ctx, firewall.AddToGroup{
			Group:   "missing",
			SetName: "pg4_missing",
			Family:  firewall.FamilyIP,
			Field:   firewall.DynamicFieldSource,
			Timeout: 60,
		}, unix.NFPROTO_IPV4)
		if err == nil {
			t.Fatal("expected error for unregistered target set")
		}
	})
}

// decodedRuleSummary captures the chain name, UserData, and expression names
// from a serialized NFT_MSG_NEWRULE netlink message.
type decodedRuleSummary struct {
	chain     string
	userData  string
	exprNames []string
}

func captureAppliedRules(t *testing.T, tbl *firewall.Table) []decodedRuleSummary {
	t.Helper()
	var captured []netlink.Message
	conn, err := nftables.New(nftables.WithTestDial(func(msgs []netlink.Message) ([]netlink.Message, error) {
		if len(msgs) == 0 {
			return nil, io.EOF
		}
		captured = append(captured, msgs...)
		return nil, nil
	}))
	if err != nil {
		t.Fatalf("nftables.New: %v", err)
	}
	batch := nftBatch{conn: conn}
	if err := batch.applyTable(tbl); err != nil {
		t.Fatalf("applyTable: %v", err)
	}
	if err := conn.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	const newRuleType netlink.HeaderType = (unix.NFNL_SUBSYS_NFTABLES << 8) | unix.NFT_MSG_NEWRULE
	var out []decodedRuleSummary
	for _, msg := range captured {
		if msg.Header.Type != newRuleType {
			continue
		}
		ad, err := netlink.NewAttributeDecoder(msg.Data[4:])
		if err != nil {
			t.Fatalf("NewAttributeDecoder: %v", err)
		}
		var sum decodedRuleSummary
		for ad.Next() {
			switch ad.Type() {
			case unix.NFTA_RULE_CHAIN:
				sum.chain = ad.String()
			case unix.NFTA_RULE_USERDATA:
				sum.userData = string(ad.Bytes())
			case unix.NFTA_RULE_EXPRESSIONS:
				exprAD, err := netlink.NewAttributeDecoder(ad.Bytes())
				if err != nil {
					t.Fatalf("expr decoder: %v", err)
				}
				for exprAD.Next() {
					if exprAD.Type() != unix.NFTA_LIST_ELEM {
						continue
					}
					itemAD, err := netlink.NewAttributeDecoder(exprAD.Bytes())
					if err != nil {
						t.Fatalf("expr item decoder: %v", err)
					}
					for itemAD.Next() {
						if itemAD.Type() == unix.NFTA_EXPR_NAME {
							sum.exprNames = append(sum.exprNames, itemAD.String())
						}
					}
				}
			}
		}
		if err := ad.Err(); err != nil {
			t.Fatalf("rule decoder err: %v", err)
		}
		out = append(out, sum)
	}
	return out
}

func countExprName(names []string, want string) int {
	n := 0
	for _, s := range names {
		if s == want {
			n++
		}
	}
	return n
}

// VALIDATES: spec-firewall-dynamic-address-group AC-8, AC-10 -- synthetic
// dispatch and expr.Dynset insertion rules carry zero expr.Counter and empty
// Rule.UserData, while the final verdict rule in _ze_dyn_*_act carries
// strictly one expr.Counter and the operator term name in Rule.UserData.
// PREVENTS: double counting matched packets or skipping verdicts on full sets.
func TestDynamicHelperChainSingleCounter(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"recent": map[string]any{
				"dynamic": map[string]any{"family": "ipv4", "timeout": 60, "size": 256},
			},
		},
	})
	const cfg = `{"firewall":{"table":{"edge":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"accept",` +
		`"term":{"learn-drop":{"when":{"protocol":"udp","destination-port":"24444"},` +
		`"then":{"add-to-group":{"group":"@recent","field":"source"},"drop":""}}}}}}}}}`

	tables, err := firewall.ParseFirewallConfig(cfg, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if err := firewall.ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables: %v", err)
	}
	rules := captureAppliedRules(t, &tables[0])
	if len(rules) != 3 {
		t.Fatalf("got %d rules, want 3 (operator jump + dynset insert + single-counter verdict): %+v", len(rules), rules)
	}

	// Rule 0 (operator chain "input"): jump to _ze_dyn_*_act, no counter, no UserData.
	if rules[0].chain != "input" {
		t.Fatalf("rule[0].chain = %q, want input", rules[0].chain)
	}
	if rules[0].userData != "" {
		t.Fatalf("rule[0].userData = %q, want empty on suppressed dispatch rule", rules[0].userData)
	}
	if c := countExprName(rules[0].exprNames, "counter"); c != 0 {
		t.Fatalf("rule[0] counter exprs = %d, want 0", c)
	}

	// Rule 1 (_ze_dyn_*_act): dynset insertion only, no counter, no UserData.
	if !firewall.IsDynamicHelperChain(rules[1].chain) {
		t.Fatalf("rule[1].chain = %q, want _ze_dyn_* helper chain", rules[1].chain)
	}
	if rules[1].userData != "" {
		t.Fatalf("rule[1].userData = %q, want empty on dynset rule", rules[1].userData)
	}
	if c := countExprName(rules[1].exprNames, "counter"); c != 0 {
		t.Fatalf("rule[1] counter exprs = %d, want 0", c)
	}
	if c := countExprName(rules[1].exprNames, "dynset"); c != 1 {
		t.Fatalf("rule[1] dynset exprs = %d, want 1", c)
	}

	// Rule 2 (_ze_dyn_*_act): separate verdict rule with strictly one counter and operator UserData.
	if rules[2].chain != rules[1].chain {
		t.Fatalf("rule[2].chain = %q, want %q", rules[2].chain, rules[1].chain)
	}
	if rules[2].userData != "learn-drop" {
		t.Fatalf("rule[2].userData = %q, want learn-drop", rules[2].userData)
	}
	if c := countExprName(rules[2].exprNames, "counter"); c != 1 {
		t.Fatalf("rule[2] counter exprs = %d, want 1", c)
	}
	if c := countExprName(rules[2].exprNames, "dynset"); c != 0 {
		t.Fatalf("rule[2] dynset exprs = %d, want 0 (verdict must stay separated from dynset)", c)
	}
}

// VALIDATES: spec-firewall-dynamic-address-group AC-10 -- overlapping literals,
// placeholders, static groups, and multiple dynamic groups on both source and
// destination sides lower through goto helper chains (_src -> _dst -> _act)
// with strictly one counter + UserData on the final action rule and stay within
// the 1..16 jump-depth bound.
// PREVENTS: double-execution or double-counting across overlapping alternatives.
func TestDynamicMixedMatches(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"dyn-a": map[string]any{
				"dynamic": map[string]any{"family": "ipv4", "timeout": 60, "size": 128},
			},
			"dyn-b": map[string]any{
				"dynamic": map[string]any{"family": "ipv4", "timeout": 60, "size": 128},
			},
			"dyn-dst": map[string]any{
				"dynamic": map[string]any{"family": "ipv4", "timeout": 60, "size": 128},
			},
			"placeholder": map[string]any{},
		},
	})
	const cfg = `{"firewall":{"table":{"edge":{"family":"inet","chain":{"input":{` +
		`"type":"filter","hook":"input","priority":"0","policy":"accept",` +
		`"@term":["seed-a","seed-b","seed-dst","mixed"],` +
		`"term":{` +
		`"seed-a":{"when":{"protocol":"udp","destination-port":"24001"},"then":{"add-to-group":{"group":"@dyn-a","field":"source"},"accept":""}},` +
		`"seed-b":{"when":{"protocol":"udp","destination-port":"24002"},"then":{"add-to-group":{"group":"@dyn-b","field":"source"},"accept":""}},` +
		`"seed-dst":{"when":{"protocol":"udp","destination-port":"24003"},"then":{"add-to-group":{"group":"@dyn-dst","field":"destination"},"accept":""}},` +
		`"mixed":{"when":{"source-address":["@dyn-a","@dyn-b","@placeholder","10.0.0.0/8"],"destination-address":["@dyn-dst","192.0.2.0/24"]},"then":{"drop":""}}` +
		`}}}}}}}`

	tables, err := firewall.ParseFirewallConfig(cfg, groups)
	if err != nil {
		t.Fatalf("ParseFirewallConfig: %v", err)
	}
	if err := firewall.ValidateTables(tables); err != nil {
		t.Fatalf("ValidateTables: %v", err)
	}

	rules := captureAppliedRules(t, &tables[0])
	mixedCounted := 0
	for _, r := range rules {
		if r.userData == "mixed" {
			mixedCounted++
			if c := countExprName(r.exprNames, "counter"); c != 1 {
				t.Fatalf("mixed final rule has %d counters, want 1", c)
			}
			continue
		}
		if firewall.IsDynamicHelperChain(r.chain) && r.userData == "" {
			if c := countExprName(r.exprNames, "counter"); c != 0 {
				t.Fatalf("synthetic helper rule in %q has %d counters, want 0", r.chain, c)
			}
		}
	}
	if mixedCounted != 1 {
		t.Fatalf("found %d counted rules with UserData=\"mixed\", want strictly 1", mixedCounted)
	}
}
