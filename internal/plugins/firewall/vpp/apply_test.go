//go:build linux

package firewallvpp

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/adapter"
	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/nat_types"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type fakeOps struct {
	ifaces          map[string]interface_types.InterfaceIndex
	ifaceTags       map[interface_types.InterfaceIndex]string
	ifaceIPv4s      map[interface_types.InterfaceIndex][]netip.Addr
	existingACL     []aclDumpEntry
	ifaceLists      map[interface_types.InterfaceIndex]ifaceACLList
	calls           []string
	dumpErr         error
	aclDumpErr      error
	listFailOn      map[interface_types.InterfaceIndex]error
	bindFailAt      int
	bindAttempts    int
	addFailOn       map[string]error
	delFailOn       map[uint32]error
	bindFailOn      map[interface_types.InterfaceIndex]error
	natStaticFailOn map[string]error
	natCfg          nat44Config
	natMappings     []natStaticMapping
	nextIdx         uint32
}

func newFakeOps(ifaces map[string]interface_types.InterfaceIndex) *fakeOps {
	return &fakeOps{
		ifaces:          ifaces,
		ifaceTags:       make(map[interface_types.InterfaceIndex]string),
		ifaceIPv4s:      make(map[interface_types.InterfaceIndex][]netip.Addr),
		ifaceLists:      make(map[interface_types.InterfaceIndex]ifaceACLList),
		addFailOn:       map[string]error{},
		delFailOn:       map[uint32]error{},
		listFailOn:      map[interface_types.InterfaceIndex]error{},
		bindFailOn:      map[interface_types.InterfaceIndex]error{},
		natStaticFailOn: map[string]error{},
	}
}

func (f *fakeOps) dumpInterfaces() ([]vppInterface, error) {
	f.calls = append(f.calls, "dumpIfaces")
	if f.dumpErr != nil {
		return nil, f.dumpErr
	}
	out := make([]vppInterface, 0, len(f.ifaces))
	for _, name := range slices.Sorted(maps.Keys(f.ifaces)) {
		idx := f.ifaces[name]
		out = append(out, vppInterface{
			Index: idx,
			Name:  name,
			Tag:   f.ifaceTags[idx],
		})
	}
	return out, nil
}

func (f *fakeOps) interfaceIPv4Addrs(swIfIndex interface_types.InterfaceIndex) ([]netip.Addr, error) {
	return slices.Clone(f.ifaceIPv4s[swIfIndex]), nil
}

func (f *fakeOps) aclAddReplace(req *govppacl.ACLAddReplace) (uint32, error) {
	f.calls = append(f.calls, "addReplace:"+req.Tag)
	if err, ok := f.addFailOn[req.Tag]; ok {
		return 0, err
	}
	entry := aclDumpEntry{Index: req.ACLIndex, Tag: req.Tag, Rules: slices.Clone(req.R)}
	if req.ACLIndex != ^uint32(0) {
		for i := range f.existingACL {
			if f.existingACL[i].Index == req.ACLIndex {
				f.existingACL[i] = entry
				return req.ACLIndex, nil
			}
		}
		return 0, fmt.Errorf("replace nonexistent ACL %d", req.ACLIndex)
	}
	for _, existing := range f.existingACL {
		if existing.Index > f.nextIdx {
			f.nextIdx = existing.Index
		}
	}
	f.nextIdx++
	entry.Index = f.nextIdx
	f.existingACL = append(f.existingACL, entry)
	return entry.Index, nil
}

func (f *fakeOps) aclDel(aclIndex uint32) error {
	f.calls = append(f.calls, fmt.Sprintf("del:%d", aclIndex))
	if err := f.delFailOn[aclIndex]; err != nil {
		return err
	}
	for _, binding := range f.ifaceLists {
		if slices.Contains(binding.acls, aclIndex) {
			return fmt.Errorf("ACL %d is still bound", aclIndex)
		}
	}
	for i := range f.existingACL {
		if f.existingACL[i].Index == aclIndex {
			f.existingACL = slices.Delete(f.existingACL, i, i+1)
			return nil
		}
	}
	return fmt.Errorf("delete nonexistent ACL %d", aclIndex)
}

func (f *fakeOps) aclDump() ([]aclDumpEntry, error) {
	f.calls = append(f.calls, "aclDump")
	if f.aclDumpErr != nil {
		return nil, f.aclDumpErr
	}
	return append([]aclDumpEntry(nil), f.existingACL...), nil
}

func (f *fakeOps) aclInterfaceListDump(swIfIndex interface_types.InterfaceIndex) (ifaceACLList, error) {
	f.calls = append(f.calls, fmt.Sprintf("ifaceListDump:%d", swIfIndex))
	binding := f.ifaceLists[swIfIndex]
	binding.acls = slices.Clone(binding.acls)
	return binding, f.listFailOn[swIfIndex]
}

