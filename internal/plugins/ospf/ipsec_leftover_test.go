// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- SAs and policies that nothing uses, and when two interfaces share one
// Related: ipsec_shared.go -- removeLeftovers and the counts of users
// Related: config_ipsec.go -- sharedSAFault, refuseFamilyIPsec and parseIPsec
// Related: ipsec_reload_test.go -- ipsecLinks and ipsecOn
package ospf

import (
	"errors"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/core/opererr"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

func (k *kernelStates) ListSAs(uint32) ([]dataplane.SAInfo, error) {
	var installed []dataplane.SAInfo
	for key := range k.held {
		sa := k.held[key]
		installed = append(installed, dataplane.SAInfo{
			SPI: sa.SPI, Src: sa.Src, Dst: sa.Dst, Proto: sa.Proto, Mode: sa.Mode, ReqID: sa.ReqID,
		})
	}
	return installed, nil
}

// hold puts an SA in the kernel that no part of the test's Ze installed.
func (k *kernelStates) hold(sa dataplane.SAParams) sharedStateKey {
	key := newSharedStateKey(sa.SPI, sa.Dst, sa.Proto)
	k.held[key] = sa
	return key
}

// stuckStates is a kernel that deletes no SA.
type stuckStates struct{ *kernelStates }

func (stuckStates) RemoveSA(uint32, net.IP, uint8) error { return syscall.EPERM }

// TestIPsecRemovesTheSAsOfAKilledZe starts with an SA of an earlier Ze under another SPI,
// and with SAs that are not OSPF's.
//
// VALIDATES: the first interface that opens removes the old SA and no other one, and does
// not open while the kernel keeps it.
// PREVENTS: a neighbor under a key the operator replaced that still reaches OSPF, because
// the old SA has the reqid the new socket requires (RFC 4552 Section 3).
func TestIPsecRemovesTheSAsOfAKilledZe(t *testing.T) {
	links := map[string]ipsecLink{"eth0": {netip.MustParseAddr("fe80::1"), testIfIndex}}
	old := buildIPsecSA(testIfIndex, ospfv3transport.AllSPFRouters, ipsecSharedDir, *espIface(999).IPsec)
	tunnel, operator, ike := old, old, old
	tunnel.SPI, tunnel.Mode = 1000, dataplane.ModeTunnel
	operator.SPI, operator.ReqID = 1001, 7
	ike.SPI, ike.Src = 1002, netip.MustParseAddr("fe80::7").AsSlice()

	kernel, shared := newKernelStates()
	oldKey := kernel.hold(old)
	others := []sharedStateKey{kernel.hold(tunnel), kernel.hold(operator), kernel.hold(ike)}
	inst, asked := ipsecLinks(shared, links)
	inst.setConfig([]interfaceConfig{ipsecOn("eth0", 256, hexKey(32))})
	if err := inst.secure(testIfIndex, "eth0"); err != nil {
		t.Fatalf("secure: %v", err)
	}
	if asked["eth0"].ReqID != old.ReqID {
		t.Fatalf("the socket requires reqid %#x and the old SA has %#x, so this test proves nothing", asked["eth0"].ReqID, old.ReqID)
	}
	if _, ok := kernel.held[oldKey]; ok {
		t.Error("the SA of the killed Ze stays, and its packets meet the requirement of the socket")
	}
	for _, key := range others {
		if _, ok := kernel.held[key]; !ok {
			t.Errorf("the SA with SPI %d is gone, and OSPF did not install it", key.spi)
		}
	}

	stuck, _ := newKernelStates()
	stuck.hold(old)
	inst, _ = ipsecLinks(newSharedIPsecDataplane(func() (ipsecDataplane, error) { return stuckStates{stuck}, nil }), links)
	inst.setConfig([]interfaceConfig{ipsecOn("eth0", 256, hexKey(32))})
	if err := inst.secure(testIfIndex, "eth0"); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("secure = %v while the old SA stays, want the kernel's refusal", err)
	}
	if len(stuck.held) != 1 {
		t.Errorf("the kernel holds %d SAs, want the old one alone", len(stuck.held))
	}
}

// listedPolicy is what the kernel lists for a policy.
func listedPolicy(p dataplane.SPParams) dataplane.PolicyInfo {
	return dataplane.PolicyInfo{
		Src: p.Src, Dst: p.Dst, Dir: p.Dir, UpperProto: p.UpperProto, IfIndex: p.IfIndex,
		IfID: p.IfID, Action: p.Action, Mode: p.Mode, ReqID: p.ReqID,
	}
}

