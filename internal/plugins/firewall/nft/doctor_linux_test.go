//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: kernelcap_linux.go -- firewall-nftables enrolment and its doctor check

package firewallnft

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

const firewallNftablesDoctorCheckName = "kernel-capability-firewall-nftables"

// firewallNftablesDoctorCheck looks up the doctor check registered by the
// firewall-nftables kernelcap enrolment.
func firewallNftablesDoctorCheck(t *testing.T) diagnostic.DoctorCheck {
	t.Helper()
	for _, check := range diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig) {
		if check.Name == firewallNftablesDoctorCheckName {
			return check
		}
	}
	t.Fatalf("doctor check %q is not registered for phase %q", firewallNftablesDoctorCheckName, diagnostic.DoctorPhasePostConfig)
	return diagnostic.DoctorCheck{}
}

// withLoadedModules writes a fixture /proc/modules file listing names and
// points ze.test.doctor.modules-file at it for the duration of the test.
func withLoadedModules(t *testing.T, names ...string) {
	t.Helper()
	var content string
	for _, name := range names {
		content += name + " 12345 0 - Live 0x0000000000000000\n"
	}
	path := filepath.Join(t.TempDir(), "modules")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write fixture modules file: %v", err)
	}
	t.Setenv("ze.test.doctor.modules-file", path)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

// firewallTree builds the smallest config that carries a firewall block, on
// the named backend or on the default when backend is empty.
func firewallTree(backend string) *config.Tree {
	tree := config.NewTree()
	firewall := tree.GetOrCreateContainer("firewall")
	if backend != "" {
		firewall.Set("backend", backend)
	}
	return tree
}

// TestCheckFirewallNftablesWarnsWithoutTheModule drives the enrolled
// firewall-nftables doctor check over a firewall config when nf_tables is
// absent, on the default backend and on the named kernel backend.
//
// VALIDATES: doctor-firewall-nftables at error severity with a fix in both cases.
// PREVENTS: nftables kernel support gaps being missed until firewall apply.
func TestCheckFirewallNftablesWarnsWithoutTheModule(t *testing.T) {
	t.Cleanup(kernelcap.ForceAnswersForTest("firewall-nftables=absent"))
	check := firewallNftablesDoctorCheck(t)

	for _, backend := range []string{"", "kernel"} {
		diags := check.Check(diagnostic.DoctorCheckContext{Tree: firewallTree(backend)})
		if len(diags) != 1 {
			t.Fatalf("backend %q: diagnostics = %d, want 1: %+v", backend, len(diags), diags)
		}
		if diags[0].Code != codeFirewallNftables || diags[0].Severity != diagnostic.SeverityError {
			t.Fatalf("backend %q: diagnostic = %s/%s, want %s at error", backend, diags[0].Code, diags[0].Severity, codeFirewallNftables)
		}
		if diags[0].Fix == "" {
			t.Fatalf("backend %q: diagnostic %s carries no Fix", backend, diags[0].Code)
		}
	}
}

// TestCheckFirewallNftablesIsSilentOffThisBackend is the negative half: a
// loaded module, another backend, no firewall block, and no config each name
// no missing dependency on nf_tables.
//
// VALIDATES: no diagnostic in each case.
// PREVENTS: an nf_tables error on a box programmed through VPP, or on one
// whose kernel already carries the module.
func TestCheckFirewallNftablesIsSilentOffThisBackend(t *testing.T) {
	check := firewallNftablesDoctorCheck(t)

	withLoadedModules(t, "nf_tables")
	if diags := check.Check(diagnostic.DoctorCheckContext{Tree: firewallTree("")}); len(diags) != 0 {
		t.Fatalf("module loaded: diagnostics = %d, want 0: %+v", len(diags), diags)
	}

	t.Cleanup(kernelcap.ForceAnswersForTest("firewall-nftables=absent"))
	if diags := check.Check(diagnostic.DoctorCheckContext{Tree: firewallTree("vpp")}); len(diags) != 0 {
		t.Fatalf("vpp backend: diagnostics = %d, want 0", len(diags))
	}
	if diags := check.Check(diagnostic.DoctorCheckContext{Tree: config.NewTree()}); len(diags) != 0 {
		t.Fatalf("no firewall block: diagnostics = %d, want 0", len(diags))
	}
	if diags := check.Check(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("nil tree: diagnostics = %d, want 0", len(diags))
	}
}

// TestNftDoctorCheckRegistered asks the registry the doctor runner reads
// whether it holds the firewall-nftables capability check at the phase, order,
// and component the enrolment states, and whether its diagnostic codes resolve
// for `ze show diagnostic`.
//
// VALIDATES: register_kernelcap_linux.go enrolled firewall-nftables and its
// doctor check and diagnostic codes are registered.
// PREVENTS: a check that `ze doctor` stopped running while its unit tests
// stayed green.
func TestNftDoctorCheckRegistered(t *testing.T) {
	found := firewallNftablesDoctorCheck(t)
	if found.Order != 755 {
		t.Fatalf("order = %d, want 755", found.Order)
	}
	if found.Component != kernelcapComponent {
		t.Fatalf("component = %q, want %q", found.Component, kernelcapComponent)
	}

	diagnostic.RegisterBuiltinCodes()
	if diagnostic.Lookup(codeFirewallNftables) == nil {
		t.Fatalf("diagnostic code %q is not registered", codeFirewallNftables)
	}
	if diagnostic.Lookup(codeFirewallNftablesUnknown) == nil {
		t.Fatalf("diagnostic code %q is not registered", codeFirewallNftablesUnknown)
	}
}