func (f *fakeOps) aclInterfaceSetACLList(swIfIndex interface_types.InterfaceIndex, nInput uint8, acls []uint32) error {
	f.calls = append(f.calls, fmt.Sprintf("bind:%d:nIn=%d:acls=%v", swIfIndex, nInput, acls))
	f.bindAttempts++
	if f.bindFailAt != 0 && f.bindAttempts == f.bindFailAt {
		return fmt.Errorf("scripted partial bind failure")
	}
	if err := f.bindFailOn[swIfIndex]; err != nil {
		return err
	}
	f.ifaceLists[swIfIndex] = ifaceACLList{nInput: nInput, acls: slices.Clone(acls)}
	return nil
}

func (f *fakeOps) nat44RunningConfig() (nat44Config, error) {
	return f.natCfg, nil
}

func (f *fakeOps) nat44Enable() error {
	f.calls = append(f.calls, "nat44Enable")
	f.natCfg.enabled = true
	return nil
}

func (f *fakeOps) nat44Disable() error {
	f.calls = append(f.calls, "nat44Disable")
	f.natCfg.enabled = false
	return nil
}

func (f *fakeOps) nat44SetForwarding(enable bool) error {
	f.calls = append(f.calls, fmt.Sprintf("nat44Forwarding:enable=%v", enable))
	f.natCfg.forwarding = enable
	return nil
}

func (f *fakeOps) nat44AddressDump() ([]natPoolAddr, error) {
	return nil, nil
}

func (f *fakeOps) nat44AddDelAddressRange(first, last ip_types.IP4Address, vrfID uint32, isAdd bool) error {
	f.calls = append(f.calls, fmt.Sprintf("nat44AddrRange:%v-%v:vrf=%d:add=%v", first, last, vrfID, isAdd))
	return nil
}

func (f *fakeOps) nat44InterfaceAddrDump() ([]interface_types.InterfaceIndex, error) {
	return nil, nil
}

func (f *fakeOps) nat44AddDelInterfaceAddr(swIfIndex interface_types.InterfaceIndex, isAdd bool) error {
	f.calls = append(f.calls, fmt.Sprintf("nat44IfaceAddr:%d:add=%v", swIfIndex, isAdd))
	return nil
}

func (f *fakeOps) nat44AddDelStaticMapping(m natStaticMapping) error {
	f.calls = append(f.calls, fmt.Sprintf("nat44Static:%s:add=%v", m.Tag, m.IsAdd))
	if m.IsAdd {
		if err, ok := f.natStaticFailOn[m.Tag]; ok {
			return err
		}
		f.natMappings = append(f.natMappings, m)
	}
	return nil
}

func (f *fakeOps) nat44InterfaceFeatureDump() ([]natIfaceFeature, error) {
	return nil, nil
}

func (f *fakeOps) nat44OutputInterfaceDump() ([]interface_types.InterfaceIndex, error) {
	return nil, nil
}

func (f *fakeOps) nat44AddDelOutputInterface(swIfIndex interface_types.InterfaceIndex, isAdd bool) error {
	f.calls = append(f.calls, fmt.Sprintf("nat44OutIface:%d:add=%v", swIfIndex, isAdd))
	return nil
}

func (f *fakeOps) nat44AddDelInterfaceFeature(swIfIndex interface_types.InterfaceIndex, isInside, isAdd bool) error {
	side := "outside"
	if isInside {
		side = "inside"
	}
	f.calls = append(f.calls, fmt.Sprintf("nat44IfaceFeature:%d:%s:add=%v", swIfIndex, side, isAdd))
	return nil
}

func (f *fakeOps) nat44EdAddDelVrfTable(tableVrfID uint32, isAdd bool) error {
	f.calls = append(f.calls, fmt.Sprintf("nat44VrfTable:%d:add=%v", tableVrfID, isAdd))
	return nil
}

func (f *fakeOps) nat44EdAddDelVrfRoute(tableVrfID, vrfID uint32, isAdd bool) error {
	f.calls = append(f.calls, fmt.Sprintf("nat44VrfRoute:%d->%d:add=%v", tableVrfID, vrfID, isAdd))
	return nil
}

func (f *fakeOps) nat44EdVrfTablesDump() ([]natVRFTableEntry, error) {
	return nil, nil
}

func (f *fakeOps) nat44StaticMappingDump() ([]natStaticMapping, error) {
	f.calls = append(f.calls, "nat44StaticDump")
	return nil, nil
}

