package rpc

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStoredRouteReadsNoHexMembers decodes a stored route as a plugin built
// before the fields became bytes would send it. Its hex text is valid base64
// too, so only the member names tell the two forms apart.
//
// VALIDATES: the hex members fill none of the byte fields. The route is left
// with no NLRI, which the relay refuses (reactor,
// TestRelayStoredRouteRejectsMalformedInput).
// PREVENTS: an old plugin's text being relayed as if it were route bytes.
func TestStoredRouteReadsNoHexMembers(t *testing.T) {
	const old = `{"source-peer":"192.0.2.1","family":"ipv4/unicast",` +
		`"attr-hex":"40010100","next-hop-hex":"0a000001","nlri-hex":"180a0000"}`

	var route StoredRoute
	require.NoError(t, json.Unmarshal([]byte(old), &route))
	require.Equal(t, "192.0.2.1", route.SourcePeer, "the rest of the message is read")
	require.Empty(t, route.Attr)
	require.Empty(t, route.NextHop)
	require.Empty(t, route.NLRI)
}
