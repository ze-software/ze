// Design: docs/architecture/irr-owner.md -- consumer IRR/PeeringDB needs and closed-block start behavior
// Related: no_builtin_servers_schema_test.go -- schema-wide check for built-in servers
// Related: source_address_schema_test.go -- schema-wide check for source-address leaves

package infra_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas and registrations.
	resolveirr "github.com/ze-software/ze/internal/component/resolve/irr"
	"github.com/ze-software/ze/internal/component/resolve/peeringdb"
)

func parseIRRTreesForTest(t *testing.T, conf string) *config.Tree {
	t.Helper()
	res, err := config.LoadConfigForStart(conf, "irr-needs-test.conf", nil)
	require.NoError(t, err)
	require.NotNil(t, res.Tree)
	return res.Tree
}

func firstIRRNeed(tree *config.Tree) (string, bool) {
	if needs := resolveirr.NeededBy(tree); len(needs) > 0 {
		return needs[0].Where, true
	}
	return "", false
}

func firstPeeringDBNeed(tree *config.Tree) (string, bool) {
	for _, need := range resolveirr.NeededBy(tree) {
		if need.PeeringDB {
			return need.Where, true
		}
	}
	return "", false
}

// VALIDATES: Phase 3 consumer-need registration (ai/rules/plugins.md) --
// resolve/irr.NeededBy collects IRR and PeeringDB needs from BGP (direct peer,
// group-inherited, global-inherited, opted-out peer, bare ASN vs explicit
// AS-SET) and firewall (source-as-set, destination-as-set, source-asn,
// destination-asn, irr interface).
// PREVENTS: IRR validation missing an inherited BGP filter or firewall term,
// or requiring PeeringDB when every filter names an explicit AS-SET.
func TestIRRNeededBy(t *testing.T) {
	useLinuxSchema(t)

	t.Run("no consumers", func(t *testing.T) {
		tree := parseIRRTreesForTest(t, `system { host router1; }`)
		assert.Empty(t, resolveirr.NeededBy(tree))
	})

	t.Run("bgp direct peer explicit as-set needs irr only", func(t *testing.T) {
		tree := parseIRRTreesForTest(t, `
bgp {
	peer isp1 {
		connection { remote { ip 192.0.2.1; } local { ip 192.0.2.2; } }
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
			irr { as-set AS-ISP1; }
		}
		filter { import { filters [ bgp-filter-irr ]; final accept; } }
	}
}`)
		where, needIRR := firstIRRNeed(tree)
		require.True(t, needIRR)
		assert.Contains(t, where, "AS-ISP1")
		_, needPDB := firstPeeringDBNeed(tree)
		assert.False(t, needPDB, "explicit AS-SET must not require PeeringDB")
	})

	t.Run("bgp direct peer bare asn needs irr and peeringdb", func(t *testing.T) {
		tree := parseIRRTreesForTest(t, `
bgp {
	peer isp1 {
		connection { remote { ip 192.0.2.1; } local { ip 192.0.2.2; } }
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
		}
		filter { import { filters [ bgp-filter-irr ]; final accept; } }
	}
}`)
		whereIRR, needIRR := firstIRRNeed(tree)
		require.True(t, needIRR)
		assert.Contains(t, whereIRR, "AS65001")
		wherePDB, needPDB := firstPeeringDBNeed(tree)
		require.True(t, needPDB)
		assert.Contains(t, wherePDB, "AS65001")
	})

	t.Run("bgp group-inherited and global-inherited irr filter", func(t *testing.T) {
		groupTree := parseIRRTreesForTest(t, `
bgp {
	group customers {
		session {
			asn { local 65000; }
			router-id 1.2.3.4;
			irr { as-set AS-CUST; }
		}
		filter { import { filters [ bgp-filter-irr ]; final accept; } }
		peer c1 {
			connection { remote { ip 192.0.2.10; } local { ip 192.0.2.2; } }
			session { asn { remote 65010; } }
		}
	}
}`)
		where, needIRR := firstIRRNeed(groupTree)
		require.True(t, needIRR)
		assert.Contains(t, where, "AS-CUST")
		_, needPDB := firstPeeringDBNeed(groupTree)
		assert.False(t, needPDB)

		globalTree := parseIRRTreesForTest(t, `
bgp {
	router-id 1.2.3.4;
	session {
		asn { local 65000; }
	}
	filter { import { filters [ bgp-filter-irr ]; final accept; } }
	peer p1 {
		connection { remote { ip 192.0.2.11; } local { ip 192.0.2.2; } }
		session { asn { remote 65011; } }
	}
}`)
		whereIRR, needIRR := firstIRRNeed(globalTree)
		require.True(t, needIRR)
		assert.Contains(t, whereIRR, "AS65011")
		_, needPDB = firstPeeringDBNeed(globalTree)
		assert.True(t, needPDB)

		optOutTree := parseIRRTreesForTest(t, `
bgp {
	router-id 1.2.3.4;
	session {
		asn { local 65000; }
	}
	filter { import { filters [ bgp-filter-irr ]; final accept; } }
	peer p1 {
		connection { remote { ip 192.0.2.11; } local { ip 192.0.2.2; } }
		session {
			asn { remote 65011; }
			irr { enabled false; }
		}
	}
}`)
		_, needIRR = firstIRRNeed(optOutTree)
		assert.False(t, needIRR, "peer opted out with irr enabled false must not need IRR")
	})

	t.Run("firewall terms and interface bindings", func(t *testing.T) {
		setTree := parseIRRTreesForTest(t, `
firewall {
	table wan {
		family inet;
		chain input {
			type filter;
			hook input;
			priority 0;
			policy accept;
			term t1 {
				when { source-as-set AS-FW-SRC; destination-as-set AS-FW-DST; }
				then { accept; }
			}
		}
	}
}`)
		needs := resolveirr.NeededBy(setTree)
		require.Len(t, needs, 2)
		assert.Contains(t, needs[0].Where, "AS-FW-SRC")
		assert.Contains(t, needs[1].Where, "AS-FW-DST")
		_, needPDB := firstPeeringDBNeed(setTree)
		assert.False(t, needPDB)

		asnTree := parseIRRTreesForTest(t, `
firewall {
	table wan {
		family inet;
		chain input {
			type filter;
			hook input;
			priority 0;
			policy accept;
			term t1 {
				when { source-asn 65020; }
				then { accept; }
			}
		}
	}
}`)
		whereIRR, needIRR := firstIRRNeed(asnTree)
		require.True(t, needIRR)
		assert.Contains(t, whereIRR, "AS65020")
		_, needPDB = firstPeeringDBNeed(asnTree)
		assert.True(t, needPDB)

		ifaceTree := parseIRRTreesForTest(t, `
interface { ethernet eth0 {} }
firewall {
	irr {
		interface eth0 { source-as-set AS-IFACE; }
	}
}`)
		whereIRR, needIRR = firstIRRNeed(ifaceTree)
		require.True(t, needIRR)
		assert.Contains(t, whereIRR, "AS-IFACE")
		_, needPDB = firstPeeringDBNeed(ifaceTree)
		assert.False(t, needPDB)
	})
}

