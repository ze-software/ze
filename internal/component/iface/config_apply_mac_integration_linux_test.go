//go:build integration && linux

// Design: docs/features/interfaces.md -- Permanent hardware MAC restoration on kernel NICs
// Related: mac_restore.go -- restoreRemovedMACAddresses and snapshot handling
// Related: config_apply_mac_test.go -- host unit tests for AC-1 through AC-7

package iface

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/test/userns"
	"github.com/ze-software/ze/pkg/zefs"
)

// TestIntegrationMACRestoredToPermanent proves AC-1 (deleting mac address) and
// AC-2 (deleting the whole ethernet entry) restore IFLA_PERM_ADDRESS on a real
// kernel NIC reporting a non-empty PermanentMAC.
//
// It never mutates an AdminStateUp interface (for example QEMU's SSH NIC eth0).
func TestIntegrationMACRestoredToPermanent(t *testing.T) {
	// VALIDATES: AC-1 (leaf removal) and AC-2 (entry deletion) on a real NIC
	// reporting IFLA_PERM_ADDRESS in Linux / QEMU.
	// PREVENTS: Overridden MAC addresses remaining stuck on hardware NICs until
	// reboot after the operator removes mac address or deletes the ethernet entry.
	ensureBackendForIntegration(t)
	b := GetBackend()
	if b == nil {
		t.Fatal("kernel backend was not loaded")
	}

	infos, err := b.ListInterfaces()
	if err != nil {
		t.Fatalf("ListInterfaces: %v", err)
	}

	target := pickPermanentMACInterface(infos)
	if target == nil {
		if created := tryCreateNetdevsim(t, b, infos); created != nil {
			target = created
		}
	}
	if target == nil {
		for i := range infos {
			info := &infos[i]
			if info.PermanentMAC != "" && !sameMAC(info.PermanentMAC, zeroMAC) {
				t.Logf("read-only observation: %s (admin=%v, master=%d) reports PermanentMAC=%s MAC=%s",
					info.Name, info.AdminState, info.MasterIndex, info.PermanentMAC, info.MAC)
			}
		}
		t.Skip("no free admin-down interface reporting IFLA_PERM_ADDRESS is available")
	}

	origMAC := target.MAC
	permMAC := target.PermanentMAC
	if origMAC == "" || sameMAC(origMAC, zeroMAC) {
		origMAC = permMAC
	}

	overrideMAC := "02:5a:45:00:ca:fe"
	if sameMAC(overrideMAC, permMAC) || sameMAC(overrideMAC, origMAC) {
		overrideMAC = "02:5a:45:00:ca:fd"
	}

	bs, err := storage.Create(t.TempDir())
	if err != nil {
		t.Fatalf("storage.Create: %v", err)
	}
	statestore.SetStore(bs)
	t.Cleanup(func() {
		statestore.SetStore(nil)
	})

	t.Cleanup(func() {
		if origMAC != "" {
			if restoreErr := b.SetMACAddress(target.Name, origMAC); restoreErr != nil {
				t.Errorf("cleanup: restore MAC %s on %s: %v", origMAC, target.Name, restoreErr)
			}
		}
		if downErr := b.SetAdminDown(target.Name); downErr != nil {
			t.Errorf("cleanup: restore admin-down on %s: %v", target.Name, downErr)
		}
	})

	cfgOverride := &ifaceConfig{
		Backend: "kernel",
		Ethernet: []ifaceEntry{{
			Name:       target.Name,
			MACAddress: overrideMAC,
		}},
	}

	t.Run("AC-1-leaf-removal-restores-permanent", func(t *testing.T) {
		errs, deferred := applyConfigPass(cfgOverride, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("override apply failed on %s: deferred=%v errs=%v", target.Name, deferred, errs)
		}
		got, macErr := b.GetMACAddress(target.Name)
		if macErr != nil {
			t.Fatalf("GetMACAddress(%s) after override: %v", target.Name, macErr)
		}
		if !sameMAC(got, overrideMAC) {
			t.Fatalf("%s MAC after override = %q, want %q", target.Name, got, overrideMAC)
		}

		cfgLeafRemoved := &ifaceConfig{
			Backend:  "kernel",
			Ethernet: []ifaceEntry{{Name: target.Name}},
		}
		errs, deferred = applyConfigPass(cfgLeafRemoved, cfgOverride, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("leaf-removal apply failed on %s: deferred=%v errs=%v", target.Name, deferred, errs)
		}
		got, macErr = b.GetMACAddress(target.Name)
		if macErr != nil {
			t.Fatalf("GetMACAddress(%s) after leaf removal: %v", target.Name, macErr)
		}
		if !sameMAC(got, permMAC) {
			t.Fatalf("%s MAC after leaf removal = %q, want permanent %q", target.Name, got, permMAC)
		}
	})

	t.Run("AC-2-entry-deletion-restores-permanent", func(t *testing.T) {
		errs, deferred := applyConfigPass(cfgOverride, nil, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("override apply failed on %s: deferred=%v errs=%v", target.Name, deferred, errs)
		}
		got, macErr := b.GetMACAddress(target.Name)
		if macErr != nil {
			t.Fatalf("GetMACAddress(%s) after override: %v", target.Name, macErr)
		}
		if !sameMAC(got, overrideMAC) {
			t.Fatalf("%s MAC after override = %q, want %q", target.Name, got, overrideMAC)
		}

		cfgDeleted := &ifaceConfig{Backend: "kernel"}
		errs, deferred = applyConfigPass(cfgDeleted, cfgOverride, b)
		if deferred || len(errs) > 0 {
			t.Fatalf("entry-delete apply failed on %s: deferred=%v errs=%v", target.Name, deferred, errs)
		}
		got, macErr = b.GetMACAddress(target.Name)
		if macErr != nil {
			t.Fatalf("GetMACAddress(%s) after entry delete: %v", target.Name, macErr)
		}
		if !sameMAC(got, permMAC) {
			t.Fatalf("%s MAC after entry delete = %q, want permanent %q", target.Name, got, permMAC)
		}
	})
}

