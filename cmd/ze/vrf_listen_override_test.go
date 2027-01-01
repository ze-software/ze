// Design: docs/architecture/config/environment.md -- AC-19 list-entry env override and derived CLI --web-listen precedence

//go:build ze_core

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

func mustEndpointForTest(t *testing.T, instance, addr string) vrfnet.Endpoint {
	t.Helper()
	scope := networkinstance.DefaultScope()
	if instance != "" && instance != networkinstance.DefaultName {
		var err error
		scope, err = networkinstance.NamedScope(instance)
		require.NoError(t, err)
	}
	ep, err := vrfnet.NewEndpoint(scope, addr)
	require.NoError(t, err)
	return ep
}

// VALIDATES: spec-vrf-management-listeners AC-19 --
//  1. Setting ze.environment.web.server="mgmt ip 0.0.0.0 port 3443 network-instance default"
//     moves an existing environment web server mgmt entry out of mgmt into default
//     before listener resolution runs (at start via ApplyConfigPathOverrides and
//     at reload via LoadReloadConfig), with zero scan findings.
//  2. The derived CLI option of ze.web.listen (--web-listen, before or after
//     `ze start`) wins over the ze.web.listen OS environment variable while
//     preserving AC-17 (single named instance and loopback refusal) and AC-18
//     (multi-instance ignore).
//
// PREVENTS: list-entry environment overrides failing to move a management
// listener between network instances, or --web-listen either losing to
// ze.web.listen, being ignored after `ze start`, or bypassing instance rules.
func TestAC19WebListEntryEnvOverrideAndCLIFlagPrecedence(t *testing.T) {
	savedFlags := zeFlags
	t.Cleanup(func() {
		zeFlags = savedFlags
		env.ClearCLI()
		env.ResetCache()
	})

	const webInMgmtConfig = `
network {
	instance mgmt {
		table 1000;
	}
}
environment {
	web {
		enabled true;
		server mgmt {
			ip 0.0.0.0;
			port 3443;
			network-instance mgmt;
		}
	}
}
`

	t.Run("ze.environment.web.server moves web out of mgmt into default at start and reload", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.web.listen", "")
		t.Setenv("ze.environment.web.server", "mgmt ip 0.0.0.0 port 3443 network-instance default")
		env.ResetCache()

		// Start path: ReadConfigForStart + ApplyConfigPathOverrides + shared resolver.
		startRes, err := config.ReadConfigForStart(webInMgmtConfig, "ze.conf", nil)
		require.NoError(t, err)
		findings := config.ApplyConfigPathOverrides(startRes.Tree, nil)
		for _, f := range findings {
			if f.Key == "ze.environment.web.server" {
				t.Fatalf("unexpected scan finding for ze.environment.web.server: %+v", f)
			}
		}

		resolvedStart, err := config.ResolveManagementServiceListeners(
			config.MgmtServiceWeb, startRes.Tree, config.ManagementListenerResolveInputs{ReadOnly: true},
		)
		require.NoError(t, err)
		assert.Nil(t, resolvedStart.Ignored)
		assert.Equal(t, []vrfnet.Endpoint{mustEndpointForTest(t, "", "0.0.0.0:3443")}, resolvedStart.Endpoints)

		// Reload path: LoadReloadConfig applies ApplyConfigPathOverrides too.
		reloadRes, err := config.LoadReloadConfig(webInMgmtConfig, "ze.conf", nil, nil)
		require.NoError(t, err)
		resolvedReload, err := config.ResolveManagementServiceListeners(
			config.MgmtServiceWeb, reloadRes.Tree, config.ManagementListenerResolveInputs{ReadOnly: true},
		)
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{mustEndpointForTest(t, "", "0.0.0.0:3443")}, resolvedReload.Endpoints)
	})

	t.Run("derived --web-listen before start beats ze.web.listen and preserves mgmt", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.environment.web.server", "")
		t.Setenv("ze.web.listen", "192.0.2.99:9999")
		env.ResetCache()
		zeFlags = zeGlobalFlags{chaosRate: -1}

		assert.Equal(t, "--web-listen", env.CLIFlagName("ze.web.listen"))

		args, code := zeParseGlobalFlags([]string{"--web-listen", "192.0.2.55:4443", "start", "ze.conf"})
		require.Equal(t, 0, code)
		require.Equal(t, []string{"start", "ze.conf"}, args)
		assert.Equal(t, "192.0.2.55:4443", env.Get("ze.web.listen"))
		assert.True(t, env.HasCLI("ze.web.listen"))

		startRes, err := config.ReadConfigForStart(webInMgmtConfig, "ze.conf", nil)
		require.NoError(t, err)
		resolved, err := config.ResolveManagementServiceListeners(
			config.MgmtServiceWeb, startRes.Tree, config.ManagementListenerResolveInputs{ReadOnly: true},
		)
		require.NoError(t, err)
		assert.Nil(t, resolved.Ignored)
		assert.Equal(t, []vrfnet.Endpoint{mustEndpointForTest(t, "mgmt", "192.0.2.55:4443")}, resolved.Endpoints)
	})

	t.Run("derived --web-listen after start parses without mistaking value for config path", func(t *testing.T) {
		env.ClearCLI()
		t.Setenv("ze.environment.web.server", "")
		t.Setenv("ze.web.listen", "192.0.2.99:9999")
		env.ResetCache()

		startArgs := []string{"--web-listen", "192.0.2.66:4444", "router.conf"}
		assert.Equal(t, "router.conf", startConfigPath(startArgs))

		table := buildCLIEnvFlagTable()
		consumed, outcome := applyDerivedCLIArg(table, startArgs, "--web-listen", "", false, startVerb)
		require.Equal(t, derivedCLIArgApplied, outcome)
		assert.Equal(t, 2, consumed)
		assert.Equal(t, "192.0.2.66:4444", env.Get("ze.web.listen"))
		assert.True(t, env.HasCLI("ze.web.listen"))

		startRes, err := config.ReadConfigForStart(webInMgmtConfig, "ze.conf", nil)
		require.NoError(t, err)
		resolved, err := config.ResolveManagementServiceListeners(
			config.MgmtServiceWeb, startRes.Tree, config.ManagementListenerResolveInputs{ReadOnly: true},
		)
		require.NoError(t, err)
		assert.Equal(t, []vrfnet.Endpoint{mustEndpointForTest(t, "mgmt", "192.0.2.66:4444")}, resolved.Endpoints)
	})
}
