package static

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/internal/core/routingtable"
	_ "github.com/ze-software/ze/internal/plugins/routingtable"
)

// VALIDATES: Phase 2 YANG schema, parsing, validation, and Loc-RIB lowering
// for static `next-table` across default, network instances, and named routing
// tables.
// PREVENTS: regressions in YANG parsing, target table resolution, staticPath
// NextHopTableID lowering, or named routing table refusal.
func TestStaticNextTablePhase1Wiring(t *testing.T) {
	t.Run("default table parses against YANG and resolves next-table", func(t *testing.T) {
		tree, err := config.ParseTreeWithYANG(`
network {
	instance red {
		table 1001;
	}
}
static {
	table default {
		route 10.0.0.0/8 {
			next-table red;
		}
	}
}
`, nil)
		require.NoError(t, err)

		sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{pluginName, ni.ConfigRoot})
		require.NoError(t, err)

		routes, err := parseStaticConfig(sections[0].Data)
		require.NoError(t, err)
		require.Len(t, routes, 1)
		assert.Equal(t, actionNextTable, routes[0].Action)
		assert.Equal(t, "red", routes[0].NextTable)
		require.NoError(t, verifyStaticConfig(sections))
	})

	t.Run("network instance parses against YANG and resolves default", func(t *testing.T) {
		tree, err := config.ParseTreeWithYANG(`
network {
	instance red {
		table 1001;
		static {
			route 10.0.0.0/8 {
				next-table default;
			}
		}
	}
}
`, nil)
		require.NoError(t, err)

		sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{instanceRoot, ni.ConfigRoot})
		require.NoError(t, err)

		routes, err := parseInstanceStaticRoutes(sections[0])
		require.NoError(t, err)
		require.Len(t, routes, 1)
		assert.Equal(t, actionNextTable, routes[0].Action)
		assert.Equal(t, "default", routes[0].NextTable)
		require.NoError(t, verifyStaticConfig(sections))
	})

	t.Run("named routing table refuses next-table", func(t *testing.T) {
		tree, err := config.ParseTreeWithYANG(`
routing {
	table lns {
		id 100;
		static {
			route 0.0.0.0/0 {
				next-table default;
			}
		}
	}
}
`, nil)
		require.NoError(t, err)

		sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{routingtable.ConfigRoot})
		require.NoError(t, err)
		require.Len(t, sections, 1)

		_, err = parseRoutingTableStaticRoutes(sections[0].Data, routingtable.New(map[string]uint32{"lns": 100}))
		require.Error(t, err)
		var refusal *opererr.Error
		require.ErrorAs(t, err, &refusal)
		assert.Contains(t, refusal.Problem(), "named routing table")
	})

	t.Run("staticPath lowers actionNextTable to Loc-RIB Path", func(t *testing.T) {
		path, err := staticPath(staticRoute{
			Prefix:          netip.MustParsePrefix("10.0.0.0/8"),
			Table:           1001,
			NetworkInstance: "surfprotect",
			Action:          actionNextTable,
			NextTable:       "default",
			NextTableID:     ni.DefaultTableID,
		})
		require.NoError(t, err)
		assert.Equal(t, routetype.Unicast, path.RouteType)
		assert.Equal(t, ni.DefaultTableID, path.NextHopTableID)
	})
}