// TestIntegrationMACRestoredOnKernelVeth exercises boot-scoped snapshot
// persistence, restart restoration, direct A->B override, and bond member
// release restoration on real Linux netlink links in an isolated netns.
func TestIntegrationMACRestoredOnKernelVeth(t *testing.T) {
	// VALIDATES: AC-3 (snapshot restore across restart), AC-5 (direct A->B
	// override), AC-6 (bond member release restores pre-enslavement MAC), and
	// AC-7 (real Linux /proc/sys/kernel/random/boot_id persisted in snapshot).
	// PREVENTS: Virtual interfaces or released bond members retaining overridden
	// or bond-assigned MAC addresses on real Linux netlink.
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		b := GetBackend()
		bs, err := storage.Create(t.TempDir())
		if err != nil {
			t.Fatalf("storage.Create: %v", err)
		}
		statestore.SetStore(bs)
		t.Cleanup(func() {
			statestore.SetStore(nil)
		})

		wantBootID, err := currentBootID()
		if err != nil || wantBootID == "" {
			t.Fatalf("currentBootID() = (%q, %v), want non-empty Linux boot_id", wantBootID, err)
		}

		t.Run("AC-3-AC-7-snapshot-and-restart-restore", func(t *testing.T) {
			createVethForTest(t, "zemv0", "zemv0p")
			const origMAC = "02:5a:45:00:d0:01"
			const macA = "02:5a:45:00:d0:aa"
			const macB = "02:5a:45:00:d0:bb"

			if setErr := b.SetMACAddress("zemv0", origMAC); setErr != nil {
				t.Fatalf("SetMACAddress(zemv0, %s): %v", origMAC, setErr)
			}

			cfgA := &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "zemv0", MACAddress: macA}},
			}
			errs, deferred := applyConfigPass(cfgA, nil, b)
			if deferred || len(errs) > 0 {
				t.Fatalf("override A apply failed: deferred=%v errs=%v", deferred, errs)
			}
			got, macErr := b.GetMACAddress("zemv0")
			if macErr != nil {
				t.Fatalf("GetMACAddress(zemv0) after A: %v", macErr)
			}
			if !sameMAC(got, macA) {
				t.Fatalf("zemv0 MAC after A = %q, want %q", got, macA)
			}

			raw, ok := statestore.Get(zefs.KeyIfaceOriginalMAC.Pattern)
			if !ok {
				t.Fatalf("expected snapshot stored under %s", zefs.KeyIfaceOriginalMAC.Pattern)
			}
			var snap macSnapshotStore
			if unmarshalErr := json.Unmarshal(raw, &snap); unmarshalErr != nil {
				t.Fatalf("unmarshal snapshot: %v", unmarshalErr)
			}
			if snap.BootID != wantBootID {
				t.Fatalf("snapshot boot-id = %q, want %q", snap.BootID, wantBootID)
			}
			if !sameMAC(snap.Devices["zemv0"], origMAC) {
				t.Fatalf("snapshot devices[zemv0] = %q, want %q", snap.Devices["zemv0"], origMAC)
			}

			// AC-5: direct A -> B change keeps B on real kernel veth.
			cfgB := &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "zemv0", MACAddress: macB}},
			}
			errs, deferred = applyConfigPass(cfgB, cfgA, b)
			if deferred || len(errs) > 0 {
				t.Fatalf("override B apply failed: deferred=%v errs=%v", deferred, errs)
			}
			got, macErr = b.GetMACAddress("zemv0")
			if macErr != nil {
				t.Fatalf("GetMACAddress(zemv0) after B: %v", macErr)
			}
			if !sameMAC(got, macB) {
				t.Fatalf("zemv0 MAC after B = %q, want %q", got, macB)
			}

			// AC-3 + AC-7: simulated daemon restart (previous == nil) with mac address removed.
			cfgRemoved := &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "zemv0"}},
			}
			errs, deferred = applyConfigPass(cfgRemoved, nil, b)
			if deferred || len(errs) > 0 {
				t.Fatalf("restart restore apply failed: deferred=%v errs=%v", deferred, errs)
			}
			got, macErr = b.GetMACAddress("zemv0")
			if macErr != nil {
				t.Fatalf("GetMACAddress(zemv0) after restart remove: %v", macErr)
			}
			if !sameMAC(got, origMAC) {
				t.Fatalf("zemv0 MAC after restart remove = %q, want original %q", got, origMAC)
			}
			if rawAfter, stillPresent := statestore.Get(zefs.KeyIfaceOriginalMAC.Pattern); stillPresent {
				var snapAfter macSnapshotStore
				if unmarshalErr := json.Unmarshal(rawAfter, &snapAfter); unmarshalErr != nil {
					t.Fatalf("unmarshal post-restore snapshot: %v", unmarshalErr)
				}
				if _, exists := snapAfter.Devices["zemv0"]; exists {
					t.Fatalf("snapshot entry for zemv0 must be cleared after restore, got %+v", snapAfter)
				}
			}
		})

		t.Run("AC-6-bond-member-release-restores-original", func(t *testing.T) {
			createVethForTest(t, "zemv1", "zemv1p")
			t.Cleanup(func() { _ = DeleteInterface("zembnd0") })
			const origMAC = "02:5a:45:00:d1:01"
			const bondMAC = "02:5a:45:00:d1:10"

			if setErr := b.SetMACAddress("zemv1", origMAC); setErr != nil {
				t.Fatalf("SetMACAddress(zemv1, %s): %v", origMAC, setErr)
			}

			cfgBond := &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "zemv1"}},
				Bond: []bondEntry{{
					Name:       "zembnd0",
					MACAddress: bondMAC,
					Spec:       defaultBondSpec("zembnd0"),
					Members:    []string{"zemv1"},
				}},
			}
			errs, deferred := applyConfigPass(cfgBond, nil, b)
			if deferred || len(errs) > 0 {
				t.Fatalf("bond enslave apply failed: deferred=%v errs=%v", deferred, errs)
			}
			enslavedMAC, macErr := b.GetMACAddress("zemv1")
			if macErr != nil {
				t.Fatalf("GetMACAddress(zemv1) while enslaved: %v", macErr)
			}
			if !sameMAC(enslavedMAC, bondMAC) {
				t.Logf("note: kernel kept zemv1 MAC %s while enslaved (bond MAC %s)", enslavedMAC, bondMAC)
			}

			cfgRelease := &ifaceConfig{
				Backend:  "kernel",
				Ethernet: []ifaceEntry{{Name: "zemv1"}},
				Bond: []bondEntry{{
					Name:       "zembnd0",
					MACAddress: bondMAC,
					Spec:       defaultBondSpec("zembnd0"),
				}},
			}
			errs, deferred = applyConfigPass(cfgRelease, cfgBond, b)
			if deferred || len(errs) > 0 {
				t.Fatalf("bond release apply failed: deferred=%v errs=%v", deferred, errs)
			}
			releasedMAC, macErr := b.GetMACAddress("zemv1")
			if macErr != nil {
				t.Fatalf("GetMACAddress(zemv1) after release: %v", macErr)
			}
			if !sameMAC(releasedMAC, origMAC) {
				t.Fatalf("zemv1 MAC after bond release = %q, want original %q", releasedMAC, origMAC)
			}
		})
	})
}