// VALIDATES: AC-3, AC-4, AC-5, AC-12 -- strict validation refuses missing
// system irr / system peeringdb server/url or source-address with one error
// carrying the fix lines, allows refresh-interval alone when no consumer needs
// IRR, and LoadConfigForStart keeps the block closed under
// doctor-service-not-started instead of aborting startup.
// PREVENTS: Ze silently contacting a built-in IRR/PeeringDB server or failing
// to start when stored lists should remain enforced.
func TestStartReportsIRRWithoutServer(t *testing.T) {
	useLinuxSchema(t)

	bgpWithASSet := `
bgp {
	peer isp1 {
		connection { remote { ip 192.0.2.1; } local { ip 192.0.2.2; } }
		session {
			asn { local 65000; remote 65001; }
			router-id 1.2.3.4;
			irr { as-set AS-EXAMPLE; }
		}
		filter { import { filters [ bgp-filter-irr ]; final accept; } }
	}
}
`
	t.Run("absent system irr with consumer reports one closed finding with both lines", func(t *testing.T) {
		_, err := config.LoadConfig(bgpWithASSet, "irr-absent.conf", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "AS-EXAMPLE")
		assert.Contains(t, err.Error(), "set system irr server "+resolveirr.SuggestedWhoisServer)
		assert.Contains(t, err.Error(), "set system irr source-address auto")

		res, err := config.LoadConfigForStart(bgpWithASSet, "irr-absent.conf", nil)
		require.NoError(t, err)
		require.Len(t, res.ExcludedBlocks, 1)
		blk := res.ExcludedBlocks[0]
		assert.Equal(t, "system/irr/server", blk.Path)
		assert.Equal(t, "system irr", blk.Service)
		assert.NotEmpty(t, blk.KeptEffect)
		require.Error(t, blk.Cause)
		assert.Contains(t, blk.Cause.Error(), "set system irr server "+resolveirr.SuggestedWhoisServer)
		assert.Contains(t, blk.Cause.Error(), "set system irr source-address auto")
	})

	t.Run("server without source and source without server are refused strictly and closed at start", func(t *testing.T) {
		serverOnly := `system { irr { server whois.example.test; } }`
		_, err := config.LoadConfig(serverOnly, "server-only.conf", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "set system irr source-address auto")

		res, err := config.LoadConfigForStart(serverOnly, "server-only.conf", nil)
		require.NoError(t, err)
		require.Len(t, res.ExcludedBlocks, 1)
		assert.Equal(t, "system/irr/source-address", res.ExcludedBlocks[0].Path)
		assert.NotEmpty(t, res.ExcludedBlocks[0].KeptEffect)
		// Closed leaf keeps the server leaf in memory so show irr displays it.
		irrBlock := res.Tree.GetContainerPath("system/irr")
		require.NotNil(t, irrBlock)
		srv, _ := irrBlock.Get("server")
		assert.Equal(t, "whois.example.test", srv)

		sourceOnly := `system { irr { source-address auto; } }`
		_, err = config.LoadConfig(sourceOnly, "source-only.conf", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "set system irr server "+resolveirr.SuggestedWhoisServer)

		res, err = config.LoadConfigForStart(sourceOnly, "source-only.conf", nil)
		require.NoError(t, err)
		require.Len(t, res.ExcludedBlocks, 1)
		assert.Equal(t, "system/irr/server", res.ExcludedBlocks[0].Path)
	})

	t.Run("refresh-interval alone with no consumer is accepted", func(t *testing.T) {
		_, err := config.LoadConfig(`system { irr { refresh-interval 7200; } }`, "interval-only.conf", nil)
		require.NoError(t, err)
	})

	t.Run("wrong family source-address is refused strictly and closed at start", func(t *testing.T) {
		badFamily := `system { irr { server 192.0.2.43; source-address 2001:db8::1; } }`
		_, err := config.LoadConfig(badFamily, "bad-family.conf", nil)
		require.Error(t, err)

		res, err := config.LoadConfigForStart(badFamily, "bad-family.conf", nil)
		require.NoError(t, err)
		require.Len(t, res.ExcludedBlocks, 1)
		assert.Equal(t, "system/irr/source-address", res.ExcludedBlocks[0].Path)
	})

	t.Run("peeringdb required for bare asn filter and optional for explicit as-set", func(t *testing.T) {
		withIRR := `system { irr { server 192.0.2.43; source-address auto; } }` + "\n" + bgpWithASSet
		_, err := config.LoadConfig(withIRR, "as-set-only.conf", nil)
		require.NoError(t, err, "explicit AS-SET filter must not require system peeringdb")

		bareASN := `
system { irr { server 192.0.2.43; source-address auto; } }
bgp {
	peer isp1 {
		connection { remote { ip 192.0.2.1; } local { ip 192.0.2.2; } }
		session { asn { local 65000; remote 65001; } router-id 1.2.3.4; }
		filter { import { filters [ bgp-filter-irr ]; final accept; } }
	}
}`
		_, err = config.LoadConfig(bareASN, "bare-asn.conf", nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "set system peeringdb url "+peeringdb.KnownURL)
		assert.Contains(t, err.Error(), "set system peeringdb source-address auto")

		res, err := config.LoadConfigForStart(bareASN, "bare-asn.conf", nil)
		require.NoError(t, err)
		require.Len(t, res.ExcludedBlocks, 1)
		assert.Equal(t, "system/peeringdb/url", res.ExcludedBlocks[0].Path)
		assert.NotEmpty(t, res.ExcludedBlocks[0].KeptEffect)

		withBoth := `
system {
	irr { server 192.0.2.43; source-address auto; }
	peeringdb { url "https://peeringdb.example.test"; source-address auto; }
}
bgp {
	peer isp1 {
		connection { remote { ip 192.0.2.1; } local { ip 192.0.2.2; } }
		session { asn { local 65000; remote 65001; } router-id 1.2.3.4; }
		filter { import { filters [ bgp-filter-irr ]; final accept; } }
	}
}`
		_, err = config.LoadConfig(withBoth, "both-set.conf", nil)
		require.NoError(t, err)
	})
}
