//go:build linux

package iface

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/test/userns"
)

// deleteOrderBackend wraps Backend to record DeleteInterface call order.
type deleteOrderBackend struct {
	Backend
	deleted []string
}

func (b *deleteOrderBackend) DeleteInterface(name string) error {
	b.deleted = append(b.deleted, name)
	return b.Backend.DeleteInterface(name)
}

func TestIntegrationApplyConfigCreateVLANUnit(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// VALIDATES: config commit with a VLAN unit creates the sub-interface.
	// PREVENTS: regression where applyConfig Phase 2 fails to create VLAN
	// sub-interfaces from the config unit list.
	withNetNS(t, func() {
		b := GetBackend()
		createDummyForTest(t, "parent0")

		cfg := &ifaceConfig{
			Backend: "kernel",
			Dummy: []ifaceEntry{{
				Name: "parent0",
				Units: []unitEntry{
					{Label: "default", Addresses: []string{"10.50.0.1/24"}},
					{Label: "100", VLANID: 100, Addresses: []string{"10.50.100.1/24"}},
				},
			}},
		}
		t.Cleanup(func() { _ = DeleteInterface("parent0.100") })

		if errs := applyConfig(cfg, nil, b); len(errs) > 0 {
			t.Fatalf("applyConfig: %v", errs)
		}

		if !linkExists("parent0") {
			t.Fatal("parent0 should exist after apply")
		}
		if !linkExists("parent0.100") {
			t.Fatal("parent0.100 VLAN sub-interface should exist after apply")
		}
		requireAddress(t, "parent0", "10.50.0.1/24")
		requireAddress(t, "parent0.100", "10.50.100.1/24")
	})
}

func TestIntegrationApplyConfigDeleteVLANUnit(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// VALIDATES: config reload that removes a VLAN unit deletes the sub-interface.
	// PREVENTS: regression where applyConfig Phase 4 fails to reconcile removed
	// VLAN sub-interfaces, or where the parent interface is deleted instead.
	withNetNS(t, func() {
		b := GetBackend()
		createDummyForTest(t, "parent0")

		previous := &ifaceConfig{
			Backend: "kernel",
			Dummy: []ifaceEntry{{
				Name: "parent0",
				Units: []unitEntry{
					{Label: "default", Addresses: []string{"10.50.0.1/24"}},
					{Label: "100", VLANID: 100, Addresses: []string{"10.50.100.1/24"}},
				},
			}},
		}
		t.Cleanup(func() { _ = DeleteInterface("parent0.100") })

		if errs := applyConfig(previous, nil, b); len(errs) > 0 {
			t.Fatalf("applyConfig (initial): %v", errs)
		}
		if !linkExists("parent0.100") {
			t.Fatal("parent0.100 should exist after initial apply")
		}

		current := &ifaceConfig{
			Backend: "kernel",
			Dummy: []ifaceEntry{{
				Name: "parent0",
				Units: []unitEntry{
					{Label: "default", Addresses: []string{"10.50.0.1/24"}},
				},
			}},
		}

		if errs := applyConfig(current, previous, b); len(errs) > 0 {
			t.Fatalf("applyConfig (reload): %v", errs)
		}

		if !linkExists("parent0") {
			t.Fatal("parent interface parent0 must survive unit deletion")
		}
		requireAddress(t, "parent0", "10.50.0.1/24")
		requireNoLink(t, "parent0.100")
	})
}

func TestIntegrationApplyConfigVLANUnitAddressReconcile(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// VALIDATES: config reload that changes addresses on a VLAN unit reconciles
	// correctly (adds new, removes old).
	withNetNS(t, func() {
		b := GetBackend()
		createDummyForTest(t, "parent0")

		previous := &ifaceConfig{
			Backend: "kernel",
			Dummy: []ifaceEntry{{
				Name: "parent0",
				Units: []unitEntry{
					{Label: "200", VLANID: 200, Addresses: []string{"10.60.200.1/24"}},
				},
			}},
		}
		t.Cleanup(func() { _ = DeleteInterface("parent0.200") })

		if errs := applyConfig(previous, nil, b); len(errs) > 0 {
			t.Fatalf("applyConfig (initial): %v", errs)
		}
		requireAddress(t, "parent0.200", "10.60.200.1/24")

		current := &ifaceConfig{
			Backend: "kernel",
			Dummy: []ifaceEntry{{
				Name: "parent0",
				Units: []unitEntry{
					{Label: "200", VLANID: 200, Addresses: []string{"10.60.200.2/24"}},
				},
			}},
		}

		if errs := applyConfig(current, previous, b); len(errs) > 0 {
			t.Fatalf("applyConfig (reload): %v", errs)
		}

		if !linkExists("parent0.200") {
			t.Fatal("parent0.200 should still exist after address change")
		}
		requireAddress(t, "parent0.200", "10.60.200.2/24")
		if hasAddress("parent0.200", "10.60.200.1/24") {
			t.Error("old address 10.60.200.1/24 should have been removed")
		}
	})
}

func TestIntegrationApplyConfigDeleteParentAndVLANs(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	// VALIDATES: Phase 4 pruneOrder deletes removed VLAN sub-interfaces before
	// their removed parent dummy interface on real Linux netlink.
	// PREVENTS: deleting the parent before its VLANs or failing when the parent
	// removal cascades to VLAN sub-interfaces.
	withNetNS(t, func() {
		createDummyForTest(t, "foreign0")
		b := GetBackend()

		previous := &ifaceConfig{
			Backend: "kernel",
			Dummy: []ifaceEntry{
				{
					Name: "parent0",
					Units: []unitEntry{
						{Label: "100", VLANID: 100},
						{Label: "200", VLANID: 200},
					},
				},
				{Name: "keep0"},
			},
		}
		t.Cleanup(func() {
			_ = DeleteInterface("parent0.100")
			_ = DeleteInterface("parent0.200")
			_ = DeleteInterface("parent0")
			_ = DeleteInterface("keep0")
		})

		if errs := applyConfig(previous, nil, b); len(errs) > 0 {
			t.Fatalf("applyConfig (initial): %v", errs)
		}
		for _, name := range []string{"parent0", "parent0.100", "parent0.200", "keep0", "foreign0"} {
			if !linkExists(name) {
				t.Fatalf("%s should exist before reload", name)
			}
		}

		rec := &deleteOrderBackend{Backend: b}
		current := &ifaceConfig{
			Backend: "kernel",
			Dummy:   []ifaceEntry{{Name: "keep0"}},
		}

		if errs := applyConfig(current, previous, rec); len(errs) > 0 {
			t.Fatalf("applyConfig (reload): %v", errs)
		}

		requireNoLink(t, "parent0")
		requireNoLink(t, "parent0.100")
		requireNoLink(t, "parent0.200")
		if !linkExists("keep0") {
			t.Fatal("managed keep0 should remain after reload")
		}
		if !linkExists("foreign0") {
			t.Fatal("unmanaged foreign0 should remain after reload")
		}

		wantDeleted := []string{"parent0.100", "parent0.200", "parent0"}
		if !slices.Equal(rec.deleted, wantDeleted) {
			t.Fatalf("deleted order = %v, want %v", rec.deleted, wantDeleted)
		}
	})
}
