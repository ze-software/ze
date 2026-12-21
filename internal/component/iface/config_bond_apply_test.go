// Design: docs/features/interfaces.md -- Bond apply, reload, member move, and selector exclusion tests
// Related: config_bond_apply.go -- releaseRemovedAggregatorMembers, applyBondReload, enslaveBondMembers, classifyBondReload
// Related: config_apply.go -- applyConfigPass, devicesWithMAC, aggregatingDevices

package iface

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// bondRecordingBackend wraps *fakeBackend to capture exact call order and
// simulate Linux master/bond semantics (EBUSY on double-enslave, stolen MAC,
// admin-down on BondAddMember) without modifying config_test.go.
type bondRecordingBackend struct {
	*fakeBackend
	ops        []string
	bondInfos  map[string]*BondInfo
	rejectBusy bool
}

func newBondRecordingBackend() *bondRecordingBackend {
	return &bondRecordingBackend{
		fakeBackend: &fakeBackend{},
		bondInfos:   make(map[string]*BondInfo),
	}
}

func (b *bondRecordingBackend) ListInterfaces() ([]InterfaceInfo, error) {
	infos, err := b.fakeBackend.ListInterfaces()
	if err != nil {
		return nil, err
	}
	for i := range infos {
		if bi, ok := b.bondInfos[infos[i].Name]; ok {
			copyBI := *bi
			infos[i].Bond = &copyBI
		}
	}
	return infos, nil
}

func (b *bondRecordingBackend) GetLink(name string) (*InterfaceInfo, error) {
	info, err := b.fakeBackend.GetLink(name)
	if err != nil {
		return nil, err
	}
	if bi, ok := b.bondInfos[name]; ok {
		copyBI := *bi
		info.Bond = &copyBI
	}
	return info, nil
}

func (b *bondRecordingBackend) CreateBond(spec BondSpec) error {
	b.ops = append(b.ops, "create-bond:"+spec.Name)
	if err := b.fakeBackend.CreateBond(spec); err != nil {
		return err
	}
	norm := normalizeBondSpec(spec)
	b.bondInfos[spec.Name] = &BondInfo{
		Mode:           norm.Mode.String(),
		HashPolicy:     norm.HashPolicy.String(),
		MinLinks:       norm.MinLinks,
		LACPRate:       norm.LACPRate.String(),
		LACPMode:       norm.LACPMode.String(),
		SystemPriority: norm.LACPSystemPriority,
		LACPSelect:     norm.LACPSelect.String(),
	}
	return nil
}

func (b *bondRecordingBackend) UpdateBond(spec BondSpec) error {
	b.ops = append(b.ops, "update-bond:"+spec.Name)
	norm := normalizeBondSpec(spec)
	b.bondInfos[spec.Name] = &BondInfo{
		Mode:           norm.Mode.String(),
		HashPolicy:     norm.HashPolicy.String(),
		MinLinks:       norm.MinLinks,
		LACPRate:       norm.LACPRate.String(),
		LACPMode:       norm.LACPMode.String(),
		SystemPriority: norm.LACPSystemPriority,
		LACPSelect:     norm.LACPSelect.String(),
		Primary:        spec.Primary,
	}
	return b.fakeBackend.UpdateBond(spec)
}

func (b *bondRecordingBackend) BondAddMember(bondName, portName string, spec BondSpec) error {
	b.ops = append(b.ops, "bond-add:"+bondName+":"+portName)
	b.ensureMaps()
	bond, haveBond := b.ifaces[bondName]
	if !haveBond {
		return fmt.Errorf("bond %q not found", bondName)
	}
	port, havePort := b.ifaces[portName]
	if !havePort {
		return fmt.Errorf("port %q not found", portName)
	}
	if b.rejectBusy && port.masterIndex != 0 && port.masterIndex != bond.index {
		return unix.EBUSY
	}
	port.state = LinkStateDown
	port.masterIndex = bond.index
	b.ifaces[portName] = port
	if bond.permMAC == "" && port.mac != "" {
		bond.mac = port.mac
		b.ifaces[bondName] = bond
	}
	return b.fakeBackend.BondAddMember(bondName, portName, spec)
}

