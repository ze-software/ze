//go:build integration && linux

// Design: docs/features/interfaces.md -- Restoring the original MTU on kernel links
// Related: mtu_restore.go -- restoreRemovedMTUs
// Related: config_apply_mtu_restore_test.go -- host unit tests of the same behavior

package iface

import (
	"testing"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/test/userns"
)

// TestIntegrationMTURestoredWhenRemoved proves the restore on real links, where
// the kernel caps a VLAN when its parent falls and refuses one above it.
func TestIntegrationMTURestoredWhenRemoved(t *testing.T) {
	// VALIDATES: a reload that deletes mtu returns the device, a VLAN that
	// existed before Ze and a VLAN Ze created to the MTU each should have,
	// whether mtu had raised or lowered them.
	// PREVENTS: a removed mtu staying on kernel links until reboot.
	if !userns.Enter(t) {
		return
	}
	for name, configured := range map[string]int{"raised": 4000, "lowered": 1300} {
		t.Run(name, func(t *testing.T) {
			withNetNS(t, func() {
				bs, err := storage.Create(t.TempDir())
				if err != nil {
					t.Fatalf("storage.Create: %v", err)
				}
				statestore.SetStore(bs)
				t.Cleanup(func() { statestore.SetStore(nil) })

				b := GetBackend()
				createVethForTest(t, "zemtu0", "zemtu0p")
				if err := b.SetMTU("zemtu0", 1600); err != nil {
					t.Fatalf("set the original mtu: %v", err)
				}
				if err := b.CreateVLAN(VLANSpec{Parent: "zemtu0", VLANID: 100}); err != nil {
					t.Fatalf("create the VLAN Ze adopts: %v", err)
				}
				if err := b.SetMTU("zemtu0.100", 1500); err != nil {
					t.Fatalf("set the VLAN's original mtu: %v", err)
				}

				config := func(mtu int) *ifaceConfig {
					return &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{
						Name: "zemtu0",
						MTU:  mtu,
						Units: []unitEntry{
							{Label: "100", VLANID: 100},
							{Label: "200", VLANID: 200},
						},
					}}}
				}
				requireMTU := func(when, device string, want int) {
					t.Helper()
					link, err := b.GetLink(device)
					if err != nil {
						t.Fatalf("%s: read %s: %v", when, device, err)
					}
					if link.MTU != want {
						t.Fatalf("%s: %s mtu = %d, want %d", when, device, link.MTU, want)
					}
				}

				set := config(configured)
				if errs, deferred := applyConfigPass(set, nil, b); deferred || len(errs) > 0 {
					t.Fatalf("apply mtu: deferred=%v errs=%v", deferred, errs)
				}
				for _, device := range []string{"zemtu0", "zemtu0.100", "zemtu0.200"} {
					requireMTU("mtu set", device, configured)
				}
				if errs, deferred := applyConfigPass(config(0), set, b); deferred || len(errs) > 0 {
					t.Fatalf("remove mtu: deferred=%v errs=%v", deferred, errs)
				}
				requireMTU("mtu removed", "zemtu0", 1600)
				requireMTU("mtu removed", "zemtu0.100", 1500)
				requireMTU("mtu removed", "zemtu0.200", 1600)
			})
		})
	}
}

// TestIntegrationMTURestoredAfterBondRelease proves the restore of a port whose
// mtu was deleted as it joined a bond. The kernel gives a released port the MTU
// it joined with, which is the one Ze had configured.
func TestIntegrationMTURestoredAfterBondRelease(t *testing.T) {
	// VALIDATES: the port ends at its original MTU after the bond releases it.
	// PREVENTS: the port keeping the deleted mtu until reboot.
	if !userns.Enter(t) {
		return
	}
	withNetNS(t, func() {
		bs, err := storage.Create(t.TempDir())
		if err != nil {
			t.Fatalf("storage.Create: %v", err)
		}
		statestore.SetStore(bs)
		t.Cleanup(func() { statestore.SetStore(nil) })

		b := GetBackend()
		createVethForTest(t, "zemtu1", "zemtu1p")
		t.Cleanup(func() { _ = DeleteInterface("zemtub0") })

		config := func(mtu int, bonds ...bondEntry) *ifaceConfig {
			return &ifaceConfig{Backend: "kernel", Ethernet: []ifaceEntry{{Name: "zemtu1", MTU: mtu}}, Bond: bonds}
		}
		bond := func(members ...string) bondEntry {
			return bondEntry{Name: "zemtub0", Spec: defaultBondSpec("zemtub0"), Members: members}
		}
		steps := []struct {
			name string
			cfg  *ifaceConfig
			want int
		}{
			{"mtu set", config(4000), 4000},
			{"joined the bond", config(0, bond("zemtu1")), 1500},
			{"released", config(0, bond()), 1500},
		}
		var previous *ifaceConfig
		for _, step := range steps {
			if errs, deferred := applyConfigPass(step.cfg, previous, b); deferred || len(errs) > 0 {
				t.Fatalf("%s: deferred=%v errs=%v", step.name, deferred, errs)
			}
			previous = step.cfg
			link, err := b.GetLink("zemtu1")
			if err != nil {
				t.Fatalf("%s: read zemtu1: %v", step.name, err)
			}
			if link.MTU != step.want {
				t.Fatalf("%s: zemtu1 mtu = %d, want %d", step.name, link.MTU, step.want)
			}
		}
	})
}
