// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier

//go:build linux

package container

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/projquota"
)

// TestContainerKernelCapabilitiesAreEnrolled proves every kernel capability
// the plugin declares is enrolled by the package init(), refuses a start
// when absent, is in use whenever the config holds a container to run (one
// whose enabled leaf is not false), and names its own pair of registered
// codes, spelled from the capability's name.
//
// Method: the declaration, the live enrolment and the code registry.
//
// MUTATION: remove the loop of register_kernelcap_linux.go and no capability
// is enrolled.
func TestContainerKernelCapabilitiesAreEnrolled(t *testing.T) {
	capabilities := containerKernelCapabilities()
	if len(capabilities) == 0 {
		t.Fatal("the plugin declares no kernel capability")
	}
	symbols := make([]string, 0, len(capabilities))
	for i := range capabilities {
		capability := &capabilities[i]
		symbols = append(symbols, capability.Kernel)

		name, prefixed := strings.CutPrefix(capability.Subsystem, "container-")
		if !prefixed {
			t.Fatalf("capability %s is not named container-NAME", capability.Subsystem)
		}
		if want := "doctor-container-kernel-" + name + "-unavailable"; capability.CodeAbsent != want {
			t.Errorf("capability %s names the absent code %s, want %s", capability.Subsystem, capability.CodeAbsent, want)
		}
		if want := "doctor-container-kernel-" + name + "-unknown"; capability.CodeUnknown != want {
			t.Errorf("capability %s names the unknown code %s, want %s", capability.Subsystem, capability.CodeUnknown, want)
		}
		for _, code := range []string{capability.CodeAbsent, capability.CodeUnknown} {
			if diagnostic.Lookup(code) == nil {
				t.Errorf("capability %s names code %s, which is not in the code registry", capability.Subsystem, code)
			}
		}
		if capability.Degrades != "" {
			t.Errorf("capability %s only degrades, want a refusal: a container without its limit must not run", capability.Subsystem)
		}
		if !slices.Contains(kernelcap.Enrolled(), capability.Subsystem) {
			t.Errorf("capability %s is not enrolled by the package init()", capability.Subsystem)
		}

		if capability.InUse(nil) {
			t.Errorf("capability %s is in use with a nil tree", capability.Subsystem)
		}
		if capability.InUse(config.NewTree()) {
			t.Errorf("capability %s is in use with no container root", capability.Subsystem)
		}
		empty := config.NewTree()
		empty.GetOrCreateContainer(configRoot)
		if capability.InUse(empty) {
			t.Errorf("capability %s is in use with a container root that holds no instance", capability.Subsystem)
		}
		configured := config.NewTree()
		configured.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", config.NewTree())
		if !capability.InUse(configured) {
			t.Errorf("capability %s is not in use with a container whose enabled leaf is absent, which defaults to true", capability.Subsystem)
		}
		disabled := config.NewTree()
		stopped := config.NewTree()
		stopped.Set(leafEnabled, "false")
		disabled.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", stopped)
		if capability.InUse(disabled) {
			t.Errorf("capability %s is in use with only a disabled container, which runs nothing", capability.Subsystem)
		}
		mixed := config.NewTree()
		running := config.NewTree()
		running.Set(leafEnabled, "true")
		mixedRoot := mixed.GetOrCreateContainer(configRoot)
		mixedRoot.AddListEntry(listInstance, "db", stopped)
		mixedRoot.AddListEntry(listInstance, "web", running)
		if !capability.InUse(mixed) {
			t.Errorf("capability %s is not in use with one enabled container beside a disabled one", capability.Subsystem)
		}
	}
	if !slices.Contains(symbols, "CONFIG_CFS_BANDWIDTH") {
		t.Errorf("the plugin enrolls %v, want the hard CPU limit's CONFIG_CFS_BANDWIDTH among them", symbols)
	}
}

// TestSysctlPresenceTellsAbsentFromUnknown proves the probe answers present
// for a setting that exists, absent for one that does not, and unknown, never
// absent, when the directory that would hold it cannot be read.
//
// Method: a temporary directory standing for /proc/sys/kernel.
func TestSysctlPresenceTellsAbsentFromUnknown(t *testing.T) {
	directory := t.TempDir()

	if got := sysctlPresence(directory); got.State != kernelcap.StateAbsent || got.Reason == nil {
		t.Errorf("a directory without the setting answered %s (reason %v), want absent with a reason", got.State, got.Reason)
	}

	if err := os.WriteFile(filepath.Join(directory, cpuBandwidthSysctl), []byte("5000\n"), 0o600); err != nil {
		t.Fatalf("writing the fixture setting failed: %v", err)
	}
	if got := sysctlPresence(directory); got.State != kernelcap.StatePresent || got.Reason != nil {
		t.Errorf("a directory with the setting answered %s (reason %v), want present with no reason", got.State, got.Reason)
	}

	missing := filepath.Join(directory, "no-such-directory")
	if got := sysctlPresence(missing); got.State != kernelcap.StateUnknown || got.Reason == nil {
		t.Errorf("a directory that does not exist answered %s (reason %v), want unknown with a reason", got.State, got.Reason)
	}
}

