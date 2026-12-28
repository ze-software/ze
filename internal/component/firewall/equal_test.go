package firewall

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTableEqualAndClone(t *testing.T) {
	lvl := uint32(4)
	grp := uint16(2)
	src := Table{
		Name:   "ze_filter",
		Family: FamilyInet,
		Chains: []Chain{{
			Name:     "in",
			IsBase:   true,
			Type:     ChainFilter,
			Hook:     HookInput,
			Priority: 0,
			Policy:   PolicyAccept,
			Terms: []Term{{
				Name: "allow-ssh",
				Matches: []Match{
					MatchSourceAddress{Prefixes: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}},
					MatchDestinationPort{Ranges: []PortRange{{Lo: 22, Hi: 22}}},
				},
				Actions: []Action{
					Log{Prefix: "ssh: ", Level: &lvl, Group: &grp},
					Accept{},
				},
			}},
		}},
		Sets: []Set{{
			Name:     "dyn4",
			Type:     SetTypeIPv4,
			Flags:    SetFlagDynamic,
			Size:     1024,
			Elements: []SetElement{{Value: "10.0.0.1"}},
		}},
		Flowtables: []Flowtable{{
			Name:    "ft0",
			Hook:    HookIngress,
			Devices: []string{"eth0"},
		}},
		CtHelpers: []CtHelper{{
			Name:     "ftp",
			Helper:   "ftp",
			Protocol: "tcp",
		}},
	}

	cloned := CloneTables([]Table{src})
	require.Len(t, cloned, 1)
	assert.True(t, src.Equal(cloned[0]))

	// Mutating source slices and pointers must not affect the clone.
	lvl = 7
	sa, ok := src.Chains[0].Terms[0].Matches[0].(MatchSourceAddress)
	require.True(t, ok)
	sa.Prefixes[0] = netip.MustParsePrefix("192.0.2.0/24")
	src.Flowtables[0].Devices[0] = "eth1"
	assert.False(t, src.Equal(cloned[0]))

	// Nil vs empty slices must compare equal.
	a := Table{Name: "ze_empty", Family: FamilyInet, Chains: []Chain{}}
	b := Table{Name: "ze_empty", Family: FamilyInet}
	assert.True(t, a.Equal(b))

	// Topology changes on tables without topology-sensitive matches must still compare equal,
	// so unrelated network-instance reloads do not rebuild top-level ze_filter handles.
	topoBefore := &NetworkTopology{DefaultInterfaces: []string{"eth0", "eth1"}}
	topoAfter := &NetworkTopology{
		DefaultInterfaces: []string{"eth0"},
		Instances:         []NetworkInstanceTopology{{Name: "red", TableID: 1001, Members: []string{"eth1"}}},
	}
	plainBefore := cloned[0]
	plainBefore.Topology = topoBefore
	plainAfter := cloned[0]
	plainAfter.Topology = topoAfter
	assert.True(t, plainBefore.Equal(plainAfter))

	// Topology-sensitive matches MUST detect NetworkTopology changes.
	for _, m := range []Match{
		MatchInputInterface{Name: "eth1"},
		MatchInputNetworkInstance{Name: "red"},
		MatchOutputNetworkInstance{Name: "red"},
		MatchInSet{SetName: "ifaces", MatchField: SetFieldInputIface},
	} {
		sensBefore := Table{
			Name:     "ze_sens",
			Family:   FamilyInet,
			Topology: topoBefore,
			Chains: []Chain{{
				Name: "in",
				Terms: []Term{{
					Name:    "t1",
					Matches: []Match{m},
					Actions: []Action{Accept{}},
				}},
			}},
		}
		sensAfter := sensBefore
		sensAfter.Topology = topoAfter
		assert.False(t, sensBefore.Equal(sensAfter))
	}
}
