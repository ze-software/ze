// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- per-interface proto-89 PolicyRoleOSPFCatchAll DISCARD beneath PROTECT
// Related: ipsec_install.go -- buildIPsecCatchAll, installLocked, uninstallLocked
// Related: ipsec_shared.go -- sharedIPsecDataplane, sharedPolicyKey, ospfIPsecPolicy, removeLeftoverPoliciesLocked
//
// VALIDATES: RFC 4301 Section 4.4.1 on OSPFv3 RFC 4552 manual-keyed IPsec: every protected
// interface places its nominal final DISCARD entry (PolicyRoleOSPFCatchAll,
// PriorityUnmatched, proto 89, IfIndex) beneath its PROTECT policies before SAs and
// PROTECT are installed, keeps the interface down without PROTECT or SAs if installing
// that catch-all fails, removes it last on teardown, refcounts PROTECT and catch-all
// independently across OSPFv3 instances, and sweeps orphaned template-free DISCARD
// leftovers across restarts.
// PREVENTS: an OSPFv3 manual-key SPD without a final DISCARD entry, an interface opening
// with PROTECT/SAs after catch-all failure, multi-instance refcount aliasing between
// PROTECT and DISCARD, and orphaned DISCARD policies surviving restart without IPsec.
package ospf

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

type ospfCatchAllStep struct {
	kind string
	role dataplane.PolicyRole
	dir  dataplane.SADir
}

// orderedCatchAllDP records every dataplane operation in order and can refuse a chosen
// catch-all direction on InstallPolicy.
type orderedCatchAllDP struct {
	steps         []ospfCatchAllStep
	installedPols []dataplane.SPParams
	installedSAs  []dataplane.SAParams
	removedPols   []dataplane.SPParams
	removedSAs    []netip.Addr
	failCatchAll  dataplane.SADir
}

func (d *orderedCatchAllDP) ListSAs(uint32) ([]dataplane.SAInfo, error) {
	return nil, dataplane.ErrNotSupported
}

func (d *orderedCatchAllDP) ListPolicies() ([]dataplane.PolicyInfo, error) {
	return nil, dataplane.ErrNotSupported
}

func (d *orderedCatchAllDP) InstallSA(p dataplane.SAParams) error {
	d.steps = append(d.steps, ospfCatchAllStep{kind: "sa+", dir: p.Dir})
	d.installedSAs = append(d.installedSAs, p)
	return nil
}

func (d *orderedCatchAllDP) RemoveSA(_ uint32, dst net.IP, _ uint8) error {
	addr, ok := netip.AddrFromSlice(dst)
	if !ok {
		panic("BUG: orderedCatchAllDP.RemoveSA: dst is not an IP address")
	}
	d.steps = append(d.steps, ospfCatchAllStep{kind: "sa-"})
	d.removedSAs = append(d.removedSAs, addr.Unmap())
	return nil
}

func (d *orderedCatchAllDP) InstallPolicy(p dataplane.SPParams) error {
	if p.Role == dataplane.PolicyRoleOSPFCatchAll && d.failCatchAll != 0 && p.Dir == d.failCatchAll {
		return syscall.EPERM
	}
	d.steps = append(d.steps, ospfCatchAllStep{kind: "pol+", role: p.Role, dir: p.Dir})
	d.installedPols = append(d.installedPols, p)
	return nil
}

func (d *orderedCatchAllDP) RemovePolicyParams(p dataplane.SPParams) error {
	d.steps = append(d.steps, ospfCatchAllStep{kind: "pol-", role: p.Role, dir: p.Dir})
	d.removedPols = append(d.removedPols, p)
	return nil
}

// TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast checks the exact ordering and
// selector attributes of the OSPFv3 manual-key per-interface final DISCARD entry.
//
// RFC requirement: RFC4301-4.4.1-3 positive -- OSPFv3 manual-key installer places
// PolicyRoleOSPFCatchAll DISCARD (PriorityUnmatched, proto 89, IfIndex) before
// SAs/PROTECT and removes it last.
func TestRFC4301OSPFv3FinalSPDEntryInstalledFirstRemovedLast(t *testing.T) {
	dp := &orderedCatchAllDP{}
	inst := newIPsecInstaller(nil, nil)
	inst.dpSource = func() (ipsecDataplane, error) { return dp, nil }
	inst.setTransportSource(func(string) (netip.Addr, int, bool) {
		return netip.MustParseAddr("fe80::1"), testIfIndex, true
	})
	inst.setSocketProtector(func(string, dataplane.SocketIPsec) error {
		dp.steps = append(dp.steps, ospfCatchAllStep{kind: "socket"})
		return nil
	})
	inst.setConfig([]interfaceConfig{espIface(256)})
	if err := inst.secure(testIfIndex, "eth1"); err != nil {
		t.Fatalf("secure: %v", err)
	}

	wantInstall := []ospfCatchAllStep{
		{kind: "socket"},
		{kind: "pol+", role: dataplane.PolicyRoleOSPFCatchAll, dir: dataplane.SADirOut},
		{kind: "pol+", role: dataplane.PolicyRoleOSPFCatchAll, dir: dataplane.SADirIn},
		{kind: "pol+", role: dataplane.PolicyRoleOSPFCatchAll, dir: dataplane.SADirFwd},
		{kind: "sa+", dir: ipsecSharedDir},
		{kind: "sa+", dir: ipsecSharedDir},
		{kind: "sa+", dir: dataplane.SADirIn},
		{kind: "pol+", role: dataplane.PolicyRoleOSPF, dir: dataplane.SADirOut},
		{kind: "pol+", role: dataplane.PolicyRoleOSPF, dir: dataplane.SADirIn},
		{kind: "pol+", role: dataplane.PolicyRoleOSPF, dir: dataplane.SADirFwd},
	}
	if !slices.Equal(dp.steps, wantInstall) {
		t.Fatalf("install order = %+v, want %+v", dp.steps, wantInstall)
	}
	for i := range 3 {
		ca := dp.installedPols[i]
		if ca.Action != dataplane.SPActionDiscard {
			t.Errorf("catch-all[%d] action = %v, want discard", i, ca.Action)
		}
		if ca.Priority != dataplane.PriorityUnmatched {
			t.Errorf("catch-all[%d] priority = %d, want PriorityUnmatched (%d)", i, ca.Priority, int(dataplane.PriorityUnmatched))
		}
		if ca.UpperProto != ospfv3transport.Protocol {
			t.Errorf("catch-all[%d] upper proto = %d, want %d", i, ca.UpperProto, ospfv3transport.Protocol)
		}
		if ca.IfIndex != testIfIndex || ca.IfID != 0 {
			t.Errorf("catch-all[%d] ifindex/if_id = (%d, %d), want (%d, 0)", i, ca.IfIndex, ca.IfID, testIfIndex)
		}
		assertWildcardV6(t, "catch-all src", ca.Src)
		assertWildcardV6(t, "catch-all dst", ca.Dst)
	}

	dp.steps = nil
	inst.onInterfaceDown(testIfIndex, "eth1")
	wantRemove := []ospfCatchAllStep{
		{kind: "pol-", role: dataplane.PolicyRoleOSPF, dir: dataplane.SADirOut},
		{kind: "pol-", role: dataplane.PolicyRoleOSPF, dir: dataplane.SADirIn},
		{kind: "pol-", role: dataplane.PolicyRoleOSPF, dir: dataplane.SADirFwd},
		{kind: "sa-"},
		{kind: "sa-"},
		{kind: "sa-"},
		{kind: "pol-", role: dataplane.PolicyRoleOSPFCatchAll, dir: dataplane.SADirOut},
		{kind: "pol-", role: dataplane.PolicyRoleOSPFCatchAll, dir: dataplane.SADirIn},
		{kind: "pol-", role: dataplane.PolicyRoleOSPFCatchAll, dir: dataplane.SADirFwd},
	}
	if !slices.Equal(dp.steps, wantRemove) {
		t.Fatalf("removal order = %+v, want %+v", dp.steps, wantRemove)
	}
}

