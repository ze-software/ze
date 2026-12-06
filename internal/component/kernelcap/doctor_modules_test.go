// Design: docs/architecture/doctor-and-health-checks.md -- vendor-kernel module readiness doctor check
// Related: doctor_modules.go -- kernel-modules post-config doctor check

package kernelcap

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

func withModuleDoctorCaps(t *testing.T, caps ...Capability) {
	t.Helper()
	capabilities.Lock()
	savedEntries := append([]Capability(nil), capabilities.entries...)
	savedNames := make(map[string]struct{}, len(capabilities.names))
	for name := range capabilities.names {
		savedNames[name] = struct{}{}
	}
	capabilities.entries = nil
	capabilities.names = make(map[string]struct{})
	capabilities.Unlock()

	for i := range caps {
		EnrolForTest(caps[i])
	}

	t.Cleanup(func() {
		capabilities.Lock()
		capabilities.entries = savedEntries
		capabilities.names = savedNames
		capabilities.Unlock()
	})
}

func makeDoctorModuleCap(subsystem, leaf string, modules ...string) Capability {
	return Capability{
		Subsystem:    subsystem,
		Component:    "test",
		Kernel:       "CONFIG_TEST_" + strings.ToUpper(strings.ReplaceAll(subsystem, "-", "_")),
		ConfigLeaf:   leaf,
		ModuleSource: SourceModules,
		Modules:      modules,
		CodeAbsent:   "doctor-test-absent",
		CodeUnknown:  "doctor-test-unknown",
		Order:        750,
		InUse: func(tree *config.Tree) bool {
			return tree != nil && tree.GetContainer(leaf) != nil
		},
		Probe: func() Result { return Result{State: StatePresent} },
	}
}

func testDoctorDeps(release string, family VendorFamily, vendorID, modprobeReason string, modprobeOK bool, modDisabled LoadPrecondition, loaded, builtin, dep map[string]bool) doctorModulesDeps {
	return doctorModulesDeps{
		readRelease:          func() (string, error) { return release, nil },
		detectVendor:         func() (VendorFamily, string) { return family, vendorID },
		inspectModprobe:      func() (string, string, bool) { return "/sbin/modprobe", modprobeReason, modprobeOK },
		checkModulesDisabled: func() (LoadPrecondition, string) { return modDisabled, "" },
		loadedModules:        func() map[string]bool { return loaded },
		builtinModules:       func(string) map[string]bool { return builtin },
		depModules:           func(string) map[string]bool { return dep },
	}
}

// VALIDATES: the kernel-modules doctor check is registered with the diagnostic
// registry and every code it declares resolves through diagnostic.Lookup.
// PREVENTS: unregistered doctor codes breaking `ze show diagnostic` or
// `./le arch doctor-coverage check`.
func TestKernelModulesDoctorCheckRegistered(t *testing.T) {
	checks := diagnostic.DoctorChecks()
	idx := slices.IndexFunc(checks, func(c diagnostic.DoctorCheck) bool {
		return c.Name == kernelModulesCheckName
	})
	require.NotEqual(t, -1, idx, "kernel-modules doctor check must be registered")
	registered := checks[idx]
	assert.Equal(t, diagnostic.DoctorPhasePostConfig, registered.Phase)
	assert.Equal(t, kernelModulesCheckOrder, registered.Order)
	assert.Contains(t, registered.Codes, CodeDoctorKernelModuleStatus)
	assert.Contains(t, registered.Codes, CodeDoctorKernelModuleNotShipped)
	assert.Contains(t, registered.Codes, CodeDoctorKernelModuleLoaderMissing)
	assert.Contains(t, registered.Codes, CodeDoctorKernelModulesDisabled)
	assert.Contains(t, registered.Codes, CodeDoctorKernelUnrecognisedDistribution)

	for _, code := range registered.Codes {
		assert.NotNil(t, diagnostic.Lookup(code), "declared code %q must have metadata registered", code)
	}
}

// VALIDATES: AC-16 on Ze's own -ze kernel produces zero diagnostics even when
// SourceModules capabilities are in use, because Ze's kernel builds features in.
// PREVENTS: vendor-kernel module diagnostics firing on Ze's own kernel.
func TestDoctorKernelModulesNoOpOnZeKernel(t *testing.T) {
	withModuleDoctorCaps(t, makeDoctorModuleCap("policer", "policer-block", "act_police"))
	tree := config.NewTree()
	tree.GetOrCreateContainer("policer-block")

	deps := testDoctorDeps("7.3-ze", FamilyDebian, "debian", "", true, PreconditionOK, nil, nil, nil)
	diags := evaluateKernelModules(tree, deps)
	assert.Empty(t, diags, "-ze kernel must emit no vendor-kernel module rows")
}

