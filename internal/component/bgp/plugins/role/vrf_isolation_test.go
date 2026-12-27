// Design: docs/architecture/meta/role.md -- per-VRF BGP role and OTC isolation
// Related: run.go -- roleState and roleRun.instances
// Related: role.go -- applyValidateOpen, forgetRemovedPeer, pruneLearnedRoles

package role

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/slogutil"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRoleIsolatesVRFs verifies that overlapping peer IP 192.0.2.2 configured
// with different RFC 9234 roles in default (provider), red (customer), and
// blue (peer) gets isolated capabilities, OPEN validation, learned roles,
// OTC ingress/egress decisions, and removal cleanup with zero cross-VRF bleed.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-34 (role per-VRF isolation).
// PREVENTS: cross-VRF bleed on peer role config, learned roles, or OTC gates.
func TestRoleIsolatesVRFs(t *testing.T) {
	t.Parallel()

	run := newRoleRun(slogutil.DiscardLogger())
	sections := []sdk.ConfigSection{
		{
			Root: configRootBGP,
			Data: `{"bgp":{"peer":{"192.0.2.2":{"connection":{"remote":{"ip":"192.0.2.2"}},"session":{"asn":{"local":65000,"remote":65001}},"role":{"import":"provider"}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "red",
			Data:            `{"network":{"instance":{"red":{"bgp":{"peer":{"192.0.2.2":{"connection":{"remote":{"ip":"192.0.2.2"}},"session":{"asn":{"local":65000,"remote":65002}},"role":{"import":"customer"}}}}}}}}`,
		},
		{
			Root:            instanceRootBGP,
			NetworkInstance: "blue",
			Data:            `{"network":{"instance":{"blue":{"bgp":{"peer":{"192.0.2.2":{"connection":{"remote":{"ip":"192.0.2.2"}},"session":{"asn":{"local":65000,"remote":65003}},"role":{"import":"peer"}}}}}}}}`,
		},
	}

	// 1. Per-VRF capability declarations carry NetworkInstance and distinct role codes.
	decl, err := run.capabilityExtractor()(sections)
	require.NoError(t, err)
	caps := decl.Capabilities
	require.Len(t, caps, 3)
	capByInst := make(map[string]sdk.CapabilityDecl, len(caps))
	for _, c := range caps {
		assert.Equal(t, uint8(roleCapCode), c.Code)
		capByInst[c.NetworkInstance] = c
	}
	assert.Equal(t, "00", capByInst[""].Payload)     // provider = 0
	assert.Equal(t, "03", capByInst["red"].Payload)  // customer = 3
	assert.Equal(t, "04", capByInst["blue"].Payload) // peer = 4

	// 2. Install config across all 3 VRFs.
	cfg, present, err := run.parseRoleConfig(sections)
	require.NoError(t, err)
	require.True(t, present)
	run.publishRoleConfig(cfg)
	run.pruneLearnedRoles()

	// 3. OPEN validation per VRF:
	// default (local provider) expects remote customer (3), rejects remote provider (0).
	// red (local customer) expects remote provider (0), rejects remote customer (3).
	// blue (local peer) expects remote peer (4).
	validate := func(inst string, remoteCode uint8, gen uint64) *sdk.ValidateOpenOutput {
		installed := run.installedRoleConfigInInstance(inst)
		return run.applyValidateOpen(installed.peers, installed.nameToIP, &sdk.ValidateOpenInput{
			NetworkInstance: inst,
			Peer:            "192.0.2.2",
			Generation:      gen,
			Remote: sdk.ValidateOpenMessage{
				Capabilities: []sdk.ValidateOpenCapability{{Code: roleCapCode, Hex: hexByte(remoteCode)}},
			},
		})
	}

	assert.True(t, validate("", 3, 1).Accept)
	assert.False(t, validate("", 0, 2).Accept)
	assert.True(t, validate("", 3, 3).Accept)

	assert.True(t, validate("red", 0, 1).Accept)
	assert.False(t, validate("red", 3, 2).Accept)
	assert.True(t, validate("red", 0, 3).Accept)

	assert.True(t, validate("blue", 4, 1).Accept)
	assert.False(t, validate("blue", 3, 2).Accept)
	assert.True(t, validate("blue", 4, 3).Accept)

	// 4. OTC ingress evaluation on the same peer IP 192.0.2.2 behaves differently per VRF:
	// default (remote customer) -> does NOT stamp OTC; red (remote provider) -> stamps ASN 65002;
	// blue (remote peer) -> stamps ASN 65003.
	peerAddr := netip.MustParseAddr("192.0.2.2")
	// Minimal IPv4 unicast UPDATE announcing 10.0.0.0/8 with ORIGIN=IGP (no OTC).
	update := []byte{0, 0, 0, 4, 0x40, 1, 1, 0, 8, 10}

	defDec := run.decideOTCIngress(filterapi.PeerFilterInfo{Address: peerAddr, Name: "192.0.2.2", PeerAS: 65001}, update)
	redDec := run.decideOTCIngress(filterapi.PeerFilterInfo{NetworkInstance: "red", Address: peerAddr, Name: "192.0.2.2", PeerAS: 65002}, update)
	blueDec := run.decideOTCIngress(filterapi.PeerFilterInfo{NetworkInstance: "blue", Address: peerAddr, Name: "192.0.2.2", PeerAS: 65003}, update)

	assert.Equal(t, uint32(0), defDec.stampASN)
	assert.Equal(t, uint32(65002), redDec.stampASN)
	assert.Equal(t, uint32(65003), blueDec.stampASN)

	// 5. Removing peer 192.0.2.2 in red forgets ONLY red's learned role; default and blue keep theirs.
	run.forgetRemovedPeer(filterapi.PeerFilterInfo{NetworkInstance: "red", Address: peerAddr, Name: "192.0.2.2"}, 10)
	_, defLearned := run.getFilterConfigInInstance("", "192.0.2.2", "192.0.2.2", "")
	_, redLearned := run.getFilterConfigInInstance("red", "192.0.2.2", "192.0.2.2", "")
	_, blueLearned := run.getFilterConfigInInstance("blue", "192.0.2.2", "192.0.2.2", "")
	assert.Equal(t, roleCustomer, defLearned)
	assert.Equal(t, "", redLearned)
	assert.Equal(t, rolePeer, blueLearned)

	// 6. Removing red via partial reload (only red's empty {} section) drops ONLY
	// red config while keeping default and blue intact.
	cfgAfter, present, err := run.parseRoleConfigWithBase(cfg, []sdk.ConfigSection{
		{Root: instanceRootBGP, NetworkInstance: "red", Data: `{}`},
	})
	require.NoError(t, err)
	require.True(t, present)
	run.publishRoleConfig(cfgAfter)
	run.pruneLearnedRoles()

	defCfg, _ := run.getFilterConfigInInstance("", "192.0.2.2", "192.0.2.2", "")
	redCfg, _ := run.getFilterConfigInInstance("red", "192.0.2.2", "192.0.2.2", "")
	blueCfg, _ := run.getFilterConfigInInstance("blue", "192.0.2.2", "192.0.2.2", "")
	require.NotNil(t, defCfg)
	assert.Nil(t, redCfg)
	require.NotNil(t, blueCfg)

	// 7. Per-VRF drop metrics carry network_instance label ("default" vs "red").
	rec := installRecordingMetrics(t)
	run.recordDropInInstance(dropLeak, "", peerAddr, roleCustomer)
	run.recordDropInInstance(dropLeak, "red", peerAddr, roleCustomer)
	assert.Equal(t, int64(1), rec.value(metricRouteRejects, reasonLabelLeak+",default"))
	assert.Equal(t, int64(1), rec.value(metricRouteRejects, reasonLabelLeak+",red"))
	assert.Equal(t, int64(0), rec.value(metricRouteRejects, reasonLabelLeak+",blue"))
}