// TestRFC4301OSPFv3FinalSPDEntryRefusesFailedCatchAll checks rollback and refusal when
// installing any PolicyRoleOSPFCatchAll DISCARD policy fails.
//
// RFC requirement: RFC4301-4.4.1-3 negative -- if installing PolicyRoleOSPFCatchAll
// fails, installLocked keeps the interface down without leaving PROTECT or SAs installed.
func TestRFC4301OSPFv3FinalSPDEntryRefusesFailedCatchAll(t *testing.T) {
	dp := &orderedCatchAllDP{failCatchAll: dataplane.SADirIn}
	inst := newIPsecInstaller(nil, nil)
	inst.dpSource = func() (ipsecDataplane, error) { return dp, nil }
	inst.setTransportSource(func(string) (netip.Addr, int, bool) {
		return netip.MustParseAddr("fe80::1"), testIfIndex, true
	})
	inst.setConfig([]interfaceConfig{espIface(256)})

	err := inst.secure(testIfIndex, "eth1")
	if !errors.Is(err, syscall.EPERM) {
		t.Fatalf("secure error = %v, want EPERM when catch-all install fails", err)
	}
	if _, ok := inst.status("eth1"); ok {
		t.Error("status reports eth1 protected despite catch-all install failure")
	}
	if len(dp.installedSAs) != 0 {
		t.Errorf("installed %d SAs after catch-all failure, want 0", len(dp.installedSAs))
	}
	for _, pol := range dp.installedPols {
		if pol.Role == dataplane.PolicyRoleOSPF {
			t.Errorf("PROTECT policy %+v was installed after catch-all failure", pol)
		}
	}
	if len(dp.installedPols) != 1 || len(dp.removedPols) != 1 {
		t.Fatalf("installed=%d removed=%d catch-alls on SADirIn failure, want 1 installed and 1 rolled back",
			len(dp.installedPols), len(dp.removedPols))
	}
	if dp.removedPols[0].Role != dataplane.PolicyRoleOSPFCatchAll || dp.removedPols[0].Dir != dataplane.SADirOut {
		t.Errorf("rolled back %+v, want PolicyRoleOSPFCatchAll SADirOut", dp.removedPols[0])
	}
}

