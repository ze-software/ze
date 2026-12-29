// Design: docs/architecture/plugin/rib-storage-design.md -- the FlowSpec command answers for the default instance alone
// Related: rib_flowspec_gate.go -- refuseFlowSpecInstance
// Related: rib_vrf_runtime.go -- handleExecuteCommand

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: the FlowSpec command refuses a caller that runs in red, and answers
// one that runs in none or in `default`. The command declares the instance form,
// so an endpoint pinned to red runs it in red.
// PREVENTS: an endpoint pinned to a VRF that is given a FlowSpec verdict, where Ze
// runs no FlowSpec.
//
// MUTATION: remove the r.networkInstance check of refuseFlowSpecInstance.
func TestFlowSpecGateRefusesCallerInVRF(t *testing.T) {
	prevPlugin := activePlugin.Load()
	prevManager := activeManager.Load()
	t.Cleanup(func() {
		activePlugin.Store(prevPlugin)
		activeManager.Store(prevManager)
	})
	require.True(t, command.AnswersInInstance(flowSpecGateCommand))

	rp := newRIBPlugin(t.Context(), nil, false)
	require.NoError(t, rp.initRuntime())
	t.Cleanup(rp.shutdown)
	cfg, hasCfg, err := parseRIBPluginConfigSections(unconfiguredPluginRIB(), []sdk.ConfigSection{
		{Root: configRootBGP, Data: `{"bgp":{"router-id":"192.0.2.1","local-as":65000}}`},
		{Root: instanceRootBGP, NetworkInstance: "red", Table: 1022, Data: `{"network":{"instance":{"red":{"bgp":{"router-id":"192.0.2.1","local-as":65000}}}}}`},
	})
	require.NoError(t, err)
	require.True(t, hasCfg)
	require.NoError(t, rp.installConfig(cfg))

	for _, request := range []string{
		`{"routes":true}`,
		flowSpecGateRequest(t, ribevents.ValidationRoute{Peer: netip.MustParseAddr("192.0.2.188"), PeerOwner: 1701, ConnectionID: 41,
			Family: family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}, NLRI: string([]byte{5, 1, 24, 10, 77, 0})}),
	} {
		ask := func(caller string) (string, any, error) {
			return rp.handleExecuteCommand(sdk.CommandInstance{Name: caller}, "", flowSpecGateCommand, []string{request}, "", nil)
		}
		status, data, err := ask("red")
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		require.Contains(t, refusal.Problem(), `runs in network instance "red"`)
		require.Equal(t, statusError, status)
		require.Nil(t, data)

		for _, caller := range []string{"", "default"} {
			status, data, err := ask(caller)
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
			require.IsType(t, ribevents.FlowSpecAnswer{}, data)
		}
	}
}

// VALIDATES: a query that names red is refused with its whole request, for every
// operation, while the same query with no name, or with `default`, reads the rule.
// PREVENTS: the path of a rule of the default instance answered for red, because
// flowSpecPath reads no instance.
//
// MUTATION: remove the loop over the queries of refuseFlowSpecInstance.
func TestFlowSpecGateRefusesQueryNamingVRF(t *testing.T) {
	r, _ := flowValidationFixture(t)
	peer := netip.MustParseAddr("192.0.2.188")
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	raw := []byte{5, 1, 24, 10, 77, 0}
	flowValidationReceive(t, r, 1702, netip.MustParseAddr("192.0.2.189"), 65001, 70, family.IPv4Unicast, []byte{8, 10}, flowValidationAttrs(flowValidationPath(2, 65001), netip.Addr{}, 0, nil), false)
	event := flowValidationReceive(t, r, 1701, peer, 65000, 71, fam, raw, flowValidationAttrs(nil, netip.Addr{}, 0, nil), false)
	own := ribevents.ValidationRoute{Peer: peer, PeerOwner: 1701, ConnectionID: event.ConnectionID, Family: fam, NLRI: string(raw)}
	foreign := own
	foreign.NetworkInstance = "red"

	ask := func(request string) (any, error) {
		_, data, err := r.handleCommand(flowSpecGateCommand, "", []string{request})
		return data, err
	}
	data, err := ask(flowSpecGateRequest(t, own, foreign))
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	require.Contains(t, refusal.Problem(), "query 1 names a network instance other than default")
	require.Nil(t, data)

	// ribevents.ValidationRoute encodes `default` as no name, so it is written here.
	route, err := json.Marshal(own)
	require.NoError(t, err)
	named := `{"queries":[{"operation":"path","route":{"network-instance":"default",` + string(route[1:]) + `}]}`
	for _, request := range []string{flowSpecGateRequest(t, own), named} {
		data, err := ask(request)
		require.NoError(t, err)
		answer, ok := data.(ribevents.FlowSpecAnswer)
		require.True(t, ok)
		require.NotEmpty(t, answer.Results)
		for _, result := range answer.Results {
			require.True(t, result.Verdict)
		}
	}
}

// flowSpecGateRequest encodes one path query for each route.
func flowSpecGateRequest(t *testing.T, routes ...ribevents.ValidationRoute) string {
	t.Helper()
	var request ribevents.FlowSpecRequest
	for _, route := range routes {
		request.Queries = append(request.Queries, ribevents.FlowSpecQuery{Operation: ribevents.FlowSpecPathOf, Route: route})
	}
	encoded, err := json.Marshal(request)
	require.NoError(t, err)
	return string(encoded)
}
