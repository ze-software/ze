// Design: docs/plugin-development/metrics.md -- the received routes of a BGP peer that Adj-RIB-In refused
// RFC naming: untagged -- tests what Ze does with a route it has no room for, and its metric
// Related: store_refusals.go -- recordStoreRefusalLocked, under test
// Related: refused_route_metric.go -- which peers the metric has, under test

package adj_rib_in

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRefusedReplacementRemovesTheOldRoute fills the attribute table, and has a
// neighbor replace one of its two routes by an announcement whose attributes need
// room.
//
// VALIDATES: AC-5: the older route is gone from show, from what selection may use
// and from replay, the other route stays in all three, and the doctor names the
// neighbor, the refused route and the one removed. With room again, the same
// announcement is stored.
// PREVENTS: a route that its neighbor replaced staying in use (RFC 4271 Section 9).
//
// MUTATION: in refuseRouteLocked, leave out the call of removeInstalled.
func TestRefusedReplacementRemovesTheOldRoute(t *testing.T) {
	host := newWiredHost(t)
	r := host.forInstance("")
	source := newWiredSource(t, host, "10.0.0.1", 1)
	source.state(rpc.SessionStateUp)
	small := wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", nil, nil)
	source.receive(wiredBody(small, []byte{24, 10, 1, 1}, []byte{24, 10, 1, 2}))
	route := func(prefix string) ribevents.ValidationRoute {
		return ribevents.ValidationRoute{Peer: source.address, PeerOwner: 1, ConnectionID: wiredConnection,
			Family: family.IPv4Unicast, Prefix: routeKeyFromStrings(family.IPv4Unicast, prefix, 0).Prefix}
	}
	inUse := func() (shown []string, replayed int) {
		t.Helper()
		_, answer, err := r.handleCommand(ribevents.ReplayRoutesCommand, []string{"10.0.0.9", "0"}, "")
		require.NoError(t, err)
		page, ok := answer.(ribevents.ReplayPage)
		require.True(t, ok)
		return spec11RowPrefixes(t, spec11QueryJSON(t, r, cmdAdjRIBInQueryRoutes)), len(page.Routes)
	}
	require.True(t, r.routeEligible(route("10.1.1.0/24"), 0))
	shown, replayed := inUse()
	require.Equal(t, []string{"10.1.1.0/24", "10.1.2.0/24"}, shown)
	require.Equal(t, 2, replayed)

	large := wiredBody(wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", nil, make([]uint32, 50)), []byte{24, 10, 1, 1})
	empty := host.shared.attributes.FillForTest()
	source.receive(large)
	require.False(t, r.routePresent(route("10.1.1.0/24")))
	require.False(t, r.routeEligible(route("10.1.1.0/24"), 0))
	require.True(t, r.routeEligible(route("10.1.2.0/24"), 0))
	shown, replayed = inUse()
	require.Equal(t, []string{"10.1.2.0/24"}, shown)
	require.Equal(t, 1, replayed)

	findings, err := host.doctorCheck(adjRIBInRuntimeDoctorName)
	require.NoError(t, err)
	require.Len(t, findings, 1)
	require.Equal(t, codeDoctorBGPAdjRIBInStoreFull, findings[0].Code)
	require.Contains(t, findings[0].Message, "did not store 1 received route of peer")
	require.Contains(t, findings[0].Message, "10.0.0.1")
	require.Contains(t, findings[0].Message, "removed 1 older")

	empty()
	source.receive(large)
	require.True(t, r.routeEligible(route("10.1.1.0/24"), 0))
}

// refusedRouteLine is the line of the counter in a scrape, without its value.
func refusedRouteLine(instance, name string) string {
	return `ze_bgp_peer_routes_total{about="adj-rib-in",bgp_peer="` + name + `",direction="in",network_instance="` + instance + `",result="refused"}`
}

// scrapeRefusedRoutes reads the counter as Prometheus does: the value of each line.
func scrapeRefusedRoutes(t *testing.T) map[string]string {
	t.Helper()
	scraped := metrics.NewPrometheusRegistry()
	scraped.RegisterSubjects()
	answer := httptest.NewRecorder()
	scraped.Handler().ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	require.Equal(t, http.StatusOK, answer.Code, answer.Body.String())
	lines := make(map[string]string)
	for line := range strings.Lines(answer.Body.String()) {
		if !strings.HasPrefix(line, "ze_bgp_peer_routes_total{") {
			continue
		}
		at := strings.LastIndexByte(line, ' ')
		lines[line[:at]] = strings.TrimSpace(line[at:])
	}
	return lines
}

// refusedRoutePeers is a configuration with a peer of its own, a group with one
// peer, a group of dynamic peers, and the peer "edge" in network instance red too.
// edge says whether the default instance has its peer "edge".
func refusedRoutePeers(edge bool) []sdk.ConfigSection {
	peer := ""
	if edge {
		peer = `"peer":{"edge":{"connection":{"remote":{"ip":"192.0.2.1"}}}},`
	}
	return []sdk.ConfigSection{
		{Root: protocolNameBGP, Data: `{"bgp":{` + peer + `"group":{` +
			`"transit":{"peer":{"paris":{"connection":{"remote":{"ip":"192.0.2.2"}}}}},` +
			`"clients":{"connection":{"remote":{"ip":"dynamic"}}}}}}`},
		{Root: instanceRootBGP, NetworkInstance: "red",
			Data: `{"network":{"instance":{"red":{"bgp":{"peer":{"edge":{"connection":{"remote":{"ip":"192.0.2.1"}}}}}}}}}`},
	}
}

// TestRefusedRouteCounterExistsFromConfiguration reads the counter of refused
// routes before any session, over commits, and while the store is full. It changes
// the metrics of the process, so it MUST NOT run in parallel with another test.
//
// VALIDATES: the counter is at 0 for each configured peer, and for each group of
// dynamic peers, before its first session; it stays over a refused commit and goes
// with the peer; it counts every refused route, also those that the log line and the
// report leave out, under the name of the peer and of its network instance.
// PREVENTS: a counter that first appears with a refusal, so that no alert sees it
// rise, one that names a peer by its address, and one that stays after the peer.
//
// MUTATION: for the presence, remove the call of extendMetricPeers, or
// protocolNameBGP from the ConfigReads in register.go; for the removal, make
// settleMetricPeers do nothing; for the count, move countRefusedRouteLocked to the
// end of recordStoreRefusalLocked.
func TestRefusedRouteCounterExistsFromConfiguration(t *testing.T) {
	registration := registry.Lookup(adjRIBInPluginName)
	require.NotNil(t, registration)
	require.Contains(t, registration.ConfigReads, protocolNameBGP, "the daemon sends the plugin no list of peers")
	require.NotContains(t, registration.ConfigRoots, protocolNameBGP, "bgp owns the block")
	t.Cleanup(func() { receivedRoutesSubject.Reconcile(nil) })
	everyPeer := map[string]string{
		refusedRouteLine("default", "edge"):    "0",
		refusedRouteLine("default", "paris"):   "0",
		refusedRouteLine("default", "clients"): "0",
		refusedRouteLine("red", "edge"):        "0",
	}
	withoutEdge := map[string]string{
		refusedRouteLine("default", "paris"):   "0",
		refusedRouteLine("default", "clients"): "0",
		refusedRouteLine("red", "edge"):        "0",
	}

	for _, transport := range pluginengine.Transports() {
		t.Run("commits over "+transport.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			engine := pluginengine.Start(t, transport, runAdjRIBInPlugin)
			require.Empty(t, scrapeRefusedRoutes(t), "the plugin started with no peer")
			send := func(method string, input any) {
				t.Helper()
				raw, err := engine.Callback(ctx, method, input)
				require.NoError(t, err)
				var answer struct {
					Status string `json:"status"`
				}
				if len(raw) != 0 {
					require.NoError(t, json.Unmarshal(raw, &answer), string(raw))
				}
				require.NotEqual(t, rpc.StatusError, answer.Status, string(raw))
			}
			apply := func(sections []sdk.ConfigSection) {
				t.Helper()
				send(conformanceAdjRIBInVerify, rpc.ConfigVerifyInput{Sections: sections})
				send(conformanceAdjRIBInApply, rpc.ConfigApplyInput{})
			}
			complete := func(accepted bool) {
				t.Helper()
				send("ze-plugin-callback:config-complete", rpc.ConfigCompleteInput{
					TransactionID: "tx-1", Accepted: accepted, DeadlineMS: time.Now().Add(time.Minute).UnixMilli(),
				})
			}

			apply(refusedRoutePeers(true))
			require.Equal(t, everyPeer, scrapeRefusedRoutes(t))
			complete(true)
			require.Equal(t, everyPeer, scrapeRefusedRoutes(t))

			apply(refusedRoutePeers(false))
			require.Equal(t, everyPeer, scrapeRefusedRoutes(t), "another plugin can still refuse the commit")
			send("ze-plugin-callback:config-rollback", map[string]string{"transaction-id": "tx-1"})
			complete(false)
			require.Equal(t, everyPeer, scrapeRefusedRoutes(t), "the commit was refused")

			apply(refusedRoutePeers(false))
			complete(true)
			require.Equal(t, withoutEdge, scrapeRefusedRoutes(t))
		})
	}

	t.Run("refused routes", func(t *testing.T) {
		host := newWiredHost(t)
		tx := newAdjRIBInHostConfigTx(host, nil, &prePolicyRuntime{})
		require.NoError(t, tx.Configure(refusedRoutePeers(true)))
		host.settleMetricPeers()
		edge := newWiredSource(t, host, "192.0.2.1", 1)
		edge.name = "edge"
		paris := newWiredSource(t, host, "192.0.2.2", 2)
		paris.name, paris.group = "paris", "transit"
		member := newWiredSource(t, host, "192.0.2.9", 3)
		member.name, member.group = "dyn-192.0.2.9", "clients"
		for _, source := range []*wiredSource{edge, paris, member} {
			source.state(rpc.SessionStateUp)
		}
		require.Equal(t, everyPeer, scrapeRefusedRoutes(t), "a session refuses nothing")

		empty := host.shared.attributes.FillForTest()
		attributes := wireAttrsSpec11(0, []uint32{65001}, "192.0.2.1", nil, nil)
		// Within one minute, so the log line and the report name the first alone.
		edge.receive(wiredBody(attributes, []byte{24, 10, 1, 1}, []byte{24, 10, 1, 2}))
		edge.receive(wiredBody(attributes, []byte{24, 10, 1, 3}))
		member.receive(wiredBody(attributes, []byte{24, 10, 1, 1}))
		empty()
		paris.receive(wiredBody(attributes, []byte{24, 10, 1, 1}))
		require.Equal(t, map[string]string{
			refusedRouteLine("default", "edge"):    "3",
			refusedRouteLine("default", "paris"):   "0",
			refusedRouteLine("default", "clients"): "1",
			refusedRouteLine("red", "edge"):        "0",
		}, scrapeRefusedRoutes(t))
	})
}
