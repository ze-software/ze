// Design: docs/architecture/testing/qemu-integration.md -- VPN proof on Ze's own system.
// Related: dockerlab.go -- native hardware acceleration, image provenance and teardown.
// Related: ../deployment/vpnproof.go -- negotiated ESP transforms and WireGuard traffic.
package testqemu

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
	setupdockerhost "github.com/ze-software/ze/internal/le/setup/docker/host"
)

// vpnGuestPreparation runs only in the disposable snapshot this action boots.
// Disable loading before checking the module list to close the autoload race.
// An already-loaded module refuses the proof rather than supplying hidden support.
// Trace only this fixed block: failed assertions need their inputs in the console,
// but the caller's subsequent service provisioning must not inherit tracing.
const vpnGuestPreparation = `set -x
echo 1 > /proc/sys/kernel/modules_disabled
modules_disabled=$(cat /proc/sys/kernel/modules_disabled)
test "$modules_disabled" = 1
loaded_modules=$(cat /proc/modules)
test -z "$loaded_modules"
rm -f /sbin/modprobe
test ! -e /sbin/modprobe
test ! -L /sbin/modprobe
set +x
`

// runVPNKernelHere deliberately has no image or kernel override. The shared
// docker-host resolver boots Ze's kernel and base for the native host architecture.
func runVPNKernelHere(args leaction.Arguments) (any, int) {
	root, err := lepath.Root()
	if err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	if err := vpnKernelConfig(root); err != nil {
		leaction.ReportError(err)
		return nil, 1
	}
	runArgs := leaction.Arguments{keywordLab: {"test deployment vpn-kernel"}}
	if timeout := args.One(keywordTimeout); timeout != "" {
		runArgs[keywordTimeout] = []string{timeout}
	}
	ctx, cancel := guestContext()
	defer cancel()
	return runDockerLab(ctx, root, runArgs, vpnGuestPreparation)
}

// vpnKernelConfig checks the emitted config of the cached runtime kernel the
// image embeds (setupdockerhost.CachedRuntimeKernel, which never builds), not
// the requested fragment or another staged kernel.
func vpnKernelConfig(root string) error {
	tree, err := setupdockerhost.CachedRuntimeKernel(root, GuestArch())
	if err != nil {
		return err
	}
	// #nosec G304 -- tree is the kernel tree the native cache resolver returned, not request data.
	config, err := os.ReadFile(filepath.Join(tree, "config"))
	if err != nil {
		return fmt.Errorf("read VPN proof emitted kernel config: %w", err)
	}
	for _, manifest := range []string{"kernel.require", "runtime.require"} {
		// #nosec G304 -- the path is the checkout root joined with one of two fixed manifest names.
		required, err := os.ReadFile(filepath.Join(root, "deploy", "kernel", "runtime", manifest))
		if err != nil {
			return fmt.Errorf("read VPN proof kernel requirements: %w", err)
		}
		if err := requireVPNBuiltins(string(config), string(required)); err != nil {
			return fmt.Errorf("%s: %w", tree, err)
		}
	}
	return nil
}

func requireVPNBuiltins(config, required string) error {
	enabled := make(map[string]bool)
	for actual := range strings.SplitSeq(config, "\n") {
		if symbol, found := strings.CutSuffix(actual, "=y"); found {
			enabled[symbol] = true
		}
	}
	for line := range strings.SplitSeq(required, "\n") {
		symbol := strings.TrimSpace(line)
		if symbol == "" {
			continue
		}
		if strings.HasPrefix(symbol, "#") {
			continue
		}
		symbol = strings.TrimSuffix(symbol, "=y")
		if !enabled[symbol] {
			return fmt.Errorf("VPN proof requires emitted %s=y", symbol)
		}
	}
	return nil
}
