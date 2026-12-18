// Design: standards/rfc/short/rfc5882.md -- one session per remote system, whatever asks for it
//
// VALIDATES: Canonical marks the local address it chose from the link table
// (LocalDerived), and NamedKey then leaves that address out while Key keeps it.
// An address the client named, and a request Canonical could not complete, are
// not marked. Method: each request goes through Canonical over linkTable.
// PREVENTS: the engine being unable to tell a derived address from a pin.
package api

import (
	"net/netip"
	"testing"
)

func TestNamedKeyLeavesOutADerivedLocal(t *testing.T) {
	peer, local := netip.MustParseAddr("172.30.0.10"), netip.MustParseAddr("172.30.0.2")
	offLink := netip.MustParseAddr("198.51.100.7")
	cases := []struct {
		name      string
		req       SessionRequest
		derived   bool
		wantLocal netip.Addr
		wantNamed netip.Addr
	}{
		{name: "client names neither", req: SessionRequest{Peer: peer}, derived: true, wantLocal: local},
		{name: "client names only its link", req: SessionRequest{Peer: peer, Interface: "eth0"}, derived: true, wantLocal: local},
		{name: "client names only its address", req: SessionRequest{Peer: peer, Local: local}, wantLocal: local, wantNamed: local},
		{name: "peer on no connected prefix", req: SessionRequest{Peer: offLink}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.req
			req.Mode = SingleHop
			got := req.Canonical(Topology{Links: linkTable()})
			if got.LocalDerived != tc.derived {
				t.Errorf("LocalDerived = %v, want %v", got.LocalDerived, tc.derived)
			}
			if key := got.Key(); key.Local != tc.wantLocal {
				t.Errorf("Key local = %v, want %v", key.Local, tc.wantLocal)
			}
			named := got.NamedKey()
			if named.Local != tc.wantNamed {
				t.Errorf("NamedKey local = %v, want %v", named.Local, tc.wantNamed)
			}
			if named.Interface != got.Interface {
				t.Errorf("NamedKey interface = %q, want %q", named.Interface, got.Interface)
			}
		})
	}
}