func (k *kernelStates) ListPolicies() ([]dataplane.PolicyInfo, error) {
	return slices.Clone(k.policies), nil
}

// InstallPolicy replaces the policy with the same selector.
func (k *kernelStates) InstallPolicy(p dataplane.SPParams) error {
	k.policies = append(k.policiesWithout(p), listedPolicy(p))
	return k.fakeDP.InstallPolicy(p)
}

func (k *kernelStates) RemovePolicyParams(p dataplane.SPParams) error {
	if err := k.fakeDP.RemovePolicyParams(p); err != nil {
		return err
	}
	kept := k.policiesWithout(p)
	if len(kept) == len(k.policies) {
		return syscall.ENOENT
	}
	k.policies = kept
	return nil
}

// policiesWithout answers the policies whose selector is not that of p. The template plays
// no part, and neither does a policy on a socket.
func (k *kernelStates) policiesWithout(p dataplane.SPParams) []dataplane.PolicyInfo {
	var kept []dataplane.PolicyInfo
	for i := range k.policies {
		held := &k.policies[i]
		selector := dataplane.SPParams{
			Src: held.Src, Dst: held.Dst, Dir: held.Dir, UpperProto: held.UpperProto, IfIndex: held.IfIndex, IfID: held.IfID,
		}
		if held.PerSocket || !dataplane.PolicySelectorsEqual(selector, p) {
			kept = append(kept, *held)
		}
	}
	return kept
}

// policiesOn counts the policies of one interface index.
func (k *kernelStates) policiesOn(ifindex int) int {
	count := 0
	for i := range k.policies {
		if k.policies[i].IfIndex == ifindex {
			count++
		}
	}
	return count
}

// useXFRMProbe makes the kernel answer whether it has XFRM.
func useXFRMProbe(t *testing.T, present bool) {
	t.Helper()
	saved := xfrmProbe
	xfrmProbe = func() bool { return present }
	t.Cleanup(func() { xfrmProbe = saved })
}

// TestIPsecRemovesThePoliciesOfAKilledZe opens an interface whose ipsec block the operator
// removed after Ze was killed. No other interface has a block. The kernel also holds
// policies that each differ from OSPF's in one thing.
//
// VALIDATES: the open removes the three old policies and asks for the delete of no other.
// PREVENTS: an interface on which the kernel drops all plain OSPFv3 for good, and the loss
// of a policy of IKE, of a socket or of another program.
func TestIPsecRemovesThePoliciesOfAKilledZe(t *testing.T) {
	useXFRMProbe(t, true)
	block := *espIface(256).IPsec
	kernel, shared := newKernelStates()
	others := []struct {
		name   string
		change func(*dataplane.PolicyInfo)
	}{
		{"another reqid", func(p *dataplane.PolicyInfo) { p.ReqID = 7 }},
		{"a reqid below the range", func(p *dataplane.PolicyInfo) { p.ReqID = ipsecReqIDBase - 1 }},
		{"a reqid above the range", func(p *dataplane.PolicyInfo) { p.ReqID = ipsecReqIDMax + 1 }},
		{"tunnel mode", func(p *dataplane.PolicyInfo) { p.Mode = dataplane.ModeTunnel }},
		{"every interface", func(p *dataplane.PolicyInfo) { p.IfIndex = 0 }},
		{"an XFRM interface", func(p *dataplane.PolicyInfo) { p.IfID = 9 }},
		{"another protocol", func(p *dataplane.PolicyInfo) { p.UpperProto = 6 }},
		{"one destination", func(p *dataplane.PolicyInfo) {
			p.Dst = &net.IPNet{IP: ipsecNeighborLinkLocal.AsSlice(), Mask: net.CIDRMask(128, 128)}
		}},
		{"a discard", func(p *dataplane.PolicyInfo) { p.Action = dataplane.SPActionDiscard }},
		{"a socket", func(p *dataplane.PolicyInfo) { p.PerSocket = true }},
	}
	for i, other := range others {
		policy := listedPolicy(buildIPsecPolicies(100+i, block)[1])
		other.change(&policy)
		kernel.policies = append(kernel.policies, policy)
	}
	want := slices.Clone(kernel.policies)
	for _, old := range buildIPsecPolicies(testIfIndex, block) {
		kernel.policies = append(kernel.policies, listedPolicy(old))
	}

	inst, _ := ipsecLinks(shared, map[string]ipsecLink{"eth0": {netip.MustParseAddr("fe80::1"), testIfIndex}})
	inst.setConfig([]interfaceConfig{{Name: "eth0"}})
	if err := inst.secure(testIfIndex, "eth0"); err != nil {
		t.Fatalf("secure: %v", err)
	}
	if got := kernel.policiesOn(testIfIndex); got != 0 {
		t.Errorf("%d policies of the killed Ze stay, and they drop the plain OSPF of eth0", got)
	}
	for i, other := range others {
		if !slices.ContainsFunc(kernel.policies, func(p dataplane.PolicyInfo) bool { return reflect.DeepEqual(p, want[i]) }) {
			t.Errorf("the policy with %s is gone, and OSPF did not install it", other.name)
		}
	}
	if got := len(kernel.removedPols); got != 3 {
		t.Errorf("Ze asked for %d deletes, want the 3 of the killed Ze", got)
	}
}