// TestContainerQuotaCapabilityStates proves probeQuotaDir maps every
// projquota.State accurately, refuses an empty data directory without probing
// ".", walks missing children up to the nearest existing ancestor, and that
// container-quota is skipped when only disabled containers are configured.
//
// Method: direct calls to probeQuotaDir with a recording fake probe over temp
// directories, plus inspection of the capabilityQuota enrolment entry.
func TestContainerQuotaCapabilityStates(t *testing.T) {
	dir := t.TempDir()

	t.Run("enforced is present", func(t *testing.T) {
		var probed string
		got := probeQuotaDir(dir, func(p string) projquota.Status {
			probed = p
			return projquota.Status{State: projquota.StateEnforced}
		})
		if probed != dir {
			t.Errorf("probed %q, want %q", probed, dir)
		}
		if got.State != kernelcap.StatePresent || got.Reason != nil {
			t.Errorf("got %s (reason %v), want present with no reason", got.State, got.Reason)
		}
	})

	for _, tc := range []struct {
		name   string
		status projquota.Status
		want   string
	}{
		{
			name:   "not-enforced is absent",
			status: projquota.Status{State: projquota.StateNotEnforced},
			want:   "not-enforced",
		},
		{
			name:   "no-feature is absent",
			status: projquota.Status{State: projquota.StateNoFeature},
			want:   "no-feature",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := probeQuotaDir(dir, func(string) projquota.Status { return tc.status })
			if got.State != kernelcap.StateAbsent {
				t.Fatalf("got state %s, want absent", got.State)
			}
			if got.Reason == nil {
				t.Fatal("got nil reason, want remediation naming ZE_DATA_DIR")
			}
			msg := got.Reason.Error()
			if !strings.Contains(msg, "ZE_DATA_DIR") || !strings.Contains(msg, tc.want) {
				t.Errorf("reason %q missing ZE_DATA_DIR or %q", msg, tc.want)
			}
		})
	}

	t.Run("unknown preserves reason", func(t *testing.T) {
		const rawReason = "projquota: quotactl_fd failed: permission denied"
		got := probeQuotaDir(dir, func(string) projquota.Status {
			return projquota.Status{State: projquota.StateUnknown, Reason: rawReason}
		})
		if got.State != kernelcap.StateUnknown {
			t.Fatalf("got state %s, want unknown", got.State)
		}
		if got.Reason == nil || !strings.Contains(got.Reason.Error(), rawReason) {
			t.Errorf("reason %v does not preserve %q", got.Reason, rawReason)
		}
	})

	t.Run("unspecified is unknown", func(t *testing.T) {
		got := probeQuotaDir(dir, func(string) projquota.Status {
			return projquota.Status{State: projquota.StateUnspecified}
		})
		if got.State != kernelcap.StateUnknown {
			t.Fatalf("got state %s, want unknown", got.State)
		}
		if got.Reason == nil || !strings.Contains(got.Reason.Error(), "unspecified") {
			t.Errorf("reason %v does not describe unspecified state", got.Reason)
		}
	})

	t.Run("empty dataDir returns unknown without probing", func(t *testing.T) {
		called := false
		got := probeQuotaDir("", func(string) projquota.Status {
			called = true
			return projquota.Status{State: projquota.StateEnforced}
		})
		if called {
			t.Fatal("probe was called for an empty data directory; must never probe '.'")
		}
		if got.State != kernelcap.StateUnknown {
			t.Fatalf("got state %s, want unknown", got.State)
		}
		if got.Reason == nil || !strings.Contains(got.Reason.Error(), "ZE_DATA_DIR") {
			t.Errorf("reason %v does not name ZE_DATA_DIR", got.Reason)
		}
	})

	t.Run("missing child walks up to existing parent", func(t *testing.T) {
		nested := filepath.Join(dir, "missing", "child")
		var probed string
		got := probeQuotaDir(nested, func(p string) projquota.Status {
			probed = p
			return projquota.Status{State: projquota.StateEnforced}
		})
		if got.State != kernelcap.StatePresent {
			t.Fatalf("got state %s (reason %v), want present", got.State, got.Reason)
		}
		if probed != dir {
			t.Errorf("probed %q, want existing ancestor %q", probed, dir)
		}
	})

	t.Run("disabled-only config skips container-quota", func(t *testing.T) {
		var quotaCap *kernelcap.Capability
		caps := containerKernelCapabilities()
		for i := range caps {
			if caps[i].Subsystem == capabilityQuota {
				quotaCap = &caps[i]
				break
			}
		}
		if quotaCap == nil {
			t.Fatalf("capability %s is not enrolled", capabilityQuota)
		}
		if quotaCap.Order != 791 || quotaCap.Kernel != "CONFIG_QUOTA" {
			t.Errorf("got order=%d kernel=%q, want order=791 kernel=CONFIG_QUOTA", quotaCap.Order, quotaCap.Kernel)
		}
		disabled := config.NewTree()
		stopped := config.NewTree()
		stopped.Set(leafEnabled, "false")
		disabled.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", stopped)
		if quotaCap.InUse(disabled) {
			t.Errorf("capability %s reported in use for disabled-only config", capabilityQuota)
		}
		enabled := config.NewTree()
		enabled.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", config.NewTree())
		if !quotaCap.InUse(enabled) {
			t.Errorf("capability %s did not report in use for enabled instance", capabilityQuota)
		}
	})
}