func (b *bondRecordingBackend) BondDelMember(portName string) error {
	b.ops = append(b.ops, "bond-del:"+portName)
	b.ensureMaps()
	if port, ok := b.ifaces[portName]; ok {
		port.masterIndex = 0
		b.ifaces[portName] = port
	}
	return b.fakeBackend.BondDelMember(portName)
}

func (b *bondRecordingBackend) BridgeAddPort(bridge, portName string) error {
	b.ops = append(b.ops, "bridge-add:"+bridge+":"+portName)
	b.ensureMaps()
	if b.rejectBusy {
		if br, ok := b.ifaces[bridge]; ok {
			if port, ok := b.ifaces[portName]; ok && port.masterIndex != 0 && port.masterIndex != br.index {
				return unix.EBUSY
			}
		}
	}
	return b.fakeBackend.BridgeAddPort(bridge, portName)
}

func (b *bondRecordingBackend) BridgeDelPort(portName string) error {
	b.ops = append(b.ops, "bridge-del:"+portName)
	return b.fakeBackend.BridgeDelPort(portName)
}

func (b *bondRecordingBackend) SetAdminUp(name string) error {
	b.ops = append(b.ops, "admin-up:"+name)
	return b.fakeBackend.SetAdminUp(name)
}

func (b *bondRecordingBackend) SetAdminDown(name string) error {
	b.ops = append(b.ops, "admin-down:"+name)
	return b.fakeBackend.SetAdminDown(name)
}

func (b *bondRecordingBackend) SetMTU(name string, mtu int) error {
	b.ops = append(b.ops, "set-mtu:"+name)
	return b.fakeBackend.SetMTU(name, mtu)
}

func (b *bondRecordingBackend) SetMACAddress(name, mac string) error {
	b.ops = append(b.ops, "set-mac:"+name)
	return b.fakeBackend.SetMACAddress(name, mac)
}

func (b *bondRecordingBackend) CreateVLAN(spec VLANSpec) error {
	b.ops = append(b.ops, fmt.Sprintf("create-vlan:%s.%d", spec.Parent, spec.VLANID))
	return b.fakeBackend.CreateVLAN(spec)
}

func (b *bondRecordingBackend) DeleteInterface(name string) error {
	b.ops = append(b.ops, "delete:"+name)
	return b.fakeBackend.DeleteInterface(name)
}

func (b *bondRecordingBackend) AddAddress(name, cidr string) error {
	b.ops = append(b.ops, "add-addr:"+name+":"+cidr)
	return b.fakeBackend.AddAddress(name, cidr)
}

func (b *bondRecordingBackend) RemoveAddress(name, cidr string) error {
	b.ops = append(b.ops, "del-addr:"+name+":"+cidr)
	return b.fakeBackend.RemoveAddress(name, cidr)
}

