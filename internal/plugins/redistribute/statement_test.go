// Design: docs/guide/redistribution.md -- composable policy statements on redistribute import chains
// Related: config.go -- compileRuleChains compiles statement chains via policy.CompileRouteChain
// Related: register.go -- redistribute import attachment carries tag and metric as settable fields

package redistribute

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func parseRedistAndPolicySections(t *testing.T, cfgText string) []sdk.ConfigSection {
	t.Helper()
	tree, err := config.ParseTreeWithYANG(cfgText, nil)
	require.NoError(t, err)
	var sections []sdk.ConfigSection
	for _, root := range []string{configRoot, policy.RootName} {
		sub := tree.GetContainer(root)
		if sub == nil {
			continue
		}
		data, err := json.Marshal(map[string]any{root: sub.ToPluginMap()})
		require.NoError(t, err)
		sections = append(sections, sdk.ConfigSection{Root: root, Data: string(data)})
	}
	return sections
}

// TestRedistributeStatementChains proves that redistribute import chains
// execute policy statements with accept, deny, next, continue, inline prefix
// matching, intra-statement set visibility, and set tag/metric, while
// refusing Loc-RIB-only fields such as set distance.
//
// VALIDATES: AC-4, AC-7, AC-9, AC-10 on the `redistribute import` attachment.
// PREVENTS: Redistribution chains failing to compile statements, dropping
// immediate accept verdicts under final deny, or permitting set distance.
func TestRedistributeStatementChains(t *testing.T) {
	restoreGlobal(t)
	require.NoError(t, configredist.RegisterSource(configredist.RouteSource{Name: "fakeredist", Protocol: "fakeredist"}))

	const cfgText = `
policy {
	statement REDIST-TAG {
		rule bump-tag {
			when { tag [ 10 ]; }
			set { tag 11; }
			action next;
		}
		rule set-metric-on-retagged {
			when { tag [ 11 ]; }
			set { metric 50; }
			action continue;
		}
		rule fallback-metric {
			set { metric 99; }
			action continue;
		}
		default continue;
	}
	statement REDIST-ALLOW {
		rule drop-bogon {
			when { prefix 192.0.2.0/24; }
			action deny;
		}
		rule allow-regional {
			when { prefix 198.51.100.0/22 { le 24; } }
			action accept;
		}
		default deny;
	}
}
redistribute {
	destination ospf {
		import fakeredist {
			filters [ REDIST-TAG REDIST-ALLOW ];
			final deny;
		}
	}
}
`
	require.NoError(t, (&ruleState{}).configure(parseRedistAndPolicySections(t, cfgText)))
	ev := configredist.Global()
	require.NotNil(t, ev)

	makeRoute := func(prefix string, tag uint32) *configredist.RedistRoute {
		return &configredist.RedistRoute{
			Origin: "fakeredist",
			Source: "fakeredist",
			Table:  mainTable,
			Route: ribpolicy.Route{
				Family: family.IPv4Unicast,
				Prefix: netip.MustParsePrefix(prefix),
				Tag:    tag,
				HasTag: true,
			},
		}
	}

	// 1. 198.51.100.0/24 tag 10: bump-tag (next) -> set-metric-on-retagged (continue, skipping fallback-metric)
	//    -> allow-regional (accept, bypassing final deny).
	sets, accepted := ev.Accept(makeRoute("198.51.100.0/24", 10), "ospf")
	require.True(t, accepted, "198.51.100.0/24 must be accepted by REDIST-ALLOW")
	assert.True(t, sets.HasTag)
	assert.Equal(t, uint32(11), sets.Tag)
	assert.True(t, sets.HasMetric)
	assert.Equal(t, uint32(50), sets.Metric)

	// 2. 198.51.101.0/24 tag 20: misses bump-tag and set-metric-on-retagged,
	//    hits fallback-metric (metric 99, continue) -> allow-regional (accept).
	sets, accepted = ev.Accept(makeRoute("198.51.101.0/24", 20), "ospf")
	require.True(t, accepted, "198.51.101.0/24 must be accepted by REDIST-ALLOW")
	assert.False(t, sets.HasTag)
	assert.True(t, sets.HasMetric)
	assert.Equal(t, uint32(99), sets.Metric)

	// 3. 192.0.2.0/24: dropped by drop-bogon (action deny).
	_, accepted = ev.Accept(makeRoute("192.0.2.0/24", 10), "ospf")
	assert.False(t, accepted, "192.0.2.0/24 must be denied by drop-bogon")

	// 4. 203.0.113.0/24: unmatched in REDIST-ALLOW -> default deny.
	_, accepted = ev.Accept(makeRoute("203.0.113.0/24", 10), "ospf")
	assert.False(t, accepted, "203.0.113.0/24 must be denied by default deny")

	// 5. Attachment field check: set distance is Loc-RIB only and must be refused on redistribute import.
	const badDistCfg = `
policy {
	statement BAD-DIST {
		rule r1 {
			set { distance 90; }
			action accept;
		}
	}
}
redistribute {
	destination ospf {
		import fakeredist {
			filters [ BAD-DIST ];
			final accept;
		}
	}
}
`
	err := (&ruleState{}).configure(parseRedistAndPolicySections(t, badDistCfg))
	require.Error(t, err, "set distance must be refused on redistribute import")
	assert.Contains(t, err.Error(), "sets distance")
}
