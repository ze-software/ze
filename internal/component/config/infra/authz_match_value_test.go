// Design: docs/architecture/api/commands.md -- where the dispatcher writes a command's values in the line it authorizes
// Related: authz_match_test.go -- storeWithEditMatches, and the config permission strings
// Related: authz_match_bgp_test.go -- the same question for the peer selector

package infra

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The external tests of this package link plugin/all, which brings the modules of
// the commands below.

// TestUnknownMatchEntriesReadsAValueInItsPlace asks whether an entry is compared
// with the line the dispatcher authorizes, where a mandatory value that a word of the
// command names or anchors stands behind that word.
//
// Method: entries on the commands of the real YANG model, one at a time.
//
// VALIDATES: an entry that holds the value, or stops before it, is known; an entry
// that leaves the value out is reported. An entry on a command whose value is
// optional is known without it.
// PREVENTS: no warning on `deny create interface name address`, which covers no line that
// adds an address.
// MUTATION: mark only the leaf named selector as placed in commandForm; the entries
// that leave the value out are then known.
func TestUnknownMatchEntriesReadsAValueInItsPlace(t *testing.T) {
	for _, test := range []struct {
		match string
		known bool
	}{
		{"create interface", true},
		{"create interface name eth0", true},
		{"create interface name eth0 address", true},
		{"create interface name address", false},
		{"create interface dummy", true},
		{"create interface dummy name lo1 unit", true},
		{"update fleet divergence", true},
		{"update fleet divergence name edge-01", true},
		{"update fleet divergence name edge-01 adopt", true},
		{"update fleet divergence name adopt", false},
		{"delete agent skill", true},
		{"delete agent all skill", true},
	} {
		t.Run(test.match, func(t *testing.T) {
			unknown, err := unknownMatchEntries(storeWithEditMatches(t, test.match))

			require.NoError(t, err)
			assert.Equal(t, test.known, len(unknown) == 0)
		})
	}
}
