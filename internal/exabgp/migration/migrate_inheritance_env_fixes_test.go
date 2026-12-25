// Design: docs/exabgp/exabgp-migration.md -- chained templates, minimal family, FlowSpec actions, env isolation, and INI parsing.
// Related: migrate.go, migrate_family.go, migrate_bus.go, migrate_routes.go, env.go

package migration

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/env"
)

// TestMigrateChainedTemplateInheritanceAndCycleDetection verifies that
// template inheritance resolves chained templates (t2 -> t1), detects cycles
// cleanly, and warns on unknown template names.
//
// VALIDATES: chained templates merge in priority order (neighbor > t2 > t1);
// cyclic template inheritance returns an error; unknown template emits warning.
// PREVENTS: silently dropping grandparent templates or unknown template typos.
func TestMigrateChainedTemplateInheritanceAndCycleDetection(t *testing.T) {
	t.Run("chained-templates", func(t *testing.T) {
		const input = `
template {
	neighbor base {
		router-id 1.1.1.1;
		local-as 65001;
		hold-time 120;
	}
	neighbor edge {
		inherit base;
		peer-as 65002;
		hold-time 60;
	}
}
neighbor 10.0.0.1 {
	inherit edge;
	local-address 10.0.0.2;
}
`
		tree, err := ParseExaBGPConfig(input)
		require.NoError(t, err)
		res, err := MigrateFromExaBGP(tree)
		require.NoError(t, err)
		output := SerializeTree(res.Tree)
		assert.Contains(t, output, "local 65001")
		assert.Contains(t, output, "remote 65002")
		assert.Contains(t, output, "receive-hold-time 60")
	})

	t.Run("cyclic-templates-refused", func(t *testing.T) {
		const input = `
template {
	neighbor a {
		inherit b;
		local-as 65001;
	}
	neighbor b {
		inherit a;
		peer-as 65002;
	}
}
neighbor 10.0.0.1 {
	inherit a;
	router-id 1.1.1.1;
	local-address 10.0.0.2;
}
`
		tree, err := ParseExaBGPConfig(input)
		require.NoError(t, err)
		_, err = MigrateFromExaBGP(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "cycle")
	})

	t.Run("unknown-template-warns", func(t *testing.T) {
		const input = `
neighbor 10.0.0.1 {
	inherit missing-tmpl;
	router-id 1.1.1.1;
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
}
`
		tree, err := ParseExaBGPConfig(input)
		require.NoError(t, err)
		res, err := MigrateFromExaBGP(tree)
		require.NoError(t, err)
		joined := ""
		for _, w := range res.Warnings {
			joined += w + "\n"
		}
		assert.Contains(t, joined, "missing-tmpl")
	})
}

// TestMigrateFamilyMinimal verifies that ExaBGP's `family { minimal; }` expands
// to the peer address's own unicast family (`ipv4/unicast` or `ipv6/unicast`)
// in both `session > family` and the wrapper `--family` flag.
//
// VALIDATES: `family { minimal; }` never emits literal `minimal`.
// PREVENTS: invalid `family minimal` rejected at Ze config load time.
func TestMigrateFamilyMinimal(t *testing.T) {
	const input = `
process p1 {
	run ./p1.py;
}
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	family {
		minimal;
	}
	api {
		processes [ p1 ];
	}
}
neighbor 2001:db8::1 {
	router-id 1.1.1.1;
	local-address 2001:db8::2;
	local-as 65001;
	peer-as 65002;
	family {
		minimal;
	}
	api {
		processes [ p1 ];
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	res, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)
	output := SerializeTree(res.Tree)
	assert.NotContains(t, output, "minimal")
	assert.Contains(t, output, "ipv4/unicast { prefix { maximum 10000; } }")
	assert.Contains(t, output, "ipv6/unicast { prefix { maximum 10000; } }")
	assert.Contains(t, output, "--family ipv4/unicast --family ipv6/unicast")
}

// TestMigrateFlowSpecThenLargeCommunityAndUnsupportedAction verifies that
// FlowSpec `then` blocks preserve `large-community`, accept `accept`, and
// refuse unsupported actions instead of silently dropping them.
//
// VALIDATES: `large-community` migrated; `accept` tolerated; unknown action refused.
// PREVENTS: silent loss of FlowSpec traffic actions during migration.
func TestMigrateFlowSpecThenLargeCommunityAndUnsupportedAction(t *testing.T) {
	t.Run("large-community-and-accept", func(t *testing.T) {
		const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	flow {
		route r1 {
			match {
				destination 192.0.2.0/24;
			}
			then {
				large-community [ 65001:1:2 65001:3:4 ];
			}
		}
		route r2 {
			match {
				destination 198.51.100.0/24;
			}
			then {
				accept;
			}
		}
	}
}
`
		tree, err := ParseExaBGPConfig(input)
		require.NoError(t, err)
		res, err := MigrateFromExaBGP(tree)
		require.NoError(t, err)
		output := SerializeTree(res.Tree)
		assert.Contains(t, output, "large-community [65001:1:2 65001:3:4]")
	})

	t.Run("unsupported-then-action-refused", func(t *testing.T) {
		const input = `
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	flow {
		route r1 {
			match {
				destination 192.0.2.0/24;
			}
			then {
				unknown-action 42;
			}
		}
	}
}
`
		tree, err := ParseExaBGPConfig(input)
		require.NoError(t, err)
		_, err = MigrateFromExaBGP(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown-action")
	})
}