// TestOSPFv3SharedDataplaneRefcountsCatchAllAndSweepsLeftovers checks that
// sharedIPsecDataplane refcounts PolicyRoleOSPF and PolicyRoleOSPFCatchAll
// independently across two instances on one interface and sweeps orphaned template-free
// DISCARD entries across restarts without touching unrelated or active policies.
func TestOSPFv3SharedDataplaneRefcountsCatchAllAndSweepsLeftovers(t *testing.T) {
	useXFRMProbe(t, true)
	kernel, shared := newKernelStates()
	links := map[string]ipsecLink{"eth0": {netip.MustParseAddr("fe80::1"), 3}}
	inst1, _ := ipsecLinks(shared, links)
	inst2, _ := ipsecLinks(shared, links)
	cfg := []interfaceConfig{ipsecOn("eth0", 256, hexKey(32))}
	inst1.setConfig(cfg)
	inst2.setConfig(cfg)

	if err := inst1.secure(3, "eth0"); err != nil {
		t.Fatalf("inst1 secure: %v", err)
	}
	firstPols := len(kernel.pols)
	if firstPols != 6 {
		t.Fatalf("first instance InstallPolicy count = %d, want 6 (3 catch-all + 3 protect)", firstPols)
	}
	if err := inst2.secure(3, "eth0"); err != nil {
		t.Fatalf("inst2 secure: %v", err)
	}
	if len(kernel.pols) != firstPols {
		t.Fatalf("second instance sent %d extra InstallPolicy calls, want 0 (refcounted)", len(kernel.pols)-firstPols)
	}
	inst1.onInterfaceDown(3, "eth0")
	if len(kernel.removedPols) != 0 {
		t.Fatalf("inst1 down removed %d policies while inst2 active, want 0", len(kernel.removedPols))
	}
	inst2.onInterfaceDown(3, "eth0")
	if len(kernel.removedPols) != 6 {
		t.Fatalf("inst2 down removed %d policies, want 6 (3 protect then 3 catch-all)", len(kernel.removedPols))
	}
	if len(kernel.held) != 0 || kernel.policiesOn(3) != 0 {
		t.Fatalf("after both instances down: SAs=%d policiesOn(3)=%d, want 0 and 0", len(kernel.held), kernel.policiesOn(3))
	}

	// Simulate restart with orphaned template-free PolicyRoleOSPFCatchAll DISCARD
	// policies left in the kernel (ReqID=0, Mode=0, Role=PolicyRoleUnspecified) plus
	// unrelated policies that MUST survive the sweep.
	restartKernel, restartShared := newKernelStates()
	for _, ca := range buildIPsecCatchAll(3) {
		listed := listedPolicy(ca)
		listed.Priority = dataplane.PriorityUnmatched
		listed.Role = dataplane.PolicyRoleUnspecified
		restartKernel.policies = append(restartKernel.policies, listed)
	}
	controls := []dataplane.PolicyInfo{
		{
			Src: ospfWildcardNet(), Dst: ospfWildcardNet(), Dir: dataplane.SADirIn,
			UpperProto: 0, IfIndex: 0, Action: dataplane.SPActionDiscard, Priority: dataplane.PriorityUnmatched,
		},
		{
			Src: ospfWildcardNet(), Dst: ospfWildcardNet(), Dir: dataplane.SADirIn,
			UpperProto: ospfv3transport.Protocol, IfIndex: 5, IfID: 9, Action: dataplane.SPActionDiscard, Priority: dataplane.PriorityUnmatched,
		},
		{
			Src: &net.IPNet{IP: net.ParseIP("2001:db8:1::"), Mask: net.CIDRMask(48, 128)},
			Dst: ospfWildcardNet(), Dir: dataplane.SADirOut,
			UpperProto: ospfv3transport.Protocol, IfIndex: 3, Action: dataplane.SPActionDiscard, Priority: 100,
		},
	}
	restartKernel.policies = append(restartKernel.policies, controls...)

	activeLinks := map[string]ipsecLink{
		"eth0": {netip.MustParseAddr("fe80::1"), 3},
		"eth1": {netip.MustParseAddr("fe80::2"), 4},
	}
	activeInst, _ := ipsecLinks(restartShared, activeLinks)
	activeInst.setConfig([]interfaceConfig{ipsecOn("eth1", 257, hexKey(32))})
	if err := activeInst.secure(4, "eth1"); err != nil {
		t.Fatalf("eth1 secure before sweep: %v", err)
	}
	// Seed orphaned template-free PolicyRoleOSPFCatchAll DISCARD policies on ifindex 3
	// after resetting swept via an unreachable removal so the next open sweeps ifindex 3
	// while retaining eth1's active PROTECT and PolicyRoleOSPFCatchAll entries on ifindex 4.
	restartKernel.failRemovals(nil, syscall.EPERM)
	if err := restartShared.RemovePolicyParams(buildIPsecCatchAll(3)[0]); err == nil {
		t.Fatal("expected EPERM on simulated failed removal")
	}
	restartKernel.failRemovals(nil, nil)

	activeInst.setConfig([]interfaceConfig{{Name: "eth0"}, ipsecOn("eth1", 257, hexKey(32))})
	if err := activeInst.secure(3, "eth0"); err != nil {
		t.Fatalf("sweep secure: %v", err)
	}
	if got := restartKernel.policiesOn(3); got != 1 {
		t.Fatalf("ifindex 3 has %d policies after sweep, want only the operator priority-100 discard", got)
	}
	if got := restartKernel.policiesOn(4); got != 3 {
		t.Fatalf("active ifindex 4 has %d policies after sweep, want 3 retained", got)
	}
	for idx, want := range controls {
		if !slices.ContainsFunc(restartKernel.policies, func(p dataplane.PolicyInfo) bool {
			return p.Dir == want.Dir && p.UpperProto == want.UpperProto && p.IfIndex == want.IfIndex &&
				p.IfID == want.IfID && p.Priority == want.Priority && p.Action == want.Action
		}) {
			t.Errorf("control policy %d (%+v) was wrongly removed", idx, want)
		}
	}
}
