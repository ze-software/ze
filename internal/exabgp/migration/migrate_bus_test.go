// Design: docs/architecture/exabgp-bridge.md -- unit tests for bus endpoint migration (S17, S38, S40, AC-12, AC-41, AC-43)
// Related: migrate_bus.go -- bus endpoint builder, Q-E4 event mapping, and capability flags
// Related: migrate_process_name.go -- endpoint name sanitization

package migration

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/core/env"

	_ "github.com/ze-software/ze/internal/component/bgp/plugin"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/watchdog"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	_ "github.com/ze-software/ze/internal/component/hub/yang"
	_ "github.com/ze-software/ze/internal/component/plugin/yang"
)

func parseAndValidateMigrated(t *testing.T, output string) *config.Tree {
	t.Helper()
	reparsed, err := config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "config.ParseTreeWithYANG refused migrated output:\n%s", output)
	require.NoError(t, config.ValidateBusConfig(reparsed), "config.ValidateBusConfig refused migrated output:\n%s", output)
	return reparsed
}

func migrateAndValidate(t *testing.T, source string) (string, *MigrateResult, *config.Tree) {
	t.Helper()
	tree, err := ParseExaBGPConfig(source)
	require.NoError(t, err, "ParseExaBGPConfig")
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err, "MigrateFromExaBGP")
	output := SerializeTree(result.Tree)
	reparsed := parseAndValidateMigrated(t, output)
	return output, result, reparsed
}

