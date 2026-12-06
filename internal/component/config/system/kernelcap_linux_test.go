//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: kernelcap_linux.go -- conntrack helper enrolments derived from conntrackHelpers

package system

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: AC-22 every helper in conntrackHelpers produces one enrolled
// kernelcap.Capability declaring nf_conntrack_<helper> and
// CONFIG_NF_CONNTRACK_<HELPER>, with no second hand-written list.
// PREVENTS: a helper added to conntrackHelpers escaping kernelcap enrolment or
// vendor-kernel module loading.
func TestConntrackHelperKernelCapabilitiesAreEnrolled(t *testing.T) {
	caps := conntrackHelperKernelCapabilities()
	if len(caps) != len(conntrackHelpers) {
		t.Fatalf("got %d capabilities, want %d (one per conntrackHelpers entry)", len(caps), len(conntrackHelpers))
	}

	enrolled := kernelcap.Enrolled()
	for i, helper := range conntrackHelpers {
		capability := caps[i]
		wantSub := "conntrack-helper-" + helper.Name
		wantUnderscore := strings.ReplaceAll(helper.Name, "-", "_")
		wantMod := "nf_conntrack_" + wantUnderscore
		wantSym := "CONFIG_NF_CONNTRACK_" + strings.ToUpper(wantUnderscore)

		if capability.Subsystem != wantSub {
			t.Errorf("entry %d Subsystem = %q, want %q", i, capability.Subsystem, wantSub)
		}
		if capability.Kernel != wantSym {
			t.Errorf("%s Kernel = %q, want %q", capability.Subsystem, capability.Kernel, wantSym)
		}
		if capability.ModuleSource != kernelcap.SourceModules {
			t.Errorf("%s ModuleSource = %s, want modules", capability.Subsystem, capability.ModuleSource)
		}
		if !slices.Equal(capability.Modules, []string{wantMod}) {
			t.Errorf("%s Modules = %v, want [%s]", capability.Subsystem, capability.Modules, wantMod)
		}
		if !slices.Contains(enrolled, wantSub) {
			t.Errorf("%s is not enrolled by package init()", wantSub)
		}
	}
}

// VALIDATES: conntrackHelperInUse returns true only for helpers explicitly
// listed under system conntrack module.
// PREVENTS: configuring one helper (e.g. ftp) from loading or gating unrelated
// helpers (e.g. sip, netbios-ns).
func TestConntrackHelperInUse(t *testing.T) {
	ftpInUse := conntrackHelperInUse("ftp")
	netbiosInUse := conntrackHelperInUse("netbios-ns")
	sipInUse := conntrackHelperInUse("sip")

	if ftpInUse(nil) {
		t.Fatal("nil tree must not activate ftp helper")
	}
	if ftpInUse(config.NewTree()) {
		t.Fatal("empty tree must not activate ftp helper")
	}

	tree := config.NewTree()
	ct := tree.GetOrCreateContainer("system").GetOrCreateContainer("conntrack")
	ct.SetSlice("module", []string{"ftp", "netbios-ns"})

	if !ftpInUse(tree) {
		t.Fatal("system conntrack module ftp must activate conntrack-helper-ftp")
	}
	if !netbiosInUse(tree) {
		t.Fatal("system conntrack module netbios-ns must activate conntrack-helper-netbios-ns")
	}
	if sipInUse(tree) {
		t.Fatal("unlisted helper sip must not be active")
	}
}
