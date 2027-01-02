// Design: docs/architecture/l2tp/cpe-1-pppoe-client.md -- the MTU of a PPPoE interface after a renegotiation
// Related: pppoe_client.go -- runSession, which applies each result of the dialer
// Related: pppoe_changes_test.go -- newChangeSession, and every other change of a running session
//
// VALIDATES: the MTU the PPPoE client asks for when the server lowers its MRU
// on a session that is up.
// PREVENTS: an RFC 1332 Section 2.1 claim that rests on the first negotiation,
// whose MTU another statement of runSession sets.

package iface

import (
	"reflect"
	"testing"
	"testing/synctest"
)

// TestRFC1332RenegotiatedClientAsksForTheNewMTU gives a session that came up
// with a size of 1492 a result with the same addresses and a size of 1400.
//
// RFC requirement: RFC1332-2.1-3 negative -- on a PPPoE client session that is up with a negotiated size of 1492, a new result of the dialer with a size of 1400 makes the client ask for an MTU of 1400 once, on the same interface, and change nothing else there. The dialer is a fixture, so this test runs no LCP and sends no packet
func TestRFC1332RenegotiatedClientAsksForTheNewMTU(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newChangeSession(t, &PPPoEClientConfig{})
		h.changes <- changedResult("192.0.2.2", "192.0.2.1", 1400)
		synctest.Wait()
		if want := []changeCall{{op: "mtu", device: "wan", mtu: 1400}}; !reflect.DeepEqual(h.backend.calls, want) {
			t.Fatalf("the client asked for %+v, want %+v", h.backend.calls, want)
		}
	})
}
