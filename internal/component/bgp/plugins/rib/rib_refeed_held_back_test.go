// Design: docs/architecture/plugin/rib-storage-design.md -- direct-row refeed past a row the engine held back.
// Related: rib_replay.go -- refeedLocal, refeedLocalRow
// Related: rib_route_left_alone_test.go -- leftAloneCauses, leftAloneAnswer
package rib

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRefeedLocalGoesOnPastHeldBackRow rebuilds two direct rows, and the engine
// leaves the first one alone.
//
// VALIDATES: the second row is offered too, the command succeeds, and its count
// names only the row that was rebuilt.
// PREVENTS: one owed or overtaken row that keeps the old next hop on every later
// direct row of the family, and ends the reactor's pass before the later families.
func TestRefeedLocalGoesOnPastHeldBackRow(t *testing.T) {
	for name, tc := range leftAloneCauses {
		t.Run(name, func(t *testing.T) {
			r, first := ownerExcludedSingleAuxFixture(t)
			second := testRibOutGet(&r.ribOut, 702, family.IPv4Unicast, first)
			// The attributes of the fixture's row, with a pool reference of its own.
			handle, err := pool.RibOut.Intern([]byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1})
			require.NoError(t, err)
			second.AttrHandle, second.MsgID = handle, 1703
			r.ribOut.Set(702, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.102.0/24")}, second)
			var offered []any
			r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
				offered = append(offered, in.Meta[bgptypes.SentOwnerMessageMeta])
				if len(offered) == 1 {
					return leftAloneAnswer(tc.cause)
				}
				return &rpc.UpdateRouteOutput{Announced: 1}, nil
			}
			status, answer, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{
				"192.0.2.70", "owner", "702", "session", "42", "family", "ipv4/unicast",
			})
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
			require.Equal(t, []any{"1702", "1703"}, offered, "each row is offered once")
			result, ok := answer.(map[string]any)
			require.True(t, ok)
			require.Equal(t, 1, result["rebuilt"])
		})
	}
}
