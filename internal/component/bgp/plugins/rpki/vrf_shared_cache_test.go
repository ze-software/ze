// Design: docs/architecture/plugin/rib-storage-design.md -- Option B2 single-process shared ROACache/aSPACache across VRFs
// VALIDATES: AC-34, AC-54, Parent P-5 -- one ROACache and one aSPACache serve default, red, and blue
// with overlapping peer IP 192.0.2.2, distinct per-VRF policy actions, isolated trackers/teardown,
// instance-scoped show bgp rpki views, and network_instance-labeled Prometheus metrics.
// PREVENTS: Per-VRF VRP/ASPA cache duplication and cross-VRF policy or tracker bleed.
package rpki

import (
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestRPKISharesCacheAcrossVRFs(t *testing.T) {
	require.True(t, command.AnswersInInstance(commandShowRPKI), "show bgp rpki must declare Instance: true")
	require.True(t, command.AnswersInInstance(cmdRequestRPKIValidate), "request bgp rpki validate must declare Instance: true")

	reg := metrics.NewPrometheusRegistry()
	prevMetrics := rpkiMetricsPtr.Load()
	SetMetricsRegistry(reg)
	t.Cleanup(func() { rpkiMetricsPtr.Store(prevMetrics) })

	// Configure router-global RTR cache + default action (invalid accept),
	// red peer 192.0.2.2 (invalid reject), and blue peer 192.0.2.2 (invalid log-only).
	sections := []sdk.ConfigSection{
		{
			Root: configRootBGP,
			Data: `{"bgp":{"rpki":{` +
				`"cache-server":{"192.0.2.10":{"port":"323","source-address":"auto","trusted-network":"true"}},` +
				`"action":{"invalid":"accept","not-found":"accept"},` +
				`"aspa":{"validation":"true","action":{"invalid":"reject","unknown":"accept"}}` +
				`}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "red",
			Data: `{"network":{"instance":{"red":{"bgp":{"peer":{"cust-red":{` +
				`"connection":{"remote":{"ip":"192.0.2.2"}},` +
				`"rpki":{"action":{"invalid":"reject"}}` +
				`}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Data: `{"network":{"instance":{"blue":{"bgp":{"peer":{"cust-blue":{` +
				`"connection":{"remote":{"ip":"192.0.2.2"}},` +
				`"rpki":{"action":{"invalid":"log-only"}}` +
				`}}}}}}}`,
		},
	}

	cfg, err := parseRPKISections(sections, nil)
	require.NoError(t, err)
	require.Contains(t, cfg.ConfiguredInstances, "red")
	require.Contains(t, cfg.ConfiguredInstances, "blue")

	bridge := rpc.NewDirectBridge()
	bridge.SetReady()
	c1, c2 := net.Pipe()
	t.Cleanup(func() {
		_ = c1.Close()
		_ = c2.Close()
	})
	p := sdk.NewWithConn("bgp-rpki", rpc.NewBridgedConn(c1, bridge))

	type emittedRecord struct {
		instance string
		peer     string
		raw      string
	}
	var emitted []emittedRecord
	bridge.SetEmitEventInstance(func(networkInstance, _, _, _, peerAddr, event string) (int, error) {
		emitted = append(emitted, emittedRecord{instance: networkInstance, peer: peerAddr, raw: event})
		return 1, nil
	})

	sharedROA := newROACache()
	sharedASPA := newASPACache()
	rp := &rPKIPlugin{
		plugin:     p,
		cache:      sharedROA,
		aspaCache:  sharedASPA,
		validateCh: make(chan validationRequest, 64),
		stopCh:     make(chan struct{}),
	}
	rp.ensureInstanceState("")
	rp.active.Store(true)
	rp.aspaEnabled.Store(cfg.ASPAValidation)
	rp.originInvalidAction.Store(uint32(cfg.OriginInvalidAction))
	rp.originNotFoundAction.Store(uint32(cfg.OriginNotFoundAction))
	rp.aspaInvalidAction.Store(uint32(cfg.ASPAInvalidAction))
	rp.aspaUnknownAction.Store(uint32(cfg.ASPAUnknownAction))
	rp.applyInstancePeerActions(cfg)

	// Populate the ONE shared ROACache and ONE shared aSPACache.
	sharedROA.Add(makeVRP("10.0.0.0/24", 24, 65999))
	sharedASPA.Set(65010, []uint32{65100})

	// Feed identical peer IP 192.0.2.2 and identical prefix 10.0.0.0/24 (wrong origin 65010 -> Invalid)
	// into default, red, and blue.
	makeUpdate := func(msgID uint64, owner, conn uint64) *bgp.Event {
		return &bgp.Event{
			Message:      &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: msgID},
			PeerOwner:    owner,
			ConnectionID: conn,
			Peer: json.RawMessage(`{"name":"cust","local":{"as":65000},` +
				`"remote":{"address":"192.0.2.2","as":65010}}`),
			ASPath: []uint32{65010},
			FamilyOps: map[family.Family][]bgp.FamilyOperation{
				family.IPv4Unicast: {{Action: routeaction.Add, NLRIs: []any{"10.0.0.0/24"}}},
			},
		}
	}

	rp.handleEventInInstance("", makeUpdate(10, 1, 101))
	rp.handleEventInInstance("red", makeUpdate(10, 2, 202))
	rp.handleEventInInstance("blue", makeUpdate(10, 3, 303))

	// Verify shared cache pointers are literally one ROACache and one aSPACache.
	assert.Same(t, sharedROA, rp.cache)
	assert.Same(t, sharedASPA, rp.aspaCache)

	// Verify each instance tracked its own route independently.
	assert.Equal(t, 1, rp.instanceState("").originTracker.count())
	assert.Equal(t, 1, rp.instanceState("red").originTracker.count())
	assert.Equal(t, 1, rp.instanceState("blue").originTracker.count())

	// Verify buildDecisions enforces per-VRF policy actions with zero cross-VRF bleed.
	reqs := drainRequests(rp.validateCh)
	require.Len(t, reqs, 3)
	decisions := rp.buildDecisions(reqs)
	require.Len(t, decisions, 3)

	byInst := make(map[string]rpc.ValidationDecision, 3)
	for _, d := range decisions {
		byInst[d.NetworkInstance] = d
	}
	assert.True(t, byInst[""].Accept, "default inherits invalid accept")
	assert.False(t, byInst[""].Ineligible)
	assert.Equal(t, ValidationInvalid, byInst[""].ValState)

	assert.False(t, byInst["red"].Accept, "red enforces invalid reject")
	assert.True(t, byInst["red"].Ineligible)
	assert.Equal(t, ValidationInvalid, byInst["red"].ValState)

	assert.True(t, byInst["blue"].Accept, "blue enforces invalid log-only")
	assert.False(t, byInst["blue"].Ineligible)
	assert.Equal(t, ValidationInvalid, byInst["blue"].ValState)

	// Verify emitted bgp:rpki events carry each instance's NetworkInstance.
	require.Len(t, emitted, 3)
	assert.Equal(t, "", emitted[0].instance)
	assert.NotContains(t, emitted[0].raw, `"network-instance"`)
	assert.Equal(t, "red", emitted[1].instance)
	assert.Contains(t, emitted[1].raw, `"network-instance":"red"`)
	assert.Equal(t, "blue", emitted[2].instance)
	assert.Contains(t, emitted[2].raw, `"network-instance":"blue"`)

	// Verify Prometheus metrics include network_instance label per VRF.
	scraped := scrapeRPKIMetrics(t, reg)
	assert.Contains(t, scraped, `ze_rpki_validation_outcomes_total{network_instance="default",result="invalid"} 1`)
	assert.Contains(t, scraped, `ze_rpki_validation_outcomes_total{network_instance="red",result="invalid"} 1`)
	assert.Contains(t, scraped, `ze_rpki_validation_outcomes_total{network_instance="blue",result="invalid"} 1`)

	// Verify show bgp rpki | status returns shared VRP count + per-VRF peer-actions.
	checkStatus := func(inst, wantInvalidAction string, wantPeerCount int) {
		t.Helper()
		status, raw, cmdErr := rp.handleCommandWithPipesInInstance(inst, commandShowRPKI, nil, []sdk.PipeOperation{{Name: pipeOpStatus}})
		require.NoError(t, cmdErr)
		require.Equal(t, statusDone, status)
		var doc struct {
			VRPCountIPv4 int `json:"vrp-count-ipv4"`
			ASPARecords  int `json:"aspa-records"`
			PeerActions  []struct {
				Peer    string `json:"peer"`
				Invalid struct {
					Action string `json:"action"`
				} `json:"invalid"`
			} `json:"peer-actions"`
		}
		rawMsg, ok := raw.(json.RawMessage)
		require.True(t, ok)
		require.NoError(t, json.Unmarshal(rawMsg, &doc))
		assert.Equal(t, 1, doc.VRPCountIPv4, "shared VRP count visible in instance %q", inst)
		assert.Equal(t, 1, doc.ASPARecords, "shared ASPA count visible in instance %q", inst)
		require.Len(t, doc.PeerActions, wantPeerCount)
		if wantPeerCount > 0 {
			assert.Equal(t, "192.0.2.2", doc.PeerActions[0].Peer)
			assert.Equal(t, wantInvalidAction, doc.PeerActions[0].Invalid.Action)
		}
	}
	checkStatus("", "", 0)
	checkStatus("red", "reject", 1)
	checkStatus("blue", "log-only", 1)

	// Update the ONE shared ROACache so origin 65010 becomes Valid, then trigger
	// handleROAChange and verify all three VRFs re-validate independently.
	emitted = nil
	sharedROA.Add(makeVRP("10.0.0.0/24", 24, 65010))
	rp.handleROAChange()

	revalReqs := drainRequests(rp.validateCh)
	require.Len(t, revalReqs, 3)
	revalDecisions := rp.buildDecisions(revalReqs)
	revalByInst := make(map[string]rpc.ValidationDecision, 3)
	for _, d := range revalDecisions {
		revalByInst[d.NetworkInstance] = d
	}
	for _, inst := range []string{"", "red", "blue"} {
		d, ok := revalByInst[inst]
		require.True(t, ok, "missing revalidation decision for instance %q", inst)
		assert.True(t, d.Accept)
		assert.False(t, d.Ineligible)
		assert.Equal(t, ValidationValid, d.ValState)
	}
	require.Len(t, emitted, 3)

	// Remove ONLY red's network/instance/*/bgp section and apply via changePerInstancePolicy.
	// Verify red's trackers/actions are torn down while shared cache, default, and blue remain untouched.
	cfgWithoutRed, err := parseRPKISections([]sdk.ConfigSection{
		{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`},
	}, cfg)
	require.NoError(t, err)
	assert.NotContains(t, cfgWithoutRed.ConfiguredInstances, "red")
	assert.Contains(t, cfgWithoutRed.ConfiguredInstances, "blue")

	// Clear plugin so changePerInstancePolicy executes pure local teardown without RPC.
	rp.plugin = nil
	require.NoError(t, rp.replaceConfig(cfg, cfgWithoutRed))
	rp.plugin = p

	assert.Nil(t, rp.instanceState("red"), "removed instance red must be torn down")
	assert.Equal(t, 1, rp.instanceState("").originTracker.count(), "default tracker must survive red removal")
	assert.Equal(t, 1, rp.instanceState("blue").originTracker.count(), "blue tracker must survive red removal")
	assert.Same(t, sharedROA, rp.cache, "shared ROACache must survive red removal")
	assert.Same(t, sharedASPA, rp.aspaCache, "shared aSPACache must survive red removal")

	// Next ROA cache update must re-validate ONLY default and blue (never red).
	sharedROA.Remove(makeVRP("10.0.0.0/24", 24, 65010))
	rp.handleROAChange()
	afterRemoval := drainRequests(rp.validateCh)
	require.Len(t, afterRemoval, 2)
	for _, req := range afterRemoval {
		assert.False(t, strings.EqualFold(req.networkInstance, "red"), "torn-down red must not re-validate")
	}
}