// TestIPsecKeepsThePoliciesInUse has one OSPFv3 instance with IPsec on two interfaces. The
// kernel does not delete the policies of the first when it closes, and another instance
// then opens that interface without IPsec.
//
// VALIDATES: the open removes the policies that stayed, and not those of the interface that
// still runs with IPsec.
// PREVENTS: OSPF that leaves an interface in clear, because another instance of this Ze took
// its policies for leftovers.
func TestIPsecKeepsThePoliciesInUse(t *testing.T) {
	useXFRMProbe(t, true)
	recordIssues(t)
	kernel, shared := newKernelStates()
	links := map[string]ipsecLink{"eth0": {netip.MustParseAddr("fe80::1"), 3}, "eth1": {netip.MustParseAddr("fe80::2"), 4}}
	inst, _ := ipsecLinks(shared, links)
	inst.setConfig([]interfaceConfig{ipsecOn("eth0", 256, hexKey(32)), ipsecOn("eth1", 257, hexKey(32))})
	for name, link := range links {
		if err := inst.secure(link.index, name); err != nil {
			t.Fatalf("secure %s: %v", name, err)
		}
	}
	kernel.failRemovals(nil, syscall.EPERM)
	inst.onInterfaceDown(3, "eth0")
	kernel.failRemovals(nil, nil)
	if got := kernel.policiesOn(3); got != 3 {
		t.Fatalf("%d policies of eth0 stay, want 3, so this test proves nothing", got)
	}

	other, _ := ipsecLinks(shared, links)
	if err := other.secure(3, "eth0"); err != nil {
		t.Fatalf("secure eth0 without IPsec: %v", err)
	}
	if got := kernel.policiesOn(3); got != 0 {
		t.Errorf("%d policies stay on eth0, which has no IPsec any more", got)
	}
	if got := kernel.policiesOn(4); got != 3 {
		t.Errorf("eth1 runs with IPsec and has %d policies, want 3", got)
	}
}

// TestIPsecLeftoverPolicyThatStaysIsReported opens interfaces without IPsec while the kernel
// does not delete the policies of a killed Ze.
//
// VALIDATES: the interface opens, one WARN line has the interface, the cause and the next
// step, and the next interface that opens removes the policies. A kernel without XFRM is not
// asked and nothing is reported.
// PREVENTS: a plain interface that a fault of the kernel's IPsec keeps down, and one whose
// OSPF is dropped with no word to the operator.
func TestIPsecLeftoverPolicyThatStaysIsReported(t *testing.T) {
	useXFRMProbe(t, true)
	kernel, shared := newKernelStates()
	for _, old := range buildIPsecPolicies(testIfIndex, *espIface(256).IPsec) {
		kernel.policies = append(kernel.policies, listedPolicy(old))
	}
	inst, _ := ipsecLinks(shared, nil)
	sink := warnSinkFor(inst)

	kernel.failRemovals(nil, syscall.EPERM)
	if err := inst.secure(testIfIndex, "eth0"); err != nil {
		t.Fatalf("eth0 has no ipsec block and does not open: %v", err)
	}
	lines := warnLines(sink.String())
	if len(lines) != 1 {
		t.Fatalf("%d WARN lines, want 1:\n%s", len(lines), sink.String())
	}
	for _, part := range []string{"interface=eth0", "code=" + codeOSPFv3IPsec, `fix="ze doctor"`, syscall.EPERM.Error(), "drops every OSPF packet"} {
		if !strings.Contains(lines[0], part) {
			t.Errorf("the WARN line does not have %q: %s", part, lines[0])
		}
	}

	sink.Reset()
	useXFRMProbe(t, false)
	if err := inst.secure(4, "eth1"); err != nil {
		t.Fatalf("eth1 on a kernel without XFRM: %v", err)
	}
	if sink.Len() != 0 {
		t.Errorf("a kernel without XFRM has no policy, and Ze reports one:\n%s", sink.String())
	}

	useXFRMProbe(t, true)
	kernel.failRemovals(nil, nil)
	if err := inst.secure(4, "eth1"); err != nil {
		t.Fatalf("secure eth1: %v", err)
	}
	if got := kernel.policiesOn(testIfIndex); got != 0 {
		t.Errorf("%d old policies stay after eth1 opened", got)
	}
}