// TestMigrateIgnoreProcessEnvOption verifies that ambient `exabgp_api_version=4`
// never leaks `on-exit keep` into migrated endpoint output (the wrapper states
// keep at run time from the script's API version instead, AC-3, AC-10).
//
// VALIDATES: migration output depends only on the supplied config.
// PREVENTS: ambient environment variables synthesizing `on-exit keep`.
func TestMigrateIgnoreProcessEnvOption(t *testing.T) {
	t.Setenv("exabgp_api_version", "4")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	const input = `
process p1 {
	run ./p1.py;
}
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	api {
		processes [ p1 ];
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)

	withEnv, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)
	assert.NotContains(t, SerializeTree(withEnv.Tree), "on-exit keep")

	withoutEnv, err := MigrateFromExaBGPWithOptions(tree, MigrateOptions{IgnoreProcessEnv: true})
	require.NoError(t, err)
	assert.NotContains(t, SerializeTree(withoutEnv.Tree), "on-exit keep")
}

// TestEnvParseInlineCommentHeaderAndCaseInsensitiveBool verifies that INI
// section headers with trailing inline comments and Python-capitalized `True`
// booleans parse and map properly.
//
// VALIDATES: `[exabgp.log] # comment` and `packets = True`.
// PREVENTS: silently dropping entire INI sections or disabling capitalized topics.
func TestEnvParseInlineCommentHeaderAndCaseInsensitiveBool(t *testing.T) {
	const input = `
[exabgp.log] # logging section
packets = True
rib = FALSE
`
	entries, err := ParseExaBGPEnv(input)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	output := MapEnvToZe(entries)
	assert.Contains(t, output, "# log.packets = True -- no longer supported")
	assert.Contains(t, output, "# log.rib = FALSE -- no longer supported")
}

// TestMigrateTwoAnonymousAPIBlocksInOneNeighbor verifies that a single
// neighbor with two anonymous `api { }` blocks parses cleanly (via `ze:ordered`
// on `list api` in exabgp.yang) and unions both processes onto the bus.
//
// VALIDATES: two anonymous `api { }` blocks in one neighbor do not fail as
// duplicate list keys and bind both scripts.
// PREVENTS: valid multi-api ExaBGP neighbors failing at parse time.
func TestMigrateTwoAnonymousAPIBlocksInOneNeighbor(t *testing.T) {
	const input = `
process p1 {
	run ./p1.py;
}
process p2 {
	run ./p2.py;
}
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	api {
		processes [ p1 ];
	}
	api {
		processes [ p2 ];
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	res, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)
	output := SerializeTree(res.Tree)
	assert.Contains(t, output, "endpoint p1 {")
	assert.Contains(t, output, "endpoint p2 {")
}

// TestMigrateRepeatedStaticAddPathAndDistinctRD verifies that repeated static
// routes with distinct `path-information` across two `static` blocks or across
// template+neighbor inheritance, and same-prefix L3VPN routes with distinct
// `rd`, are all preserved rather than rejected or overwritten.
//
// VALIDATES: InlineListNode repeat preservation in parser_freeform.go and tree.go.
// PREVENTS: silent ADD-PATH overwrite on merge and duplicate-key refusal on L3VPN RDs.
func TestMigrateRepeatedStaticAddPathAndDistinctRD(t *testing.T) {
	const input = `
template {
	neighbor base {
		router-id 1.1.1.1;
		local-address 10.0.0.2;
		local-as 65001;
		peer-as 65002;
		static {
			route 192.0.2.0/24 next-hop 10.0.0.10 path-information 0.0.0.1;
		}
	}
}
neighbor 10.0.0.1 {
	inherit base;
	static {
		route 192.0.2.0/24 next-hop 10.0.0.20 path-information 0.0.0.2;
	}
	static {
		route 198.51.100.0/24 next-hop 10.0.0.30 rd 65001:1 label [ 100 ];
		route 198.51.100.0/24 next-hop 10.0.0.40 rd 65001:2 label [ 200 ];
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	res, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)
	output := SerializeTree(res.Tree)
	assert.Contains(t, output, "10.0.0.10")
	assert.Contains(t, output, "10.0.0.20")
	assert.Contains(t, output, "rd 65001:1")
	assert.Contains(t, output, "rd 65001:2")
}
