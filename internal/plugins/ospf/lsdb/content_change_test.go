// VALIDATES: RFC 3623 Section 3.2 -- the content-change observer, which ends a graceful
// restart helper's help, fires when the contents of a received LSA differ from the copy it
// replaces (RFC 2328 Section 13.2) and stays silent on a periodic refresh.
// PREVENTS: a neighbor's 30-minute refresh ending the help, and a change missed because only
// part of the LSA was compared.
package lsdb

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func TestContentChangeObserverIgnoresARefresh(t *testing.T) {
	const first = types.InitialSequenceNumber
	base := routerLSA(t, rid("2.2.2.2"), first, 10)
	variant := func(edit func(*packet.LSAHeader), links int, metric types.Metric) packet.LSA {
		body := packet.RouterLSA{}
		for range links {
			body.Links = append(body.Links, packet.RouterLink{LinkID: lsid("10.0.0.0"), LinkData: ip4("255.255.255.0"), Type: packet.RouterLinkTypeStub, Metric: metric})
		}
		h := base.Header
		h.Sequence = first.Next()
		edit(&h)
		return encodeDecodeLSA(t, packet.LSA{Header: h, Router: &body})
	}
	same := func(*packet.LSAHeader) {}

	for _, tc := range []struct {
		name    string
		next    packet.LSA
		changed bool
	}{
		{"periodic refresh", variant(same, 1, 10), false},
		{"body", variant(same, 1, 11), true},
		{"length", variant(same, 2, 10), true},
		{"options", variant(func(h *packet.LSAHeader) { h.Options |= types.OptionO }, 1, 10), true},
		{"flush", variant(func(h *packet.LSAHeader) { h.Age = types.LSAge(types.MaxAge) }, 1, 10), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, _, clock := opaqueOriginateDB(t)
			fired := 0
			db.SetContentChangeObserver(func(types.AreaID, types.LSType) { fired++ })
			receiveOnEth0(t, db, base)
			if fired != 1 {
				t.Fatalf("observer fired %d times for an LSA with no previous copy, want 1", fired)
			}
			clock.Add(10 * time.Second) // past MinLSArrival
			receiveOnEth0(t, db, tc.next)
			got, ok := db.Lookup(area("0.0.0.0"), base.Header.Key())
			if !ok || got.Sequence != first.Next() {
				t.Fatalf("database copy = %+v ok=%v, want the second instance installed", got, ok)
			}
			if changed := fired == 2; changed != tc.changed {
				t.Fatalf("observer fired %d times over both instances, want a change = %v", fired, tc.changed)
			}
		})
	}
}
