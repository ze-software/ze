// Design: docs/architecture/api/process-protocol.md -- a plugin only an optional dependency loads
// Related: optionalboot.go -- the owner engine this registration runs
// Related: provider/register.go -- the paired provider registered in its own package

// Package optionalboot registers fake-optional-owner, the test-only owner half
// of the pair that drives the boot rule for a plugin only an optional
// dependency loads (plan/records/ruling-optional-plugin-boot-failure.md)
// through the daemon. The paired provider lives in the sibling subpackage
// optionalboot/provider so plugin-declarations pairs one runner to one
// registration.
//
// fake-optional-owner owns the `fake-optional-owner` section and names
// fake-optional-provider in its OptionalDependencies, and nothing else: no
// hard dependency, no config need, no config read. fake-optional-provider owns
// the `fake-optional-provider` section and refuses every configuration it is
// sent, so its start always fails. A config that writes only the owner's
// section loads the provider through the optional edge alone, and ze starts
// without it. A config that also writes the provider's section names the
// provider, and ze refuses to start. No real plugin can be made to fail on
// demand, which is why the pair exists.
//
// Neither declares a failure policy nor FatalOnConfigError: either would stop
// ze through the plugin's own declaration, a different rule from the one the
// pair proves.
package optionalboot

import (
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	optionalbootyang "github.com/ze-software/ze/internal/test/plugins/optionalboot/yang"
)

const (
	// OwnerName is the owner's registry name, and the section it owns.
	OwnerName = "fake-optional-owner"
	// ProviderName is the provider's registry name, and the section it owns.
	ProviderName = "fake-optional-provider"
)

func init() {
	owner := registry.Registration{
		Name:        OwnerName,
		Description: "Test-only owner whose optional dependency loads fake-optional-provider (harmless unless `fake-optional-owner { }` is configured)",
		Features:    "yang",
		YANG:        optionalbootyang.ZeFakeOptionalOwnerConf,
		ConfigRoots: []string{OwnerName},
		// The one edge to the provider is optional, so the provider is
		// loaded only by it when the config does not name the provider.
		OptionalDependencies: []string{ProviderName},
		RunEngine:            runOwner,
		ConfigureEngineLogger: func(loggerName string) {
			ownerLog.set(slogutil.Logger(loggerName))
		},
	}
	owner.CLIHandler = func(_ []string) int { return 1 }
	if err := registry.Register(owner); err != nil {
		panic("BUG: optionalboot: owner registration failed: " + err.Error())
	}
}