func (f *fakeOps) countPrefix(prefix string) int {
	n := 0
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func newOpsBackend() *backend {
	return &backend{
		aclIndexes: make(map[string]uint32),
	}
}

func applyWithOpsLocked(b *backend, ops vppOps, desired []firewall.Table) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.applyWithOps(ops, desired)
}

func oneChainTable() []firewall.Table {
	return []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name:   "input",
			IsBase: true,
			Type:   firewall.ChainFilter,
			Hook:   firewall.HookInput,
			Policy: firewall.PolicyDrop,
			Terms: []firewall.Term{{
				Name:    "allow-ssh",
				Matches: []firewall.Match{firewall.MatchProtocol{Protocol: "tcp"}, firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 22, Hi: 22}}}},
				Actions: []firewall.Action{firewall.Accept{}},
			}},
		}},
	}}
}

func TestApplyCreatesACL(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	if err := applyWithOpsLocked(b, fake, oneChainTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if fake.countPrefix("addReplace:") != 1 {
		t.Errorf("want 1 addReplace call, got %d", fake.countPrefix("addReplace:"))
	}
	if fake.countPrefix("bind:") != 1 {
		t.Errorf("want 1 bind call, got %d", fake.countPrefix("bind:"))
	}
	if _, ok := b.aclIndexes["ze/wan/input"]; !ok {
		t.Error("aclIndexes missing ze/wan/input")
	}
}

func TestApplyUpdatesACLInPlace(t *testing.T) {
	b := newOpsBackend()
	fake1 := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	if err := applyWithOpsLocked(b, fake1, oneChainTable()); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	firstIdx := b.aclIndexes["ze/wan/input"]

	fake2 := fake1
	fake2.calls = nil
	if err := applyWithOpsLocked(b, fake2, oneChainTable()); err != nil {
		t.Fatalf("second apply: %v", err)
	}

	if fake2.countPrefix("addReplace:") != 1 {
		t.Errorf("second apply: want 1 addReplace, got %d", fake2.countPrefix("addReplace:"))
	}
	if fake2.countPrefix("del:") != 0 {
		t.Errorf("update path should not delete, got %d del calls", fake2.countPrefix("del:"))
	}
	if got := b.aclIndexes["ze/wan/input"]; got != firstIdx {
		t.Errorf("update changed index: got %d, want %d", got, firstIdx)
	}
}

func TestApplyUndoOnFailure(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	tables := []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{
			{Name: "input", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookInput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "t1", Actions: []firewall.Action{firewall.Accept{}}}}},
			{Name: "output", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookOutput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "t2", Actions: []firewall.Action{firewall.Accept{}}}}},
		},
	}}
	fake.addFailOn["ze/wan/output"] = fmt.Errorf("scripted fail")

	err := applyWithOpsLocked(b, fake, tables)
	if err == nil {
		t.Fatal("expected error")
	}
	if fake.countPrefix("del:") < 1 {
		t.Errorf("undo should delete the successfully created ACL, got %d del calls", fake.countPrefix("del:"))
	}
	if len(fake.existingACL) != 0 || len(b.aclIndexes) != 0 {
		t.Fatalf("successful undo retained owned state: %v / %v", fake.existingACL, b.aclIndexes)
	}
}

func TestApplyReconcileRemovesStaleACLs(t *testing.T) {
	b := newOpsBackend()
	fake1 := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	twoChains := []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{
			{Name: "input", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookInput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "t1", Actions: []firewall.Action{firewall.Accept{}}}}},
			{Name: "output", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookOutput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "t2", Actions: []firewall.Action{firewall.Drop{}}}}},
		},
	}}
	if err := applyWithOpsLocked(b, fake1, twoChains); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if len(b.aclIndexes) != 2 {
		t.Fatalf("want 2 ACL indexes after first apply, got %d", len(b.aclIndexes))
	}

	fake2 := fake1
	fake2.calls = nil
	if err := applyWithOpsLocked(b, fake2, oneChainTable()); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if fake2.countPrefix("del:") != 1 {
		t.Errorf("reconcile should delete 1 stale ACL, got %d del calls", fake2.countPrefix("del:"))
	}
	if len(b.aclIndexes) != 1 {
		t.Errorf("want 1 ACL index after second apply, got %d", len(b.aclIndexes))
	}
}

