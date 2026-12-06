// Design: docs/exabgp/exabgp-migration.md -- peer/group/endpoint name uniqueness, wrapper command quoting, and template expansion bounds
// Related: migrate.go, migrate_bus.go, migrate_process_name.go

package migration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/exabgp/bridge"
)

// TestMigrateDeduplicatesPeerNamesAndSanitizesGroupName verifies that
// duplicate neighbor descriptions (including inherited template descriptions),
// reserved peer names, and special characters in template names never emit
// invalid `#1` keys or illegal YANG identifiers.
//
// VALIDATES: two neighbors sharing a description get distinct valid peer names
// and bus paths; reserved/dyn- names are disambiguated; template group names
// are sanitized and pass Ze YANG validation.
// PREVENTS: `peer name#1` or illegal `group` names rejected by `ze config
// validate`, and bus peer path collisions merging two peers' filters.
func TestMigrateDeduplicatesPeerNamesAndSanitizesGroupName(t *testing.T) {
	const input = `
template {
	neighbor edge/template {
		description "shared-edge";
		router-id 1.1.1.1;
		local-as 65001;
		peer-as 65002;
	}
}
neighbor 10.0.0.1 {
	inherit edge/template;
}
neighbor 10.0.0.2 {
	inherit edge/template;
}
neighbor 10.0.0.3 {
	description "list";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65003;
}
neighbor 10.0.0.4 {
	description "dyn-peer";
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65004;
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output := SerializeTree(result.Tree)
	assert.NotContains(t, output, "#")
	assert.Contains(t, output, "peer shared-edge {")
	assert.Contains(t, output, "peer shared-edge-2 {")
	assert.NotContains(t, output, "peer list {")
	assert.NotContains(t, output, "peer dyn-peer {")
	assert.NotContains(t, output, "group edge/template {")

	reparsed, err := config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated output must parse cleanly:\n%s", output)
	require.NoError(t, config.ValidateBusConfig(reparsed), "migrated bus config must validate:\n%s", output)
}

// TestMigrateReservesInternalEndpointNames verifies that ExaBGP processes
// named `bgp-rib` or `bgp-watchdog` are renamed cleanly rather than colliding
// with Ze's injected internal endpoints.
//
// VALIDATES: ExaBGP processes named `bgp-rib` and `bgp-watchdog` become
// `bgp-rib-2` and `bgp-watchdog-2` with rename warnings, and the serialized
// config validates cleanly.
// PREVENTS: `endpoint bgp-rib#1` / `endpoint bgp-watchdog#1` rejected by
// ipc.CheckPluginName.
func TestMigrateReservesInternalEndpointNames(t *testing.T) {
	const input = `
process bgp-rib {
	run ./rib-helper.py;
}
process bgp-watchdog {
	run ./wd-helper.py;
}
neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
	api {
		processes [ bgp-rib bgp-watchdog ];
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err)

	output := SerializeTree(result.Tree)
	assert.NotContains(t, output, "#")
	assert.Contains(t, output, "endpoint bgp-rib-2 {")
	assert.Contains(t, output, "endpoint bgp-watchdog-2 {")

	reparsed, err := config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "migrated output must parse cleanly:\n%s", output)
	require.NoError(t, config.ValidateBusConfig(reparsed), "migrated bus config must validate:\n%s", output)
}

// TestMigrateShellQuotesWrapperRunFlags verifies that buildWrapperRunCommand
// shell-quotes untrusted `--family` and `--form` tokens and separates commands
// beginning with `-` using `--`.
//
// VALIDATES: clean tokens remain unquoted, metacharacter tokens are POSIX
// shell-quoted, and leading-dash script commands get `--` before argv[0].
// PREVENTS: shell injection through malformed family/neighbor tokens in
// `external > run` and flag confusion for commands starting with `-`.
func TestMigrateShellQuotesWrapperRunFlags(t *testing.T) {
	proc := &migratedProcess{
		RunCmd:  "-script.py",
		Encoder: bridge.EncoderText,
	}
	st := &scriptEndpointState{
		families: map[string]bool{"ipv4/unicast;id": true},
	}
	cmd := buildWrapperRunCommand(proc, st, []string{"10.0.0.1$(whoami):receive-packets"}, nil)
	assert.Contains(t, cmd, "--family 'ipv4/unicast;id'")
	assert.Contains(t, cmd, "--form '10.0.0.1$(whoami):receive-packets'")
	assert.Contains(t, cmd, " -- -script.py")
}

// TestMigrateTemplateExpansionBound verifies that template inheritance enforces
// a bound on total expanded route entries so a small input with a large
// template inherited by many neighbors cannot OOM the daemon.
//
// VALIDATES: exceeding maxTemplateExpandedRoutes returns an error instead of
// unboundedly cloning routes.
// PREVENTS: memory amplification DoS via `show exabgp migration config`.
func TestMigrateTemplateExpansionBound(t *testing.T) {
	var b strings.Builder
	b.WriteString("template {\n\tneighbor big {\n\t\trouter-id 1.1.1.1;\n\t\tlocal-as 65001;\n\t\tpeer-as 65002;\n\t\tstatic {\n")
	for i := range 300 {
		fmt.Fprintf(&b, "\t\t\troute 10.%d.%d.0/24 next-hop 10.0.0.2;\n", i/256, i%256)
	}
	b.WriteString("\t\t}\n\t}\n}\n")
	for i := range 200 {
		fmt.Fprintf(&b, "neighbor 192.0.%d.%d {\n\tinherit big;\n}\n", i/256, (i%256)+1)
	}

	tree, err := ParseExaBGPConfig(b.String())
	require.NoError(t, err)
	_, err = MigrateFromExaBGP(tree)
	require.Error(t, err, "template expansion exceeding bound must fail rather than OOM")
	assert.Contains(t, err.Error(), "template expansion")
}

// TestMigrateCollectProcessBindingsUsesWrittenAPIKey verifies that error
// messages for repeated api blocks name the written key (`default` or the
// operator's block name) rather than an internal storage key like `default#1`.
//
// VALIDATES: inherited + neighbor repeated api blocks report `api default:`
// on mutual exclusion, never `api default#1:`.
// PREVENTS: leaking internal storage keys in operator-facing migration errors.
func TestMigrateCollectProcessBindingsUsesWrittenAPIKey(t *testing.T) {
	const input = `
process p1 {
	run ./p1.py;
}
template {
	neighbor t1 {
		router-id 1.1.1.1;
		local-as 65001;
		peer-as 65002;
		api {
			processes [ p1 ];
		}
	}
}
neighbor 10.0.0.1 {
	inherit t1;
	api {
		processes [ p1 ];
		processes-match [ p.* ];
	}
}
`
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err)
	_, err = MigrateFromExaBGP(tree)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "api default:")
	assert.NotContains(t, err.Error(), "default#")
}
