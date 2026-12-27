// Design: docs/architecture/bgp/filter-irr.md -- Option B2 shared datasets and interest key across network instances
// Related: instance.go -- per-instance runtime state and shared coordinators
// Related: config_tx.go -- partial-root and multi-instance config transactions

package filter_irr

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

func vrfBGPSection(t *testing.T, vrf string, bgpMap map[string]any) sdk.ConfigSection {
	t.Helper()
	if bgpMap == nil {
		return sdk.ConfigSection{Root: instanceRootBGP, NetworkInstance: vrf, Data: "{}"}
	}
	payload := map[string]any{
		"network": map[string]any{
			"instance": map[string]any{
				vrf: map[string]any{
					"bgp": bgpMap,
				},
			},
		},
	}
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	return sdk.ConfigSection{Root: instanceRootBGP, NetworkInstance: vrf, Data: string(raw)}
}

func verdictInInstance(plug *irrPlugin, instance string, from session, filter, prefix string) sdk.FilterAction {
	return plug.handleFilterUpdate(&sdk.FilterUpdateInput{
		NetworkInstance: instance,
		Filter:          filter,
		Direction:       "import",
		Peer:            "192.0.2.2",
		PeerAS:          65001,
		Fields:          withSession(from.name, from.group, announceFields(prefix)),
	}).Action
}

type recordingInstanceEmitter struct {
	instances []string
	events    []string
}

func (e *recordingInstanceEmitter) EmitEvent(_ context.Context, _, _, _, _, event string) (int, error) {
	e.instances = append(e.instances, "")
	e.events = append(e.events, event)
	return 1, nil
}

func (e *recordingInstanceEmitter) EmitEventInInstance(_ context.Context, networkInstance, _, _, _, _, event string) (int, error) {
	e.instances = append(e.instances, networkInstance)
	e.events = append(e.events, event)
	return 1, nil
}

