package source

import (
	"net/netip"
	"testing"
)

// VALIDATES: AC-4 — overlapping peer IP 192.0.2.2 in default ("" or "default")
// and VRF "red" receive distinct SourceIDs, distinct Source metadata, and
// independent reverse lookups.
// PREVENTS: identical peer IPs across network instances aliasing onto one
// SourceID in source.Registry.peerIdx.
func TestRegistryOverlappingPeerIPAcrossInstances(t *testing.T) {
	r := NewRegistry()
	ip := netip.MustParseAddr("192.0.2.2")

	idDef := r.RegisterPeer(ip, 65001)
	idDefAlias := r.RegisterPeerInInstance("default", ip, 65001)
	idRed := r.RegisterPeerInInstance("red", ip, 65100)

	if idDef == InvalidSourceID || idRed == InvalidSourceID {
		t.Fatalf("got InvalidSourceID: default=%v red=%v", idDef, idRed)
	}
	if idDefAlias != idDef {
		t.Errorf("RegisterPeerInInstance(\"default\") = %v, want %v", idDefAlias, idDef)
	}
	if idDef == idRed {
		t.Fatalf("overlapping peer 192.0.2.2 aliased onto same SourceID %v", idDef)
	}

	gotDef, okDef := r.LookupPeer(ip)
	if !okDef || gotDef != idDef {
		t.Errorf("LookupPeer = (%v, %v), want (%v, true)", gotDef, okDef, idDef)
	}
	gotDefNamed, okDefNamed := r.LookupPeerInInstance("default", ip)
	if !okDefNamed || gotDefNamed != idDef {
		t.Errorf("LookupPeerInInstance(default) = (%v, %v), want (%v, true)", gotDefNamed, okDefNamed, idDef)
	}
	gotRed, okRed := r.LookupPeerInInstance("red", ip)
	if !okRed || gotRed != idRed {
		t.Errorf("LookupPeerInInstance(red) = (%v, %v), want (%v, true)", gotRed, okRed, idRed)
	}
	gotBlue, okBlue := r.LookupPeerInInstance("blue", ip)
	if okBlue || gotBlue != InvalidSourceID {
		t.Errorf("LookupPeerInInstance(blue) = (%v, %v), want (InvalidSourceID, false)", gotBlue, okBlue)
	}

	srcDef, ok := r.Get(idDef)
	if !ok || srcDef.NetworkInstance != "" || srcDef.PeerAS != 65001 {
		t.Errorf("Get(default) = (%+v, %v), want NetworkInstance=\"\" AS=65001", srcDef, ok)
	}
	if srcDef.String() != "peer:192.0.2.2" {
		t.Errorf("default Source.String() = %q, want peer:192.0.2.2", srcDef.String())
	}

	srcRed, ok := r.Get(idRed)
	if !ok || srcRed.NetworkInstance != "red" || srcRed.PeerAS != 65100 {
		t.Errorf("Get(red) = (%+v, %v), want NetworkInstance=red AS=65100", srcRed, ok)
	}
	if srcRed.String() != "peer:red:192.0.2.2" {
		t.Errorf("red Source.String() = %q, want peer:red:192.0.2.2", srcRed.String())
	}
}