// TestIPsecSurvivesAnUnreachableKernel closes an interface while the kernel's IPsec cannot
// be reached, and then gives its SPI to another interface.
//
// VALIDATES: each entry that stays is reported, the second interface opens, and nothing the
// first one left is in the kernel after that.
// PREVENTS: a panic of OSPF over a fault of the host.
func TestIPsecSurvivesAnUnreachableKernel(t *testing.T) {
	kernel, _ := newKernelStates()
	reachable := true
	shared := newSharedIPsecDataplane(func() (ipsecDataplane, error) {
		if !reachable {
			return nil, syscall.EPERM
		}
		return kernel, nil
	})
	links := map[string]ipsecLink{"eth0": {netip.MustParseAddr("fe80::1"), 3}, "eth1": {netip.MustParseAddr("fe80::2"), 4}}
	inst, asked := ipsecLinks(shared, links)
	sink := warnSinkFor(inst)
	raised := recordIssues(t)
	inst.setConfig([]interfaceConfig{ipsecOn("eth0", 256, hexKey(32)), ipsecOn("eth1", 256, hexKey(32))})
	if err := inst.secure(3, "eth0"); err != nil {
		t.Fatalf("secure eth0: %v", err)
	}
	inst.onNeighborSeen("eth0", ridOf("10.0.0.2"), ipsecNeighborLinkLocal)

	reachable = false
	inst.onNeighborLost("eth0", ridOf("10.0.0.2"))
	inst.onInterfaceDown(3, "eth0")
	reachable = true
	// The neighbor's SA, the interface's three SAs, its three PROTECT policies and its
	// three catch-all DISCARD policies.
	if got := len(warnLines(sink.String())); got != 10 {
		t.Errorf("%d WARN lines, want 10, one for each entry that stays:\n%s", got, sink.String())
	}
	if got := len(raised.withCode(codeOSPFv3IPsecEntryLeft)); got != 10 {
		t.Errorf("%d events for the entries that stay, want 10", got)
	}

	if err := inst.secure(4, "eth1"); err != nil {
		t.Fatalf("secure eth1: %v", err)
	}
	if len(kernel.held) != 3 {
		t.Errorf("the kernel holds %d SAs, want the 3 of eth1", len(kernel.held))
	}
	for key := range kernel.held {
		if got := kernel.held[key].ReqID; got != asked["eth1"].ReqID {
			t.Errorf("the SA to %s has reqid %#x, and the socket of eth1 requires %#x", key.dst, got, asked["eth1"].ReqID)
		}
	}
}

