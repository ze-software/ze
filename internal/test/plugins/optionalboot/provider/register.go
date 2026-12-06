// Design: docs/architecture/api/process-protocol.md -- a plugin only an optional dependency loads
// Related: provider.go -- the engine this registration runs
// Related: ../register.go -- the paired owner whose optional dependency loads this provider

// Package provider registers fake-optional-provider, the test-only provider
// half of the optional-dependency boot-failure pair
// (plan/records/ruling-optional-plugin-boot-failure.md).
//
// fake-optional-provider owns the `fake-optional-provider` section and refuses
// every configuration it is sent, so its start always fails. It sits in its own
// package so plugin-declarations pairs one runner to one registration.
//
// It declares neither a failure policy nor FatalOnConfigError: either would
// stop ze through the plugin's own declaration, a different rule from the one
// the pair proves.
package provider

import (
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	optionalbootyang "github.com/ze-software/ze/internal/test/plugins/optionalboot/yang"
)

// Name is the provider's registry name, and the section it owns.
const Name = "fake-optional-provider"

func init() {
	provider := registry.Registration{
		Name:        Name,
		Description: "Test-only provider that refuses every configuration, so its start always fails (harmless unless fake-optional-owner or `fake-optional-provider { }` is configured)",
		Features:    "yang",
		YANG:        optionalbootyang.ZeFakeOptionalProviderConf,
		ConfigRoots: []string{Name},
		RunEngine:   runProvider,
		ConfigureEngineLogger: func(loggerName string) {
			providerLog.set(slogutil.Logger(loggerName))
		},
	}
	provider.CLIHandler = func(_ []string) int { return 1 }
	if err := registry.Register(provider); err != nil {
		panic("BUG: optionalboot/provider: registration failed: " + err.Error())
	}
}
