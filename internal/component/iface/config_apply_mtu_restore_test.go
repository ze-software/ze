// Design: docs/features/interfaces.md -- Restoring the original MTU tests
// Related: mtu_restore.go -- original MTU recording and restore
// Related: config_apply.go -- applyConfigPass MTU set and restore calls

package iface

import (
	"fmt"
	"testing"
)

// mtuKernelBackend gives fakeBackend the two MTU rules Linux has for a VLAN:
// lowering a parent caps every VLAN above it, and a VLAN refuses an MTU above
// its parent's (ERANGE).
//
// It gives a bond the rule Linux has for a port: the port takes the bond's MTU
// when it joins, and gets back the one it joined with when it is released.
type mtuKernelBackend struct {
	*fakeBackend
	writes []string
	joined map[string]int
}

func newMTUKernelBackend(ifaces ...fakeIface) *mtuKernelBackend {
	b := &mtuKernelBackend{fakeBackend: &fakeBackend{}}
	b.ensureMaps()
	for _, f := range ifaces {
		b.ifaces[f.name] = f
	}
	return b
}

func (b *mtuKernelBackend) SetMTU(name string, mtu int) error {
	b.writes = append(b.writes, name)
	target := b.ifaces[name]
	for childName, child := range b.ifaces {
		if child.linkType != linkTypeVLAN {
			continue
		}
		if childName == name {
			continue
		}
		if child.parentIndex != target.index {
			continue
		}
		if child.mtu > mtu {
			child.mtu = mtu
			b.ifaces[childName] = child
		}
	}
	if target.linkType == linkTypeVLAN {
		for _, parent := range b.ifaces {
			if parent.index != target.parentIndex {
				continue
			}
			if mtu > parent.mtu {
				return fmt.Errorf("set mtu %d on %s: numerical result out of range", mtu, name)
			}
		}
	}
	return b.fakeBackend.SetMTU(name, mtu)
}

func (b *mtuKernelBackend) BondAddMember(bondName, portName string, spec BondSpec) error {
	port, bond := b.ifaces[portName], b.ifaces[bondName]
	if b.joined == nil {
		b.joined = make(map[string]int)
	}
	b.joined[portName] = port.mtu
	port.mtu = bond.mtu
	port.masterIndex = bond.index
	b.ifaces[portName] = port
	return b.fakeBackend.BondAddMember(bondName, portName, spec)
}

func (b *mtuKernelBackend) BondDelMember(portName string) error {
	port := b.ifaces[portName]
	port.mtu = b.joined[portName]
	port.masterIndex = 0
	b.ifaces[portName] = port
	return b.fakeBackend.BondDelMember(portName)
}

func (b *mtuKernelBackend) requireMTU(t *testing.T, when, name string, want int) {
	t.Helper()
	if got := b.ifaces[name].mtu; got != want {
		t.Fatalf("%s: %s mtu = %d, want %d", when, name, got, want)
	}
}

func applyMTUConfig(t *testing.T, when string, cfg, previous *ifaceConfig, b Backend) {
	t.Helper()
	errs, deferred := applyConfigPass(cfg, previous, b)
	if deferred {
		t.Fatalf("%s: apply deferred", when)
	}
	if len(errs) > 0 {
		t.Fatalf("%s: apply failed: %v", when, errs)
	}
}

func mtuTestConfig(mtu int, vlans ...int) *ifaceConfig {
	entry := ifaceEntry{Name: "eth0", MTU: mtu}
	for _, id := range vlans {
		entry.Units = append(entry.Units, unitEntry{Label: fmt.Sprint(id), VLANID: id})
	}
	return &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{entry}}
}

func mtuTestNIC(mtu int) fakeIface {
	return fakeIface{name: "eth0", linkType: "device", index: 2, mtu: mtu, state: LinkStateUp}
}

func mtuTestVLAN(mtu int) fakeIface {
	return fakeIface{name: "eth0.100", linkType: linkTypeVLAN, index: 3, parentIndex: 2, mtu: mtu, state: LinkStateUp}
}