func TestStartupOrphanCleanup(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	fake.existingACL = []aclDumpEntry{
		{Index: 10, Tag: "ze/old/chain"},
		{Index: 11, Tag: "ze/wan/input"},
		{Index: 99, Tag: "foreign/acl"},
	}

	if err := applyWithOpsLocked(b, fake, oneChainTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	delCalls := 0
	for _, c := range fake.calls {
		if c == "del:10" {
			delCalls++
		}
		if c == "del:99" {
			t.Error("should not delete foreign ACL index 99")
		}
	}
	if delCalls != 1 {
		t.Errorf("want 1 orphan deletion (ze/old/chain), got %d", delCalls)
	}
}

func TestStartupOrphanPreservesDesired(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	fake.existingACL = []aclDumpEntry{
		{Index: 11, Tag: "ze/wan/input"},
	}

	if err := applyWithOpsLocked(b, fake, oneChainTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	for _, c := range fake.calls {
		if c == "del:11" {
			t.Error("should not delete desired ACL ze/wan/input during orphan cleanup")
		}
	}
}

func TestBindPreservesForeignACLs(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	fake.ifaceLists[5] = ifaceACLList{
		nInput: 1,
		acls:   []uint32{100, 200},
	}

	if err := applyWithOpsLocked(b, fake, oneChainTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	found := false
	for _, c := range fake.calls {
		if strings.HasPrefix(c, "bind:5:") {
			found = true
			if !strings.Contains(c, "100") || !strings.Contains(c, "200") {
				t.Errorf("bind should preserve foreign ACLs 100 and 200, got %s", c)
			}
		}
	}
	if !found {
		t.Error("no bind call for interface 5")
	}
}

func TestBindMergesInputAndOutput(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	tables := []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{
			{Name: "input", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookInput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "t1", Actions: []firewall.Action{firewall.Accept{}}}}},
			{Name: "output", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookOutput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "t2", Actions: []firewall.Action{firewall.Drop{}}}}},
		},
	}}

	if err := applyWithOpsLocked(b, fake, tables); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	found := false
	for _, c := range fake.calls {
		if strings.HasPrefix(c, "bind:5:") {
			found = true
			if !strings.Contains(c, "nIn=1") {
				t.Errorf("want nIn=1 (one input ACL), got %s", c)
			}
		}
	}
	if !found {
		t.Error("no bind call for interface 5")
	}
}

func TestBindUnbindsPreviouslyBoundInterfaces(t *testing.T) {
	b := newOpsBackend()
	fake1 := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	if err := applyWithOpsLocked(b, fake1, oneChainTable()); err != nil {
		t.Fatalf("first apply: %v", err)
	}

	fake2 := fake1
	fake2.calls = nil
	if err := applyWithOpsLocked(b, fake2, []firewall.Table{}); err != nil {
		t.Fatalf("empty apply: %v", err)
	}

	found := false
	for _, c := range fake2.calls {
		if strings.HasPrefix(c, "bind:5:") {
			found = true
			if !strings.Contains(c, "nIn=0") || !strings.Contains(c, "acls=[]") {
				t.Errorf("empty apply should clear bindings, got %s", c)
			}
		}
	}
	if !found {
		t.Error("empty apply should issue bind call to clear previously-bound interface 5")
	}
}

func TestApplyEmptyDesired(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	if err := applyWithOpsLocked(b, fake, []firewall.Table{}); err != nil {
		t.Fatalf("empty apply: %v", err)
	}
	if len(b.aclIndexes) != 0 {
		t.Errorf("want 0 ACL indexes, got %d", len(b.aclIndexes))
	}
}

// A config that drops the firewall restarts a VPP that Ze starts without the
// ACL plugin, and the flush that follows meets a VPP with no ACL messages.
//
// VALIDATES: a flush of a VPP without the ACL plugin has nothing left to do.
// PREVENTS: a commit that removes the firewall failing on the ACL dump, and the
// opposite: rules reported as applied to a VPP that cannot hold them.
func TestApplyWithoutACLPlugin(t *testing.T) {
	missing := fmt.Errorf("ACLDump: %w", &adapter.UnknownMsgError{MsgName: "acl_dump"})

	b := newOpsBackend()
	b.lastApplied = oneChainTable()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	fake.aclDumpErr = missing
	if err := applyWithOpsLocked(b, fake, nil); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if len(b.lastApplied) != 0 {
		t.Fatalf("tables after the flush=%v", b.lastApplied)
	}

	if err := applyWithOpsLocked(b, fake, oneChainTable()); !errors.Is(err, missing) {
		t.Fatalf("apply with a table=%v, want the missing plugin", err)
	}

	fake.aclDumpErr = errors.New("connection closed")
	if err := applyWithOpsLocked(b, fake, nil); !errors.Is(err, fake.aclDumpErr) {
		t.Fatalf("flush over a failed dump=%v, want the failure", err)
	}
}