// TestMigrateWritesScriptEndpoints verifies that ExaBGP process migration emits
// Ze `bus { endpoint <name> { ... } }` blocks with no retired `exabgp`,
// `plugin`, or `attach process` syntax, and that every output validates cleanly
// through config.ParseTreeWithYANG and config.ValidateBusConfig.
//
// VALIDATES: S17, S38, S40, AC-12, AC-33, AC-41, AC-43, Q-E4, Q-E11.
// PREVENTS: Emitting retired bridge/plugin/attach syntax, leaking --respawn or
// --on-exit onto the wrapper run line, losing per-neighbor forms/directions, or
// silently merging conflicting ADD-PATH modes across neighbors.
func TestMigrateWritesScriptEndpoints(t *testing.T) {
	t.Run("S17_two_processes_json_and_unfiltered", func(t *testing.T) {
		const source = `
process p1 {
	run ./p1.py;
	encoder json;
}
process p2 {
	run ./p2.py;
}
neighbor 192.0.2.1 {
	description "peerA";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	api {
		processes [ p1 ];
		receive {
			update;
		}
	}
}
neighbor 192.0.2.2 {
	description "peerB";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65003;
	api {
		processes [ p2 ];
	}
}
`
		output, result, reparsed := migrateAndValidate(t, source)
		assert.True(t, result.RIBInjected)
		assert.NotContains(t, output, "exabgp {")
		assert.NotContains(t, output, "plugin {")
		assert.NotContains(t, output, "attach process")
		assert.NotContains(t, output, "exabgp-bridge")

		endpoints := reparsed.GetContainer("bus").GetList("endpoint")
		require.NotNil(t, endpoints["bgp-rib"])
		ribInternal, _ := endpoints["bgp-rib"].Get("internal")
		assert.Equal(t, "bgp-rib", ribInternal)

		require.NotNil(t, endpoints["bgp-watchdog"])
		wdInternal, _ := endpoints["bgp-watchdog"].Get("internal")
		assert.Equal(t, "bgp-watchdog", wdInternal)

		p1 := endpoints["p1"]
		require.NotNil(t, p1)
		p1Run, _ := p1.GetContainer("external").Get("run")
		assert.Equal(t, "ze exabgp plugin "+wantAllFamilyFlags()+" --encoder json --api-endpoint p1=p1 --api-endpoint p2=p2 ./p1.py", p1Run)
		p1Recv := p1.GetContainer("receive")
		require.NotNil(t, p1Recv)
		assert.Equal(t, []string{"/bgp/group/default/peer/peerA"}, p1Recv.GetSlice("from"))
		assert.Equal(t, []string{"bgp:update"}, p1Recv.GetSlice("allow"))
		p1Upd := p1Recv.GetList("message")["bgp:update"]
		require.NotNil(t, p1Upd)
		assert.Empty(t, p1Upd.GetSlice("from"))
		p1Dir := p1Upd.GetList("tag")["direction"]
		require.NotNil(t, p1Dir)
		assert.Equal(t, []string{"received"}, p1Dir.GetSlice("value"))
		p1Send := p1.GetContainer("send")
		require.NotNil(t, p1Send)
		assert.Equal(t, []string{"/bgp/group/default/peer/peerA"}, p1Send.GetSlice("to"))

		p2 := endpoints["p2"]
		require.NotNil(t, p2)
		p2Run, _ := p2.GetContainer("external").Get("run")
		assert.Equal(t, "ze exabgp plugin "+wantAllFamilyFlags()+" --api-endpoint p1=p1 --api-endpoint p2=p2 ./p2.py", p2Run)
		p2Recv := p2.GetContainer("receive")
		require.NotNil(t, p2Recv)
		assert.Equal(t, []string{"none"}, p2Recv.GetSlice("from"))
		assert.Empty(t, p2Recv.GetSlice("allow"))
		p2Send := p2.GetContainer("send")
		require.NotNil(t, p2Send)
		assert.Equal(t, []string{"/bgp/group/default/peer/peerB"}, p2Send.GetSlice("to"))
	})

	t.Run("S38_on_exit_respawn_and_api_v4_keep", func(t *testing.T) {
		const source = `
process k {
	run ./k.py;
	on-exit keep;
}
process w {
	run ./w.py;
	on-exit withdraw;
}
process v4 {
	run ./v4.py;
}
process r {
	run ./r.py;
	respawn false;
}
neighbor 192.0.2.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	api {
		processes [ k w v4 r ];
	}
}
`
		// Explicit `on-exit keep` and `on-exit withdraw` are copied as written;
		// omitted `on-exit` stays omitted so the wrapper's runtime disposition decides.
		output, _, reparsed := migrateAndValidate(t, source)
		assert.NotContains(t, output, "--on-exit")
		assert.NotContains(t, output, "--respawn")

		endpoints := reparsed.GetContainer("bus").GetList("endpoint")
		kOnExit, ok := endpoints["k"].GetContainer("external").Get("on-exit")
		assert.True(t, ok)
		assert.Equal(t, "keep", kOnExit)

		wOnExit, wHasOnExit := endpoints["w"].GetContainer("external").Get("on-exit")
		assert.True(t, wHasOnExit, "explicit on-exit withdraw must be copied as written so it overrides runtime API 4 keep")
		assert.Equal(t, "withdraw", wOnExit)

		_, v4HasOnExit := endpoints["v4"].GetContainer("external").Get("on-exit")
		assert.False(t, v4HasOnExit, "unset on-exit must be omitted")

		rRespawn, ok := endpoints["r"].GetContainer("external").Get("respawn")
		assert.True(t, ok)
		assert.Equal(t, "false", rRespawn)

		// API version 4 via OS env: unset on-exit stays omitted (wrapper states keep at run time);
		// explicit withdraw stays `withdraw`.
		t.Run("api_v4_env", func(t *testing.T) {
			t.Setenv("exabgp_api_version", "4")
			env.ResetCache()
			t.Cleanup(env.ResetCache)

			outputV4, _, reparsedV4 := migrateAndValidate(t, source)
			assert.NotContains(t, outputV4, "--on-exit")
			assert.NotContains(t, outputV4, "--respawn")

			epV4 := reparsedV4.GetContainer("bus").GetList("endpoint")
			_, ok := epV4["v4"].GetContainer("external").Get("on-exit")
			assert.False(t, ok, "API version 4 with unset on-exit must omit on-exit so wrapper runtime disposition decides")

			wV4OnExit, wV4HasOnExit := epV4["w"].GetContainer("external").Get("on-exit")
			assert.True(t, wV4HasOnExit, "explicit on-exit withdraw must be preserved under API version 4")
			assert.Equal(t, "withdraw", wV4OnExit)
		})

		// API version 4 via tree environment container is consumed by the ledger
		// without synthesizing `on-exit keep`.
		tree, err := ParseExaBGPConfig(source)
		require.NoError(t, err)
		tree.GetOrCreateContainer("environment").GetOrCreateContainer("exabgp").GetOrCreateContainer("api").Set("version", "4")
		resTreeV4, err := MigrateFromExaBGP(tree)
		require.NoError(t, err)
		reparsedTreeV4 := parseAndValidateMigrated(t, SerializeTree(resTreeV4.Tree))
		_, ok = reparsedTreeV4.GetContainer("bus").GetList("endpoint")["v4"].GetContainer("external").Get("on-exit")
		assert.False(t, ok)
	})

	t.Run("AC12_per_neighbor_forms_message_subsets_and_sanitization", func(t *testing.T) {
		const source = `
process watch_routes.1 {
	run ./p1.py;
	encoder json;
}
neighbor 192.0.2.1 {
	description "peerA";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	api {
		processes [ watch_routes.1 ];
		receive {
			packets;
			update;
		}
	}
}
neighbor 192.0.2.2 {
	description "peerB";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65003;
	api {
		processes [ watch_routes.1 ];
		neighbor-changes;
	}
}
`
		_, result, reparsed := migrateAndValidate(t, source)

		// Verify deterministic rename and migration warning.
		require.NoError(t, ipc.CheckPluginName("watch-routes-1"))
		warned := false
		for _, w := range result.Warnings {
			if strings.Contains(w, "watch_routes.1") && strings.Contains(w, "watch-routes-1") {
				warned = true
			}
		}
		assert.True(t, warned, "expected rename warning for watch_routes.1 -> watch-routes-1, got %v", result.Warnings)

		ep := reparsed.GetContainer("bus").GetList("endpoint")["watch-routes-1"]
		require.NotNil(t, ep)

		runLine, _ := ep.GetContainer("external").Get("run")
		assert.Equal(t, "ze exabgp plugin "+wantAllFamilyFlags()+" --encoder json --form 192.0.2.1:receive-packets --api-endpoint watch_routes.1=watch-routes-1 ./p1.py", runLine)

		recv := ep.GetContainer("receive")
		require.NotNil(t, recv)
		assert.Equal(t, []string{"/bgp/group/default/peer/peerA", "/bgp/group/default/peer/peerB"}, recv.GetSlice("from"))
		assert.Equal(t, []string{"bgp:connected", "bgp:state", "bgp:update"}, recv.GetSlice("allow"))

		updMsg := recv.GetList("message")["bgp:update"]
		require.NotNil(t, updMsg)
		assert.Equal(t, []string{"/bgp/group/default/peer/peerA"}, updMsg.GetSlice("from"))
		require.NotNil(t, updMsg.GetList("tag")["direction"])
		assert.Equal(t, []string{"received"}, updMsg.GetList("tag")["direction"].GetSlice("value"))

		stateMsg := recv.GetList("message")["bgp:state"]
		require.NotNil(t, stateMsg)
		assert.Equal(t, []string{"/bgp/group/default/peer/peerB"}, stateMsg.GetSlice("from"))
		assert.Empty(t, stateMsg.GetList("tag"))

		connMsg := recv.GetList("message")["bgp:connected"]
		require.NotNil(t, connMsg)
		assert.Equal(t, []string{"/bgp/group/default/peer/peerB"}, connMsg.GetSlice("from"))
		assert.Empty(t, connMsg.GetList("tag"))

		send := ep.GetContainer("send")
		require.NotNil(t, send)
		assert.Equal(t, []string{"/bgp/group/default/peer/peerA", "/bgp/group/default/peer/peerB"}, send.GetSlice("to"))
	})

	t.Run("AC43_virtual_session_capabilities_and_add_path_conflict", func(t *testing.T) {
		const source = `
process s1 {
	run ./s1.py;
}
process s2 {
	run ./s2.py;
}
neighbor 192.0.2.1 {
	description "edge1";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	family {
		ipv4 unicast;
		ipv6 unicast;
	}
	capability {
		route-refresh;
		add-path send/receive;
	}
	api {
		processes [ s1 s2 ];
	}
}
`
		_, _, reparsed := migrateAndValidate(t, source)
		endpoints := reparsed.GetContainer("bus").GetList("endpoint")

		s1Run, _ := endpoints["s1"].GetContainer("external").Get("run")
		assert.Equal(t, "ze exabgp plugin --family ipv4/unicast --family ipv6/unicast --route-refresh --add-path both --api-endpoint s1=s1 --api-endpoint s2=s2 ./s1.py", s1Run)

		s2Run, _ := endpoints["s2"].GetContainer("external").Get("run")
		assert.Equal(t, "ze exabgp plugin --family ipv4/unicast --family ipv6/unicast --route-refresh --add-path both --api-endpoint s1=s1 --api-endpoint s2=s2 ./s2.py", s2Run)

		// Without route-refresh or add-path, neither flag is emitted.
		noCapSource := strings.Replace(source, "route-refresh;", "", 1)
		noCapSource = strings.Replace(noCapSource, "add-path send/receive;", "", 1)
		_, _, reparsedNoCap := migrateAndValidate(t, noCapSource)
		s1NoCapRun, _ := reparsedNoCap.GetContainer("bus").GetList("endpoint")["s1"].GetContainer("external").Get("run")
		assert.Equal(t, "ze exabgp plugin --family ipv4/unicast --family ipv6/unicast --api-endpoint s1=s1 --api-endpoint s2=s2 ./s1.py", s1NoCapRun)

		// Conflicting ADD-PATH modes across neighbors naming one process must error.
		const conflictSource = `
process shared {
	run ./shared.py;
}
neighbor 192.0.2.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	capability {
		add-path receive;
	}
	api {
		processes [ shared ];
	}
}
neighbor 192.0.2.2 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65003;
	capability {
		add-path send;
	}
	api {
		processes [ shared ];
	}
}
`
		conflictTree, err := ParseExaBGPConfig(conflictSource)
		require.NoError(t, err)
		_, err = MigrateFromExaBGP(conflictTree)
		require.Error(t, err, "conflicting ADD-PATH modes across neighbors naming one process must be refused")
		assert.Contains(t, err.Error(), "shared")
		assert.Contains(t, err.Error(), "receive")
		assert.Contains(t, err.Error(), "send")
	})

	t.Run("QE4_all_api_keys_mapped_and_operational_ignored", func(t *testing.T) {
		const source = `
process full {
	run ./full.py;
	encoder json;
}
neighbor 192.0.2.1 {
	description "edge1";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	api {
		processes [ full ];
		neighbor-changes;
		negotiated;
		fsm;
		signal;
		receive {
			open;
			keepalive;
			operational;
		}
		send {
			notification;
			refresh;
			operational;
		}
	}
}
`
		_, _, reparsed := migrateAndValidate(t, source)
		ep := reparsed.GetContainer("bus").GetList("endpoint")["full"]
		require.NotNil(t, ep)
		recv := ep.GetContainer("receive")
		require.NotNil(t, recv)

		assert.Equal(t, []string{
			"bgp:connected",
			"bgp:fsm",
			"bgp:keepalive",
			"bgp:negotiated",
			"bgp:notification",
			"bgp:open",
			"bgp:refresh",
			"bgp:signal",
			"bgp:state",
		}, recv.GetSlice("allow"))

		assert.Equal(t, []string{"received"}, recv.GetList("message")["bgp:open"].GetList("tag")["direction"].GetSlice("value"))
		assert.Equal(t, []string{"received"}, recv.GetList("message")["bgp:keepalive"].GetList("tag")["direction"].GetSlice("value"))
		assert.Equal(t, []string{"sent"}, recv.GetList("message")["bgp:notification"].GetList("tag")["direction"].GetSlice("value"))
		assert.Equal(t, []string{"sent"}, recv.GetList("message")["bgp:refresh"].GetList("tag")["direction"].GetSlice("value"))
	})

	t.Run("unscoped_process_without_neighbor_omits_bus_filters", func(t *testing.T) {
		const source = `
process solo {
	run ./solo.py;
}
`
		_, _, reparsed := migrateAndValidate(t, source)
		ep := reparsed.GetContainer("bus").GetList("endpoint")["solo"]
		require.NotNil(t, ep)
		runLine, _ := ep.GetContainer("external").Get("run")
		assert.Equal(t, "ze exabgp plugin "+wantAllFamilyFlags()+" --api-endpoint solo=solo ./solo.py", runLine)
		assert.Nil(t, ep.GetContainer("receive"))
		assert.Nil(t, ep.GetContainer("send"))
	})
}

