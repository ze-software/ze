// Design: docs/architecture/iface/logical-name-resolution.md -- a VLAN unit's learned state lives on <entry>.<vlan-id>
// Related: register.go -- reconcileDHCP, writtenRoutePriorities, handleDHCPLeaseEvent
// Related: disable_test.go -- dhcpClientRecorder

package iface

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// vlanDHCPConfig builds one ethernet interface with an untagged unit and a VLAN
// unit, both asking for DHCPv4. entryBody carries leaves of the entry itself,
// such as a hardware selector.
func vlanDHCPConfig(t *testing.T, name, entryBody, vlanID string) *ifaceConfig {
	t.Helper()
	return mustParseIfaceJSON(t, `{
		"interface": {
			"ethernet": {
				"`+name+`": {`+entryBody+`
					"unit": {
						"0": {"ipv4": {"dhcp": {"enabled": "true"}}},
						"isp": {
							"vlan-id": "`+vlanID+`",
							"ipv4": {"dhcp": {"enabled": "true"}}
						}
					}
				}
			}
		}
	}`)
}

// TestDHCPClientOfAVLANUnitRunsOnTheVLAN drives an operator's config through
// the parser into the reconcile that starts the DHCP clients.
//
// VALIDATES: the client of a unit with a vlan-id is started on the VLAN,
// <entry>.<vlan-id>, and the client of an untagged unit on the entry itself.
// PREVENTS: a VLAN unit whose client asks for its lease untagged on the parent
// and installs the address and the default route there, so the VLAN never gets
// an address and the parent carries one the operator did not ask for.
func TestDHCPClientOfAVLANUnitRunsOnTheVLAN(t *testing.T) {
	log := slog.New(slog.DiscardHandler)

	t.Run("each unit gets its own device", func(t *testing.T) {
		recorder := newDHCPClientRecorder(t)
		active := map[dhcpUnitKey]dhcpEntry{}

		reconcileDHCP(vlanDHCPConfig(t, "eth0", "", "100"), nil, active, log)

		assert.ElementsMatch(t, []string{"eth0/0", "eth0.100/isp"}, recorder.created)
	})

	t.Run("a VLAN of a selector-bound entry keeps its logical name", func(t *testing.T) {
		recorder := newDHCPClientRecorder(t)
		active := map[dhcpUnitKey]dhcpEntry{}
		cfg := vlanDHCPConfig(t, "wan", `"os-name": "enp1s0",`, "100")

		reconcileDHCP(cfg, nil, active, log)

		assert.ElementsMatch(t, []string{"wan/0", "wan.100/isp"}, recorder.created)
		assert.Contains(t, cfg.selectedUnitMap(), "wan.100",
			"the resolver has to know the name the client was given")
	})

	t.Run("a new vlan-id moves the client", func(t *testing.T) {
		recorder := newDHCPClientRecorder(t)
		active := map[dhcpUnitKey]dhcpEntry{}
		reconcileDHCP(vlanDHCPConfig(t, "eth0", "", "100"), nil, active, log)
		before := recorder.clients["eth0.100/isp"]
		require.NotNil(t, before)

		reconcileDHCP(vlanDHCPConfig(t, "eth0", "", "200"), nil, active, log)

		assert.True(t, before.stopped, "the client of the old VLAN must stop")
		assert.Contains(t, recorder.created, "eth0.200/isp")
		assert.False(t, recorder.clients["eth0/0"].stopped, "the untagged unit did not change")
		assert.Len(t, active, 2)
	})
}

// TestDHCPLeaseOfAVLANUnitFollowsTheVLANLink proves the failover state is found
// under the name the kernel's link events carry.
//
// VALIDATES: a lease on the VLAN records its gateway on the entry a link event
// for the VLAN reaches, and on no entry of the parent.
// PREVENTS: a VLAN that loses its carrier and keeps its default route at full
// priority, or a parent event that moves a route the parent never held.
func TestDHCPLeaseOfAVLANUnitFollowsTheVLANLink(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	newDHCPClientRecorder(t)
	active := map[dhcpUnitKey]dhcpEntry{}
	reconcileDHCP(vlanDHCPConfig(t, "eth0", "", "100"), nil, active, log)

	handleDHCPLeaseEvent(`{"name":"eth0.100","unit":"isp","router":"192.0.2.1"}`, active, log)

	assert.Equal(t, "192.0.2.1", active[dhcpUnitKey{ifaceName: "eth0.100", unit: "isp"}].gateway)
	assert.Empty(t, active[dhcpUnitKey{ifaceName: "eth0", unit: "0"}].gateway)
}

// TestWrittenRoutePriorityOfAVLANUnitNamesTheVLAN covers the IPv6 half of a
// unit's learned default routes.
//
// VALIDATES: route-priority written on a VLAN unit makes ze own the router
// advertisement default routes of the VLAN, and leaves the parent's to the
// kernel unless the parent's own unit writes the leaf.
// PREVENTS: ze suppressing the kernel's IPv6 default route on the parent, and
// never installing the VLAN's at the metric the operator wrote.
func TestWrittenRoutePriorityOfAVLANUnitNamesTheVLAN(t *testing.T) {
	config := func(untagged string) *ifaceConfig {
		return mustParseIfaceJSON(t, `{
			"interface": {
				"ethernet": {
					"eth0": {
						"unit": {
							"0": {`+untagged+`},
							"isp": {"vlan-id": "100", "route-priority": "7", "ipv6": {"accept-ra": "2"}}
						}
					}
				}
			}
		}`)
	}

	assert.Equal(t, map[string]int{"eth0.100": 7}, writtenRoutePriorities(config("")))
	assert.Equal(t, map[string]int{"eth0": 3, "eth0.100": 7},
		writtenRoutePriorities(config(`"route-priority": "3", "ipv6": {"accept-ra": "2"}`)))
}