// VALIDATES: AC-16 emits no rows when no SourceModules capability is in use by
// the configuration, even on a vendor kernel.
// PREVENTS: unused capabilities polluting `ze doctor` or breaking "all checks passed".
func TestDoctorKernelModulesSilentWhenNoModuleCapInUse(t *testing.T) {
	withModuleDoctorCaps(t, makeDoctorModuleCap("policer", "policer-block", "act_police"))
	tree := config.NewTree()

	deps := testDoctorDeps("6.12.48+deb13-amd64", FamilyDebian, "debian", "", true, PreconditionOK, nil, nil, nil)
	diags := evaluateKernelModules(tree, deps)
	assert.Empty(t, diags, "unused SourceModules capability must emit no rows")
}

// VALIDATES: AC-16 classifies in-use modules into all four states (loaded,
// built-in, loadable via modules.dep, and not-shipped) and carries kernel
// identity, vendor family, modprobe path, and family-specific package fix.
// PREVENTS: missing states, wrong severities, or missing package install fixes.
func TestDoctorKernelModulesAllFourStates(t *testing.T) {
	withModuleDoctorCaps(t,
		makeDoctorModuleCap("cap-loaded", "leaf-loaded", "mod_loaded"),
		makeDoctorModuleCap("cap-builtin", "leaf-builtin", "mod_builtin"),
		makeDoctorModuleCap("cap-loadable", "leaf-loadable", "mod_loadable"),
		makeDoctorModuleCap("cap-missing", "leaf-missing", "mod_missing"),
		makeDoctorModuleCap("cap-unused", "leaf-unused", "mod_unused"),
	)

	tree := config.NewTree()
	tree.GetOrCreateContainer("leaf-loaded")
	tree.GetOrCreateContainer("leaf-builtin")
	tree.GetOrCreateContainer("leaf-loadable")
	tree.GetOrCreateContainer("leaf-missing")

	release := "5.14.0-427.el9.x86_64"
	deps := testDoctorDeps(
		release,
		FamilyRHEL,
		"rocky",
		"",
		true,
		PreconditionOK,
		map[string]bool{"mod_loaded": true},
		map[string]bool{"mod_builtin": true},
		map[string]bool{"mod_loadable": true},
	)

	diags := evaluateKernelModules(tree, deps)
	require.Len(t, diags, 5, "expected 1 summary row + 4 module rows (unused omitted)")

	// Summary row.
	assert.Equal(t, CodeDoctorKernelModuleStatus, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityInfo, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "kernel-identity=vendor")
	assert.Contains(t, diags[0].Message, release)
	assert.Contains(t, diags[0].Message, "vendor-family=rhel")
	assert.Contains(t, diags[0].Message, "modprobe=/sbin/modprobe")
	assert.NotEmpty(t, diags[0].Fix)

	byModule := make(map[string]diagnostic.Diagnostic)
	for _, d := range diags[1:] {
		assert.NotEmpty(t, d.Fix, "every diagnostic must carry a standalone Fix")
		assert.NotContains(t, d.Message, "mod_unused")
		for _, name := range []string{"mod_loaded", "mod_builtin", "mod_loadable", "mod_missing"} {
			if strings.Contains(d.Message, name) {
				byModule[name] = d
			}
		}
	}

	require.Contains(t, byModule, "mod_loaded")
	assert.Equal(t, CodeDoctorKernelModuleStatus, byModule["mod_loaded"].Code)
	assert.Equal(t, diagnostic.SeverityInfo, byModule["mod_loaded"].Severity)
	assert.Contains(t, byModule["mod_loaded"].Message, "is loaded")

	require.Contains(t, byModule, "mod_builtin")
	assert.Equal(t, CodeDoctorKernelModuleStatus, byModule["mod_builtin"].Code)
	assert.Equal(t, diagnostic.SeverityInfo, byModule["mod_builtin"].Severity)
	assert.Contains(t, byModule["mod_builtin"].Message, "is built-in")

	require.Contains(t, byModule, "mod_loadable")
	assert.Equal(t, CodeDoctorKernelModuleStatus, byModule["mod_loadable"].Code)
	assert.Equal(t, diagnostic.SeverityInfo, byModule["mod_loadable"].Severity)
	assert.Contains(t, byModule["mod_loadable"].Message, "is loadable")
	assert.Equal(t, fixDoctorModulesLoad, byModule["mod_loadable"].Fix)

	require.Contains(t, byModule, "mod_missing")
	assert.Equal(t, CodeDoctorKernelModuleNotShipped, byModule["mod_missing"].Code)
	assert.Equal(t, diagnostic.SeverityError, byModule["mod_missing"].Severity)
	assert.Contains(t, byModule["mod_missing"].Message, "is not-shipped")
	assert.Equal(t, "sudo dnf install kernel-modules-extra-"+release, byModule["mod_missing"].Fix)
}

