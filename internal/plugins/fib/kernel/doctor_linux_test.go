//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the readiness check this plugin owns
// Detail: doctor_linux.go -- checkKernelNexthop and its registration

package fibkernel

import (
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestCheckKernelNexthopWarnsWithoutNexthopObjects drives the check over a
// kernel that answers RTM_GETNEXTHOP with EOPNOTSUPP, as one before Linux 5.3 does.
//
// VALIDATES: the diagnostic carries doctor-kernel-nexthop as a warning and
// names what Ze cannot install.
// PREVENTS: an operator finding out from a missing route alone that this kernel
// takes no ECMP route from Ze.
func TestCheckKernelNexthopWarnsWithoutNexthopObjects(t *testing.T) {
	kernelNexthopsAnswer(t, unix.EOPNOTSUPP)

	diags := checkKernelNexthop(diagnostic.DoctorCheckContext{})
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %d, want 1: %+v", len(diags), diags)
	}
	if diags[0].Code != codeKernelNexthop || diags[0].Severity != diagnostic.SeverityWarning {
		t.Fatalf("diagnostic = %s/%s, want %s at warning", diags[0].Code, diags[0].Severity, codeKernelNexthop)
	}
	if !strings.Contains(diags[0].Message, "nexthop") || !strings.Contains(diags[0].Message, "cannot install a route with several next hops") {
		t.Fatalf("message = %q, want the nexthop objects and what Ze cannot install", diags[0].Message)
	}
}

// TestCheckKernelNexthopIsSilentWithNexthopObjects is the positive half.
//
// VALIDATES: no diagnostic on a kernel that answers the question.
// PREVENTS: a warning on every modern kernel, which an operator learns to
// ignore.
func TestCheckKernelNexthopIsSilentWithNexthopObjects(t *testing.T) {
	kernelNexthopsAnswer(t, nil)

	if diags := checkKernelNexthop(diagnostic.DoctorCheckContext{}); len(diags) != 0 {
		t.Fatalf("diagnostics = %d, want 0: %+v", len(diags), diags)
	}
}

// TestKernelNexthopDoctorCheckRegistered asks the registry the doctor runner
// reads whether it holds this plugin's check, at the phase and order the
// declaration states, and whether the code it emits resolves for `ze show diagnostic`.
//
// VALIDATES: the init() in register_linux.go installed the check and the
// registry accepted it.
// PREVENTS: a check that `ze doctor` stopped running while its unit tests
// stayed green.
func TestKernelNexthopDoctorCheckRegistered(t *testing.T) {
	want := kernelNexthopDoctorCheck
	var found *diagnostic.DoctorCheck
	checks := diagnostic.DoctorChecksForPhase(want.Phase)
	for i := range checks {
		if checks[i].Name == want.Name {
			found = &checks[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("doctor check %q is not registered for phase %q", want.Name, want.Phase)
	}
	if found.Order != want.Order {
		t.Fatalf("order = %d, want %d", found.Order, want.Order)
	}
	if found.Component != want.Component {
		t.Fatalf("component = %q, want %q", found.Component, want.Component)
	}

	diagnostic.RegisterBuiltinCodes()
	if diagnostic.Lookup(codeKernelNexthop) == nil {
		t.Fatalf("diagnostic code %q is not registered", codeKernelNexthop)
	}
}
