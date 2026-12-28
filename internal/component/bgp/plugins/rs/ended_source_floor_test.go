// Design: docs/architecture/plugin/rib-storage-design.md -- receive validation gate

package rs

import (
	"encoding/json"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestEndedSourceOwesNoReceiveProgress offers a route whose source is up, and
// one a graceful restart retained after the source's session ended.
//
// VALIDATES: a query for a live source names the UPDATE the store must have
// applied, one for an ended source names none, and both routes are offered.
// PREVENTS: the store refusing the query for an ended source, so a retained
// route could not be restored.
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
			rs, source, destination, route := newRSTestOfferFixture(t)
			rs.receiveGate = gate
			if !tc.live {
				rs.peers[source].Up = false
				rs.peers[source].downApplied = true
				rs.peers[source].sourceRetained = true
				rs.peers[source].retainedFamilies = map[family.Family]bool{family.IPv4Unicast: true}
				rs.setWithdrawalLocked(source.address.String(), withdrawalKey{owner: source.owner, fam: family.IPv4Unicast, prefix: netip.MustParsePrefix("198.51.100.0/24")}, withdrawalEntry{
					owner: source.owner, connectionID: source.connectionID, sourceReceipt: 901, sourcePolicyEpoch: 3, msgID: 401, retained: true,
				})
			}
			var floors []uint64
			rs.dispatchCommandHook = func(command string, args []string, _ string) (string, json.RawMessage, error) {
				if command != gate {
					return statusDone, rsOfferReplayPageJSON(t, route), nil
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

			offer, err := rs.handleCurrentExportOffer(t.Context(), rsOfferTestInput(destination.address.String(), destination.owner, 502, family.IPv4Unicast, []byte{24, 198, 51, 100}))
			require.NoError(t, err)
			require.Equal(t, rpc.CurrentExportOfferOffered, offer.Status, "a restore is offered the route")
			require.Equal(t, []uint64{tc.floor}, floors)
		})
	}
}
