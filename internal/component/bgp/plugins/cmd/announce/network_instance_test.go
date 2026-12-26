package announce

import (
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// VALIDATES: AC-4 — cmd/announce Registry scopes entries by network-instance so
// overlapping peer selector 192.0.2.2 with identical tags in default and VRF
// "red" stay isolated across List, withdrawTagInInstance,
// withdrawEntryByIDInInstance, and withdrawAllInInstance.
// PREVENTS: withdrawing a tagged or ID-referenced announcement in one VRF from
// retracting an overlapping peer's announcement in another VRF.
func TestRegistryOverlappingPeerAcrossInstances(t *testing.T) {
	withdrawnCount := 0
	reg := NewRegistry(func(_ *selector.Selector, _ types.NLRIBatch, _ plugin.Sender) error {
		withdrawnCount++
		return nil
	})

	sel := selector.ParseDefault("192.0.2.2")
	batch := types.NLRIBatch{Family: family.IPv4Unicast}
	sender := plugin.OperatorSender()

	idDef, err := reg.Announce("mitigation", "ddos", sel, batch, "cli", sender, 0)
	if err != nil {
		t.Fatalf("Announce(default): %v", err)
	}
	idRed, err := reg.AnnounceInInstance("red", "mitigation", "ddos", sel, batch, "cli", sender, 0)
	if err != nil {
		t.Fatalf("AnnounceInInstance(red): %v", err)
	}

	defEntries := reg.List(listFilter{InstanceScoped: true})
	if len(defEntries) != 1 || defEntries[0].ID != idDef || defEntries[0].NetworkInstance != "" {
		t.Fatalf("List(default) = %+v, want only id %d", defEntries, idDef)
	}
	redEntries := reg.List(listFilter{NetworkInstance: "red", InstanceScoped: true})
	if len(redEntries) != 1 || redEntries[0].ID != idRed || redEntries[0].NetworkInstance != "red" {
		t.Fatalf("List(red) = %+v, want only id %d", redEntries, idRed)
	}

	// Cross-instance withdraw by ID must not find default's entry from red.
	found, err := reg.withdrawEntryByIDInInstance("red", "192.0.2.2", idDef)
	if err != nil || found {
		t.Fatalf("withdrawEntryByIDInInstance(red, default-id) = (%v, %v), want (false, nil)", found, err)
	}

	// Withdraw by tag in red removes only red's announcement.
	n, err := reg.withdrawTagInInstance("red", "192.0.2.2", "mitigation", "ddos")
	if err != nil || n != 1 {
		t.Fatalf("withdrawTagInInstance(red) = (%d, %v), want (1, nil)", n, err)
	}
	if reg.Len() != 1 {
		t.Fatalf("reg.Len() after red withdraw = %d, want 1", reg.Len())
	}

	// Default announcement still present and withdrawable from default.
	nDef, err := reg.withdrawAll("192.0.2.2")
	if err != nil || nDef != 1 {
		t.Fatalf("withdrawAll(default) = (%d, %v), want (1, nil)", nDef, err)
	}
	if reg.Len() != 0 {
		t.Fatalf("reg.Len() after default withdraw = %d, want 0", reg.Len())
	}
	if withdrawnCount != 2 {
		t.Fatalf("withdrawnCount = %d, want 2", withdrawnCount)
	}
}