func TestSplitForeignPreservesOrder(t *testing.T) {
	zeACLs := map[uint32]bool{10: true, 20: true}
	existing := ifaceACLList{
		nInput: 3,
		acls:   []uint32{5, 10, 15, 20, 25},
	}
	fIn, fOut := splitForeign(existing, zeACLs)
	wantIn := []uint32{5, 15}
	wantOut := []uint32{25}
	if !equalU32(fIn, wantIn) {
		t.Errorf("foreignInput = %v, want %v", fIn, wantIn)
	}
	if !equalU32(fOut, wantOut) {
		t.Errorf("foreignOutput = %v, want %v", fOut, wantOut)
	}
}

func TestSplitForeignEmptyExisting(t *testing.T) {
	fIn, fOut := splitForeign(ifaceACLList{}, map[uint32]bool{10: true})
	if fIn != nil || fOut != nil {
		t.Errorf("want nil/nil, got %v/%v", fIn, fOut)
	}
}

func TestSplitForeignAllZe(t *testing.T) {
	zeACLs := map[uint32]bool{1: true, 2: true}
	existing := ifaceACLList{nInput: 1, acls: []uint32{1, 2}}
	fIn, fOut := splitForeign(existing, zeACLs)
	if fIn != nil || fOut != nil {
		t.Errorf("want nil/nil when all are ze, got %v/%v", fIn, fOut)
	}
}

func TestDesiredACLTags(t *testing.T) {
	tables := []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{
			{Name: "input", IsBase: true},
			{Name: "helper", IsBase: false},
			{Name: "nat", IsBase: true, Type: firewall.ChainNAT},
		},
	}}
	tags := desiredACLTags(tables)
	if !tags["ze/wan/input"] {
		t.Error("missing ze/wan/input")
	}
	if tags["ze/wan/helper"] {
		t.Error("non-base chain should not be in desired tags")
	}
	if tags["ze/wan/nat"] {
		t.Error("NAT chain should not be in desired ACL tags")
	}
}

func TestHookIsInput(t *testing.T) {
	inputHooks := []firewall.ChainHook{firewall.HookInput, firewall.HookForward, firewall.HookPrerouting, firewall.HookIngress}
	outputHooks := []firewall.ChainHook{firewall.HookOutput, firewall.HookPostrouting, firewall.HookEgress}
	for _, h := range inputHooks {
		if !hookIsInput(h) {
			t.Errorf("%s should be input", h)
		}
	}
	for _, h := range outputHooks {
		if hookIsInput(h) {
			t.Errorf("%s should be output", h)
		}
	}
}

func TestApplyDumpInterfacesFailure(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(nil)
	fake.dumpErr = fmt.Errorf("VPP not connected")

	err := applyWithOpsLocked(b, fake, oneChainTable())
	if err == nil {
		t.Fatal("expected error when dumpInterfaces fails")
	}
	if !strings.Contains(err.Error(), "VPP not connected") {
		t.Errorf("want VPP not connected in error, got %v", err)
	}
}

func TestApplyBindFailureRetainsOwnership(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	fake.bindFailOn[5] = fmt.Errorf("bind rejected")

	err := applyWithOpsLocked(b, fake, oneChainTable())
	if err == nil {
		t.Fatal("expected error when bind fails")
	}
	if fake.countPrefix("del:") != 0 {
		t.Error("a failed binding write must not delete a possibly bound ACL")
	}
	if len(fake.existingACL) != 1 || len(b.aclIndexes) != 1 {
		t.Errorf("bind failure lost created ACL ownership: %v / %v", fake.existingACL, b.aclIndexes)
	}
}

func TestReconcileRemovalsDeleteFailurePropagates(t *testing.T) {
	b := newOpsBackend()
	fake1 := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	twoChains := []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{
			{Name: "input", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookInput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "t1", Actions: []firewall.Action{firewall.Accept{}}}}},
			{Name: "output", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookOutput, Policy: firewall.PolicyDrop,
				Terms: []firewall.Term{{Name: "t2", Actions: []firewall.Action{firewall.Drop{}}}}},
		},
	}}
	if err := applyWithOpsLocked(b, fake1, twoChains); err != nil {
		t.Fatalf("first apply: %v", err)
	}

	fake2 := fake1
	fake2.calls = nil
	for _, idx := range b.aclIndexes {
		fake2.delFailOn[idx] = fmt.Errorf("delete failed")
	}
	err := applyWithOpsLocked(b, fake2, oneChainTable())
	if err == nil || !strings.Contains(err.Error(), "delete failed") {
		t.Fatalf("reconcile delete failure must fail Apply: %v", err)
	}
}

func TestCleanupStartupOrphansDeleteFailurePropagates(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	fake.existingACL = []aclDumpEntry{
		{Index: 10, Tag: "ze/old/chain"},
	}
	fake.delFailOn[10] = fmt.Errorf("delete orphan failed")

	err := applyWithOpsLocked(b, fake, oneChainTable())
	if err == nil || !strings.Contains(err.Error(), "delete orphan failed") {
		t.Fatalf("orphan delete failure must fail Apply: %v", err)
	}
	if fake.countPrefix("del:10") < 1 {
		t.Error("should have attempted to delete orphan ACL 10")
	}
}