// TestBondPhase2aReleaseBeforeEnslave verifies AC-15: moving a member from
// bond0->bond1, br0->bond0, and bond0->br0 in a single commit releases every
// removed member strictly before any enslave call and produces zero EBUSY.
func TestBondPhase2aReleaseBeforeEnslave(t *testing.T) {
	// VALIDATES: AC-15 unified two-step Phase 2a release-before-enslave.
	// PREVENTS: EBUSY on single-commit bond<->bond and bridge<->bond moves.
	tests := []struct {
		name     string
		setup    func(b *bondRecordingBackend)
		previous *ifaceConfig
		desired  *ifaceConfig
		wantDel  string
		wantAdd  string
	}{
		{
			name: "bond0-to-bond1",
			setup: func(b *bondRecordingBackend) {
				b.ensureMaps()
				b.ifaces["bond0"] = fakeIface{name: "bond0", linkType: TypeBond, index: 10, state: LinkStateUp}
				b.ifaces["bond1"] = fakeIface{name: "bond1", linkType: TypeBond, index: 11, state: LinkStateUp}
				b.ifaces["eth1"] = fakeIface{name: "eth1", linkType: "device", index: 1, masterIndex: 10, state: LinkStateDown}
				b.ifaces["eth2"] = fakeIface{name: "eth2", linkType: "device", index: 2, masterIndex: 10, state: LinkStateDown}
				b.bondInfos["bond0"] = &BondInfo{Mode: "802.3ad", HashPolicy: "layer2+3", LACPRate: "slow", LACPMode: "active", SystemPriority: 65535, LACPSelect: "stable"}
				b.bondInfos["bond1"] = &BondInfo{Mode: "802.3ad", HashPolicy: "layer2+3", LACPRate: "slow", LACPMode: "active", SystemPriority: 65535, LACPSelect: "stable"}
			},
			previous: &ifaceConfig{
				Backend: "kernel",
				Ethernet: []ifaceEntry{
					{Name: "eth1"},
					{Name: "eth2"},
				},
				Bond: []bondEntry{
					{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"eth1", "eth2"}},
					{Name: "bond1", Spec: defaultBondSpec("bond1")},
				},
			},
			desired: &ifaceConfig{
				Backend: "kernel",
				Ethernet: []ifaceEntry{
					{Name: "eth1"},
					{Name: "eth2"},
				},
				Bond: []bondEntry{
					{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"eth1"}},
					{Name: "bond1", Spec: defaultBondSpec("bond1"), Members: []string{"eth2"}},
				},
			},
			wantDel: "bond-del:eth2",
			wantAdd: "bond-add:bond1:eth2",
		},
		{
			name: "bridge-to-bond",
			setup: func(b *bondRecordingBackend) {
				b.ensureMaps()
				b.ifaces["br0"] = fakeIface{name: "br0", linkType: "bridge", index: 20, state: LinkStateUp, stp: BridgeSTPOff}
				b.ifaces["bond0"] = fakeIface{name: "bond0", linkType: TypeBond, index: 10, state: LinkStateUp}
				b.ifaces["eth1"] = fakeIface{name: "eth1", linkType: "device", index: 1, masterIndex: 20, state: LinkStateUp}
				b.bondInfos["bond0"] = &BondInfo{Mode: "802.3ad", HashPolicy: "layer2+3", LACPRate: "slow", LACPMode: "active", SystemPriority: 65535, LACPSelect: "stable"}
			},
			previous: &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "eth1"}},
				Bridge:   []bridgeEntry{{Name: "br0", Members: []string{"eth1"}}},
				Bond:     []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0")}},
			},
			desired: &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "eth1"}},
				Bridge:   []bridgeEntry{{Name: "br0"}},
				Bond:     []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"eth1"}}},
			},
			wantDel: "bridge-del:eth1",
			wantAdd: "bond-add:bond0:eth1",
		},
		{
			name: "bond-to-bridge",
			setup: func(b *bondRecordingBackend) {
				b.ensureMaps()
				b.ifaces["bond0"] = fakeIface{name: "bond0", linkType: TypeBond, index: 10, state: LinkStateUp}
				b.ifaces["br0"] = fakeIface{name: "br0", linkType: "bridge", index: 20, state: LinkStateUp, stp: BridgeSTPOff}
				b.ifaces["eth1"] = fakeIface{name: "eth1", linkType: "device", index: 1, masterIndex: 10, state: LinkStateDown}
				b.bondInfos["bond0"] = &BondInfo{Mode: "802.3ad", HashPolicy: "layer2+3", LACPRate: "slow", LACPMode: "active", SystemPriority: 65535, LACPSelect: "stable"}
			},
			previous: &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "eth1"}},
				Bond:     []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"eth1"}}},
				Bridge:   []bridgeEntry{{Name: "br0"}},
			},
			desired: &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "eth1"}},
				Bond:     []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0")}},
				Bridge:   []bridgeEntry{{Name: "br0", Members: []string{"eth1"}}},
			},
			wantDel: "bond-del:eth1",
			wantAdd: "bridge-add:br0:eth1",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := newBondRecordingBackend()
			b.rejectBusy = true
			tc.setup(b)

			errs, deferred := applyConfigPass(tc.desired, tc.previous, b)
			if deferred {
				t.Fatalf("unexpected deferred apply")
			}
			if len(errs) > 0 {
				t.Fatalf("apply failed: %v (ops=%v)", errs, b.ops)
			}

			delIdx := slices.Index(b.ops, tc.wantDel)
			addIdx := slices.Index(b.ops, tc.wantAdd)
			if delIdx < 0 {
				t.Fatalf("missing release op %q in %v", tc.wantDel, b.ops)
			}
			if addIdx < 0 {
				t.Fatalf("missing enslave op %q in %v", tc.wantAdd, b.ops)
			}
			if delIdx >= addIdx {
				t.Fatalf("release %q (idx %d) MUST precede enslave %q (idx %d): %v", tc.wantDel, delIdx, tc.wantAdd, addIdx, b.ops)
			}
		})
	}
}