// VALIDATES: AC-16 reports SeverityError under CodeDoctorKernelModulesDisabled
// and CodeDoctorKernelModuleLoaderMissing when loadable modules require loading
// and the host either disables module loading or lacks an executable modprobe.
// PREVENTS: doctor reporting ready when loadable modules cannot actually load.
func TestDoctorKernelModulesLoaderReadinessFaults(t *testing.T) {
	withModuleDoctorCaps(t, makeDoctorModuleCap("policer", "policer-block", "act_police"))
	tree := config.NewTree()
	tree.GetOrCreateContainer("policer-block")

	t.Run("modules disabled and modprobe missing when loadable", func(t *testing.T) {
		deps := testDoctorDeps(
			"6.12.48+deb13-amd64",
			FamilyDebian,
			"debian",
			"no such file or directory",
			false,
			PreconditionModulesDisabled,
			nil,
			nil,
			map[string]bool{"act_police": true},
		)
		diags := evaluateKernelModules(tree, deps)

		var hasDisabled, hasMissing bool
		for _, d := range diags {
			assert.NotEmpty(t, d.Fix)
			switch d.Code {
			case CodeDoctorKernelModulesDisabled:
				hasDisabled = true
				assert.Equal(t, diagnostic.SeverityError, d.Severity)
				assert.Contains(t, d.Fix, "/etc/modules-load.d/ze.conf")
				assert.Contains(t, d.Fix, "act_police")
			case CodeDoctorKernelModuleLoaderMissing:
				hasMissing = true
				assert.Equal(t, diagnostic.SeverityError, d.Severity)
				assert.Equal(t, "sudo apt install kmod", d.Fix)
			}
		}
		assert.True(t, hasDisabled, "expected CodeDoctorKernelModulesDisabled")
		assert.True(t, hasMissing, "expected CodeDoctorKernelModuleLoaderMissing")
	})

	t.Run("already loaded modules do not fail on disabled loader or missing modprobe", func(t *testing.T) {
		deps := testDoctorDeps(
			"6.12.48+deb13-amd64",
			FamilyDebian,
			"debian",
			"no such file or directory",
			false,
			PreconditionModulesDisabled,
			map[string]bool{"act_police": true},
			nil,
			nil,
		)
		diags := evaluateKernelModules(tree, deps)
		for _, d := range diags {
			assert.NotEqual(t, diagnostic.SeverityError, d.Severity, "loaded module should not fail readiness: %+v", d)
		}
	})
}

// VALIDATES: AC-11 and AC-16 emit SeverityWarning under
// CodeDoctorKernelUnrecognisedDistribution when /etc/os-release matches no
// known family, and use family-neutral sudo modprobe fix commands on failure.
// PREVENTS: unknown distributions silently falling back to a wrong distro package manager.
func TestDoctorKernelModulesUnrecognisedDistribution(t *testing.T) {
	withModuleDoctorCaps(t, makeDoctorModuleCap("policer", "policer-block", "act_police"))
	tree := config.NewTree()
	tree.GetOrCreateContainer("policer-block")

	deps := testDoctorDeps(
		"6.11.0-void",
		FamilyUnrecognised,
		"void",
		"",
		true,
		PreconditionOK,
		nil,
		nil,
		nil,
	)
	diags := evaluateKernelModules(tree, deps)

	var hasUnrec, hasNotShipped bool
	for _, d := range diags {
		assert.NotEmpty(t, d.Fix)
		switch d.Code {
		case CodeDoctorKernelUnrecognisedDistribution:
			hasUnrec = true
			assert.Equal(t, diagnostic.SeverityWarning, d.Severity)
			assert.Contains(t, d.Message, "void")
			assert.Contains(t, d.Message, "6.11.0-void")
			assert.Contains(t, d.Message, "/sbin/modprobe")
			assert.Equal(t, fixDoctorJSON, d.Fix)
		case CodeDoctorKernelModuleNotShipped:
			hasNotShipped = true
			assert.Equal(t, diagnostic.SeverityError, d.Severity)
			assert.Equal(t, "sudo modprobe -- act_police", d.Fix)
		}
	}
	assert.True(t, hasUnrec, "expected CodeDoctorKernelUnrecognisedDistribution warning")
	assert.True(t, hasNotShipped, "expected CodeDoctorKernelModuleNotShipped error")
}