// TestIPsecSharedSAHasNoReplayWindow gives two interfaces one block with a replay window,
// and one interface that block in two address families.
//
// VALIDATES: RFC 4302 Section 2.5, the two interfaces are refused with a free SPI as the
// fix, and accepted without a window or with an SPI each. One interface is accepted.
// PREVENTS: a neighbor whose packets the kernel drops as replayed, because another link's
// neighbor sends under the same SA.
func TestIPsecSharedSAHasNoReplayWindow(t *testing.T) {
	windowed := func(name string, spi uint32, window uint64) interfaceConfig {
		ic := ipsecOn(name, spi, hexKey(32))
		ic.Enabled = true
		ic.IPsec.ReplayWindow = window
		return ic
	}
	family := func(interfaces ...interfaceConfig) v6AFConfig {
		cfg := defaultOSPFConfig()
		cfg.present = true
		cfg.Areas = []areaConfig{{}} // area 0, which every interface here is in
		cfg.Interfaces = interfaces
		if got := len(cfg.activeInterfaces()); got != len(interfaces) {
			t.Fatalf("%d of %d interfaces are active, and the check skips the others", got, len(interfaces))
		}
		return v6AFConfig{af: afIPv6Unicast, cfg: cfg}
	}
	for name, families := range map[string][]v6AFConfig{
		"no window":           {family(windowed("eth0", 256, 0), windowed("eth1", 256, 0))},
		"an SPI each":         {family(windowed("eth0", 256, 64), windowed("eth1", 257, 64))},
		"one interface twice": {family(windowed("eth0", 256, 64)), family(windowed("eth0", 256, 64))},
	} {
		if err := validateSharedIPsec(families); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	err := validateSharedIPsec([]v6AFConfig{family(windowed("eth0", 256, 64), windowed("eth1", 256, 64))})
	issue, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("two links under one SA with a replay window got %v, want an operator error", err)
	}
	if want := "OSPFv3 interfaces eth0 and eth1 both use ipsec spi 256 with esp, and their replay-window is not 0"; issue.Problem() != want {
		t.Errorf("problem = %q, want %q", issue.Problem(), want)
	}
	if want := "set ospf address-family ipv6 interfaces interface eth1 ipsec spi 257"; issue.Fix() != want {
		t.Errorf("fix = %q, want %q", issue.Fix(), want)
	}
}

// TestIPsecBlocksThatMeanTheSameAreEqual writes one block in two ways.
//
// VALIDATES: the null cipher equals no encryption-algorithm, and the case of a key plays no
// part. Another key still differs.
// PREVENTS: a refusal of two interfaces whose blocks are the same, and an adjacency that
// restarts because a key was typed again in the other case.
func TestIPsecBlocksThatMeanTheSameAreEqual(t *testing.T) {
	block := func(key, encKey, algorithm string) *ipsecInterfaceConfig {
		leaves := map[string]any{"protocol": "esp", "spi": "256", "algorithm": "sha256", "key": key}
		if algorithm != "" {
			leaves["encryption-algorithm"] = algorithm
		}
		if encKey != "" {
			leaves["encryption-key"] = encKey
		}
		return parseIPsec(leaves)
	}
	key, encKey := hexKey(32), hexKey(16)
	if !ipsecEqual(block(key, "", ""), block(strings.ToUpper(key), "", ipsecEncNull)) {
		t.Error("no cipher and the null cipher, with the key in two cases, are two different blocks")
	}
	if !ipsecEqual(block(key, encKey, ipsecEncAES128), block(key, strings.ToUpper(encKey), ipsecEncAES128)) {
		t.Error("an encryption key in two cases makes two different blocks")
	}
	if ipsecEqual(block(key, "", ""), block(hexKeyOf("7d", 32), "", "")) {
		t.Error("two keys make one block")
	}
}

// TestIPsecUnderAnotherFamilyNamesWhereItBelongs writes the only ipsec block of an interface
// under the IPv4-unicast family of OSPFv3.
//
// VALIDATES: the refusal says that the block belongs under ipv6, and its fix opens it there.
// PREVENTS: an operator who removes the block and runs the interface without IPsec.
func TestIPsecUnderAnotherFamilyNamesWhereItBelongs(t *testing.T) {
	ic := ipsecOn("eth0", 256, hexKey(32))
	extra := v6AFConfig{af: afIPv4Unicast, cfg: ospfConfig{Interfaces: []interfaceConfig{ic}}}
	for name, unicast := range map[string]*ospfConfig{
		"ipv6 is not configured": nil,
		"no block under ipv6":    {Interfaces: []interfaceConfig{{Name: "eth0"}, ipsecOn("eth1", 257, hexKey(32))}},
	} {
		t.Run(name, func(t *testing.T) {
			issue, ok := errors.AsType[*opererr.Error](refuseFamilyIPsec(&extra, unicast))
			if !ok {
				t.Fatal("the block is accepted, or refused without a fix")
			}
			if want := "edit ospf address-family ipv6 interfaces interface eth0 ipsec"; issue.Fix() != want {
				t.Errorf("fix = %q, want %q", issue.Fix(), want)
			}
			if want := "delete ospf address-family ipv4-unicast interfaces interface eth0 ipsec"; !strings.Contains(issue.Why(), want) {
				t.Errorf("the refusal does not say how to remove the block: %s", issue.Why())
			}
		})
	}
}