func TestApplyMTURestoredWhenRemoved(t *testing.T) {
	// VALIDATES: deleting mtu puts back the MTU the device had before Ze first
	// changed it, through several values, a daemon restart, a deleted entry and
	// a removal made while the daemon was stopped.
	// PREVENTS: a removed mtu staying on the device until reboot.
	removed := mtuTestConfig(0)
	tests := []struct {
		name    string
		final   *ifaceConfig
		restart bool
	}{
		{"leaf removed on reload", removed, false},
		{"entry removed on reload", &ifaceConfig{Backend: "kernel"}, false},
		{"leaf removed across a restart", removed, true},
		{"entry removed across a restart", &ifaceConfig{Backend: "kernel"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupMACTestStore(t, "boot-mtu")
			b := newMTUKernelBackend(mtuTestNIC(1600))
			first, second := mtuTestConfig(9000), mtuTestConfig(4000)
			applyMTUConfig(t, "first mtu", first, nil, b)
			applyMTUConfig(t, "second mtu", second, first, b)
			b.requireMTU(t, "second mtu", "eth0", 4000)

			previous := second
			if tt.restart {
				previous = nil
			}
			applyMTUConfig(t, "mtu removed", tt.final, previous, b)
			b.requireMTU(t, "mtu removed", "eth0", 1600)

			// The record is spent: an MTU set by hand afterwards is not Ze's.
			nic := b.ifaces["eth0"]
			nic.mtu = 1400
			b.ifaces["eth0"] = nic
			applyMTUConfig(t, "restart after restore", tt.final, nil, b)
			b.requireMTU(t, "restart after restore", "eth0", 1400)
		})
	}
}

func TestApplyMTURestoredOnVLANs(t *testing.T) {
	// VALIDATES: a removed mtu reaches the VLANs of the entry. One that existed
	// before Ze changed it gets its own MTU back, and one Ze created gets its
	// parent's.
	// PREVENTS: a VLAN left at the removed MTU, above all one Linux capped when
	// its parent was lowered and does not raise again.
	for _, configured := range []int{9000, 1280} {
		t.Run(fmt.Sprintf("mtu %d", configured), func(t *testing.T) {
			setupMACTestStore(t, "boot-mtu")
			b := newMTUKernelBackend(mtuTestNIC(1600), mtuTestVLAN(1500))
			set := mtuTestConfig(configured, 100, 200)
			applyMTUConfig(t, "mtu set", set, nil, b)
			for _, name := range []string{"eth0", "eth0.100", "eth0.200"} {
				b.requireMTU(t, "mtu set", name, configured)
			}
			applyMTUConfig(t, "mtu removed", mtuTestConfig(0, 100, 200), set, b)
			b.requireMTU(t, "mtu removed", "eth0", 1600)
			b.requireMTU(t, "mtu removed", "eth0.100", 1500)
			b.requireMTU(t, "mtu removed", "eth0.200", 1600)
		})
	}
}

func TestApplyMTURestoreRolledBack(t *testing.T) {
	// VALIDATES: a commit that removes mtu and then fails puts the configured
	// MTU back on the device and its VLANs, and a later commit still restores.
	// PREVENTS: a failed commit losing the original MTU, or leaving a VLAN
	// capped because it was put back before its parent.
	for _, configured := range []int{9000, 1280} {
		t.Run(fmt.Sprintf("mtu %d", configured), func(t *testing.T) {
			setupMACTestStore(t, "boot-mtu")
			b := newMTUKernelBackend(mtuTestNIC(1600), mtuTestVLAN(1500))
			set := mtuTestConfig(configured, 100)
			applyMTUConfig(t, "mtu set", set, nil, b)

			const address = "198.51.100.1/24"
			failing := mtuTestConfig(0, 100)
			failing.Ethernet[0].Units[0].Addresses = []string{address}
			b.addAddressErr = map[string]error{addressErrKey("eth0.100", address): fmt.Errorf("injected failure")}
			b.writes = nil
			if errs, _ := applyConfigPass(failing, set, b); len(errs) != 1 {
				t.Fatalf("failing commit errors = %v, want the injected failure alone", errs)
			}
			if len(b.writes) == 0 {
				t.Fatal("the failing commit never wrote an MTU, so its rollback proves nothing")
			}
			b.requireMTU(t, "rolled back", "eth0", configured)
			b.requireMTU(t, "rolled back", "eth0.100", configured)

			applyMTUConfig(t, "mtu removed", mtuTestConfig(0, 100), set, b)
			b.requireMTU(t, "mtu removed", "eth0", 1600)
			b.requireMTU(t, "mtu removed", "eth0.100", 1500)
		})
	}
}

func TestApplyMTURestoreRolledBackWithRemovedVLAN(t *testing.T) {
	// VALIDATES: a failed commit that removed mtu and a VLAN unit together puts
	// the VLAN back at the configured MTU.
	// PREVENTS: the VLAN staying capped at the restored MTU while the running
	// config still asks for the higher one.
	setupMACTestStore(t, "boot-mtu")
	b := newMTUKernelBackend(mtuTestNIC(1600))
	set := mtuTestConfig(9000, 200)
	applyMTUConfig(t, "mtu set", set, nil, b)

	const address = "198.51.100.1/24"
	failing := mtuTestConfig(0)
	failing.Ethernet[0].Units = []unitEntry{{Label: "0", Addresses: []string{address}}}
	b.addAddressErr = map[string]error{addressErrKey("eth0", address): fmt.Errorf("injected failure")}
	if errs, _ := applyConfigPass(failing, set, b); len(errs) != 1 {
		t.Fatalf("failing commit errors = %v, want the injected failure alone", errs)
	}
	b.requireMTU(t, "rolled back", "eth0", 9000)
	b.requireMTU(t, "rolled back", "eth0.200", 9000)
}

