// Design: docs/features/interfaces.md -- Permanent and snapshot MAC restoration tests
// Related: mac_restore.go -- snapshot tracking and restore orchestration
// Related: config_apply.go -- applyConfigPass MAC set and restore calls
// Related: config_bond_apply.go -- releaseRemovedBondMembers

package iface

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

type macCall struct {
	name string
	mac  string
}

// macRecordingBackend wraps *fakeBackend to update f.mac on SetMACAddress,
// record every MAC write in order, track bond membership, and inject a failure
// on a selected address add to verify rollback semantics.
type macRecordingBackend struct {
	*fakeBackend
	macCalls    []macCall
	ops         []string
	bondInfos   map[string]*BondInfo
	failAddAddr string
}

func newMACRecordingBackend() *macRecordingBackend {
	return &macRecordingBackend{
		fakeBackend: &fakeBackend{},
		bondInfos:   make(map[string]*BondInfo),
	}
}

func (b *macRecordingBackend) ListInterfaces() ([]InterfaceInfo, error) {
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

func (b *macRecordingBackend) GetLink(name string) (*InterfaceInfo, error) {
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

func (b *macRecordingBackend) SetMACAddress(name, mac string) error {
	b.ensureMaps()
	f, ok := b.ifaces[name]
	if !ok {
		return fmt.Errorf("iface: set mac on %q: not found: link not found", name)
	}
	b.macCalls = append(b.macCalls, macCall{name: name, mac: mac})
	b.ops = append(b.ops, "set-mac:"+name+":"+mac)
	f.mac = mac
	b.ifaces[name] = f
	return b.fakeBackend.SetMACAddress(name, mac)
}

func (b *macRecordingBackend) BondAddMember(bondName, portName string, spec BondSpec) error {
	b.ensureMaps()
	b.ops = append(b.ops, "bond-add:"+bondName+":"+portName)
	bond, haveBond := b.ifaces[bondName]
	if !haveBond {
		return fmt.Errorf("bond %q not found", bondName)
	}
	port, havePort := b.ifaces[portName]
	if !havePort {
		return fmt.Errorf("port %q not found", portName)
	}
	port.state = LinkStateDown
	port.masterIndex = bond.index
	b.ifaces[portName] = port
	return b.fakeBackend.BondAddMember(bondName, portName, spec)
}

func (b *macRecordingBackend) BondDelMember(portName string) error {
	b.ensureMaps()
	b.ops = append(b.ops, "bond-del:"+portName)
	if port, ok := b.ifaces[portName]; ok {
		port.masterIndex = 0
		b.ifaces[portName] = port
	}
	return b.fakeBackend.BondDelMember(portName)
}

func (b *macRecordingBackend) AddAddress(ifaceName, cidr string) error {
	if b.failAddAddr != "" && cidr == b.failAddAddr {
		return fmt.Errorf("injected AddAddress failure for %s on %s", cidr, ifaceName)
	}
	return b.fakeBackend.AddAddress(ifaceName, cidr)
}

func setupMACTestStore(t *testing.T, bootID string) {
	t.Helper()
	bs, err := storage.Create(t.TempDir())
	if err != nil {
		t.Fatalf("storage.Create: %v", err)
	}
	statestore.SetStore(bs)
	t.Cleanup(func() {
		statestore.SetStore(nil)
	})
	prevRead := readBootIDFunc
	readBootIDFunc = func() (string, error) {
		return bootID, nil
	}
	t.Cleanup(func() {
		readBootIDFunc = prevRead
	})
}

func loadMACSnapshotForTest(t *testing.T) (macSnapshotStore, bool) {
	t.Helper()
	data, ok := statestore.Get(zefs.KeyIfaceOriginalMAC.Pattern)
	if !ok {
		return macSnapshotStore{}, false
	}
	var snap macSnapshotStore
	if err := json.Unmarshal(data, &snap); err != nil {
		t.Fatalf("unmarshal %s: %v", zefs.KeyIfaceOriginalMAC.Pattern, err)
	}
	return snap, true
}

func putMACSnapshotForTest(t *testing.T, snap macSnapshotStore) {
	t.Helper()
	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal %s: %v", zefs.KeyIfaceOriginalMAC.Pattern, err)
	}
	if _, err := statestore.Put(zefs.KeyIfaceOriginalMAC.Pattern, data); err != nil {
		t.Fatalf("statestore.Put(%s): %v", zefs.KeyIfaceOriginalMAC.Pattern, err)
	}
}

func TestApplyMACRestoreToPermanent(t *testing.T) {
	// VALIDATES: AC-1 (leaf removal), AC-2 (entry deletion), selector re-point
	// targeting the previous bound device, and AC-5 (direct A -> B writes B
	// without flashing through the permanent MAC).
	// PREVENTS: Overridden MACs remaining on hardware NICs after removing
	// mac address or deleting the entry, restoring the wrong NIC after a
	// selector re-point, or flapping through the permanent MAC on A -> B.
	t.Run("leaf-removed", func(t *testing.T) {
		setupMACTestStore(t, "boot-perm")
		const perm = "02:5a:45:00:ca:01"
		const override = "02:5a:45:00:ca:aa"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["eth0"] = fakeIface{name: "eth0", linkType: "device", index: 1, mac: perm, permMAC: perm, state: LinkStateUp}

		cfgA := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "eth0", MACAddress: override}}}
		errs, deferred := applyConfigPass(cfgA, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("initial apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["eth0"].mac; got != override {
			t.Fatalf("eth0 mac after override = %q, want %q", got, override)
		}

		cfgRemoved := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "eth0"}}}
		errs, deferred = applyConfigPass(cfgRemoved, cfgA, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("leaf removal apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["eth0"].mac; got != perm {
			t.Fatalf("eth0 mac after leaf removal = %q, want permanent %q", got, perm)
		}
	})

	t.Run("entry-deleted", func(t *testing.T) {
		setupMACTestStore(t, "boot-perm")
		const perm = "02:5a:45:00:ca:02"
		const override = "02:5a:45:00:ca:ab"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["eth0"] = fakeIface{name: "eth0", linkType: "device", index: 1, mac: perm, permMAC: perm, state: LinkStateUp}

		cfgA := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "eth0", MACAddress: override}}}
		errs, deferred := applyConfigPass(cfgA, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("initial apply failed: deferred=%v errs=%v", deferred, errs)
		}

		cfgEmpty := &ifaceConfig{Backend: "kernel"}
		errs, deferred = applyConfigPass(cfgEmpty, cfgA, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("entry delete apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["eth0"].mac; got != perm {
			t.Fatalf("eth0 mac after entry delete = %q, want permanent %q", got, perm)
		}
	})

	t.Run("selector-repoint-restores-previous-device", func(t *testing.T) {
		setupMACTestStore(t, "boot-perm")
		const perm0 = "02:5a:45:00:ca:11"
		const perm1 = "02:5a:45:00:ca:22"
		const macA = "02:5a:45:00:ca:a1"
		const macB = "02:5a:45:00:ca:b2"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["eth0"] = fakeIface{name: "eth0", linkType: "device", index: 1, mac: perm0, permMAC: perm0, state: LinkStateUp}
		b.ifaces["eth1"] = fakeIface{name: "eth1", linkType: "device", index: 2, mac: perm1, permMAC: perm1, state: LinkStateUp}

		cfg1 := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "uplink", OSName: "eth0", MACAddress: macA}}}
		errs, deferred := applyConfigPass(cfg1, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("initial apply failed: deferred=%v errs=%v", deferred, errs)
		}

		cfg2 := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "uplink", OSName: "eth1", MACAddress: macB}}}
		errs, deferred = applyConfigPass(cfg2, cfg1, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("selector re-point apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["eth0"].mac; got != perm0 {
			t.Fatalf("previous device eth0 mac = %q, want permanent %q", got, perm0)
		}
		if got := b.ifaces["eth1"].mac; got != macB {
			t.Fatalf("new device eth1 mac = %q, want %q", got, macB)
		}
	})

	t.Run("direct-change-A-to-B-skips-permanent", func(t *testing.T) {
		setupMACTestStore(t, "boot-perm")
		const perm = "02:5a:45:00:ca:03"
		const macA = "02:5a:45:00:ca:aa"
		const macB = "02:5a:45:00:ca:bb"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["eth0"] = fakeIface{name: "eth0", linkType: "device", index: 1, mac: perm, permMAC: perm, state: LinkStateUp}

		cfgA := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "eth0", MACAddress: macA}}}
		errs, deferred := applyConfigPass(cfgA, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("apply A failed: deferred=%v errs=%v", deferred, errs)
		}
		b.macCalls = nil

		cfgB := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "eth0", MACAddress: macB}}}
		errs, deferred = applyConfigPass(cfgB, cfgA, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("apply B failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["eth0"].mac; got != macB {
			t.Fatalf("eth0 mac = %q, want %q", got, macB)
		}
		if len(b.macCalls) != 1 || b.macCalls[0].name != "eth0" || b.macCalls[0].mac != macB {
			t.Fatalf("A->B macCalls = %+v, want single direct write [{eth0 %s}]", b.macCalls, macB)
		}
	})
}

