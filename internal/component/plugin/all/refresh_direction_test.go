// Design: docs/architecture/api/process-protocol.md -- sent ROUTE-REFRESH observations
// Related: all_test.go -- composition-root invariants over registry.All

package all_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// refreshDirections returns the directions reg receives bgp:refresh in, and
// false when it does not receive it. A declaration with no direction tag
// answers nil: the engine reads it as both.
func refreshDirections(reg *registry.Registration) ([]string, bool) {
	index := slices.IndexFunc(reg.Receives, func(decl rpc.MessageReceiveDecl) bool {
		return decl.Message == bgpevents.Namespace+":"+bgpevents.EventRefresh
	})
	if index < 0 {
		return nil, false
	}
	for _, tag := range reg.Receives[index].Tags {
		if tag.Name == events.TagDirection {
			return tag.Values, true
		}
	}
	return nil, true
}

// VALIDATES: every compiled-in plugin that receives bgp:refresh names its
// direction, and the plugins that act on a peer's request or markers (bgp-rib,
// bgp-ls-export) receive the peer's messages alone. BMP mirrors both. The route
// server receives none: bgp-rib answers its clients (RFC 2918 Section 4).
// PREVENTS: a plugin taking a ROUTE-REFRESH Ze sent for one the peer sent. The
// RIB then purges the peer's routes on the EoRR of Ze's own answer. Also, a
// route server that turns one client's request into a request to every other.
func TestRefreshReceiversNameTheirDirection(t *testing.T) {
	received := []string{events.DirectionReceived}
	want := map[string][]string{
		"bgp-rib":       received,
		"bgp-ls-export": received,
		"bgp-bmp":       {events.DirectionReceived, events.DirectionSent},
	}
	got := make(map[string][]string)
	for _, reg := range registry.All() {
		// The BGP engine publishes the events. What it receives under this name
		// is a process asking it to send a ROUTE-REFRESH, which has no direction.
		if reg.Name == "bgp" {
			continue
		}
		directions, receives := refreshDirections(reg)
		if !receives {
			continue
		}
		require.NotEmpty(t, directions, "%s receives bgp:refresh and names no direction, which is both", reg.Name)
		got[reg.Name] = directions
	}
	for name, directions := range want {
		require.Equal(t, directions, got[name], name)
	}
	require.NotNil(t, registry.Lookup("bgp-rs"), "bgp-rs is compiled in, so its absence below is a declaration")
	require.NotContains(t, got, "bgp-rs", "the route server receives no bgp:refresh")
}
