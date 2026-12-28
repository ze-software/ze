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
}