func TestApplyMACRestoreFromSnapshotAndSurvivesRestart(t *testing.T) {
	// VALIDATES: AC-3 -- devices without IFLA_PERM_ADDRESS record their
	// pre-override MAC under zefs.KeyIfaceOriginalMAC before the first override
	// and restore it after a simulated restart (previous == nil) when the leaf
	// is removed.
	// PREVENTS: Virtual or VPP interfaces losing their pre-override MAC across
	// a daemon restart or leaving stale snapshot entries behind after restore.
	setupMACTestStore(t, "boot-1")
	const orig = "02:5a:45:00:cb:01"
	const override = "02:5a:45:00:cb:aa"
	b := newMACRecordingBackend()
	b.ensureMaps()
	b.ifaces["veth0"] = fakeIface{name: "veth0", linkType: "veth", index: 1, mac: orig, permMAC: "", state: LinkStateUp}

	cfgA := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "veth0", MACAddress: override}}}
	errs, deferred := applyConfigPass(cfgA, nil, b)
	if deferred || len(errs) > 0 {
		t.Fatalf("initial apply failed: deferred=%v errs=%v", deferred, errs)
	}
	snap, ok := loadMACSnapshotForTest(t)
	if !ok {
		t.Fatalf("expected snapshot stored under %s", zefs.KeyIfaceOriginalMAC.Pattern)
	}
	if snap.Version != macSnapshotVersion {
		t.Fatalf("snapshot version = %d, want %d", snap.Version, macSnapshotVersion)
	}
	if snap.BootID != "boot-1" {
		t.Fatalf("snapshot boot-id = %q, want %q", snap.BootID, "boot-1")
	}
	if snap.Devices["veth0"] != orig {
		t.Fatalf("snapshot devices[veth0] = %q, want %q", snap.Devices["veth0"], orig)
	}

	// Simulate daemon restart with the same boot ID and mac address removed.
	cfgRemoved := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "veth0"}}}
	errs, deferred = applyConfigPass(cfgRemoved, nil, b)
	if deferred || len(errs) > 0 {
		t.Fatalf("restart apply failed: deferred=%v errs=%v", deferred, errs)
	}
	if got := b.ifaces["veth0"].mac; got != orig {
		t.Fatalf("veth0 mac after restart leaf removal = %q, want %q", got, orig)
	}
	if snap, ok = loadMACSnapshotForTest(t); ok {
		if _, exists := snap.Devices["veth0"]; exists {
			t.Fatalf("snapshot entry for veth0 must be removed after restore, got %+v", snap)
		}
	}
}

