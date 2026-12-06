//go:build !zetest

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier

package kernelcap

import (
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: a build without the zetest tag, which is every shipped ze, ignores
// ze.test.kernelcap.force in both its spellings and runs the real probe.
// METHOD: set the variable in the process environment the way an operator
// would, then probe a capability whose real answer is absent.
// PREVENTS: the forced answer becoming the operator override the owner refused
// (2026-08-14): a shipped daemon told "present" by its environment would start
// on a kernel that lacks the feature.
func TestShippedBuildIgnoresTheForceVariable(t *testing.T) {
	for _, spelling := range []string{forceEnv, "ze_test_kernelcap_force"} {
		t.Run(spelling, func(t *testing.T) {
			t.Setenv(spelling, "alpha=present")
			env.ResetCache()
			t.Cleanup(env.ResetCache)
			withEnrolment(t, capabilityFor("alpha", StateAbsent, nil))

			rows := ProbeAll()
			if len(rows) != 1 || rows[0].State != "absent" {
				t.Errorf("rows = %+v, want alpha absent from the real probe", rows)
			}
		})
	}
}

// VALIDATES: shipped (!zetest) builds neither register nor read the loader
// fixture override variables (ze.test.kernelcap.os-release,
// ze.test.kernelcap.modules-root, ze.test.kernelcap.self-status).
// PREVENTS: a shipped daemon honoring test fixture paths from its environment.
func TestShippedBuildIgnoresLoaderFixtureVariables(t *testing.T) {
	keys := []string{testOSReleaseEnv, testModulesRootEnv, testSelfStatusEnv}
	for _, entry := range env.AllEntries() {
		for _, key := range keys {
			if entry.Key == key {
				t.Errorf("shipped build registered zetest-only key %q", key)
			}
		}
	}

	for _, envVar := range []string{
		testOSReleaseEnv, "ZE_TEST_KERNELCAP_OS_RELEASE",
		testModulesRootEnv, "ZE_TEST_KERNELCAP_MODULES_ROOT",
		testSelfStatusEnv, "ZE_TEST_KERNELCAP_SELF_STATUS",
	} {
		t.Setenv(envVar, "/tmp/fixture")
	}
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	if got := TestOSReleasePath(); got != "" {
		t.Errorf("TestOSReleasePath() = %q in shipped build, want empty", got)
	}
	if got := TestModulesRoot(); got != "" {
		t.Errorf("TestModulesRoot() = %q in shipped build, want empty", got)
	}
	if got := TestSelfStatusPath(); got != "" {
		t.Errorf("TestSelfStatusPath() = %q in shipped build, want empty", got)
	}
}
