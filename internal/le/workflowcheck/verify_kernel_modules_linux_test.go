//go:build linux && ze_ike

// Design: docs/architecture/testing/ci-workflows.md -- what every verify shard prepares
// Related: workflowcheck_test.go -- kernelModuleStep, kernelModuleLoop
// Related: ../../appliance/kernelreq_enrolled_linux_test.go -- the same comparison for Ze's own kernel

package workflowcheck

import (
	"slices"
	"strings"
	"testing"

	_ "github.com/ze-software/ze/cmd/ze/hub"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// TestVerifyLoadsEveryEnrolledKernelModule compares the modules verify.yml loads
// with the modules the enrolled kernel capabilities declare.
// VALIDATES: the workflow loads every module a capability a vendor kernel ships
// as modules names, and no module no capability names.
// PREVENTS: a capability enrolled with no module in the workflow, after which
// every functional test that configures its feature is refused on CI for a
// module the runner could have loaded (act_police, cls_matchall and eight others
// until 2026-12-18).
// METHOD: the blank import of the hub, the daemon's composition root, links every
// enrolling package under the unit-test tag set. The enrolments are Linux-only,
// and the ze_ike tag links the IPsec ones the guard below asks for.
func TestVerifyLoadsEveryEnrolledKernelModule(t *testing.T) {
	var enrolled []string
	capabilities := kernelcap.Capabilities()
	for index := range capabilities {
		if capabilities[index].ModuleSource == kernelcap.SourceModules {
			enrolled = append(enrolled, capabilities[index].Modules...)
		}
	}
	slices.Sort(enrolled)
	enrolled = slices.Compact(enrolled)
	for _, known := range []string{"xfrm_user", "act_police", "nf_conntrack_ftp"} {
		if !slices.Contains(enrolled, known) {
			t.Fatalf("the hub links no capability that names %s, so this test compares less than it should: %v", known, enrolled)
		}
	}

	script := workflowStepRun(t, "verify.yml", "verify", kernelModuleStep)
	_, list, found := strings.Cut(script, kernelModuleLoop)
	if !found {
		t.Fatalf("the %q step no longer opens its list with %q", kernelModuleStep, kernelModuleLoop)
	}
	list, _, found = strings.Cut(list, "; do")
	if !found {
		t.Fatalf("the %q step no longer ends its list with \"; do\"", kernelModuleStep)
	}
	loaded := strings.Fields(strings.ReplaceAll(list, "\\\n", " "))
	slices.Sort(loaded)

	for _, module := range enrolled {
		if !slices.Contains(loaded, module) {
			t.Errorf("an enrolled capability needs %s and verify.yml does not load it: add it to the %q step", module, kernelModuleStep)
		}
	}
	for _, module := range loaded {
		if !slices.Contains(enrolled, module) {
			t.Errorf("verify.yml loads %s and no enrolled capability names it: remove it from the %q step", module, kernelModuleStep)
		}
	}
}