// TestBondReloadActionSelection verifies AC-16 reload classification across
// kernel live, IFDOWN, NOSLAVES, and VPP reattach/recreate actions.
func TestBondReloadActionSelection(t *testing.T) {
	// VALIDATES: AC-16 reload matrix classifier.
	// PREVENTS: silent no-op reloads or needless member flaps.
	base := defaultBondSpec("bond0")
	live := &BondInfo{
		Mode:           "802.3ad",
		HashPolicy:     "layer2+3",
		MinLinks:       0,
		LACPRate:       "slow",
		LACPMode:       "active",
		SystemPriority: 65535,
		LACPSelect:     "stable",
	}

	t.Run("live-match-none", func(t *testing.T) {
		if got := classifyBondReload(live, base, "", "kernel"); got != bondReloadNone {
			t.Fatalf("got %s, want none", got)
		}
	})

	t.Run("kernel-live-fields", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*BondSpec)
		}{
			{"hash-policy", func(s *BondSpec) { s.HashPolicy = BondHashPolicyLayer34 }},
			{"min-links", func(s *BondSpec) { s.MinLinks = 2 }},
			{"system-priority", func(s *BondSpec) { s.LACPSystemPriority = 100; s.LACPSystemPrioritySet = true }},
			{"primary-reselect", func(s *BondSpec) {
				s.Mode = BondModeActiveBackup
				s.PrimaryReselect = BondPrimaryReselectFailure
			}},
			{"miimon", func(s *BondSpec) { s.Miimon = 200; s.MiimonSet = true }},
			{"up-delay", func(s *BondSpec) { s.UpDelay = 400; s.UpDelaySet = true }},
			{"down-delay", func(s *BondSpec) { s.DownDelay = 400; s.DownDelaySet = true }},
		}
		for _, tc := range cases {
			prev := base
			next := base
			if tc.name == "primary-reselect" {
				prev.Mode = BondModeActiveBackup
			}
			tc.mutate(&next)
			if got := classifyBondSpecReload(prev, next, "", "", "kernel"); got != bondReloadLive {
				t.Errorf("%s: got %s, want live", tc.name, got)
			}
		}
	})

	t.Run("kernel-ifdown-fields", func(t *testing.T) {
		cases := []struct {
			name   string
			mutate func(*BondSpec)
		}{
			{"lacp-rate", func(s *BondSpec) { s.LACPRate = BondLACPRateFast }},
			{"lacp-mode", func(s *BondSpec) { s.LACPMode = BondLACPModePassive }},
			{"lacp-select", func(s *BondSpec) { s.LACPSelect = BondLACPSelectBandwidth }},
		}
		for _, tc := range cases {
			next := base
			tc.mutate(&next)
			if got := classifyBondSpecReload(base, next, "", "", "kernel"); got != bondReloadIfDown {
				t.Errorf("%s: got %s, want ifdown", tc.name, got)
			}
			if got := classifyBondReload(live, next, "", "kernel"); got != bondReloadIfDown {
				t.Errorf("live %s: got %s, want ifdown", tc.name, got)
			}
		}
	})

	t.Run("kernel-noslaves-fields", func(t *testing.T) {
		modeNext := base
		modeNext.Mode = BondModeBalanceXOR
		if got := classifyBondSpecReload(base, modeNext, "", "", "kernel"); got != bondReloadNoSlaves {
			t.Fatalf("mode change: got %s, want noslaves", got)
		}
		fomNext := base
		fomNext.FailOverMac = BondFailOverMacActive
		if got := classifyBondSpecReload(base, fomNext, "", "", "kernel"); got != bondReloadNoSlaves {
			t.Fatalf("fail-over-mac change: got %s, want noslaves", got)
		}
	})

	t.Run("vpp-reattach-and-recreate", func(t *testing.T) {
		rateNext := base
		rateNext.LACPRate = BondLACPRateFast
		if got := classifyBondReload(live, rateNext, "", "vpp"); got != bondReloadVPPReattach {
			t.Fatalf("vpp lacp-rate: got %s, want vpp-reattach", got)
		}
		modeNext := base
		modeNext.LACPMode = BondLACPModePassive
		if got := classifyBondReload(live, modeNext, "", "vpp"); got != bondReloadVPPReattach {
			t.Fatalf("vpp lacp-mode: got %s, want vpp-reattach", got)
		}
		hashNext := base
		hashNext.HashPolicy = BondHashPolicyLayer34
		if got := classifyBondReload(live, hashNext, "", "vpp"); got != bondReloadVPPRecreate {
			t.Fatalf("vpp hash-policy: got %s, want vpp-recreate", got)
		}
		bondModeNext := base
		bondModeNext.Mode = BondModeBalanceRR
		if got := classifyBondReload(live, bondModeNext, "", "vpp"); got != bondReloadVPPRecreate {
			t.Fatalf("vpp mode: got %s, want vpp-recreate", got)
		}
	})
}

