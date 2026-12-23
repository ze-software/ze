// Design: docs/architecture/wire/capabilities.md -- Extended Next Hop shown by `show bgp decode`

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDecodeOpenShowsWideExtendedNextHopSAFI decodes an OPEN whose Extended Next
// Hop lists SAFI 257 and then IPv4 unicast. The answer crosses both readers: the
// capability is parsed, encoded again, and handed to the bgp-capa decoder.
//
// VALIDATES: both tuples are shown, SAFI 257 with its own number.
// PREVENTS: SAFI 257 shown as ipv4/unicast, or missing from the answer.
// MUTATION: encoding from Families alone drops the first entry. Converting the
// SAFI to 8 bits in the bgp-capa decoder answers ipv4/unicast twice.
func TestDecodeOpenShowsWideExtendedNextHopSAFI(t *testing.T) {
	decoded := decodeOneCapability(t, []byte{5, 12, 0, 1, 1, 1, 0, 2, 0, 1, 0, 1, 0, 2})
	require.Equal(t, "extended-nexthop", decoded["name"])
	require.Equal(t, []any{"ipv4/safi-257->ipv6", "ipv4/unicast->ipv6"}, decoded["value"])
}
