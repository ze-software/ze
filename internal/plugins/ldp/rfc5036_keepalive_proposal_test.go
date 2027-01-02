// RFC: standards/rfc/short/rfc5036.md -- the KeepAlive Time this LSR proposes (Section 3.5.3)
// Design: docs/architecture/ldp/mpls-ldp.md -- LDP plugin
// Related: keepalive_test.go -- proposedKeepalive and testAdjacency, and the configured value on the wire
// Related: rfc5036_test.go -- the same field on receipt
//
// VALIDATES: the KeepAlive Time in the Initialization message Ze sends is never zero, at both
// ends of the range and for a session value outside it.
// PREVENTS: an Initialization that proposes 0, which the peer must refuse.
package ldp

import (
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestSessionKeepaliveBoundaries walks the range RFC 5036 Section 3.5.3 can carry:
// "Two octet unsigned non zero integer". One second and 65535 seconds are proposed
// as written; a value under or over that cannot be encoded, so the session
// proposes the default instead of a truncated number the peer would read as
// another interval.
//
// RFC requirement: RFC5036-3.5.3-1 positive -- the Initialization message SendInit writes
// proposes a KeepAlive Time of 1 for a configured one second and 65535 for 65535 seconds, and
// the default of 60 for a session created with 0 or 65536 seconds, which no configuration gives.
func TestSessionKeepaliveBoundaries(t *testing.T) {
	tests := []struct {
		name       string
		configured time.Duration
		want       uint16
	}{
		{"lowest encodable", time.Second, 1},
		{"highest encodable", keepaliveTimeMax, 65535},
		{"below the range", 0, uint16(DefaultKeepaliveTime.Seconds())},
		{"above the range", keepaliveTimeMax + time.Second, uint16(DefaultKeepaliveTime.Seconds())},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local, peer := net.Pipe()
			defer func() { _ = local.Close() }()
			defer func() { _ = peer.Close() }()

			sessCfg := sessionConfigForAdj([4]byte{10, 0, 0, 1}, tt.configured, testAdjacency())
			sess := NewSession(local, sessCfg, newLIB(), slogutil.DiscardLogger())

			assert.Equal(t, tt.want, proposedKeepalive(t, sess, peer))
		})
	}
}
