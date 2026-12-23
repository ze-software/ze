// Design: docs/architecture/api/json-format.md -- Extended Next Hop entries of an OPEN event

package format

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDecodeOpenExtendedNextHopEntries decodes an OPEN with two Extended Next Hop
// instances: IPv4 unicast, then SAFI 257 alone.
//
// VALIDATES: the event lists one entry for each, and SAFI 257 has its own number.
// PREVENTS: SAFI 257 shown as ipv4/unicast, or its instance shown as empty.
// MUTATION: listing Families in place of Tuples gives the second entry no value.
func TestDecodeOpenExtendedNextHopEntries(t *testing.T) {
	body := []byte{4, 0, 1, 0, 90, 192, 0, 2, 1, 18, 2, 16,
		5, 6, 0, 1, 0, 1, 0, 2,
		5, 6, 0, 1, 1, 1, 0, 2}
	require.Equal(t, []DecodedCapability{
		{Code: 5, Name: "extended-nexthop", Value: "ipv4/unicast ipv6"},
		{Code: 5, Name: "extended-nexthop", Value: "ipv4/safi-257 ipv6"},
	}, DecodeOpen(body).Capabilities)
}
