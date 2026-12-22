// Design: docs/guide/redistribution.md -- the kernel source imports main-table routes only
// Related: register_kernel_import_main_only.go -- the fixture name this file serves
// Related: plugin_fixture_12_redistribute_chain.go -- the synthetic consumer this driver reads back
// Related: rib_import_daemon_fixture.go -- the link and kernel-listing helpers

package fixture

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	kernelImportMainLink     = "zekimp0"
	kernelImportMainAddress  = "198.18.84.1/30"
	kernelImportMainGateway  = "198.18.84.2"
	kernelImportOtherLink    = "zekimp1"
	kernelImportOtherAddress = "198.18.85.1/30"
	kernelImportOtherGateway = "198.18.85.2"

	// kernelImportTable is the second table, as ip spells it.
	kernelImportTable = "1001"

	// kernelImportShared is in both tables. The other three prefixes are in one.
	kernelImportShared    = "10.7.0.0/16"
	kernelImportOtherOnly = "198.18.87.0/24"
	kernelImportProbe     = "198.18.86.0/24"
	kernelImportFence     = "198.18.88.0/24"
)

// kernelImportMainOnly adds routes to the main table and to table 1001 as
// another program would, and reads what a redistribution consumer was given.
//
// Every absence is read behind a fence: a main-table change made after the
// table 1001 change under test. The kernel reports both on the one socket the
// importer reads in order, so once the consumer shows the fence, the importer
// has already judged the table 1001 change.
func kernelImportMainOnly(ctx context.Context, plugin *sdk.Plugin) (result error) {
	if err := importCreateLink(ctx, kernelImportMainLink, kernelImportMainAddress); err != nil {
		return err
	}
	// Deleting a link removes its routes from every table.
	defer func() { result = errors.Join(result, importDeleteLink(ctx, kernelImportMainLink)) }()
	if err := importCreateLink(ctx, kernelImportOtherLink, kernelImportOtherAddress); err != nil {
		return err
	}
	defer func() { result = errors.Join(result, importDeleteLink(ctx, kernelImportOtherLink)) }()

	if err := redistChainConsume(ctx, plugin, redistChainSink); err != nil {
		return err
	}
	if err := kernelImportAwaitLive(ctx, plugin); err != nil {
		return err
	}

	// The control: a main-table route reaches the consumer.
	if err := kernelImportMainRoute(ctx, "add", kernelImportShared); err != nil {
		return err
	}
	if err := redistChainWait(ctx, plugin, redistChainSink, kernelImportShared); err != nil {
		return err
	}
	if err := importSay("the consumer holds the main-table route " + kernelImportShared); err != nil {
		return err
	}

	for _, prefix := range []string{kernelImportShared, kernelImportOtherOnly} {
		if err := kernelImportOtherRoute(ctx, "add", prefix); err != nil {
			return err
		}
	}
	// The kernel holds both table 1001 routes, so their absence from the
	// consumer below is the importer's doing.
	if err := importKernel(ctx, kernelImportShared, 2); err != nil {
		return err
	}
	if err := importKernel(ctx, kernelImportOtherOnly, 1, "table "+kernelImportTable+" "); err != nil {
		return err
	}
	if err := kernelImportMainRoute(ctx, "add", kernelImportFence); err != nil {
		return err
	}
	if err := redistChainWait(ctx, plugin, redistChainSink, kernelImportFence); err != nil {
		return err
	}
	held, err := redistChainHeld(ctx, plugin, redistChainSink)
	if err != nil {
		return err
	}
	if slices.Contains(held, kernelImportOtherOnly) {
		return fmt.Errorf("the route %s of kernel table %s was redistributed as a main-table route; the consumer holds %q", kernelImportOtherOnly, kernelImportTable, held)
	}
	if err := importSay("a route of kernel table " + kernelImportTable + " is not redistributed"); err != nil {
		return err
	}

	for _, prefix := range []string{kernelImportShared, kernelImportOtherOnly} {
		if err := kernelImportOtherRoute(ctx, "del", prefix); err != nil {
			return err
		}
	}
	// The kernel holds the main-table route alone.
	if err := importKernel(ctx, kernelImportShared, 1, "dev "+kernelImportMainLink+" "); err != nil {
		return err
	}
	if err := kernelImportMainRoute(ctx, "del", kernelImportFence); err != nil {
		return err
	}
	if err := kernelImportAwaitGone(ctx, plugin, kernelImportFence); err != nil {
		return err
	}
	held, err = redistChainHeld(ctx, plugin, redistChainSink)
	if err != nil {
		return err
	}
	if !slices.Contains(held, kernelImportShared) {
		return fmt.Errorf("removing %s from kernel table %s withdrew the main-table route; the consumer holds %q", kernelImportShared, kernelImportTable, held)
	}
	return importSay("the main-table route survives the removal of its twin from kernel table " + kernelImportTable)
}

// kernelImportAwaitLive returns once a main-table route travels from the kernel
// to the consumer. The importer and the orchestrator each subscribe on a
// goroutine, and a kernel route announced before the orchestrator listens is
// not announced again, so each attempt replaces the route: a replacement is a
// new kernel event.
func kernelImportAwaitLive(ctx context.Context, plugin *sdk.Plugin) error {
	var last error
	if Poll(ctx, redistChainAttempts, redistChainDelay, func() bool {
		if last = kernelImportMainRoute(ctx, "replace", kernelImportProbe); last != nil {
			return false
		}
		var holds bool
		holds, last = redistChainHolds(ctx, plugin, redistChainSink, kernelImportProbe)
		return holds
	}) {
		return nil
	}
	if last != nil {
		return fmt.Errorf("the kernel importer never went live: %w", last)
	}
	return fmt.Errorf("the kernel importer never went live: the main-table route %s did not reach the consumer", kernelImportProbe)
}

// kernelImportAwaitGone returns once the consumer no longer holds prefix.
func kernelImportAwaitGone(ctx context.Context, plugin *sdk.Plugin, prefix string) error {
	var last error
	if Poll(ctx, redistChainAttempts, redistChainDelay, func() bool {
		var holds bool
		holds, last = redistChainHolds(ctx, plugin, redistChainSink, prefix)
		if last != nil {
			return false
		}
		return !holds
	}) {
		return nil
	}
	if last != nil {
		return fmt.Errorf("read whether the consumer still holds %s: %w", prefix, last)
	}
	return fmt.Errorf("the consumer still holds %s after its removal from the main table", prefix)
}

func kernelImportMainRoute(ctx context.Context, verb, prefix string) error {
	return importCommandRun(ctx, "route", verb, prefix, "via", kernelImportMainGateway, "dev", kernelImportMainLink)
}

func kernelImportOtherRoute(ctx context.Context, verb, prefix string) error {
	return importCommandRun(ctx, "route", verb, prefix, "via", kernelImportOtherGateway, "dev", kernelImportOtherLink, "table", kernelImportTable)
}
