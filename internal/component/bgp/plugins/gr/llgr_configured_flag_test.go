// Related: gr_llgr.go -- parseLLGRCapValue
// RFC: standards/rfc/short/rfc9494.md -- Section 3.1, the F bit

package gr

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Goal: the configuration claims no preserved forwarding state.
// Method: build code 71 for two families and read the Flags octet of each tuple.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-12 (a). RFC 9494 Section 3.1:
// "When set (value 1), the bit indicates that the state has been preserved."
// PREVENTS: a first start whose code 71 says that it kept its routes.
func TestLLGRConfiguredValueCarriesFClear(t *testing.T) {
	jsonStr := `{"bgp":{"peer":{"192.0.2.1":{"session":{"capability":{"graceful-restart":{"long-lived":{"family":{` +
		`"ipv4/unicast":{"stale-time":3600},"ipv6/unicast":{"stale-time":60}}}}}}}}}}`
	caps := extractLLGRCapabilities(jsonStr)
	require.Len(t, caps, 1)
	payload, err := hex.DecodeString(caps[0].Payload)
	require.NoError(t, err)
	require.Len(t, payload, 14, "two AFI/SAFI tuples")
	assert.Zero(t, payload[3], "Flags of the first family")
	assert.Zero(t, payload[10], "Flags of the second family")
}