// VALIDATES: Option B2 for bgp-filter-irr — one compiled datasets cache, one
// storeReader, and one statestore interest key (meta/irr-interest/bgp-filter-irr)
// serve default, red, and blue with independent per-VRF peer policies,
// commit windows, readiness notices, and show views.
// PREVENTS: duplicating compiled prefix lists or interest keys per VRF, or
// leaking peer policies/commit windows across VRFs sharing an IP address.
func TestIRRSharesDatasetsAndInterestKeyAcrossVRFs(t *testing.T) {
	assert.True(t, command.AnswersInInstance(cmdShowIRR))
	assert.True(t, command.AnswersInInstance(cmdShowIRRCheck))

	const (
		sharedPeerIP   = "192.0.2.2"
		sharedPrefix   = "10.0.0.0/24"
		redOnlyPrefix  = "10.1.0.0/24"
		redNextPrefix  = "10.2.0.0/24"
		blueOnlyPrefix = "198.51.100.0/24"
	)

	state := newFakeConsumerState()
	state.storeList(t, "AS-SHARED", sharedPrefix)
	state.storeList(t, "AS-RED", sharedPrefix+" "+redOnlyPrefix)
	state.storeList(t, "AS-RED-NEXT", sharedPrefix+" "+redNextPrefix)
	state.storeList(t, "AS-BLUE", blueOnlyPrefix)

	plug := configured(state, map[string]any{})
	tx := irrTransaction{plug: plug, config: newIRRConfigTx(plug)}

	defaultBGP := map[string]any{
		"peer": map[string]any{
			"p-def": testPeer(sharedPeerIP, "65001", "AS-SHARED", pluginName),
		},
	}
	redBGP := map[string]any{
		"peer": map[string]any{
			"p-red": testPeer(sharedPeerIP, "65001", "AS-RED", pluginName, pluginName+":AS-SHARED"),
		},
	}
	blueBGP := map[string]any{
		"peer": map[string]any{
			"p-blue": testPeer(sharedPeerIP, "65001", "AS-BLUE", pluginName),
		},
	}

	bootSections := append(
		bgpSections(t, defaultBGP),
		vrfBGPSection(t, "red", redBGP),
		vrfBGPSection(t, "blue", blueBGP),
	)
	require.NoError(t, tx.config.Configure(bootSections))
	plug.started = true
	readStored(plug)

	// 1. One shared datasets map holds the union with AS-SHARED compiled once,
	//    and one statestore interest key (meta/irr-interest/bgp-filter-irr) holds
	//    the exact union of all VRFs' referenced AS-SETs.
	plug.mu.RLock()
	require.Len(t, plug.datasets, 3)
	sharedList := plug.datasets[datasetRef{asSet: "AS-SHARED"}].list
	require.NotNil(t, sharedList)
	defaultSnap := plug.snapshot.Load()
	redSnap := plug.instances["red"].snapshot.Load()
	blueSnap := plug.instances["blue"].snapshot.Load()
	plug.mu.RUnlock()

	assert.Same(t, sharedList, defaultSnap.datasets[datasetRef{asSet: "AS-SHARED"}].list,
		"default must reference the shared compiled AS-SHARED prefix list")
	assert.Same(t, sharedList, redSnap.datasets[datasetRef{asSet: "AS-SHARED"}].list,
		"red must reference the exact same compiled AS-SHARED prefix list")
	assert.NotNil(t, blueSnap.datasets[datasetRef{asSet: "AS-BLUE"}].list)

	interestKey := zefs.KeyIRRInterest.Key(pluginName)
	rawInterest, found, err := state.StateGet(t.Context(), interestKey)
	require.NoError(t, err)
	require.True(t, found)
	decodedInterest, err := store.DecodeInterest(rawInterest)
	require.NoError(t, err)
	assert.Equal(t, []string{"AS-BLUE", "AS-RED", "AS-SHARED"}, decodedInterest.ASSets)
	state.mu.Lock()
	interestKeyCount := 0
	for key := range state.values {
		if key == interestKey {
			interestKeyCount++
		}
	}
	state.mu.Unlock()
	assert.Equal(t, 1, interestKeyCount)

	// 2. Identical peer IP 192.0.2.2 is evaluated strictly within each instance.
	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "", session{name: "p-def"}, filterDefault, sharedPrefix))
	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "default", session{name: "p-def"}, filterDefault, sharedPrefix))
	assert.Equal(t, sdk.FilterReject, verdictInInstance(plug, "", session{name: "p-def"}, filterDefault, blueOnlyPrefix))

	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "red", session{name: "p-red"}, filterDefault, redOnlyPrefix))
	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "red", session{name: "p-red"}, "AS-SHARED", sharedPrefix))
	assert.Equal(t, sdk.FilterReject, verdictInInstance(plug, "red", session{name: "p-red"}, filterDefault, blueOnlyPrefix))

	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "blue", session{name: "p-blue"}, filterDefault, blueOnlyPrefix))
	assert.Equal(t, sdk.FilterReject, verdictInInstance(plug, "blue", session{name: "p-blue"}, filterDefault, sharedPrefix))
	// Unknown instance fails closed.
	assert.Equal(t, sdk.FilterReject, verdictInInstance(plug, "green", session{name: "p-def"}, filterDefault, sharedPrefix))

	// 3. Independent per-VRF commit windows: a partial reload touching ONLY red
	//    opens red's commitWindow without disturbing default or blue.
	redNextBGP := map[string]any{
		"peer": map[string]any{
			"p-red": testPeer(sharedPeerIP, "65001", "AS-RED-NEXT", pluginName, pluginName+":AS-SHARED"),
		},
	}
	redOnlySections := []sdk.ConfigSection{vrfBGPSection(t, "red", redNextBGP)}
	require.NoError(t, tx.verify(redOnlySections))
	require.NoError(t, tx.apply())
	plug.reader.pass(t.Context())
	tx.committed("tx-red")

	plug.mu.RLock()
	assert.Len(t, plug.window.configs, 1, "default commitWindow must stay untouched during a red-only commit")
	assert.Len(t, plug.instances["blue"].window.configs, 1, "blue commitWindow must stay untouched during a red-only commit")
	assert.Len(t, plug.instances["red"].window.configs, 2, "red commitWindow must hold both old and new configs until completion")
	plug.mu.RUnlock()

	// During the commit window, red accepts only prefixes allowed by BOTH AS-RED
	// and AS-RED-NEXT (sharedPrefix), rejecting redOnlyPrefix and redNextPrefix.
	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "red", session{name: "p-red"}, filterDefault, sharedPrefix))
	assert.Equal(t, sdk.FilterReject, verdictInInstance(plug, "red", session{name: "p-red"}, filterDefault, redOnlyPrefix))
	assert.Equal(t, sdk.FilterReject, verdictInInstance(plug, "red", session{name: "p-red"}, filterDefault, redNextPrefix))
	assert.Equal(t, []string{"AS-BLUE", "AS-RED", "AS-RED-NEXT", "AS-SHARED"}, plug.interest().ASSets)

	// Completing tx-red settles red alone and drops AS-RED from the shared cache.
	plug.completeTransaction("tx-red", true)
	plug.reader.pass(t.Context())
	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "red", session{name: "p-red"}, filterDefault, redNextPrefix))
	assert.Equal(t, sdk.FilterReject, verdictInInstance(plug, "red", session{name: "p-red"}, filterDefault, redOnlyPrefix))
	assert.Equal(t, []string{"AS-BLUE", "AS-RED-NEXT", "AS-SHARED"}, plug.interest().ASSets)

	// 4. answerPeerReady routes strictly by NetworkInstance, and sdkWaitEngine
	//    stamps NetworkInstance on emitted peer-readiness-changed events.
	redReady := plug.answerPeerReady(&sdk.PeerReadyInput{
		NetworkInstance: "red", Peer: "p-red", Address: sharedPeerIP, RemoteAS: 65001, Filters: []string{filterDefault},
	})
	assert.Equal(t, sdk.PeerReadyStart, redReady.Answer)
	wrongInstanceReady := plug.answerPeerReady(&sdk.PeerReadyInput{
		NetworkInstance: "blue", Peer: "p-red", Address: sharedPeerIP, RemoteAS: 65001, Filters: []string{filterDefault},
	})
	assert.Equal(t, sdk.PeerReadyWait, wrongInstanceReady.Answer)
	unknownInstanceReady := plug.answerPeerReady(&sdk.PeerReadyInput{
		NetworkInstance: "green", Peer: "p-def", Address: sharedPeerIP, RemoteAS: 65001, Filters: []string{filterDefault},
	})
	assert.Equal(t, sdk.PeerReadyWait, unknownInstanceReady.Answer)

	emitter := &recordingInstanceEmitter{}
	redWaitEngine := sdkWaitEngine{events: emitter, networkInstance: "red"}
	require.NoError(t, redWaitEngine.announce(t.Context(), []string{"p-red"}))
	require.Equal(t, []string{"red"}, emitter.instances)
	var notice bgpevents.PeerReadinessChanged
	require.NoError(t, json.Unmarshal([]byte(emitter.events[0]), &notice))
	assert.Equal(t, []string{"p-red"}, notice.Peers)

	// 5. show bgp irr and show bgp irr check are scoped to the requested instance.
	status, rawBlue, err := plug.handleCommandWithPipesInInstance("blue", cmdShowIRR, nil, nil)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	var blueDoc struct {
		Entries []struct {
			ASSet string   `json:"as-set"`
			Peers []string `json:"peers"`
		} `json:"entries"`
	}
	rawBlueMsg, ok := rawBlue.(json.RawMessage)
	require.True(t, ok)
	require.NoError(t, json.Unmarshal(rawBlueMsg, &blueDoc))
	require.Len(t, blueDoc.Entries, 1)
	assert.Equal(t, "AS-BLUE", blueDoc.Entries[0].ASSet)
	assert.Equal(t, []string{"p-blue"}, blueDoc.Entries[0].Peers)

	status, rawCheck, err := plug.handleCommandWithPipesInInstance("blue", cmdShowIRRCheck, []string{sharedPeerIP, blueOnlyPrefix}, nil)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	var checkDoc struct {
		ASSet    string `json:"as-set"`
		Accepted bool   `json:"accepted"`
	}
	rawCheckMsg, ok := rawCheck.(json.RawMessage)
	require.True(t, ok)
	require.NoError(t, json.Unmarshal(rawCheckMsg, &checkDoc))
	assert.Equal(t, "AS-BLUE", checkDoc.ASSet)
	assert.True(t, checkDoc.Accepted)

	// 6. Removing red via partial reload tears down ONLY red and drops AS-RED-NEXT
	//    while leaving default (AS-SHARED) and blue (AS-BLUE) untouched.
	removeRed := []sdk.ConfigSection{vrfBGPSection(t, "red", nil)}
	require.NoError(t, tx.verify(removeRed))
	require.NoError(t, tx.apply())
	tx.committed("tx-remove-red")
	plug.completeTransaction("tx-remove-red", true)
	plug.reader.pass(t.Context())

	assert.Nil(t, plug.instanceState("red"))
	assert.NotNil(t, plug.instanceState("blue"))
	assert.Equal(t, []string{"AS-BLUE", "AS-SHARED"}, plug.interest().ASSets)
	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "", session{name: "p-def"}, filterDefault, sharedPrefix))
	assert.Equal(t, sdk.FilterAccept, verdictInInstance(plug, "blue", session{name: "p-blue"}, filterDefault, blueOnlyPrefix))
	assert.Equal(t, sdk.FilterReject, verdictInInstance(plug, "red", session{name: "p-red"}, filterDefault, sharedPrefix))
}