func TestListTablesReturnsLastApplied(t *testing.T) {
	b := newOpsBackend()
	tables, err := b.ListTables()
	if err != nil {
		t.Fatalf("ListTables on fresh backend: %v", err)
	}
	if tables != nil {
		t.Errorf("fresh backend should return nil, got %v", tables)
	}

	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	if err := applyWithOpsLocked(b, fake, oneChainTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	tables, err = b.ListTables()
	if err != nil {
		t.Fatalf("ListTables after apply: %v", err)
	}
	if len(tables) != 1 {
		t.Errorf("want 1 table, got %d", len(tables))
	}
}

// VALIDATES: the VPP backend declares that ListTables is its own record, and names the command that lists what VPP holds.
// PREVENTS: show system drift answering clean for ACLs that VPP lost.
func TestVPPBackendDeclaresNoReadback(t *testing.T) {
	var b firewall.Backend = newOpsBackend()
	recordOnly, ok := b.(firewall.RecordOnlyBackend)
	if !ok {
		t.Fatal("the VPP backend lists its own record and does not declare it")
	}
	reason := recordOnly.ReadbackUnavailable()
	for _, want := range []string{
		"does not read the firewall back from VPP",
		"vppctl -s /run/ze-vpp/cli.sock show acl-plugin acl",
	} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason %q does not contain %q", reason, want)
		}
	}
}

func TestGetCountersReturnsNil(t *testing.T) {
	b := newOpsBackend()
	counters, err := b.GetCounters("wan")
	if err != nil {
		t.Fatalf("GetCounters: %v", err)
	}
	if counters != nil {
		t.Errorf("want nil counters, got %v", counters)
	}
}

func TestApplyUpdateUsesReplaceIndex(t *testing.T) {
	b := newOpsBackend()
	fake1 := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
	if err := applyWithOpsLocked(b, fake1, oneChainTable()); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if len(b.aclIndexes) != 1 {
		t.Fatalf("want 1 ACL index, got %d", len(b.aclIndexes))
	}

	fake2 := fake1
	fake2.calls = nil
	if err := applyWithOpsLocked(b, fake2, oneChainTable()); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if fake2.countPrefix("addReplace:") != 1 {
		t.Errorf("update should call addReplace once, got %d", fake2.countPrefix("addReplace:"))
	}
	if fake2.countPrefix("del:") != 0 {
		t.Errorf("update should not delete, got %d del calls", fake2.countPrefix("del:"))
	}
}

func natMasqueradeTable() []firewall.Table {
	return []firewall.Table{{
		Name:   "nat",
		Family: firewall.FamilyIP,
		Chains: []firewall.Chain{{
			Name:   "postrouting",
			IsBase: true,
			Type:   firewall.ChainNAT,
			Hook:   firewall.HookPostrouting,
			Policy: firewall.PolicyAccept,
			Terms: []firewall.Term{{
				Name:    "masq",
				Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth0"}},
				Actions: []firewall.Action{firewall.Masquerade{}},
			}},
		}},
	}}
}

func natDNATTable() []firewall.Table {
	return []firewall.Table{{
		Name:   "nat",
		Family: firewall.FamilyIP,
		Chains: []firewall.Chain{
			{
				Name:   "postrouting",
				IsBase: true,
				Type:   firewall.ChainNAT,
				Hook:   firewall.HookPostrouting,
				Policy: firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name:    "masq",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth0"}},
					Actions: []firewall.Action{firewall.Masquerade{}},
				}},
			},
			{
				Name:   "prerouting",
				IsBase: true,
				Type:   firewall.ChainNAT,
				Hook:   firewall.HookPrerouting,
				Policy: firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name: "forward-web",
					Matches: []firewall.Match{
						firewall.MatchInputInterface{Name: "eth0"},
						firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}},
						firewall.MatchProtocol{Protocol: "tcp"},
						firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}},
					},
					Actions: []firewall.Action{firewall.DNAT{
						Address: netip.MustParseAddr("10.0.0.1"),
						Port:    8080,
					}},
				}},
			},
		},
	}}
}

