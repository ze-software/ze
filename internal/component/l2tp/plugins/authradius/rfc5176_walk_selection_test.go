// Design: docs/guide/l2tp.md -- how a CoA or Disconnect-Request selects its session
// Related: coa_test.go -- the CoA route fixture

package l2tpauthradius

import (
	"testing"

	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	"github.com/ze-software/ze/internal/component/radius"
)

// TestCoAWalkSelectsL2TPSessionWithoutAcctSessionID names a live L2TP session
// by User-Name and NAS-Port alone. A request with no Acct-Session-Id has no key
// for the registry lookup, so the walk (oneSession over findSessions) is the
// only route that can select the session.
//
// VALIDATES: AC-31, R-19: the walk keeps a CoA proof of its own once a CoA
// naming the issued id takes the registry route: the session the two
// selectors name is selected, the 20M download rate is installed in the
// shaping backend, and the signed answer is CoA-ACK.
// PREVENTS: an L2TP subscriber becoming unreachable by a CoA that names it
// the way RFC 5176 Section 3 allows without an Acct-Session-Id.
// MUTATION: make findSessions answer nothing for a request that carries no
// Acct-Session-Id (its early return testing acctSessID == nil alone): the
// request then draws CoA-NAK 503 and the rate stays at 10M.
// RFC requirement: RFC5176-3.3-1 positive -- a signed CoA-Request carrying
// User-Name and NAS-Port and no Acct-Session-Id selects the live L2TP session
// they name: CoA-ACK accompanies an installed 20M download rate.
func TestCoAWalkSelectsL2TPSessionWithoutAcctSessionID(t *testing.T) {
	f := newCoARouteFixture(t)
	// The session's accounting runs, so its entry holds an issued id the
	// request does not name.
	if !subscriber.DefaultRegistry.SetAcctSessionID(f.l2tpID, "10-20-0123456789abcdef01234567-3") {
		t.Fatal("fixture subscriber left the registry")
	}

	response := f.send(t, radius.CodeCoARequest,
		radius.Attr{Type: radius.AttrUserName, Value: radius.AttrString("alice")},
		radius.Attr{Type: radius.AttrNASPort, Value: radius.AttrUint32(20)},
		radius.Attr{Type: radius.AttrFilterID, Value: radius.AttrString("20mbit")})
	if response.Code != radius.CodeCoAACK {
		t.Fatalf("CoA naming the session by User-Name and NAS-Port: got code %d, want CoA-ACK", response.Code)
	}
	f.wantRate(t, coaRouteL2TPInterface, 20_000_000)
}
