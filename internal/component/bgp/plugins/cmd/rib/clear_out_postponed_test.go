// Design: docs/architecture/api/commands.md -- clear bgp rib out lists the refreshes that wait for an End-of-RIB
// Related: rib.go -- combineClearOutResults, appendPostponedRefreshes
package rib

import (
	"encoding/json"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// TestClearRibOutListsPostponedRefreshes combines the answers of a clear bgp rib
// out that the reactor postponed for one `rib from disable` peer.
//
// VALIDATES: the answer succeeds and lists the peer's family under "postponed",
// after the rows bgp-rib lists, whether bgp-rib answered with a list, answered
// with none, or does not run; an error beside the postponed family still fails.
// PREVENTS: a postponed refresh reported as a failed command, a row of bgp-rib
// replaced by the reactor's, and a real failure hidden by a postponed family.
// Break: overwrite the list in appendPostponedRefreshes (first case), drop it from
// clearOutCountsResponse (third), or ignore waits.Failure (last check).
func TestClearRibOutListsPostponedRefreshes(t *testing.T) {
	row := ribevents.NewPostponedRefresh(netip.MustParseAddr("192.0.2.2"), family.IPv4Unicast, ribevents.RefreshPostponedForEndOfRIB)
	waits := &ribevents.PostponedRefreshError{Postponed: []ribevents.PostponedRefresh{row}}
	for _, tc := range []struct {
		name   string
		answer *plugin.Response
		err    error
		listed []string
	}{
		{"bgp-rib lists one", &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(
			`{"resent":3,"refused":0,"peers":1,"postponed":[{"address":"192.0.2.1","family":"ipv4/unicast"}]}`)}, nil,
			[]string{"192.0.2.1", "192.0.2.2"}},
		{"bgp-rib lists none", &plugin.Response{Status: plugin.StatusDone, Data: plugin.RawJSON(
			`{"resent":3,"refused":0,"peers":1}`)}, nil, []string{"192.0.2.2"}},
		{"bgp-rib stopped", nil, plugindispatch.ErrPluginProcessNotRunning, []string{"192.0.2.2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := combineClearOutResults(tc.answer, tc.err, 0, 0, 1, waits)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status)
			encoded, err := json.Marshal(resp.Data)
			require.NoError(t, err)
			var answer struct {
				Postponed []ribevents.PostponedRefresh `json:"postponed"`
			}
			require.NoError(t, json.Unmarshal(encoded, &answer))
			var listed []string
			for _, postponed := range answer.Postponed {
				listed = append(listed, postponed.Address)
			}
			require.Equal(t, tc.listed, listed)
			require.Equal(t, row, answer.Postponed[len(answer.Postponed)-1])
		})
	}

	failure := errors.New("reactor resend failed")
	resp, err := combineClearOutResults(&plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{}}, nil, 0, 0, 1,
		&ribevents.PostponedRefreshError{Postponed: waits.Postponed, Failure: failure})
	require.ErrorIs(t, err, failure)
	require.Equal(t, plugin.StatusError, resp.Status)
	require.Contains(t, resp.Error, "192.0.2.2 ipv4/unicast is postponed")
	require.Contains(t, resp.Error, "reactor resend failed")
}
