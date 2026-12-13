// Design: docs/architecture/testing/ci-format.md — BGP Wire Expectations
// Related: checker.go — parseExpectRule

package peer

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: only an absent payload leaves a separator after the sequence.
// PREVENTS: losing a final colon from a notification when parsing peer fields.
func TestPeerPayloadColons(t *testing.T) {
	for _, tc := range []struct{ rule, want string }{
		{"action=notification:conn=1:seq=1:text=reason:", "notification:reason:"},
		{"action=notification:conn=1:seq=1:text=reason::", "notification:reason::"},
		{"action=send:conn=1:seq=1:hex=ff:00:", "send:FF00"},
		{"expect=bgp:conn=1:seq=1:hex=ff:00:", "FF00"},
	} {
		_, _, got, err := parseExpectRule(tc.rule)
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
}
