package locatororigin

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

// VALIDATES: AC-4 — overlapping SRv6 locator prefix and SID in default and VRF
// red are stored and resolved independently by (network-instance, source),
// Snapshot omits network-instance in JSON for default and retains it for red,
// ClearSourceInInstance removes only the named instance, and ClearSource
// removes all instances owned by a stopped source.
// PREVENTS: SRv6 locator snapshots from one VRF overwriting or matching a SID
// resolved in another VRF.
func TestIndexOverlappingSIDAcrossInstances(t *testing.T) {
	idx := NewIndex()
	pfx := netip.MustParsePrefix("2001:db8:1::/48")
	sid := netip.MustParseAddr("2001:db8:1::1")
	addrDef := netip.MustParseAddr("2001:db8:a::1")
	addrRed := netip.MustParseAddr("2001:db8:b::1")

	snapDef := &Snapshot{
		Source:     "isis",
		Generation: 1,
		Active:     true,
		Entries: []LocatorEntry{{
			Prefix:     pfx,
			Known:      true,
			Originator: "pe-default",
			Addresses:  []netip.Addr{addrDef},
		}},
	}
	snapRed := &Snapshot{
		Source:          "isis",
		NetworkInstance: "red",
		Generation:      1,
		Active:          true,
		Entries: []LocatorEntry{{
			Prefix:     pfx,
			Known:      true,
			Originator: "pe-red",
			Addresses:  []netip.Addr{addrRed},
		}},
	}

	if !idx.ApplySnapshot(snapDef) {
		t.Fatal("ApplySnapshot(default) returned false")
	}
	if !idx.ApplySnapshot(snapRed) {
		t.Fatal("ApplySnapshot(red) returned false")
	}

	resDef := idx.Resolve(sid)
	if !resDef.Known || resDef.Originator != "pe-default" {
		t.Fatalf("Resolve(default) = %+v, want Known originator pe-default", resDef)
	}
	resDefNamed := idx.ResolveInInstance("default", sid)
	if !resDefNamed.Known || resDefNamed.Originator != "pe-default" {
		t.Fatalf("ResolveInInstance(default) = %+v, want Known originator pe-default", resDefNamed)
	}
	resRed := idx.ResolveInInstance("red", sid)
	if !resRed.Known || resRed.Originator != "pe-red" {
		t.Fatalf("ResolveInInstance(red) = %+v, want Known originator pe-red", resRed)
	}
	resBlue := idx.ResolveInInstance("blue", sid)
	if resBlue.Known || resBlue.ReasonClass != ReasonNoActiveSource {
		t.Fatalf("ResolveInInstance(blue) = %+v, want ReasonNoActiveSource", resBlue)
	}

	// JSON omits network-instance for default and preserves it for red.
	defWire, err := json.Marshal(snapDef)
	if err != nil {
		t.Fatalf("marshal default snapshot: %v", err)
	}
	if strings.Contains(string(defWire), `"network-instance"`) {
		t.Errorf("default snapshot JSON must omit network-instance, got %s", defWire)
	}
	redWire, err := json.Marshal(snapRed)
	if err != nil {
		t.Fatalf("marshal red snapshot: %v", err)
	}
	if !strings.Contains(string(redWire), `"network-instance":"red"`) {
		t.Errorf("red snapshot JSON must include network-instance=red, got %s", redWire)
	}
	var roundTripped Snapshot
	if err := json.Unmarshal(redWire, &roundTripped); err != nil {
		t.Fatalf("unmarshal red snapshot: %v", err)
	}
	if roundTripped.NetworkInstance != "red" {
		t.Errorf("round-tripped NetworkInstance = %q, want red", roundTripped.NetworkInstance)
	}

	// ClearSourceInInstance removes only red.
	idx.ClearSourceInInstance("red", "isis")
	if got := idx.ResolveInInstance("red", sid); got.Known || got.ReasonClass != ReasonNoActiveSource {
		t.Errorf("red after ClearSourceInInstance = %+v, want ReasonNoActiveSource", got)
	}
	if got := idx.Resolve(sid); !got.Known || got.Originator != "pe-default" {
		t.Errorf("default after ClearSourceInInstance(red) = %+v, want pe-default", got)
	}

	// Re-add red and prove ClearSource clears all instances for the stopped source.
	if !idx.ApplySnapshot(snapRed) {
		t.Fatal("re-apply red snapshot returned false")
	}
	idx.ClearSource("isis")
	if got := idx.Resolve(sid); got.Known || got.ReasonClass != ReasonNoActiveSource {
		t.Errorf("default after ClearSource = %+v, want ReasonNoActiveSource", got)
	}
	if got := idx.ResolveInInstance("red", sid); got.Known || got.ReasonClass != ReasonNoActiveSource {
		t.Errorf("red after ClearSource = %+v, want ReasonNoActiveSource", got)
	}
}
