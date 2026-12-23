// Design: docs/architecture/iface/logical-name-resolution.md -- a VLAN unit's learned state lives on <entry>.<vlan-id>
// Related: learned_state.go -- configuredDHCP, releaseDepartedState
// Related: dhcp_vlan_unit_test.go -- vlanDHCPConfig

package iface

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/system"
)

// TestReleaseDepartedStateStopsOnlyWhatTheNewConfigDrops covers the half of a
// reload that runs before the devices change.
//
// VALIDATES: the client of a VLAN unit the new config drops or renumbers is
// stopped, every other client keeps running, and no client is started.
// PREVENTS: a client stopped after its VLAN is deleted, which has no device to
// send its DHCPv6 Release from.
func TestReleaseDepartedStateStopsOnlyWhatTheNewConfigDrops(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	recorder := newDHCPClientRecorder(t)
	active := map[dhcpUnitKey]dhcpEntry{}
	reconcileDHCP(vlanDHCPConfig(t, "eth0", "", "100"), nil, active, log)
	vlan := recorder.clients["eth0.100/isp"]
	require.NotNil(t, vlan)
	created := len(recorder.created)

	releaseDepartedState(vlanDHCPConfig(t, "eth0", "", "200"), active,
		map[string]bool{}, map[routerKey]routerEntry{}, map[string]int{}, nil, log)

	assert.True(t, vlan.stopped, "the renumbered VLAN's client must stop before the apply")
	assert.False(t, recorder.clients["eth0/0"].stopped, "the untagged unit did not change")
	assert.Len(t, recorder.created, created, "a client of the new config waits for its device")
	assert.Contains(t, active, dhcpUnitKey{ifaceName: "eth0", unit: "0"})
	assert.NotContains(t, active, dhcpUnitKey{ifaceName: "eth0.100", unit: "isp"})
}

// TestReleaseDepartedStateKeepsTheAutoClient covers the one client no config
// names.
//
// VALIDATES: the client dhcp-auto discovered survives a reload that still has
// dhcp-auto, and stops when a unit declares DHCP.
// PREVENTS: every reload dropping the address of a router that runs on
// dhcp-auto.
func TestReleaseDepartedStateKeepsTheAutoClient(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	release := func(next *ifaceConfig) *stoppableDHCPClient {
		client := &stoppableDHCPClient{}
		active := map[dhcpUnitKey]dhcpEntry{{ifaceName: "eth0", unit: dhcpAutoUnit}: {client: client}}
		releaseDepartedState(next, active, map[string]bool{}, map[routerKey]routerEntry{}, map[string]int{}, nil, log)
		return client
	}

	assert.False(t, release(&ifaceConfig{DHCPAuto: true}).stopped)

	declared := vlanDHCPConfig(t, "eth1", "", "100")
	declared.DHCPAuto = true
	assert.True(t, release(declared).stopped)
}

// TestReleaseDepartedStateStopsWhatChangesItsInstance covers a client that both configs have,
// on an interface that moves.
//
// VALIDATES: the client of dhcp-auto stops when its card goes to a named instance, and the one
// of a PPPoE client when the client goes to another instance. Neither stops for another move.
// PREVENTS: a lease of the default instance that is in a named one until the apply ends.
//
// MUTATION: drop the comparison of the instance from releaseDepartedState, and the client of
// the PPPoE session runs on. Drop takesDevice there, and the one of dhcp-auto does.
func TestReleaseDepartedStateStopsWhatChangesItsInstance(t *testing.T) {
	useAsRunning(t, newInstanceKernel(t, instanceLinks()...), nil)
	stops := func(next *ifaceConfig, key dhcpUnitKey, params dhcpParams) bool {
		client := &stoppableDHCPClient{}
		releaseDepartedState(next, map[dhcpUnitKey]dhcpEntry{key: {client: client, params: params}},
			map[string]bool{}, map[routerKey]routerEntry{}, map[string]int{}, nil, slog.New(slog.DiscardHandler))
		return client.stopped
	}

	auto := dhcpUnitKey{ifaceName: "eth0", unit: dhcpAutoUnit}
	card, other := instancesConfig(t, instance("red", 1001, "eth0")), instancesConfig(t, instance("red", 1001, "dum0"))
	card.DHCPAuto, other.DHCPAuto = true, true
	assert.True(t, stops(card, auto, dhcpParams{v4: true}))
	assert.False(t, stops(other, auto, dhcpParams{v4: true}))

	session := dhcpUnitKey{ifaceName: "wan", unit: pppoeClientDHCPUnit}
	red := instancesConfig(t, instance("red", 1001, "wan"))
	red.PPPoEClient = []pppoeClientEntry{{
		Name: "wan", IPv6: PPPoEClientIPv6{Enabled: true, DHCPv6: dhcpv6UnitConfig{Enabled: true}},
	}}
	assert.True(t, stops(red, session, dhcpParams{v6: true}))
	assert.False(t, stops(red, session, dhcpParams{v6: true, instance: "red"}))
}

// TestRARDNSSRecordOfAVLANUnitNamesTheVLAN covers the name the servers of a
// Router Advertisement are recorded under.
//
// VALIDATES: servers announced on a VLAN carry <entry>.<vlan-id>, the name the
// unit's DHCP client records its own servers under.
// PREVENTS: one received-interface value selecting a unit's DHCP servers and
// missing its Router Advertisement servers.
func TestRARDNSSRecordOfAVLANUnitNamesTheVLAN(t *testing.T) {
	resolvers := &system.Resolvers{}
	p := newRARDNSS(resolvers, slog.New(slog.DiscardHandler))
	p.device = func(logical string) (string, error) { return logical, nil }
	t.Cleanup(p.stop)
	acceptRA := 2
	p.setTargets(&ifaceConfig{Ethernet: []ifaceEntry{{
		Name:  "eth0",
		Units: []unitEntry{{Label: "isp", VLANID: 100, IPv6: &ipv6Settings{AcceptRA: &acceptRA}}},
	}}})

	p.handle(userOptEvent(t, "eth0.100", rdnssOption(t, 600, "2001:db8::53")))

	records := raRecords(resolvers)
	require.Len(t, records, 1)
	assert.Equal(t, "eth0.100", records[0].Interface)

	p.setTargets(&ifaceConfig{})
	assert.Empty(t, raRecords(resolvers), "a dropped unit's record is withdrawn under the same name")
}
