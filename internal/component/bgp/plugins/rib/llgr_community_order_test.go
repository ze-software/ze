// Design: docs/architecture/plugin/rib-storage-design.md -- the community on a sent copy
// Related: rib_sent_lifecycle.go -- blockWithCommunity

package rib

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
)

// TestCommunityOnSentCopyHasTheOrderOfTheElection attaches LLGR_STALE to a sent copy
// without COMMUNITIES, and to the stored route that the copy was made from.
//
// VALIDATES: the copy, which a resend sends, and the stored route, which an election
// sends, hold the same bytes, so they have the same digest at the final writer.
// PREVENTS: a marked route that a client of bgp-rr or bgp-rs is sent twice.
func TestCommunityOnSentCopyHasTheOrderOfTheElection(t *testing.T) {
	llgrStale := []byte{0xff, 0xff, 0x00, 0x06}
	base := []byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9, 0x40, 3, 4, 192, 0, 2, 1, 0x40, 5, 4, 0, 0, 0, 100}
	for name, behind := range map[string][]byte{
		"reflected":            {0x80, 9, 4, 192, 0, 2, 9, 0x80, 10, 4, 192, 0, 2, 10},
		"extended communities": {0xc0, 16, 8, 0, 2, 0xfd, 0xe9, 0, 0, 0, 1},
		"large communities":    {0xc0, 32, 12, 0, 0, 0xfd, 0xe9, 0, 0, 0, 1, 0, 0, 0, 2},
		"nothing behind":       nil,
	} {
		t.Run(name, func(t *testing.T) {
			sent := append(bytes.Clone(base), behind...)
			entry, err := storage.ParseAttributes(sent)
			require.NoError(t, err)
			defer func() { entry.Release() }()
			require.True(t, newTestRIBManager(t).attachCommunity(&entry, llgrStale))
			elected, err := entry.ToWireBytes()
			require.NoError(t, err)

			resent, changed, ok := blockWithCommunity(sent, llgrStale)
			require.True(t, ok)
			require.True(t, changed)
			require.Equal(t, elected, resent)
		})
	}
}

// TestNewCommunityLeavesMPReachFirst attaches a community to a copy whose sender put
// MP_REACH_NLRI first, and to one that has it behind a higher type code than 8.
//
// VALIDATES: MP_REACH_NLRI keeps its place, and the community goes before ORIGINATOR_ID.
// PREVENTS: a COMMUNITIES attribute ahead of a leading MP_REACH_NLRI and of ORIGIN.
func TestNewCommunityLeavesMPReachFirst(t *testing.T) {
	community := []byte{0xc0, 8, 4, 0xff, 0xff, 0x00, 0x06}
	reach := []byte{0x80, 14, 5, 0, 2, 1, 0, 0}
	origin := []byte{0x40, 1, 1, 0}
	originator := []byte{0x80, 9, 4, 192, 0, 2, 9}
	for name, tc := range map[string]struct{ sent, want [][]byte }{
		"MP_REACH_NLRI first": {[][]byte{reach, origin, originator}, [][]byte{reach, origin, community, originator}},
		"MP_REACH_NLRI last":  {[][]byte{origin, originator, reach}, [][]byte{origin, community, originator, reach}},
	} {
		t.Run(name, func(t *testing.T) {
			got, changed, ok := blockWithCommunity(bytes.Join(tc.sent, nil), community[3:])
			require.True(t, ok)
			require.True(t, changed)
			require.Equal(t, bytes.Join(tc.want, nil), got)
		})
	}
}