// TestBondAddMemberFlushesLinkLocal verifies AC-21 apply behavior: Phase 2,
// Phase 2c, and Phase 3 skip enslaved bond members so they stay admin-down with
// zero address/MTU/MAC mutations after BondAddMember runs.
func TestBondAddMemberFlushesLinkLocal(t *testing.T) {
	// VALIDATES: AC-21 Phase 2, 2c, and 3 skip enslaved bond members.
	// PREVENTS: bringing an enslaved member admin-up or reinstalling IPv6 link-local.
	b := newBondRecordingBackend()
	b.ensureMaps()
	b.ifaces["eth1"] = fakeIface{
		name:     "eth1",
		linkType: "device",
		index:    1,
		state:    LinkStateUp,
		mac:      "02:00:00:00:aa:01",
		permMAC:  "02:00:00:00:aa:01",
	}
	b.addrs["eth1"] = []string{"fe80::1/64"}
	b.ifaces["eth2"] = fakeIface{
		name:     "eth2",
		linkType: "device",
		index:    2,
		state:    LinkStateUp,
		mac:      "02:00:00:00:aa:02",
		permMAC:  "02:00:00:00:aa:02",
	}
	b.addrs["eth2"] = []string{"fe80::2/64"}

	cfg := &ifaceConfig{
		Backend: "kernel",
		Ethernet: []ifaceEntry{
			{Name: "eth1", MTU: 9000, MACAddress: "02:00:00:00:99:01"},
			{Name: "eth2", MTU: 9000, MACAddress: "02:00:00:00:99:02"},
		},
		Bond: []bondEntry{
			{
				Name:    "bond0",
				MTU:     9000,
				Spec:    defaultBondSpec("bond0"),
				Members: []string{"eth1", "eth2"},
			},
		},
	}

	errs, deferred := applyConfigPass(cfg, nil, b)
	if deferred {
		t.Fatalf("unexpected deferred apply")
	}
	if len(errs) > 0 {
		t.Fatalf("apply failed: %v", errs)
	}

	for _, op := range b.ops {
		if strings.HasPrefix(op, "admin-up:eth") {
			t.Errorf("enslaved member MUST NOT be brought admin-up: %s (ops=%v)", op, b.ops)
		}
		if strings.HasPrefix(op, "set-mtu:eth") {
			t.Errorf("enslaved member MTU MUST be skipped: %s (ops=%v)", op, b.ops)
		}
		if strings.HasPrefix(op, "set-mac:eth") {
			t.Errorf("enslaved member MAC MUST be skipped: %s (ops=%v)", op, b.ops)
		}
		if strings.HasPrefix(op, "add-addr:eth") {
			t.Errorf("enslaved member address MUST be skipped: %s (ops=%v)", op, b.ops)
		}
	}
	if b.ifaces["eth1"].state != LinkStateDown || b.ifaces["eth2"].state != LinkStateDown {
		t.Fatalf("members should remain down after enslave: eth1=%s eth2=%s", b.ifaces["eth1"].state, b.ifaces["eth2"].state)
	}
}

