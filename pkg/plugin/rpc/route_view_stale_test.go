// Design: docs/architecture/api/process-protocol.md -- the stale mark of a selected path

package rpc

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AC-1 of spec-bgp-graceful-restart-rfc-defects-1 for a forked system
// RIB: a selected path carries its stale mark over the wire.
// PREVENTS: a forked system RIB that reads a route of the previous run as fresh
// and programs it over the route the kernel retained.
//
// Method: one stale path and one fresh path go through the codec both sides
// use. The fresh one writes no key, so its bytes are those of a daemon with no
// stale route.
func TestRouteViewPathCarriesStaleMark(t *testing.T) {
	for _, stale := range []bool{true, false} {
		data, err := json.Marshal(&RouteViewPath{Protocol: "bgp", NextHop: netip.MustParseAddr("192.0.2.1"), Stale: stale})
		require.NoError(t, err)
		if stale {
			assert.Contains(t, string(data), `"stale":true`)
		} else {
			assert.NotContains(t, string(data), "stale")
		}
		var decoded RouteViewPath
		require.NoError(t, json.Unmarshal(data, &decoded))
		assert.Equal(t, stale, decoded.Stale)
	}
}