func TestApplyNATMasquerade(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	if err := applyWithOpsLocked(b, fake, natMasqueradeTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if fake.countPrefix("nat44Enable") != 1 {
		t.Errorf("want 1 nat44Enable, got %d", fake.countPrefix("nat44Enable"))
	}
	if fake.countPrefix("nat44Forwarding:enable=true") != 1 {
		t.Errorf("want 1 nat44Forwarding, got %d", fake.countPrefix("nat44Forwarding:enable=true"))
	}
	if fake.countPrefix("nat44IfaceAddr:5:add=true") != 1 {
		t.Errorf("want 1 interface-bound pool entry, got %d", fake.countPrefix("nat44IfaceAddr:5:add=true"))
	}
	if fake.countPrefix("nat44OutIface:5:add=true") != 1 {
		t.Errorf("want 1 output interface call, got %d", fake.countPrefix("nat44OutIface:5:add=true"))
	}
	if fake.countPrefix("nat44Static:ze-nat/outside:add=true") != 1 {
		t.Errorf("want 1 outside ownership record, got %d", fake.countPrefix("nat44Static:ze-nat/outside:add=true"))
	}
}

func TestApplyNATDNAT(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	if err := applyWithOpsLocked(b, fake, natDNATTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if fake.countPrefix("nat44Enable") != 1 {
		t.Errorf("want 1 nat44Enable, got %d", fake.countPrefix("nat44Enable"))
	}
	if fake.countPrefix("nat44Static:ze/nat/prerouting/forward-web:add=true") != 1 {
		t.Errorf("want 1 DNAT static mapping, got %d", fake.countPrefix("nat44Static:ze/nat/prerouting/forward-web:add=true"))
	}
	var got natStaticMapping
	for _, m := range fake.natMappings {
		if m.Tag == "ze/nat/prerouting/forward-web" {
			got = m
		}
	}
	if got.ExternalAddr != addrToIP4(netip.MustParseAddr("203.0.113.10")) ||
		got.ExternalPort != 80 ||
		got.LocalAddr != addrToIP4(netip.MustParseAddr("10.0.0.1")) ||
		got.LocalPort != 8080 ||
		got.Protocol != 6 ||
		got.Flags != nat_types.NAT_IS_OUT2IN_ONLY {
		t.Errorf("unexpected DNAT mapping: %+v", got)
	}
}

func TestApplyNATSNAT(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	tables := []firewall.Table{{
		Name:   "nat",
		Family: firewall.FamilyIP,
		Chains: []firewall.Chain{{
			Name: "postrouting", IsBase: true, Type: firewall.ChainNAT,
			Hook: firewall.HookPostrouting, Policy: firewall.PolicyAccept,
			Terms: []firewall.Term{{
				Name:    "snat-pool",
				Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth0"}},
				Actions: []firewall.Action{firewall.SNAT{
					Address:    netip.MustParseAddr("1.2.3.4"),
					AddressEnd: netip.MustParseAddr("1.2.3.6"),
				}},
			}},
		}},
	}}

	if err := applyWithOpsLocked(b, fake, tables); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if fake.countPrefix("nat44AddrRange:") != 1 {
		t.Errorf("want 1 address range call, got %d", fake.countPrefix("nat44AddrRange:"))
	}
	if fake.countPrefix("nat44OutIface:5:add=true") != 1 {
		t.Errorf("want 1 output interface call, got %d", fake.countPrefix("nat44OutIface:5:add=true"))
	}
	if fake.countPrefix("nat44IfaceFeature:") != 0 {
		t.Errorf("SNAT must use output feature only, got %d inside/outside feature calls", fake.countPrefix("nat44IfaceFeature:"))
	}
	if fake.countPrefix("nat44Static:ze-nat/outside:add=true") != 1 {
		t.Errorf("want 1 outside ownership record, got %d", fake.countPrefix("nat44Static:ze-nat/outside:add=true"))
	}
	if fake.countPrefix("nat44Static:ze-nat/pool:add=true") != 1 {
		t.Errorf("want 1 pool ownership record, got %d", fake.countPrefix("nat44Static:ze-nat/pool:add=true"))
	}
}

func TestApplyNoNATSkipsEnable(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	if err := applyWithOpsLocked(b, fake, oneChainTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if fake.countPrefix("nat44Enable") != 0 {
		t.Error("filter-only table should not call nat44Enable")
	}
}

func TestApplyNATDNATUndoOnPartialFailure(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	fake.natStaticFailOn["ze/nat/prerouting/forward-https"] = fmt.Errorf("scripted DNAT fail")

	tables := []firewall.Table{{
		Name:   "nat",
		Family: firewall.FamilyIP,
		Chains: []firewall.Chain{
			{
				Name:   "postrouting",
				IsBase: true,
				Type:   firewall.ChainNAT,
				Hook:   firewall.HookPostrouting,
				Policy: firewall.PolicyAccept,
				Terms: []firewall.Term{{
					Name:    "masq",
					Matches: []firewall.Match{firewall.MatchOutputInterface{Name: "eth0"}},
					Actions: []firewall.Action{firewall.Masquerade{}},
				}},
			},
			{
				Name:   "prerouting",
				IsBase: true,
				Type:   firewall.ChainNAT,
				Hook:   firewall.HookPrerouting,
				Policy: firewall.PolicyAccept,
				Terms: []firewall.Term{
					{
						Name: "forward-http",
						Matches: []firewall.Match{
							firewall.MatchInputInterface{Name: "eth0"},
							firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}},
							firewall.MatchProtocol{Protocol: "tcp"},
							firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 80, Hi: 80}}},
						},
						Actions: []firewall.Action{firewall.DNAT{
							Address: netip.MustParseAddr("10.0.0.1"),
							Port:    8080,
						}},
					},
					{
						Name: "forward-https",
						Matches: []firewall.Match{
							firewall.MatchInputInterface{Name: "eth0"},
							firewall.MatchDestinationAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("203.0.113.10/32")}},
							firewall.MatchProtocol{Protocol: "tcp"},
							firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 443, Hi: 443}}},
						},
						Actions: []firewall.Action{firewall.DNAT{
							Address: netip.MustParseAddr("10.0.0.1"),
							Port:    8443,
						}},
					},
				},
			},
		},
	}}

	err := applyWithOpsLocked(b, fake, tables)
	if err == nil {
		t.Fatal("expected error from second DNAT")
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		t.Fatalf("complete NAT undo must not report running config lost: %v", err)
	}

	undoCalls := 0
	for _, c := range fake.calls {
		if c == "nat44Static:ze/nat/prerouting/forward-http:add=false" {
			undoCalls++
		}
	}
	if undoCalls != 1 {
		t.Errorf("want 1 undo call for the first DNAT, got %d (calls: %v)", undoCalls, fake.calls)
	}
}