func TestApplyMTURestoredOnVLANAddedLater(t *testing.T) {
	// VALIDATES: a VLAN made outside Ze and configured after its parent's mtu
	// gets its own MTU back.
	// PREVENTS: it being taken for a VLAN Ze created, and given its parent's.
	setupMACTestStore(t, "boot-mtu")
	b := newMTUKernelBackend(mtuTestNIC(1600), mtuTestVLAN(1500))
	parentOnly, both := mtuTestConfig(9000), mtuTestConfig(9000, 100)
	applyMTUConfig(t, "mtu set", parentOnly, nil, b)
	applyMTUConfig(t, "unit added", both, parentOnly, b)
	b.requireMTU(t, "unit added", "eth0.100", 9000)
	applyMTUConfig(t, "mtu removed", mtuTestConfig(0, 100), both, b)
	b.requireMTU(t, "mtu removed", "eth0", 1600)
	b.requireMTU(t, "mtu removed", "eth0.100", 1500)
}

func TestApplyMTURestoredAfterBondRelease(t *testing.T) {
	// VALIDATES: a port whose mtu was deleted as it joined a bond gets its
	// original MTU back when the bond releases it.
	// PREVENTS: the port keeping the deleted mtu, which Linux restores on
	// release, because the apply compared a listing taken before the release.
	// The bond's MTU is the port's original, so that listing already matches.
	setupMACTestStore(t, "boot-mtu")
	bond := fakeIface{name: "bond0", linkType: TypeBond, index: 9, mtu: 1600, state: LinkStateUp}
	b := newMTUKernelBackend(mtuTestNIC(1600), bond)
	set := mtuTestConfig(9000)
	applyMTUConfig(t, "mtu set", set, nil, b)

	bonded := mtuTestConfig(0)
	bonded.Bond = []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0"), Members: []string{"eth0"}}}
	applyMTUConfig(t, "joined", bonded, set, b)
	b.requireMTU(t, "joined", "eth0", 1600)

	released := mtuTestConfig(0)
	released.Bond = []bondEntry{{Name: "bond0", Spec: defaultBondSpec("bond0")}}
	applyMTUConfig(t, "released", released, bonded, b)
	b.requireMTU(t, "released", "eth0", 1600)
}

func TestApplyMTULeftAloneWhenNotZeMTU(t *testing.T) {
	// VALIDATES: Ze restores only a device it changed, in the boot it changed
	// it: a device already at the configured MTU, a device replaced under the
	// same name, and a record of an earlier boot are all left alone.
	// PREVENTS: a stale record writing another device's MTU.
	t.Run("already at the configured mtu", func(t *testing.T) {
		setupMACTestStore(t, "boot-mtu")
		b := newMTUKernelBackend(mtuTestNIC(9000))
		set := mtuTestConfig(9000)
		applyMTUConfig(t, "mtu set", set, nil, b)
		applyMTUConfig(t, "mtu removed", mtuTestConfig(0), set, b)
		if len(b.writes) != 0 {
			t.Fatalf("mtu writes = %v, want none", b.writes)
		}
	})
	t.Run("device replaced", func(t *testing.T) {
		setupMACTestStore(t, "boot-mtu")
		b := newMTUKernelBackend(mtuTestNIC(1600))
		set := mtuTestConfig(9000)
		applyMTUConfig(t, "mtu set", set, nil, b)
		replacement := mtuTestNIC(1450)
		replacement.index = 7
		b.ifaces["eth0"] = replacement
		applyMTUConfig(t, "mtu removed", mtuTestConfig(0), set, b)
		b.requireMTU(t, "mtu removed", "eth0", 1450)
	})
	t.Run("record of an earlier boot", func(t *testing.T) {
		setupMACTestStore(t, "boot-old")
		b := newMTUKernelBackend(mtuTestNIC(1600))
		applyMTUConfig(t, "mtu set", mtuTestConfig(9000), nil, b)
		readBootIDFunc = func() (string, error) { return "boot-new", nil }
		nic := mtuTestNIC(1450)
		b.ifaces["eth0"] = nic
		applyMTUConfig(t, "start after reboot", mtuTestConfig(0), nil, b)
		b.requireMTU(t, "start after reboot", "eth0", 1450)
	})
}