func TestApplyMACRestoreBootIDGuard(t *testing.T) {
	// VALIDATES: AC-7 -- a matching boot-id restores on startup (previous == nil)
	// after an offline removal, while a different boot-id discards the stale
	// snapshot without touching the device MAC.
	// PREVENTS: Post-reboot MACs being overwritten by stale pre-reboot snapshots.
	t.Run("same-boot-id-restores-on-startup", func(t *testing.T) {
		setupMACTestStore(t, "boot-same")
		const orig = "02:5a:45:00:cc:01"
		const override = "02:5a:45:00:cc:aa"
		putMACSnapshotForTest(t, macSnapshotStore{
			Version: macSnapshotVersion,
			BootID:  "boot-same",
			Devices: map[string]string{"veth0": orig},
		})
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["veth0"] = fakeIface{name: "veth0", linkType: "veth", index: 1, mac: override, permMAC: "", state: LinkStateUp}

		errs, deferred := applyConfigPass(&ifaceConfig{Backend: "kernel"}, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("startup apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["veth0"].mac; got != orig {
			t.Fatalf("veth0 mac = %q, want restored %q", got, orig)
		}
		if snap, ok := loadMACSnapshotForTest(t); ok {
			if _, exists := snap.Devices["veth0"]; exists {
				t.Fatalf("snapshot entry for veth0 must be cleared after restore, got %+v", snap)
			}
		}
	})

	t.Run("different-boot-id-discards-stale-snapshot", func(t *testing.T) {
		setupMACTestStore(t, "boot-new")
		const currentMAC = "02:5a:45:00:cc:ee"
		putMACSnapshotForTest(t, macSnapshotStore{
			Version: macSnapshotVersion,
			BootID:  "boot-old",
			Devices: map[string]string{"veth0": "02:5a:45:00:cc:01"},
		})
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["veth0"] = fakeIface{name: "veth0", linkType: "veth", index: 1, mac: currentMAC, permMAC: "", state: LinkStateUp}

		errs, deferred := applyConfigPass(&ifaceConfig{Backend: "kernel"}, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("startup apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["veth0"].mac; got != currentMAC {
			t.Fatalf("veth0 mac changed to %q on stale boot-id, want unchanged %q", got, currentMAC)
		}
		if len(b.macCalls) > 0 {
			t.Fatalf("unexpected SetMACAddress calls on stale boot-id: %+v", b.macCalls)
		}
		if snap, ok := loadMACSnapshotForTest(t); ok && len(snap.Devices) > 0 {
			t.Fatalf("stale snapshot should be discarded, got %+v", snap)
		}
	})
}

func TestApplyMACRestoreRolledBack(t *testing.T) {
	// VALIDATES: AC-4 -- when a commit removing mac address fails at a later
	// step, rollback puts the overridden MAC back and retains the snapshot.
	// PREVENTS: Losing the pre-override snapshot or leaving a partially
	// restored MAC after a failed commit.
	setupMACTestStore(t, "boot-rb")
	const orig = "02:5a:45:00:cd:01"
	const override = "02:5a:45:00:cd:aa"
	b := newMACRecordingBackend()
	b.ensureMaps()
	b.ifaces["veth0"] = fakeIface{name: "veth0", linkType: "veth", index: 1, mac: orig, permMAC: "", state: LinkStateUp}

	cfgA := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "veth0", MACAddress: override}}}
	errs, deferred := applyConfigPass(cfgA, nil, b)
	if deferred || len(errs) > 0 {
		t.Fatalf("initial apply failed: deferred=%v errs=%v", deferred, errs)
	}

	b.failAddAddr = "198.51.100.1/24"
	cfgFail := &ifaceConfig{
		Backend: "kernel",
		Ethernet: []ifaceEntry{{
			Name: "veth0",
			Units: []unitEntry{{
				Label:     "0",
				Addresses: []string{"198.51.100.1/24"},
			}},
		}},
	}
	errs, _ = applyConfigPass(cfgFail, cfgA, b)
	if len(errs) == 0 {
		t.Fatalf("expected apply failure from injected AddAddress error")
	}
	if got := b.ifaces["veth0"].mac; got != override {
		t.Fatalf("veth0 mac after rollback = %q, want configured %q", got, override)
	}
	snap, ok := loadMACSnapshotForTest(t)
	if !ok || snap.Devices["veth0"] != orig {
		t.Fatalf("snapshot after rollback = (%+v, ok=%v), want veth0=%q retained", snap, ok, orig)
	}
}