func TestApplySetMark(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	tables := []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyInet,
		Chains: []firewall.Chain{{
			Name: "input", IsBase: true, Type: firewall.ChainFilter,
			Hook: firewall.HookInput, Policy: firewall.PolicyDrop,
			Terms: []firewall.Term{{
				Name:    "mark-voip",
				Matches: []firewall.Match{firewall.MatchProtocol{Protocol: "udp"}},
				Actions: []firewall.Action{firewall.SetMark{Value: 0x10}, firewall.Accept{}},
			}},
		}},
	}}

	err := applyWithOpsLocked(b, fake, tables)
	if err == nil {
		t.Fatal("Apply accepted a mark-set, and VPP has no packet mark")
	}
	if want := `term "mark-voip": mark-set is not supported by backend vpp`; !strings.Contains(err.Error(), want) {
		t.Errorf("Apply = %v, want %q", err, want)
	}

	for _, call := range []string{"classifyTable:", "classifySession:", "policerAddDel:", "policerClassify:"} {
		if got := fake.countPrefix(call); got != 0 {
			t.Errorf("a refused mark-set made %d %s call(s)", got, call)
		}
	}
}

func TestApplyLimit(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	tables := []firewall.Table{{
		Name:   "wan",
		Family: firewall.FamilyIP,
		Chains: []firewall.Chain{{
			Name: "input", IsBase: true, Type: firewall.ChainFilter,
			Hook: firewall.HookInput, Policy: firewall.PolicyDrop,
			Terms: []firewall.Term{{
				Name:    "rate-limit-ssh",
				Matches: []firewall.Match{firewall.MatchProtocol{Protocol: "tcp"}, firewall.MatchDestinationPort{Ranges: []firewall.PortRange{{Lo: 22, Hi: 22}}}},
				Actions: []firewall.Action{firewall.Limit{Rate: 1000, Unit: "second", Dimension: firewall.RateDimensionBytes}, firewall.Accept{}},
			}},
		}},
	}}

	if err := applyWithOpsLocked(b, fake, tables); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if fake.countPrefix("classifyTable:") != 7 {
		t.Errorf("want 7 classify tables, got %d", fake.countPrefix("classifyTable:"))
	}
	if fake.countPrefix("policerAddDel:") != 2 {
		t.Errorf("want 2 policer adds, got %d", fake.countPrefix("policerAddDel:"))
	}
	if fake.countPrefix("policerClassify:") != 1 {
		t.Errorf("want 1 policer classify bind, got %d", fake.countPrefix("policerClassify:"))
	}
}

func TestApplyNoClassifyForPlainACL(t *testing.T) {
	b := newOpsBackend()
	fake := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})

	if err := applyWithOpsLocked(b, fake, oneChainTable()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if fake.countPrefix("classifyTable:") != 0 {
		t.Error("plain ACL should not create classify tables")
	}
}

func equalU32(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