func tryCreateNetdevsim(t *testing.T, b Backend, before []InterfaceInfo) *InterfaceInfo {
	t.Helper()
	const newDevPath = "/sys/bus/netdevsim/new_device"
	const delDevPath = "/sys/bus/netdevsim/del_device"
	if _, err := os.Stat(newDevPath); err != nil {
		return nil
	}
	var busID int
	for candidate := 9901; candidate < 9950; candidate++ {
		devDir := fmt.Sprintf("/sys/bus/netdevsim/devices/netdevsim%d", candidate)
		if _, err := os.Stat(devDir); os.IsNotExist(err) {
			busID = candidate
			break
		}
	}
	if busID == 0 {
		return nil
	}
	if err := os.WriteFile(newDevPath, []byte(fmt.Sprintf("%d 1\n", busID)), 0); err != nil {
		t.Logf("netdevsim new_device write skipped: %v", err)
		return nil
	}
	t.Cleanup(func() {
		if err := os.WriteFile(delDevPath, []byte(strconv.Itoa(busID)+"\n"), 0); err != nil {
			t.Errorf("cleanup: netdevsim del_device %d: %v", busID, err)
		}
	})
	after, err := b.ListInterfaces()
	if err != nil {
		t.Logf("ListInterfaces after netdevsim create: %v", err)
		return nil
	}
	seen := make(map[string]bool, len(before))
	for i := range before {
		seen[before[i].Name] = true
	}
	for i := range after {
		info := &after[i]
		if seen[info.Name] {
			continue
		}
		if info.AdminState == AdminStateUp {
			continue
		}
		if info.MasterIndex != 0 {
			continue
		}
		if info.PermanentMAC != "" && !sameMAC(info.PermanentMAC, zeroMAC) {
			return info
		}
		t.Logf("netdevsim device %s created with PermanentMAC=%q MAC=%q", info.Name, info.PermanentMAC, info.MAC)
	}
	return nil
}

func pickPermanentMACInterface(infos []InterfaceInfo) *InterfaceInfo {
	for i := range infos {
		info := &infos[i]
		if info.Name == "lo" {
			continue
		}
		if info.Type == "loopback" {
			continue
		}
		if info.MasterIndex != 0 {
			continue
		}
		if info.AdminState == AdminStateUp {
			continue
		}
		if info.PermanentMAC == "" {
			continue
		}
		if sameMAC(info.PermanentMAC, zeroMAC) {
			continue
		}
		return info
	}
	return nil
}