func TestApplyMACRestoreBondMemberRelease(t *testing.T) {
	// VALIDATES: AC-6 -- releasing a bond member restores its PermanentMAC
	// after BondDelMember unless the member keeps an explicit mac address or
	// moves into another bond in the same commit.
	// PREVENTS: Released bond members retaining a bond/overridden MAC or
	// flashing the permanent MAC before release or during bond-to-bond moves.
	t.Run("restores-permanent-mac-on-release", func(t *testing.T) {
		setupMACTestStore(t, "boot-bond")
		const perm = "02:5a:45:00:ce:01"
		const overridden = "02:5a:45:00:ce:99"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["bond0"] = fakeIface{name: "bond0", linkType: TypeBond, index: 10, state: LinkStateUp}
		b.ifaces["eth1"] = fakeIface{name: "eth1", linkType: "device", index: 1, masterIndex: 10, mac: overridden, permMAC: perm, state: LinkStateDown}
		b.bondInfos["bond0"] = &BondInfo{Mode: "802.3ad", HashPolicy: "layer2+3", LACPRate: "slow", LACPMode: "active", SystemPriority: 65535, LACPSelect: "stable"}

		prev := &ifaceConfig{
			Backend:  "kernel",
			Ethernet: []ifaceEntry{{Name: "eth1"}},
			Bond:     []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"eth1"}}},
		}
		desired := &ifaceConfig{
			Backend:  "kernel",
			Ethernet: []ifaceEntry{{Name: "eth1"}},
			Bond:     []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0")}},
		}
		errs, deferred := applyConfigPass(desired, prev, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("bond release apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["eth1"].mac; got != perm {
			t.Fatalf("released eth1 mac = %q, want permanent %q", got, perm)
		}
		delIdx := -1
		macIdx := -1
		wantMACOp := "set-mac:eth1:" + perm
		for i, op := range b.ops {
			if op == "bond-del:eth1" {
				delIdx = i
			}
			if op == wantMACOp && macIdx < 0 {
				macIdx = i
			}
		}
		if delIdx < 0 || macIdx < 0 || macIdx < delIdx {
			t.Fatalf("expected bond-del:eth1 before %s in ops=%v", wantMACOp, b.ops)
		}
	})

	t.Run("keeps-explicit-mac-on-release", func(t *testing.T) {
		setupMACTestStore(t, "boot-bond")
		const perm = "02:5a:45:00:ce:01"
		const overridden = "02:5a:45:00:ce:99"
		const explicit = "02:5a:45:00:ce:77"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["bond0"] = fakeIface{name: "bond0", linkType: TypeBond, index: 10, state: LinkStateUp}
		b.ifaces["eth1"] = fakeIface{name: "eth1", linkType: "device", index: 1, masterIndex: 10, mac: overridden, permMAC: perm, state: LinkStateDown}
		b.bondInfos["bond0"] = &BondInfo{Mode: "802.3ad", HashPolicy: "layer2+3", LACPRate: "slow", LACPMode: "active", SystemPriority: 65535, LACPSelect: "stable"}

		prev := &ifaceConfig{
			Backend:  "kernel",
			Ethernet: []ifaceEntry{{Name: "eth1"}},
			Bond:     []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"eth1"}}},
		}
		desired := &ifaceConfig{
			Backend:  "kernel",
			Ethernet: []ifaceEntry{{Name: "eth1", MACAddress: explicit}},
			Bond:     []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0")}},
		}
		errs, deferred := applyConfigPass(desired, prev, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("bond release apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["eth1"].mac; got != explicit {
			t.Fatalf("released eth1 mac = %q, want explicit %q", got, explicit)
		}
		for _, call := range b.macCalls {
			if call.name == "eth1" && call.mac == perm {
				t.Fatalf("unexpected permanent MAC write while explicit mac configured: %+v", b.macCalls)
			}
		}
	})

	t.Run("skips-restore-when-moved-to-other-bond", func(t *testing.T) {
		setupMACTestStore(t, "boot-bond")
		const perm = "02:5a:45:00:ce:01"
		const overridden = "02:5a:45:00:ce:99"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["bond0"] = fakeIface{name: "bond0", linkType: TypeBond, index: 10, state: LinkStateUp}
		b.ifaces["bond1"] = fakeIface{name: "bond1", linkType: TypeBond, index: 20, state: LinkStateUp}
		b.ifaces["eth1"] = fakeIface{name: "eth1", linkType: "device", index: 1, masterIndex: 10, mac: overridden, permMAC: perm, state: LinkStateDown}
		b.bondInfos["bond0"] = &BondInfo{Mode: "802.3ad", HashPolicy: "layer2+3", LACPRate: "slow", LACPMode: "active", SystemPriority: 65535, LACPSelect: "stable"}
		b.bondInfos["bond1"] = &BondInfo{Mode: "802.3ad", HashPolicy: "layer2+3", LACPRate: "slow", LACPMode: "active", SystemPriority: 65535, LACPSelect: "stable"}

		prev := &ifaceConfig{
			Backend:  "kernel",
			Ethernet: []ifaceEntry{{Name: "eth1"}},
			Bond: []bondEntry{
				{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"eth1"}},
				{Name: "bond1", Spec: defaultBondSpec("bond1")},
			},
		}
		desired := &ifaceConfig{
			Backend:  "kernel",
			Ethernet: []ifaceEntry{{Name: "eth1"}},
			Bond: []bondEntry{
				{Name: "bond0", Spec: defaultBondSpec("bond0")},
				{Name: "bond1", Spec: defaultBondSpec("bond1"), Members: []string{"eth1"}},
			},
		}
		errs, deferred := applyConfigPass(desired, prev, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("bond move apply failed: deferred=%v errs=%v", deferred, errs)
		}
		if len(b.macCalls) > 0 {
			t.Fatalf("unexpected SetMACAddress calls during bond-to-bond move: %+v", b.macCalls)
		}
	})
}