// TestBondSelectorExclusion verifies AC-8: a bond wearing its member's stolen
// MAC is excluded by devicesWithMAC, aggregatingDevices, and doctor
// hasLowerDevice while the member stays uniquely matched by its permanent MAC.
func TestBondSelectorExclusion(t *testing.T) {
	// VALIDATES: AC-8 bond wearing member's MAC is excluded from mac/match.
	// PREVENTS: ambiguous selector failures after enslaving a mac/match member.
	const memberMAC = "02:00:00:00:be:42"
	infos := []InterfaceInfo{
		{Name: "bond0", Type: TypeBond, Index: 10, MAC: memberMAC},
		{Name: "eth1", Type: "device", Index: 1, MasterIndex: 10, MAC: memberMAC, PermanentMAC: memberMAC},
		{Name: "eth2", Type: "device", Index: 2, MasterIndex: 10, MAC: memberMAC, PermanentMAC: "02:00:00:00:be:43"},
	}

	aggs := aggregatingDevices(infos)
	if _, ok := aggs[10]; !ok {
		t.Fatalf("expected bond0 (index 10) in aggregatingDevices: %v", aggs)
	}
	matched := devicesWithMAC(infos, memberMAC)
	if len(matched) != 1 || infos[matched[0]].Name != "eth1" {
		t.Fatalf("devicesWithMAC(%s) = %v, want [eth1]", memberMAC, matched)
	}

	tmp := t.TempDir()
	bondDir := filepath.Join(tmp, "bond0")
	ethDir := filepath.Join(tmp, "eth1")
	if err := os.MkdirAll(bondDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ethDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(ethDir, filepath.Join(bondDir, "lower_eth1")); err != nil {
		t.Fatal(err)
	}
	if !hasLowerDevice(bondDir) {
		t.Fatalf("expected hasLowerDevice(bond0) to be true when lower_eth1 exists")
	}
	if hasLowerDevice(ethDir) {
		t.Fatalf("expected hasLowerDevice(eth1) to be false")
	}
}

// TestBondAdoptionNoFlap verifies AC-13: restarting with an unchanged bond
// config adopts the live bond with zero UpdateBond, BondDelMember, or
// BondAddMember calls.
func TestBondAdoptionNoFlap(t *testing.T) {
	// VALIDATES: AC-13 hitless adoption of an already-matching bond.
	// PREVENTS: member flap or redundant netlink writes on daemon restart.
	b := newBondRecordingBackend()
	b.ensureMaps()
	b.ifaces["bond0"] = fakeIface{name: "bond0", linkType: TypeBond, index: 10, state: LinkStateUp, mac: "02:00:00:00:aa:01"}
	b.ifaces["eth1"] = fakeIface{name: "eth1", linkType: "device", index: 1, masterIndex: 10, state: LinkStateDown, mac: "02:00:00:00:aa:01", permMAC: "02:00:00:00:aa:01"}
	b.ifaces["eth2"] = fakeIface{name: "eth2", linkType: "device", index: 2, masterIndex: 10, state: LinkStateDown, mac: "02:00:00:00:aa:01", permMAC: "02:00:00:00:aa:02"}
	b.bondInfos["bond0"] = &BondInfo{
		Mode:           "802.3ad",
		HashPolicy:     "layer2+3",
		MinLinks:       2,
		LACPRate:       "fast",
		LACPMode:       "active",
		SystemPriority: 65535,
		LACPSelect:     "stable",
	}

	spec := defaultBondSpec("bond0")
	spec.MinLinks = 2
	spec.MinLinksSet = true
	spec.LACPRate = BondLACPRateFast
	spec.LACPRateSet = true

	cfg := &ifaceConfig{
		Backend: "kernel",
		Ethernet: []ifaceEntry{
			{Name: "eth1"},
			{Name: "eth2"},
		},
		Bond: []bondEntry{
			{
				Name:    "bond0",
				Spec:    spec,
				Members: []string{"eth1", "eth2"},
			},
		},
	}

	// Simulate daemon restart: previous is nil.
	errs, deferred := applyConfigPass(cfg, nil, b)
	if deferred {
		t.Fatalf("unexpected deferred apply")
	}
	if len(errs) > 0 {
		t.Fatalf("apply failed: %v", errs)
	}
	if len(b.bondsCreated) != 0 {
		t.Fatalf("expected zero CreateBond calls, got %d", len(b.bondsCreated))
	}
	if len(b.bondsUpdated) != 0 {
		t.Fatalf("expected zero UpdateBond calls, got %d", len(b.bondsUpdated))
	}
	if len(b.bondMemberDels) != 0 {
		t.Fatalf("expected zero BondDelMember calls, got %v", b.bondMemberDels)
	}
	if len(b.bondMemberAdds) != 0 {
		t.Fatalf("expected zero BondAddMember calls, got %v", b.bondMemberAdds)
	}
}

func TestBondVLANUnitBringsParentUpBeforeCreateVLAN(t *testing.T) {
	// VALIDATES: a newly created bond with an enabled VLAN unit is brought
	// administratively up before CreateVLAN so Linux vlan_dev_open does not
	// fail with ENETDOWN, and Phase 2c does not issue a redundant SetAdminUp.
	b := newBondRecordingBackend()
	b.ifaces = map[string]fakeIface{
		"eth0": {name: "eth0", linkType: zeTypeEthernet, index: 1, mtu: 1500, mac: "02:00:00:00:00:10", state: LinkStateDown},
	}

	cfg := &ifaceConfig{
		Backend:  "kernel",
		Ethernet: []ifaceEntry{{Name: "eth0"}},
		Bond: []bondEntry{{
			Name:    "bond0",
			Members: []string{"eth0"},
			Spec:    BondSpec{Name: "bond0", Mode: BondModeActiveBackup},
			Units: []unitEntry{
				{Label: "100", VLANID: 100, Addresses: []string{"198.51.100.209/28"}},
			},
		}},
	}

	if errs := applyConfig(cfg, nil, b); len(errs) > 0 {
		t.Fatalf("applyConfig: %v", errs)
	}

	upIdx := slices.Index(b.ops, "admin-up:bond0")
	vlanIdx := slices.Index(b.ops, "create-vlan:bond0.100")
	if upIdx < 0 {
		t.Fatalf("expected admin-up:bond0 in ops, got %v", b.ops)
	}
	if vlanIdx < 0 {
		t.Fatalf("expected create-vlan:bond0.100 in ops, got %v", b.ops)
	}
	if upIdx >= vlanIdx {
		t.Fatalf("expected admin-up:bond0 (idx %d) before create-vlan:bond0.100 (idx %d); ops=%v", upIdx, vlanIdx, b.ops)
	}
	upCount := 0
	for _, op := range b.ops {
		if op == "admin-up:bond0" {
			upCount++
		}
	}
	if upCount != 1 {
		t.Fatalf("expected exactly one admin-up:bond0 call, got %d; ops=%v", upCount, b.ops)
	}
}

type vppDrainFakeBackend struct {
	*bondRecordingBackend
	shouldDrain bool
}

func (b *vppDrainFakeBackend) ShouldDrainBonds() bool { return b.shouldDrain }

func TestVPPBondOnDrain(t *testing.T) {
	cfg := &ifaceConfig{
		Backend: vppBackendName,
		Bond: []bondEntry{
			{
				Name:    "bond0",
				Members: []string{"eth0", "eth1"},
				Spec:    BondSpec{Name: "bond0", Mode: BondMode8023AD},
			},
			{
				Name:    "bond1",
				Members: []string{"eth2"},
				Spec:    BondSpec{Name: "bond1", Mode: BondModeActiveBackup},
			},
		},
	}

	origWait := bondDrainWait
	bondDrainWait = 5 * time.Millisecond
	t.Cleanup(func() { bondDrainWait = origWait })

	t.Run("managed_vpp_detaches_8023ad_only", func(t *testing.T) {
		b := &vppDrainFakeBackend{bondRecordingBackend: newBondRecordingBackend(), shouldDrain: true}
		if err := drainActiveBonds(t.Context(), cfg, b); err != nil {
			t.Fatalf("drainActiveBonds: %v", err)
		}
		want := []string{"bond-del:eth0", "bond-del:eth1"}
		if !slices.Equal(b.ops, want) {
			t.Fatalf("ops = %v, want %v", b.ops, want)
		}
	})

	t.Run("drain_wait_respects_context_cancel", func(t *testing.T) {
		bondDrainWait = 5 * time.Second
		t.Cleanup(func() { bondDrainWait = 5 * time.Millisecond })
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		b := &vppDrainFakeBackend{bondRecordingBackend: newBondRecordingBackend(), shouldDrain: true}
		start := time.Now()
		if err := drainActiveBonds(ctx, cfg, b); err != nil {
			t.Fatalf("drainActiveBonds: %v", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("canceled drain wait took %v, expected immediate exit", elapsed)
		}
	})

	t.Run("external_vpp_stays_hitless", func(t *testing.T) {
		b := &vppDrainFakeBackend{bondRecordingBackend: newBondRecordingBackend(), shouldDrain: false}
		if err := drainActiveBonds(t.Context(), cfg, b); err != nil {
			t.Fatalf("drainActiveBonds: %v", err)
		}
		if len(b.ops) != 0 {
			t.Fatalf("expected no detach ops for external VPP, got %v", b.ops)
		}
	})

	t.Run("kernel_backend_stays_hitless", func(t *testing.T) {
		kernelCfg := &ifaceConfig{Backend: "kernel", Bond: cfg.Bond}
		b := &vppDrainFakeBackend{bondRecordingBackend: newBondRecordingBackend(), shouldDrain: true}
		if err := drainActiveBonds(t.Context(), kernelCfg, b); err != nil {
			t.Fatalf("drainActiveBonds: %v", err)
		}
		if len(b.ops) != 0 {
			t.Fatalf("expected no detach ops for kernel backend, got %v", b.ops)
		}
	})
}

func TestVPPBondReloadReattachAndRecreate(t *testing.T) {
	setup := func() (*bondRecordingBackend, *ifaceConfig) {
		b := newBondRecordingBackend()
		b.ifaces = map[string]fakeIface{
			"bond0": {name: "bond0", linkType: TypeBond, index: 10, state: LinkStateUp},
			"eth0":  {name: "eth0", linkType: zeTypeEthernet, index: 1, masterIndex: 10, state: LinkStateUp},
		}
		prev := &ifaceConfig{
			Backend:  vppBackendName,
			Ethernet: []ifaceEntry{{Name: "eth0"}},
			Bond: []bondEntry{{
				Name:    "bond0",
				Members: []string{"eth0"},
				Spec:    BondSpec{Name: "bond0", Mode: BondMode8023AD, HashPolicy: BondHashPolicyLayer23, LACPRate: BondLACPRateSlow},
			}},
		}
		return b, prev
	}

	t.Run("lacp_rate_reattaches_without_delete", func(t *testing.T) {
		b, prev := setup()
		next := &ifaceConfig{
			Backend:  vppBackendName,
			Ethernet: []ifaceEntry{{Name: "eth0"}},
			Bond: []bondEntry{{
				Name:    "bond0",
				Members: []string{"eth0"},
				Spec:    BondSpec{Name: "bond0", Mode: BondMode8023AD, HashPolicy: BondHashPolicyLayer23, LACPRate: BondLACPRateFast, LACPRateSet: true},
			}},
		}
		if errs := applyConfig(next, prev, b); len(errs) > 0 {
			t.Fatalf("applyConfig: %v", errs)
		}
		delIdx := slices.Index(b.ops, "bond-del:eth0")
		addIdx := slices.Index(b.ops, "bond-add:bond0:eth0")
		if delIdx < 0 || addIdx < 0 || delIdx >= addIdx {
			t.Fatalf("expected bond-del then bond-add on VPP rate change, got %v", b.ops)
		}
		if slices.Contains(b.ops, "delete:bond0") {
			t.Fatalf("rate change should reattach, not delete bond0; ops=%v", b.ops)
		}
	})

	t.Run("hash_policy_recreates_bond", func(t *testing.T) {
		b, prev := setup()
		next := &ifaceConfig{
			Backend:  vppBackendName,
			Ethernet: []ifaceEntry{{Name: "eth0"}},
			Bond: []bondEntry{{
				Name:    "bond0",
				Members: []string{"eth0"},
				Spec:    BondSpec{Name: "bond0", Mode: BondMode8023AD, HashPolicy: BondHashPolicyLayer34, HashPolicySet: true, LACPRate: BondLACPRateSlow},
			}},
		}
		if errs := applyConfig(next, prev, b); len(errs) > 0 {
			t.Fatalf("applyConfig: %v", errs)
		}
		delMember := slices.Index(b.ops, "bond-del:eth0")
		delBond := slices.Index(b.ops, "delete:bond0")
		createBond := slices.Index(b.ops, "create-bond:bond0")
		addMember := slices.Index(b.ops, "bond-add:bond0:eth0")
		if delMember < 0 || delBond < 0 || createBond < 0 || addMember < 0 {
			t.Fatalf("expected detach, delete, recreate, re-add; ops=%v", b.ops)
		}
		if delMember >= delBond || delBond >= createBond || createBond >= addMember {
			t.Fatalf("wrong VPP recreate sequence; ops=%v", b.ops)
		}
	})
}
