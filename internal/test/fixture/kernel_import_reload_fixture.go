// Design: docs/guide/redistribution.md -- the kernel source withdraws its routes when it stops
// Related: register_kernel_import_reload.go -- the fixture name this file serves
// Related: kernel_import_main_only_fixture.go -- the importer with no reload
// Related: policy_final.go -- policyFinalReload, one reload and its outcome

package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	kernelImportReloadLink      = "zekimr0"
	kernelImportReloadAddressV4 = "198.18.89.1/30"
	kernelImportReloadGatewayV4 = "198.18.89.2"
	kernelImportReloadAddressV6 = "2001:db8:89::1/64"
	kernelImportReloadGatewayV6 = "2001:db8:89::2"

	kernelImportReloadPrefixV4 = "10.7.0.0/16"
	kernelImportReloadPrefixV6 = "2001:db8:7::/48"
	// kernelImportReloadControl comes from another source, which no reload stops.
	kernelImportReloadControl = "198.18.90.0/24"
)

// kernelImportReload takes the `kernel` block out of the running configuration and
// puts it back, and reads what a redistribution consumer holds after each reload.
// The .ci declares the two configurations. The kernel holds the same two routes from
// start to end, so what changes for the consumer is the importer's doing.
func kernelImportReload(ctx context.Context, plugin *sdk.Plugin) (result error) {
	if err := importCreateLink(ctx, kernelImportReloadLink, kernelImportReloadAddressV4, kernelImportReloadAddressV6); err != nil {
		return err
	}
	// Deleting a link removes its routes.
	defer func() { result = errors.Join(result, importDeleteLink(ctx, kernelImportReloadLink)) }()
	imported := []struct{ prefix, gateway string }{
		{kernelImportReloadPrefixV4, kernelImportReloadGatewayV4},
		{kernelImportReloadPrefixV6, kernelImportReloadGatewayV6},
	}
	for _, route := range imported {
		if err := importCommandRun(ctx, "route", "add", route.prefix, "via", route.gateway, "dev", kernelImportReloadLink); err != nil {
			return err
		}
	}
	if err := redistChainConsume(ctx, plugin, redistChainSink); err != nil {
		return err
	}
	for _, route := range imported {
		if err := kernelImportAwait(ctx, plugin, route.prefix, true, "at the start"); err != nil {
			return err
		}
	}
	if err := redistChainEmit(ctx, plugin, kernelImportReloadControl); err != nil {
		return err
	}
	if err := kernelImportAwait(ctx, plugin, kernelImportReloadControl, true, "at the start"); err != nil {
		return err
	}
	if err := importSay("the consumer holds both kernel routes"); err != nil {
		return err
	}

	if err := kernelImportApply(ctx, plugin, "config-no-kernel.conf"); err != nil {
		return err
	}
	for _, route := range imported {
		if err := kernelImportAwait(ctx, plugin, route.prefix, false, "after the kernel block was removed"); err != nil {
			return err
		}
	}
	// A consumer that lost everything would say nothing about the importer.
	if err := kernelImportAwait(ctx, plugin, kernelImportReloadControl, true, "after the kernel block was removed"); err != nil {
		return err
	}
	if err := importSay("removing the kernel block withdrew both kernel routes and nothing else"); err != nil {
		return err
	}

	if err := kernelImportApply(ctx, plugin, "config-kernel.conf"); err != nil {
		return err
	}
	for _, route := range imported {
		if err := kernelImportAwait(ctx, plugin, route.prefix, true, "after the kernel block was added again"); err != nil {
			return err
		}
	}
	return importSay("adding the kernel block again announced both kernel routes")
}

// kernelImportApply reloads the daemon with the configuration in source, and fails
// unless the daemon applied it.
func kernelImportApply(ctx context.Context, plugin *sdk.Plugin, source string) error {
	config, err := os.ReadFile(source) //nolint:gosec // the source is a tmpfs file the .ci declares
	if err != nil {
		return err
	}
	if err := policyFinalReload(ctx, plugin, string(config), "applied"); err != nil {
		return fmt.Errorf("reload with %s: %w", source, err)
	}
	return nil
}

// kernelImportAwait returns once the consumer holds prefix, or no longer does when
// want is false. when says in the error what had just happened.
func kernelImportAwait(ctx context.Context, plugin *sdk.Plugin, prefix string, want bool, when string) error {
	var last error
	if Poll(ctx, WaitAttempts(20, redistChainDelay, redistChainAttempts), redistChainDelay, func() bool {
		var holds bool
		if holds, last = redistChainHolds(ctx, plugin, redistChainSink, prefix); last != nil {
			return false
		}
		return holds == want
	}) {
		return nil
	}
	if last != nil {
		return fmt.Errorf("read whether the consumer holds %s %s: %w", prefix, when, last)
	}
	held, err := redistChainHeld(ctx, plugin, redistChainSink)
	if err != nil {
		return fmt.Errorf("read what the consumer holds %s: %w", when, err)
	}
	if want {
		return fmt.Errorf("the consumer did not come to hold %s %s; it holds %q", prefix, when, held)
	}
	return fmt.Errorf("the consumer did not lose %s %s; it holds %q", prefix, when, held)
}
