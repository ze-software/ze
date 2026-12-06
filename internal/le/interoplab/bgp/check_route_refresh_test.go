// Design: docs/architecture/testing/interop.md -- FRR refresh wire discrimination.
// Related: check_route_refresh_wire.go -- the wire check these tests drive.
//
// Every test here expects requireRefreshExchange to decode BGP OPEN, UPDATE
// and ROUTE-REFRESH frames, which only the ze_bgp build can decode, so this
// file carries the same gate.

//go:build ze_bgp

package bgp

import (
	"bytes"
	"slices"
	"testing"
	"time"
)

// VALIDATES: a complete negotiated refresh distinguishes replay from an ordinary
// duplicate and an unchanged FRR table, including coalesced BoRR/UPDATE/EoRR.
func TestRouteRefreshWireDiscrimination(t *testing.T) {
	at := func(second int) time.Time { return time.Unix(int64(second), 0) }
	frame := func(kind byte, second int, body ...byte) delayOpenMessage {
		return delayOpenMessage{Type: kind, First: at(second), Complete: at(second), Body: body}
	}
	open := frame(bgpOpen, 1, 4, 0xfd, 0xe9, 0, 90, 172, 30, 0, 2, 6, 2, 4, 2, 0, 70, 0)
	keep := frame(bgpKeepalive, 2)
	eor := frame(bgpUpdate, 3, 0, 0, 0, 0)
	target := frame(bgpUpdate, 4, 0, 0, 0, 4, 64, 1, 1, 0, 24, 10, 10, 0)
	request := frame(5, 6, 0, 1, 0, 1)
	begin := frame(5, 7, 0, 1, 1, 1)
	replay := frame(bgpUpdate, 7, target.Body...)
	end := frame(5, 7, 0, 1, 2, 1)
	withdraw := frame(bgpUpdate, 8, 0, 4, 24, 10, 10, 0, 0, 0)
	original := []delayOpenMessage{open, keep, eor, target, begin, replay, end}
	peer := []delayOpenMessage{open, keep, request}
	tests := []struct {
		name    string
		ze, frr []delayOpenMessage
		want    string
	}{
		{"complete", original, peer, ""},
		{"unchanged table without request", original[:4], peer[:2], "normal request"},
		{"ordinary duplicate", slices.Insert(slices.Clone(original), 4, target), peer, "before request"},
		{"empty bracket", slices.Delete(slices.Clone(original), 5, 6), peer, "inside refresh"},
		{"late replay", []delayOpenMessage{open, keep, eor, target, begin, end, replay}, peer, "outside refresh"},
		{"withdrawal", append(slices.Clone(original), withdraw), peer, "withdraw"},
		{"no initial End-of-RIB", slices.Delete(slices.Clone(original), 2, 3), peer, "End-of-RIB"},
		{"wrong family", original, []delayOpenMessage{open, keep, frame(5, 6, 0, 2, 0, 1)}, "family"},
		{"missing EoRR", original[:6], peer, "EoRR"},
		{"missing BoRR", slices.Delete(slices.Clone(original), 4, 5), peer, "outside refresh"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := requireRefreshExchange(tc.ze, tc.frr)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !bytes.Contains([]byte(err.Error()), []byte(tc.want)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	for _, side := range []string{"FRR", "Ze"} {
		t.Run("missing enhanced capability "+side, func(t *testing.T) {
			ze, frr := slices.Clone(original), slices.Clone(peer)
			sideFrames := ze
			if side == "FRR" {
				sideFrames = frr
			}
			sideFrames[0].Body = bytes.Replace(open.Body, []byte{70, 0}, []byte{71, 0}, 1)
			if err := requireRefreshExchange(ze, frr); err == nil {
				t.Fatal("accepted one-sided enhanced refresh")
			}
		})
	}
}
