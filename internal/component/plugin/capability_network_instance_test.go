package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestCapabilityInjectorPerInstanceAndReloadReplace verifies per-VRF isolation
// of global and per-peer capabilities on overlapping peer addresses, atomic
// multi-VRF reload replacement via ReplacePluginCapabilities and
// ReplaceRPCPluginCapabilities, and surviving OPEN-policy entries across VRFs.
//
// VALIDATES: spec-vrf-4e-1-bgp-vrf-foundation AC-4 (CapabilityInjector keyed by
// network-instance and capPeerKey{instance, selector}, atomic multi-VRF reload
// replace without dropping surviving VRF OPEN-policy entries).
// PREVENTS: overlapping peer 192.0.2.2 in default and red colliding on OPEN
// capabilities or a VRF reload silently dropping another VRF's OPEN-policy
// capabilities.
func TestCapabilityInjectorPerInstanceAndReloadReplace(t *testing.T) {
	const (
		overlapPeer = "192.0.2.2"
		vrfRed      = "red"
		vrfBlue     = "blue"
	)

	t.Run("overlapping_peer_and_global_isolation", func(t *testing.T) {
		ci := NewCapabilityInjector()

		// Different global values for code 73 in default and red must coexist.
		require.NoError(t, ci.AddGlobalCapabilityInInstance("", "bgp-hostname", PluginCapability{
			Code:     73,
			Encoding: rpc.CapEncodingText,
			Payload:  "default-router",
		}))
		require.NoError(t, ci.AddGlobalCapabilityInInstance(vrfRed, "bgp-hostname", PluginCapability{
			Code:     73,
			Encoding: rpc.CapEncodingText,
			Payload:  "red-router",
		}))

		// Overlapping peer 192.0.2.2 in default and red gets distinct Role values.
		require.NoError(t, ci.AddPeerCapabilityInInstance("default", "bgp-role", overlapPeer, PluginCapability{
			Code:     9,
			Encoding: rpc.CapEncodingHex,
			Payload:  "01", // Customer in default
		}))
		require.NoError(t, ci.AddPeerCapabilityInInstance(vrfRed, "bgp-role", overlapPeer, PluginCapability{
			Code:     9,
			Encoding: rpc.CapEncodingHex,
			Payload:  "03", // Peer in red
		}))

		// ADD-PATH code 69 with conflicting modes for IPv4/unicast in default
		// (receive) vs red (send) must not conflict across VRFs.
		require.NoError(t, ci.AddPeerCapabilityInInstance("", "bgp-addpath", overlapPeer, PluginCapability{
			Code:     69,
			Encoding: rpc.CapEncodingHex,
			Payload:  "00010101", // IPv4 unicast receive
		}))
		require.NoError(t, ci.AddPeerCapabilityInInstance(vrfRed, "bgp-addpath", overlapPeer, PluginCapability{
			Code:     69,
			Encoding: rpc.CapEncodingHex,
			Payload:  "00010102", // IPv4 unicast send
		}))

		// Default queries via "", "default", and legacy GetCapabilitiesForSelectors agree.
		defGlobal := ci.GlobalCapabilitiesInInstance("")
		require.Len(t, defGlobal, 1)
		assert.Equal(t, []byte("default-router"), defGlobal[0].Value)
		assert.Empty(t, defGlobal[0].NetworkInstance)
		assert.Equal(t, defGlobal, ci.GlobalCapabilitiesInInstance("default"))

		redGlobal := ci.GlobalCapabilitiesInInstance(vrfRed)
		require.Len(t, redGlobal, 1)
		assert.Equal(t, []byte("red-router"), redGlobal[0].Value)
		assert.Equal(t, vrfRed, redGlobal[0].NetworkInstance)
		assert.Empty(t, ci.GlobalCapabilitiesInInstance(vrfBlue))

		byCode := func(caps []InjectedCapability) map[uint8]InjectedCapability {
			out := make(map[uint8]InjectedCapability, len(caps))
			for _, c := range caps {
				out[c.Code] = c
			}
			return out
		}

		defPeer := byCode(ci.CapabilitiesForPeerInInstance("default", overlapPeer))
		legacyPeer := byCode(ci.GetCapabilitiesForSelectors(overlapPeer))
		assert.Equal(t, defPeer, legacyPeer)
		assert.Equal(t, []byte{0x01}, defPeer[9].Value)
		assert.Equal(t, []byte("default-router"), defPeer[73].Value)
		assert.Equal(t, []byte{0x00, 0x01, 0x01, 0x01}, defPeer[69].Value)

		redPeer := byCode(ci.CapabilitiesForPeerInInstance(vrfRed, overlapPeer))
		assert.Equal(t, []byte{0x03}, redPeer[9].Value)
		assert.Equal(t, []byte("red-router"), redPeer[73].Value)
		assert.Equal(t, []byte{0x00, 0x01, 0x01, 0x02}, redPeer[69].Value)

		// Blue has neither default nor red capabilities.
		assert.Empty(t, ci.CapabilitiesForPeerInInstance(vrfBlue, overlapPeer))
	})

	t.Run("atomic_multi_vrf_replace_and_conflict_rollback", func(t *testing.T) {
		ci := NewCapabilityInjector()

		// Install via wire DeclareCapabilitiesInput (reading decl.NetworkInstance).
		require.NoError(t, ci.ReplaceRPCPluginCapabilities(map[string]*rpc.DeclareCapabilitiesInput{
			"bgp-role": {
				Capabilities: []rpc.CapabilityDecl{
					{NetworkInstance: "", Code: 9, Encoding: rpc.CapEncodingHex, Payload: "01", Peers: []string{overlapPeer}},
					{NetworkInstance: vrfRed, Code: 9, Encoding: rpc.CapEncodingHex, Payload: "03", Peers: []string{overlapPeer}},
					{NetworkInstance: vrfBlue, Code: 9, Encoding: rpc.CapEncodingHex, Payload: "04", Peers: []string{overlapPeer}},
				},
			},
			"ext-red": {
				Capabilities: []rpc.CapabilityDecl{
					{NetworkInstance: vrfRed, Code: 70, Encoding: rpc.CapEncodingHex, Payload: "aa", Peers: []string{overlapPeer}},
				},
			},
		}))

		// Atomic reload of bgp-role drops blue, updates red, keeps default, and
		// leaves ext-red untouched.
		require.NoError(t, ci.ReplaceRPCPluginCapabilities(map[string]*rpc.DeclareCapabilitiesInput{
			"bgp-role": {
				Capabilities: []rpc.CapabilityDecl{
					{NetworkInstance: "default", Code: 9, Encoding: rpc.CapEncodingHex, Payload: "01", Peers: []string{overlapPeer}},
					{NetworkInstance: vrfRed, Code: 9, Encoding: rpc.CapEncodingHex, Payload: "02", Peers: []string{overlapPeer}},
				},
			},
		}))

		defCaps := ci.CapabilitiesForPeerInInstance("", overlapPeer)
		require.Len(t, defCaps, 1)
		assert.Equal(t, []byte{0x01}, defCaps[0].Value)

		redCaps := ci.CapabilitiesForPeerInInstance(vrfRed, overlapPeer)
		require.Len(t, redCaps, 2)
		assert.Empty(t, ci.CapabilitiesForPeerInInstance(vrfBlue, overlapPeer))

		// Conflicting multi-VRF replace must fail atomically and preserve live state.
		conflict := map[string]*PluginCapabilities{
			"bgp-role": {
				PluginName: "bgp-role",
				Capabilities: []PluginCapability{
					{NetworkInstance: "", Code: 9, Encoding: rpc.CapEncodingHex, Payload: "00", Peers: []string{overlapPeer}},
					// Conflicts with ext-red code 70 in red:
					{NetworkInstance: vrfRed, Code: 70, Encoding: rpc.CapEncodingHex, Payload: "bb", Peers: []string{overlapPeer}},
				},
			},
		}
		require.Error(t, ci.CheckReplacePluginCapabilities(conflict))
		require.Error(t, ci.ReplacePluginCapabilities(conflict))

		// Default role must remain 0x01 (the refused candidate's 0x00 did not leak).
		afterDef := ci.CapabilitiesForPeerInInstance("", overlapPeer)
		require.Len(t, afterDef, 1)
		assert.Equal(t, []byte{0x01}, afterDef[0].Value)
	})

	t.Run("surviving_open_policy_entries_across_vrfs", func(t *testing.T) {
		ci := NewCapabilityInjector()
		require.NoError(t, ci.AddPluginCapabilities(&PluginCapabilities{
			PluginName: "bgp-role",
			Capabilities: []PluginCapability{
				{NetworkInstance: "", Code: 9, Encoding: rpc.CapEncodingHex, Payload: "01", Peers: []string{overlapPeer}},
				{NetworkInstance: vrfRed, Code: 9, Encoding: rpc.CapEncodingHex, Payload: "03", Peers: []string{overlapPeer}},
			},
			Done: true,
		}))
		// Global-only capability from a validator does NOT make it a per-peer OPEN-policy holder.
		require.NoError(t, ci.AddGlobalCapabilityInInstance(vrfRed, "bgp-global-validator", PluginCapability{
			Code:     73,
			Encoding: rpc.CapEncodingText,
			Payload:  "red-host",
		}))
		// Non-validator with per-peer capability is excluded from OPEN-policy list.
		require.NoError(t, ci.AddPeerCapabilityInInstance(vrfRed, "bgp-gr", overlapPeer, PluginCapability{
			Code:     64,
			Encoding: rpc.CapEncodingHex,
			Payload:  "0078",
		}))

		validators := map[string]bool{
			"bgp-role":             true,
			"bgp-global-validator": true,
		}
		assert.Equal(t, []string{"bgp-role"}, ci.PluginsWithPerPeerOpenPolicyInInstance("", validators, overlapPeer))
		assert.Equal(t, []string{"bgp-role"}, ci.PluginsWithPerPeerOpenPolicyInInstance(vrfRed, validators, overlapPeer))
		assert.Empty(t, ci.PluginsWithPerPeerOpenPolicyInInstance(vrfBlue, validators, overlapPeer))

		// Replacing bgp-role in red alone (dropping red's entry) preserves
		// default's surviving OPEN-policy entry.
		require.NoError(t, ci.ReplacePluginCapabilitiesInInstance(vrfRed, map[string]*PluginCapabilities{
			"bgp-role": nil,
		}))
		assert.Equal(t, []string{"bgp-role"}, ci.PluginsWithPerPeerOpenPolicyInInstance("", validators, overlapPeer))
		assert.Empty(t, ci.PluginsWithPerPeerOpenPolicyInInstance(vrfRed, validators, overlapPeer))

		// Removing bgp-role in red does not disturb default; removing in default clears default.
		ci.RemovePluginCapabilitiesInInstance("bgp-role", vrfRed)
		assert.Equal(t, []string{"bgp-role"}, ci.PluginsWithPerPeerOpenPolicyInInstance("", validators, overlapPeer))
		ci.RemovePluginCapabilitiesInInstance("bgp-role", "")
		assert.Empty(t, ci.PluginsWithPerPeerOpenPolicyInInstance("", validators, overlapPeer))
	})
}
