//go:build zetest

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Overview: probe.go -- the forced-answer grammar and the probe that reads it
// Related: probe_force_shipped.go -- the shipped build, which reads nothing

package kernelcap

import (
	"strings"

	"github.com/ze-software/ze/internal/core/env"
)

// The variable exists only in a zetest build, the functional-test daemon
// (internal/le/test/functional/binaries.go adds the tag). The tag is the same
// gate the test-only plugins use (cmd/ze/plugins_zetest.go), so no shipped ze
// registers or reads it.
var _ = env.MustRegister(env.EnvEntry{
	Key:         forceEnv,
	Type:        envTypeString,
	Description: "Force enrolled kernel capability probe answers: " + forceGrammar() + " (zetest builds only)",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         testOSReleaseEnv,
	Type:        envTypeString,
	Description: "Override /etc/os-release path for kernel module loader functional tests (zetest builds only)",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         testModulesRootEnv,
	Type:        envTypeString,
	Description: "Override /lib/modules root path for kernel module loader functional tests (zetest builds only)",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         testSelfStatusEnv,
	Type:        envTypeString,
	Description: "Override /proc/self/status path for kernel module loader functional tests (zetest builds only)",
	Private:     true,
})

// forceGrammar is the forced-answer grammar the variable's description shows,
// <subsystem>=<present|absent|...>[,...], built from forcedStates (probe.go).
func forceGrammar() string {
	spellings := make([]string, 0, len(forcedStates))
	for _, state := range forcedStates {
		spellings = append(spellings, state.String())
	}
	return "<subsystem>=<" + strings.Join(spellings, "|") + ">[,...]"
}

// forcedAnswersFromEnv returns the variable's forced-answer list.
func forcedAnswersFromEnv() string {
	return env.Get(forceEnv)
}

// TestOSReleasePath returns the fixture os-release override path in zetest
// builds, or "" when unset.
func TestOSReleasePath() string {
	return env.Get(testOSReleaseEnv)
}

// TestModulesRoot returns the fixture /lib/modules root override path in zetest
// builds, or "" when unset.
func TestModulesRoot() string {
	return env.Get(testModulesRootEnv)
}

// TestSelfStatusPath returns the fixture /proc/self/status override path in
// zetest builds, or "" when unset.
func TestSelfStatusPath() string {
	return env.Get(testSelfStatusEnv)
}
