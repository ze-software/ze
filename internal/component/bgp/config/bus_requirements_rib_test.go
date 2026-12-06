// Design: docs/architecture/api/architecture.md -- BGP bus feature requirement checks for rib to disable (C-10, AC-17).
// Related: bus_requirements.go -- checkFlowSpecRequirements, checkRedistributionRequirements, checkExplicitAIGPRequirements.
package bgpconfig

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestFlowSpecRequirementSkipsRIBToDisabledPeer validates C-10 and AC-17:
// FlowSpec authorization covers only peers whose received routes enter the RIB,
// so a FlowSpec peer with `rib { to disable; }` commits cleanly, while a peer
// without `rib to disable` whose bus rules cut the RIB is still refused, and
// both BGP redistribution (`import bgp`) and explicit `aigp` refuse peers with
// `rib { to disable; }` naming the feature, peer, and `rib { to disable; }` line.
//
// VALIDATES: AC-17 / C-10 -- checkFlowSpecRequirements skips peers with `rib to
// disable`; checkRedistributionRequirements (source bgp) and
// checkExplicitAIGPRequirements refuse `rib to disable` with an opererr.Error
// naming the feature, peer, and `rib { to disable; }` line to remove.
// PREVENTS: migrated FlowSpec configs failing commit validation when peers keep
// received routes out of the RIB, or redistribution/AIGP silently loading or
// producing a misleading generic receive-allow fix when `rib to disable` is set.
func TestFlowSpecRequirementSkipsRIBToDisabledPeer(t *testing.T) {
	t.Run("flowspec accepts peer with rib to disable", func(t *testing.T) {
		const cfg = `
bus {
    participant /bgp/peer/flow-peer {
        rib { to disable; from enable; }
    }
}
bgp {
    router-id 10.0.0.1;
    session { asn { local 65000; } }
    peer flow-peer {
        connection {
            remote { ip 10.0.0.2; }
            local  { ip 10.0.0.1; }
        }
        session {
            asn { local 65000; remote 65001; }
            family {
                ipv4/unicast { prefix { maximum 1000; } }
                ipv4/flow { prefix { maximum 1000; } }
            }
        }
    }
}
`
		res, err := config.LoadConfig(cfg, "", nil)
		require.NoError(t, err, "FlowSpec peer with rib to disable must be accepted")
		peers, err := PeersFromConfigTree(res.Tree.Clone())
		require.NoError(t, err)
		require.Len(t, peers, 1)
	})

	t.Run("flowspec still refuses non-rib-disabled peer whose bus cuts RIB", func(t *testing.T) {
		const cfg = `
bus {
    endpoint collector {
        external { run "/bin/true"; }
        receive { allow [ bgp:update bgp:state ]; }
    }
    participant /bgp/peer/flow-peer {
        rib { to disable; from enable; }
    }
}
bgp {
    router-id 10.0.0.1;
    session { asn { local 65000; } }
    peer flow-peer {
        connection {
            remote { ip 10.0.0.2; }
            local  { ip 10.0.0.1; }
        }
        session {
            asn { local 65000; remote 65001; }
            family {
                ipv4/unicast { prefix { maximum 1000; } }
                ipv4/flow { prefix { maximum 1000; } }
            }
        }
    }
    peer cut-peer {
        connection {
            remote { ip 10.0.0.3; }
            local  { ip 10.0.0.1; }
        }
        session {
            asn { local 65000; remote 65002; }
            family { ipv4/unicast { prefix { maximum 1000; } } }
        }
        bus { send { to [ /bus/endpoint/collector ]; } }
    }
}
`
		_, err := config.LoadConfig(cfg, "", nil)
		require.Error(t, err, "non-rib-disabled peer cutting RIB must still be refused under FlowSpec")
		require.Contains(t, err.Error(), "FlowSpec")
		require.Contains(t, err.Error(), "cut-peer")
		require.NotContains(t, err.Error(), "flow-peer")
	})

	t.Run("redistribution from bgp refuses peer with rib to disable", func(t *testing.T) {
		const cfg = `
bus {
    participant /bgp/peer/upstream {
        rib { to disable; from enable; }
    }
}
bgp {
    router-id 10.0.0.1;
    session { asn { local 65000; } }
    peer upstream {
        connection {
            remote { ip 10.0.0.2; }
            local  { ip 10.0.0.1; }
        }
        session {
            asn { local 65000; remote 65001; }
        }
    }
}
ospf {
    router-id 10.0.0.1;
}
redistribute {
    destination ospf {
        import bgp;
    }
}
`
		_, err := config.LoadConfig(cfg, "", nil)
		require.Error(t, err, "redistribution from bgp must refuse peer with rib to disable")
		var oe *opererr.Error
		require.ErrorAs(t, err, &oe)
		require.Contains(t, err.Error(), "redistribution")
		require.Contains(t, err.Error(), "upstream")
		require.Contains(t, err.Error(), "rib { to disable; }")
		require.Contains(t, oe.Fix(), "rib { to disable; }")
	})

	t.Run("explicit aigp refuses peer with rib to disable", func(t *testing.T) {
		const cfg = `
bus {
    participant /bgp/peer/upstream {
        rib { to disable; from enable; }
    }
}
bgp {
    router-id 10.0.0.1;
    session { asn { local 65000; } }
    peer upstream {
        connection {
            remote { ip 10.0.0.2; }
            local  { ip 10.0.0.1; }
        }
        session {
            asn { local 65000; remote 65001; }
            aigp { enabled true; }
        }
    }
}
`
		_, err := config.LoadConfig(cfg, "", nil)
		require.Error(t, err, "explicit aigp must refuse peer with rib to disable")
		var oe *opererr.Error
		require.ErrorAs(t, err, &oe)
		require.Contains(t, err.Error(), "AIGP")
		require.Contains(t, err.Error(), "upstream")
		require.Contains(t, err.Error(), "rib { to disable; }")
		require.Contains(t, oe.Fix(), "rib { to disable; }")
	})
}
