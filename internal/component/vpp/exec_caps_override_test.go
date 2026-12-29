//go:build zetest

// Design: docs/research/vpp-deployment-reference.md -- zetest capability override tests.

package vpp

import (
	"testing"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/privilege"
)

func TestExecVPPCapabilitiesBypassedWhenForcedOK(t *testing.T) {
	// VALIDATES: ZE_TEST_VPP_EXEC_CAPS=ok lets zetest stub tests exercise live exec commits.
	// PREVENTS: unset or non-ok values from bypassing capability refusal checks.
	prevMode := forcedVPPSystemdModeFn
	prevGOOS := vppHostGOOS
	prevPriv := checkVPPPrivilegesFn
	t.Cleanup(func() {
		forcedVPPSystemdModeFn = prevMode
		vppHostGOOS = prevGOOS
		checkVPPPrivilegesFn = prevPriv
		env.ResetCache()
	})
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipOther, nil))

	forcedVPPSystemdModeFn = func() string { return "off" }
	vppHostGOOS = "linux"
	checkVPPPrivilegesFn = func() ([]privilege.Capability, error) {
		return []privilege.Capability{{Name: "CAP_NET_ADMIN"}, {Name: "CAP_NET_RAW"}}, nil
	}

	t.Setenv("ZE_TEST_VPP_EXEC_CAPS", "")
	env.ResetCache()
	if err := checkVPPStartMethodForCommit(&VPPSettings{Enabled: true}); err == nil {
		t.Fatal("expected capability refusal when ZE_TEST_VPP_EXEC_CAPS is unset")
	}

	t.Setenv("ZE_TEST_VPP_EXEC_CAPS", "ok")
	env.ResetCache()
	if err := checkVPPStartMethodForCommit(&VPPSettings{Enabled: true}); err != nil {
		t.Fatalf("ZE_TEST_VPP_EXEC_CAPS=ok refused commit: %v", err)
	}
}
