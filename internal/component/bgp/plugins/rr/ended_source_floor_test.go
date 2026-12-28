// Design: docs/architecture/plugin/rib-storage-design.md -- receive validation gate

package rr

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestEndedSourceOwesNoReceiveProgress replays and offers a route whose source
// is up, and one a graceful restart retained after the source's session ended.
//
// VALIDATES: a query for a live source names the UPDATE the store must have
// applied, one for an ended source names none, and both routes are sent.
// PREVENTS: the store refusing the query for an ended source, which stopped the
// whole replay of a client that connected during a graceful restart.
func TestEndedSourceOwesNoReceiveProgress(t *testing.T) {
	const gate = "test-eligibility"
	for _, tc := range []struct {
		name  string
		live  bool
		floor uint64
	}{
		{name: "live source", live: true, floor: 401},
		{name: "retained route of an ended source", live: false, floor: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr, source, destination, route := newRRTestOfferFixture(t)
			rr.receiveGate = gate
			if !tc.live {
				rr.peers[source].Up = false
				rr.peers[source].DownSeen = true
				for key, info := range rr.withdrawals[source.address.String()] {
					info.Retained = true
					rr.withdrawals[source.address.String()][key] = info
				}
			}
			var floors []uint64
			rr.dispatchCommandHook = func(_ context.Context, command string, args []string) (string, json.RawMessage, error) {
				if command != gate {
					return statusDone, rrOfferReplayPageJSON(t, route), nil
				}
				var request ribevents.EligibilityRequest
				if err := json.Unmarshal([]byte(args[0]), &request); err != nil {
					return "", nil, err
				}
				floors = append(floors, request.Queries[0].AfterMsgID)
				// bgp-adj-rib-in tracks the progress of live sources alone.
				if !tc.live && request.Queries[0].AfterMsgID != 0 {
					return "", nil, errors.New("eligibility original source is no longer live")
				}
				answer, err := json.Marshal(ribevents.EligibilityAnswer{Answers: []bool{true}})
				return statusDone, answer, err
			}

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			admitted, err := rr.admitStoredRoute(ctx, route)
			require.NoError(t, err)
			require.True(t, admitted, "the peer-up replay sends the route")
			rr.forwards.leave()

			offer, err := rr.handleCurrentExportOffer(ctx, rrOfferTestInput(destination.address.String(), destination.owner, 502, family.IPv4Unicast, []byte{24, 198, 51, 100}))
			require.NoError(t, err)
			require.Equal(t, rpc.CurrentExportOfferOffered, offer.Status, "a restore is offered the route")
			require.Equal(t, []uint64{tc.floor, tc.floor}, floors)
		})
	}
}