// TestMigrateWritesRIBLinesAndOnExitAsWritten verifies AC-8, A-5, C-4, and AC-10:
// every migrated script endpoint and every converted BGP peer participant carries
// explicit `rib { to disable; from enable; }`, the `bgp` block carries no `rib`
// block, internal endpoints carry no `rib` block, a warning names the lines,
// `on-exit` is copied as written (`withdraw` included, pinned API 4 omitted),
// `--api-endpoint` flags map every process in sorted order, and
// `environment > exabgp > api > version` remains consumed by the ledger.
//
// VALIDATES: AC-8, A-5, C-4, AC-3, AC-10.
// PREVENTS: writing `rib` under `bgp`, writing `from disable`, omitting explicit
// `on-exit withdraw`, synthesizing `on-exit keep` for pinned API 4, or refusing
// configs with `environment > exabgp > api > version`.
func TestMigrateWritesRIBLinesAndOnExitAsWritten(t *testing.T) {
	const source = `
process alpha_1 {
	run ./alpha.py;
	on-exit withdraw;
}
process beta {
	run ./beta.py;
	on-exit keep;
}
process gamma {
	run ./gamma.py;
}
neighbor 192.0.2.1 {
	description "edgeA";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	family {
		ipv4 unicast;
	}
	api {
		processes [ alpha_1 beta ];
	}
}
neighbor 192.0.2.2 {
	description "edgeB";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65003;
	family {
		ipv4 unicast;
	}
}
`
	t.Setenv("exabgp_api_version", "4")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	tree, err := ParseExaBGPConfig(source)
	require.NoError(t, err)
	tree.GetOrCreateContainer("environment").GetOrCreateContainer("exabgp").GetOrCreateContainer("api").Set("version", "4")

	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err, "environment > exabgp > api > version must remain consumed by ledger")

	output := SerializeTree(result.Tree)
	reparsed := parseAndValidateMigrated(t, output)

	// Migration warning names `rib { to disable; from enable; }`.
	joinedWarnings := strings.Join(result.Warnings, "\n")
	assert.Contains(t, joinedWarnings, "rib { to disable; from enable; }")

	bus := reparsed.GetContainer("bus")
	require.NotNil(t, bus)

	// Every script endpoint (scoped and unscoped) carries `rib { to disable; from enable; }`.
	endpoints := bus.GetList("endpoint")
	for _, epName := range []string{"alpha-1", "beta", "gamma"} {
		ep := endpoints[epName]
		require.NotNil(t, ep, "missing endpoint %s", epName)
		rib := ep.GetContainer("rib")
		require.NotNil(t, rib, "endpoint %s missing rib block", epName)
		toVal, ok := rib.Get("to")
		assert.True(t, ok)
		assert.Equal(t, "disable", toVal)
		fromVal, ok := rib.Get("from")
		assert.True(t, ok)
		assert.Equal(t, "enable", fromVal)
	}

	// Internal endpoints do NOT carry a rib block.
	for _, internalName := range []string{"bgp-rib", "bgp-watchdog"} {
		if ep := endpoints[internalName]; ep != nil {
			assert.Nil(t, ep.GetContainer("rib"), "internal endpoint %s must not carry rib block", internalName)
		}
	}

	// Every converted BGP peer has a central `bus > participant <path>` carrying `rib { to disable; from enable; }`.
	participants := bus.GetList("participant")
	for _, peerPath := range []string{"/bgp/group/default/peer/edgeA", "/bgp/group/default/peer/edgeB"} {
		part := participants[peerPath]
		require.NotNil(t, part, "missing bus > participant %s:\n%s", peerPath, output)
		rib := part.GetContainer("rib")
		require.NotNil(t, rib, "participant %s missing rib block", peerPath)
		toVal, ok := rib.Get("to")
		assert.True(t, ok)
		assert.Equal(t, "disable", toVal)
		fromVal, ok := rib.Get("from")
		assert.True(t, ok)
		assert.Equal(t, "enable", fromVal)
	}

	// `bgp` block (root, group, peer, peer > bus) carries NO `rib` block.
	bgpTree := reparsed.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	assert.Nil(t, bgpTree.GetContainer("rib"))
	for _, group := range bgpTree.GetList("group") {
		assert.Nil(t, group.GetContainer("rib"))
		for _, peer := range group.GetList("peer") {
			assert.Nil(t, peer.GetContainer("rib"))
			if peerBus := peer.GetContainer("bus"); peerBus != nil {
				assert.Nil(t, peerBus.GetContainer("rib"))
			}
		}
	}

	// `on-exit` copied verbatim (`withdraw` kept, `keep` kept, omitted stays omitted even under pinned API 4).
	alphaOnExit, ok := endpoints["alpha-1"].GetContainer("external").Get("on-exit")
	assert.True(t, ok)
	assert.Equal(t, "withdraw", alphaOnExit)

	betaOnExit, ok := endpoints["beta"].GetContainer("external").Get("on-exit")
	assert.True(t, ok)
	assert.Equal(t, "keep", betaOnExit)

	_, gammaHasOnExit := endpoints["gamma"].GetContainer("external").Get("on-exit")
	assert.False(t, gammaHasOnExit, "omitted on-exit must stay omitted even under pinned API 4")

	// Wrapper run lines carry sorted `--api-endpoint` flags for all processes.
	alphaRun, _ := endpoints["alpha-1"].GetContainer("external").Get("run")
	assert.Contains(t, alphaRun, "--api-endpoint alpha_1=alpha-1 --api-endpoint beta=beta --api-endpoint gamma=gamma ./alpha.py")
}
