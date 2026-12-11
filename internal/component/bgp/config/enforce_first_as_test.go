// Design: docs/architecture/config/syntax.md — BGP group-to-peer inheritance
// Related: ../reactor/config.go — session enforce-first-as parsing
// Related: ../reactor/rfc7947_enforce_first_as_test.go — the leaf on the receive path

package bgpconfig

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
)

// enforceFirstASConfig sets session enforce-first-as false on a static group
// and on a dynamic group, overrides it back to true on one member of the static
// group, and leaves it unwritten on a peer outside any group.
const enforceFirstASConfig = `
bgp {
	router-id 1.2.3.4;
	filter {
		import { final accept; }
		export { final accept; }
	}
	session {
		asn { local 65000; }
	}

	group route-servers {
		session {
			enforce-first-as false;
		}
		peer inherits {
			connection {
				remote { ip 192.0.2.1; }
				local { ip auto; }
			}
			session {
				asn { remote 65001; }
			}
		}
		peer overrides {
			connection {
				remote { ip 192.0.2.2; }
				local { ip auto; }
			}
			session {
				asn { remote 65002; }
				enforce-first-as true;
			}
		}
	}

	group ix {
		connection {
			remote { ip dynamic; connect false; range 10.0.0.0/8; }
			local  { ip 10.0.0.1; accept true; }
		}
		session {
			asn { local 65010; }
			enforce-first-as false;
		}
	}

	peer standalone {
		connection {
			remote { ip 192.0.2.3; }
			local { ip auto; }
		}
		session {
			asn { remote 65003; }
		}
	}
}
`

// TestEnforceFirstASInheritsFromTheGroup parses the leaf through the YANG schema
// and the full peer walk, so the defaults and the group inheritance the daemon
// applies are the ones under test.
//
// VALIDATES: a group's enforce-first-as false reaches a member that does not
// write the leaf; a member's own true overrides its group's false; a peer
// outside any group keeps the YANG default true; a dynamic group's template
// carries the group's false to every member it builds.
// PREVENTS: a group-level switch that never reaches its peers (the operator
// turns the check off for every route server and sees routes still withdrawn),
// a peer override that the group value beats, and a dynamic member running
// with a value its group did not state.
func TestEnforceFirstASInheritsFromTheGroup(t *testing.T) {
	noInsertingPluginLoaded(t)
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(enforceFirstASConfig)
	require.NoError(t, err)

	peers, groups, err := peersAndDynamicGroups(tree)
	require.NoError(t, err)
	require.Len(t, peers, 3, "three static peers")
	require.Len(t, groups, 1, "one dynamic group")

	byAddress := make(map[netip.Addr]*reactor.PeerSettings, len(peers))
	for _, ps := range peers {
		byAddress[ps.Address] = ps
	}
	for _, tc := range []struct {
		address string
		want    bool
		why     string
	}{
		{"192.0.2.1", false, "a member that does not write the leaf inherits its group's false"},
		{"192.0.2.2", true, "a member's own true overrides its group's false"},
		{"192.0.2.3", true, "a peer outside any group keeps the YANG default"},
	} {
		ps, ok := byAddress[netip.MustParseAddr(tc.address)]
		require.True(t, ok, "no peer parsed at %s", tc.address)
		assert.Equal(t, tc.want, ps.EnforceFirstAS, "%s: %s", tc.address, tc.why)
	}

	assert.False(t, groups[0].Settings.EnforceFirstAS, "the dynamic group's template carries its false to every member")
}
