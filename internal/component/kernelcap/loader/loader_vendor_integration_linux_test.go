//go:build integration && linux

// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module loader
// Detail: loader_linux.go -- Load, execModprobe
// Related: ../../plugins/traffic/netlink/register_kernelcap_linux.go -- traffic-ingress-policer enrolment

package loader

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/kernelrelease"

	// The traffic backend brings the interface component, whose backend
	// selector then validates every config's implied `interface backend
	// kernel`. Without the kernel interface backend this test binary would
	// refuse that default, and every config-parsing test beside this one
	// (cmd_kernel_module_test.go) would fail only under the integration tag.
	_ "github.com/ze-software/ze/internal/plugins/iface/netlink"
	_ "github.com/ze-software/ze/internal/plugins/traffic/netlink"
)

const (
	vendorTestActPolice     = "act_police"
	vendorTestPolicerSubsys = "traffic-ingress-policer"
)

// VALIDATES: AC-24 — on a real vendor Linux kernel (release not ending in
// "-ze") running as root with CAP_SYS_MODULE, Load invokes the host's real
// modprobe binary to load act_police for a configuration using the ingress
// policer, records ModuleStatusLoaded on the first run and ModuleStatusPresent
// on the second run, makes act_police appear in /proc/modules, and leaves
// kernelcap.Evaluate and ProbeSubsystems reporting traffic-ingress-policer
// present.
// PREVENTS: real vendor modprobe invocation, module signing/compression, or
// /proc/modules visibility diverging from the fixture-backed unit tests.
func TestLoaderLoadsActPoliceOnVendorKernel(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root / CAP_SYS_MODULE")
	}

	release, err := kernelcap.ReadKernelRelease()
	require.NoError(t, err, "read /proc/sys/kernel/osrelease")
	if kernelrelease.IsZe(release) {
		t.Skipf("skipping vendor-kernel proof on Ze runtime kernel %q (release ends in %q)", release, kernelrelease.Suffix)
	}
	if kernelrelease.Classify(release) != kernelrelease.IdentityVendor {
		t.Skipf("skipping vendor-kernel proof on unclassified kernel release %q", release)
	}

	builtin := kernelcap.BuiltinModules(release)
	if kernelcap.ModuleLoaded(builtin, vendorTestActPolice) {
		t.Skipf("skipping: %s is built into kernel %s (listed in modules.builtin)", vendorTestActPolice, release)
	}

	beforeLoaded := kernelcap.LoadedModules()
	require.NotNil(t, beforeLoaded, "/proc/modules must be readable as root")
	t.Logf("vendor kernel %s: /proc/modules entries before load = %d (%s loaded=%t)",
		release, len(beforeLoaded), vendorTestActPolice, kernelcap.ModuleLoaded(beforeLoaded, vendorTestActPolice))
	if kernelcap.ModuleLoaded(beforeLoaded, vendorTestActPolice) {
		t.Skipf("skipping: %s is already loaded in /proc/modules before the test starts (not unloading host modules)", vendorTestActPolice)
	}

	tree := config.NewTree()
	pol := config.NewTree()
	pol.Set("mode", "policer")
	pol.Set("download-rate", "10mbit")
	pol.Set("upload-rate", "2mbit")
	tree.GetOrCreateContainer("policy").AddListEntry("shaper", "broadband", pol)
	tree.GetOrCreateContainer("l2tp").Set("shaper", "broadband")

	// First run: act_police is absent before load and must be loaded via modprobe.
	first := Load(tree)
	require.NotNil(t, first)
	require.Equal(t, kernelrelease.IdentityVendor, first.KernelIdentity)
	require.Equal(t, kernelcap.PreconditionOK, first.Precondition, "precondition reason: %s", first.PreconditionReason)

	firstOutcome, found := findModuleOutcome(first.Outcomes, vendorTestActPolice)
	require.True(t, found, "first LoadRecord must contain an outcome for %s", vendorTestActPolice)
	require.Equal(t, kernelcap.ModuleStatusLoaded, firstOutcome.Status,
		"first load of %s: status=%s stderr=%q err=%q", vendorTestActPolice, firstOutcome.Status, firstOutcome.Stderr, firstOutcome.Err)

	afterLoaded := kernelcap.LoadedModules()
	require.NotNil(t, afterLoaded, "/proc/modules must be readable after load")
	t.Logf("vendor kernel %s: /proc/modules entries after load = %d (%s loaded=%t)",
		release, len(afterLoaded), vendorTestActPolice, kernelcap.ModuleLoaded(afterLoaded, vendorTestActPolice))
	require.True(t, kernelcap.ModuleLoaded(afterLoaded, vendorTestActPolice),
		"%s must appear in /proc/modules after Load", vendorTestActPolice)

	// Second run: act_police is already loaded and must be recorded as present
	// without re-invoking modprobe.
	second := Load(tree)
	require.NotNil(t, second)
	require.Equal(t, kernelcap.PreconditionOK, second.Precondition)
	secondOutcome, found := findModuleOutcome(second.Outcomes, vendorTestActPolice)
	require.True(t, found, "second LoadRecord must contain an outcome for %s", vendorTestActPolice)
	require.Equal(t, kernelcap.ModuleStatusPresent, secondOutcome.Status,
		"second load of %s must see it already present, got %s", vendorTestActPolice, secondOutcome.Status)

	// Capability evaluation and subsystem probe must both see traffic-ingress-policer present.
	rows, err := kernelcap.ProbeSubsystems([]string{vendorTestPolicerSubsys})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, kernelcap.StatePresent.String(), rows[0].State,
		"ProbeSubsystems(%s) = %+v, want present", vendorTestPolicerSubsys, rows[0])

	diags := kernelcap.Evaluate(tree)
	for _, diag := range diags {
		require.False(t, strings.Contains(diag.Message, vendorTestPolicerSubsys),
			"Evaluate(tree) reported diagnostic for %s after module load: %+v", vendorTestPolicerSubsys, diag)
	}
}

func findModuleOutcome(outcomes []kernelcap.ModuleOutcome, module string) (kernelcap.ModuleOutcome, bool) {
	want := kernelcap.NormalizeModuleName(module)
	for i := range outcomes {
		if kernelcap.NormalizeModuleName(outcomes[i].Module) == want {
			return outcomes[i], true
		}
	}
	return kernelcap.ModuleOutcome{}, false
}