func TestApplyMACRestoreSDKStateUnavailable(t *testing.T) {
	// VALIDATES: When ifaceStatePlugin is installed after OnStarted, an RPC
	// StateUnavailable result from the daemon matches the in-process statestore
	// fallback (does not fail a live reload setting mac address on a virtual
	// device), while StatePersistFailed still fails the apply.
	// PREVENTS: Live reloads failing on storeless daemons after OnStarted
	// installs the SDK plugin handle (code-1).
	installBridgeStatus := func(t *testing.T, status rpc.StateStatus) {
		t.Helper()
		bridge := rpc.NewDirectBridge()
		bridge.SetDispatchRPC(func(_ context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
			return json.Marshal(rpc.StateOutput{
				Status:  status,
				Message: string(status),
			})
		})
		bridge.SetReady()
		pluginEnd, engineEnd := net.Pipe()
		t.Cleanup(func() {
			_ = pluginEnd.Close()
			_ = engineEnd.Close()
		})
		p := sdk.NewWithConn(componentNameInterface, rpc.NewBridgedConn(pluginEnd, bridge))
		setIfaceStatePlugin(p)
		t.Cleanup(func() {
			setIfaceStatePlugin(nil)
		})
	}

	t.Run("unavailable-allows-reload-override", func(t *testing.T) {
		setupMACTestStore(t, "boot-sdk")
		installBridgeStatus(t, rpc.StateUnavailable)
		const orig = "02:5a:45:00:cf:01"
		const override = "02:5a:45:00:cf:aa"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["veth0"] = fakeIface{name: "veth0", linkType: "veth", index: 1, mac: orig, permMAC: "", state: LinkStateUp}

		cfg := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "veth0", MACAddress: override}}}
		errs, deferred := applyConfigPass(cfg, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("expected StateUnavailable reload to succeed, got deferred=%v errs=%v", deferred, errs)
		}
		if got := b.ifaces["veth0"].mac; got != override {
			t.Fatalf("veth0 mac = %q, want %q", got, override)
		}
		if _, _, readErr := stateReadKey(zefs.KeyIfaceOriginalMAC.Pattern); !errors.Is(readErr, statestore.ErrUnavailable) {
			t.Fatalf("stateReadKey with StateUnavailable err = %v, want statestore.ErrUnavailable", readErr)
		}
		if err := stateRemoveKey(zefs.KeyIfaceOriginalMAC.Pattern); err != nil {
			t.Fatalf("stateRemoveKey with StateUnavailable returned error: %v", err)
		}
	})

	t.Run("persist-failed-still-refuses-override", func(t *testing.T) {
		setupMACTestStore(t, "boot-sdk")
		installBridgeStatus(t, rpc.StatePersistFailed)
		const orig = "02:5a:45:00:cf:02"
		const override = "02:5a:45:00:cf:bb"
		b := newMACRecordingBackend()
		b.ensureMaps()
		b.ifaces["veth0"] = fakeIface{name: "veth0", linkType: "veth", index: 1, mac: orig, permMAC: "", state: LinkStateUp}

		cfg := &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "veth0", MACAddress: override}}}
		errs, _ := applyConfigPass(cfg, nil, b)
		if len(errs) == 0 {
			t.Fatalf("expected StatePersistFailed to fail record original mac step")
		}
		if stateErr, ok := errors.AsType[*rpc.StateError](errs[0]); !ok || stateErr.Status != rpc.StatePersistFailed {
			t.Fatalf("expected *rpc.StateError with status %q, got %v", rpc.StatePersistFailed, errs[0])
		}
		if got := b.ifaces["veth0"].mac; got != orig {
			t.Fatalf("veth0 mac changed to %q despite StatePersistFailed, want %q", got, orig)
		}
	})
}
