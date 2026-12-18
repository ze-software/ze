// Design: docs/architecture/testing/interop.md -- a peer's received route count across an FRR enhanced route refresh.
// Related: check_enhanced_refresh_count_wire.go -- the wire check these tests drive.
//
// Every test here expects requireEnhancedRefreshCountExchange to decode BGP
// OPEN, UPDATE and ROUTE-REFRESH frames, which only the ze_bgp build can
// decode, so this file carries the same gate.

//go:build ze_bgp

package bgp

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

// VALIDATES: the captured session passes only as RFC 7313 orders an enhanced
// refresh FRR answers: one Ze request, then FRR's BoRR, exactly the denied
// routes withdrawn and the kept ones announced, the EoRR, then exactly the
// added routes; no NOTIFICATION from either side.
// Method: hand-built frames of both directions, one correct session and one
// per wrong one.
// PREVENTS: a refresh answered without markers, a policy FRR applied before
// the refresh, a missing or extra withdrawal or announcement inside the
// bracket, added routes counted inside it, and a maximum-prefix Cease passing.
func TestEnhancedRefreshCountWireDiscrimination(t *testing.T) {
	at := func(second int) time.Time { return time.Unix(int64(second), 0) }
	frame := func(kind byte, second int, body ...byte) delayOpenMessage {
		return delayOpenMessage{Type: kind, First: at(second), Complete: at(second), Body: body}
	}
	nlri := func(prefixes []netip.Prefix) []byte {
		var encoded []byte
		for _, prefix := range prefixes {
			octets := prefix.Addr().As4()
			encoded = append(encoded, byte(prefix.Bits()), octets[0], octets[1], octets[2])
		}
		return encoded
	}
	announce := func(second int, prefixes ...netip.Prefix) delayOpenMessage {
		return frame(bgpUpdate, second, append([]byte{0, 0, 0, 4, 64, 1, 1, 0}, nlri(prefixes)...)...)
	}
	withdraw := func(second int, prefixes ...netip.Prefix) delayOpenMessage {
		routes := nlri(prefixes)
		body := append([]byte{0, byte(len(routes))}, routes...)
		return frame(bgpUpdate, second, append(body, 0, 0)...)
	}
	open := frame(bgpOpen, 1, 4, 0xfd, 0xe9, 0, 90, 172, 30, 0, 2, 6, 2, 4, 2, 0, 70, 0)
	plainOpen := frame(bgpOpen, 1, 4, 0xfd, 0xe9, 0, 90, 172, 30, 0, 2, 4, 2, 2, 2, 0)
	keep := frame(bgpKeepalive, 2)
	cease := frame(bgpNotification, 12, 6, 1, 0, 1, 1, 0, 0, 0, 10)
	request := frame(bgpRouteRefresh, 10, 0, 1, 0, 1)
	ze := []delayOpenMessage{open, keep, request}
	originated := slices.Concat(enhancedRefreshKept, enhancedRefreshDenied)
	borr := frame(bgpRouteRefresh, 11, 0, 1, 1, 1)
	eorr := frame(bgpRouteRefresh, 12, 0, 1, 2, 1)
	frr := []delayOpenMessage{
		open, keep, frame(bgpUpdate, 3, 0, 0, 0, 0), announce(4, originated...),
		borr, withdraw(11, enhancedRefreshDenied...), announce(11, enhancedRefreshKept...), eorr,
		announce(13, enhancedRefreshAdded...),
	}
	replace := func(index int, with ...delayOpenMessage) []delayOpenMessage {
		return slices.Concat(frr[:index], with, frr[index+1:])
	}
	tests := []struct {
		name    string
		ze, frr []delayOpenMessage
		want    string
	}{
		{"complete", ze, frr, ""},
		{"policy applied before the refresh", ze, slices.Insert(slices.Clone(frr), 4, withdraw(5, enhancedRefreshDenied...)), "withdrawn before the BoRR"},
		{"route change between request and BoRR", ze, slices.Insert(slices.Clone(frr), 4, announce(10, enhancedRefreshAdded...)), "between Ze's request"},
		{"no BoRR", ze, slices.Concat(frr[:4], frr[7:]), "EoRR preceded its BoRR"},
		{"no EoRR", ze, replace(7), "no EoRR"},
		{"no answer", ze, frr[:4], "no BoRR"},
		{"routes answered without markers", ze, slices.Concat(frr[:4], frr[5:7]), "between Ze's request"},
		{"BoRR before the request", ze, replace(4, frame(bgpRouteRefresh, 9, 0, 1, 1, 1)), "precedes"},
		{"second BoRR", ze, slices.Insert(slices.Clone(frr), 5, borr), "second BoRR"},
		{"second EoRR", ze, slices.Insert(slices.Clone(frr), 8, eorr), "second EoRR"},
		{"a withdrawal missing", ze, replace(5, withdraw(11, enhancedRefreshDenied[:2]...)), "withdrawn inside the refresh: missing [10.74.9.0/24]"},
		{"a denied route re-sent", ze, replace(6, announce(11, slices.Concat(enhancedRefreshKept, enhancedRefreshDenied[:1])...)), "announced inside the refresh: missing [], unexpected [10.74.7.0/24]"},
		{"a kept route withdrawn", ze, replace(5, withdraw(11, slices.Concat(enhancedRefreshDenied, enhancedRefreshKept[:1])...)), "unexpected [10.74.0.0/24]"},
		{"a kept route not re-sent", ze, replace(6, announce(11, enhancedRefreshKept[1:]...)), "missing [10.74.0.0/24]"},
		{"added routes inside the bracket", ze, slices.Concat(frr[:7], frr[8:9], frr[7:8]), "announced after the EoRR"},
		{"added route withdrawn", ze, append(slices.Clone(frr), withdraw(14, enhancedRefreshAdded[:1]...)), "withdrawn after the EoRR"},
		{"Ze sends the maximum-prefix Cease", append(slices.Clone(ze), cease), frr, "NOTIFICATION"},
		{"FRR sends a Cease", ze, append(slices.Clone(frr), cease), "NOTIFICATION"},
		{"no Ze request", ze[:2], frr, "no Ze route refresh request"},
		{"second Ze request", append(slices.Clone(ze), frame(bgpRouteRefresh, 10, 0, 1, 0, 1)), frr, "second route refresh request"},
		{"Ze sends a marker", append(slices.Clone(ze), frame(bgpRouteRefresh, 11, 0, 1, 1, 1)), frr, "want only its normal request"},
		{"FRR sends a request", ze, slices.Insert(slices.Clone(frr), 8, frame(bgpRouteRefresh, 12, 0, 1, 0, 1)), "of its own"},
		{"no Enhanced Route Refresh", []delayOpenMessage{plainOpen, keep, request}, frr, "Enhanced Route Refresh"},
		{"wrong family", ze, replace(4, frame(bgpRouteRefresh, 11, 0, 2, 1, 1)), "family"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := requireEnhancedRefreshCountExchange(tc.ze, tc.frr)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil {
				t.Fatalf("accepted, want a refusal naming %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("refusal %q does not name %q", err, tc.want)
			}
		})
	}
	sent, err := enhancedRefreshEoRRSent(frr)
	if err != nil || !sent {
		t.Fatalf("EoRR in the complete session read as sent=%v, %v", sent, err)
	}
	sent, err = enhancedRefreshEoRRSent(frr[:7])
	if err != nil || sent {
		t.Fatalf("a session cut before the EoRR read as sent=%v, %v", sent, err)
	}

	// tcpdump holds the added routes' UPDATE back for the first read, as it did
	// in the 18 December nightly. The wait reads again rather than let the
	// caller stop the capture there.
	reads := 0
	err = waitEnhancedRefreshExchange(t.Context(), func(context.Context) ([]*delayOpenConnection, error) {
		reads++
		captured := frr
		if reads == 1 {
			captured = frr[:8]
		}
		return []*delayOpenConnection{{Ze: ze, FRR: captured}}, nil
	})
	if err != nil {
		t.Fatalf("a capture that filled on its second read was refused: %v", err)
	}
	if reads != 2 {
		t.Fatalf("the wait read the capture %d times, want 2", reads)
	}
}
