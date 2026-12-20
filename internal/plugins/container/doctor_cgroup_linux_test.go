//go:build linux

// Design: docs/architecture/container/runtime.md -- the doctor codes the container plugin owns

package container

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestContainerCgroupDoctorCheckIsRegistered proves init() registers
// container-cgroup in the post-config phase declaring codeCgroupUnavailable.
func TestContainerCgroupDoctorCheckIsRegistered(t *testing.T) {
	checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig)
	for _, check := range checks {
		if check.Name != "container-cgroup" {
			continue
		}
		if !slices.Contains(check.Codes, codeCgroupUnavailable) {
			t.Fatalf("container-cgroup declares codes %v, want %s", check.Codes, codeCgroupUnavailable)
		}
		return
	}
	t.Fatal("container-cgroup doctor check is not registered")
}

// TestContainerCgroupDoctorCheckReportsMissingControllers validates:
//   - no enabled container yields no finding even when the probe fails,
//   - an enabled container with a missing controller emits codeCgroupUnavailable at error severity,
//   - an enabled container with memory, pids, and cpu controllers emits no finding.
func TestContainerCgroupDoctorCheckReportsMissingControllers(t *testing.T) {
	dir := t.TempDir()
	saved := cgroupV2Probe
	cgroupV2Probe = func() error { return checkCgroupControllers(dir) }
	t.Cleanup(func() { cgroupV2Probe = saved })

	// No container configured: silent even with missing controllers file.
	if findings := checkContainerCgroup(diagnostic.DoctorCheckContext{Tree: config.NewTree()}); len(findings) != 0 {
		t.Fatalf("expected no finding with no container configured, got %v", findings)
	}

	// Enabled container with missing cpu controller: error with codeCgroupUnavailable.
	tree := config.NewTree()
	tree.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", config.NewTree())
	if err := os.WriteFile(filepath.Join(dir, "cgroup.controllers"), []byte("memory pids\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	findings := checkContainerCgroup(diagnostic.DoctorCheckContext{Tree: tree})
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %v", findings)
	}
	if findings[0].Code != codeCgroupUnavailable {
		t.Errorf("code = %q, want %q", findings[0].Code, codeCgroupUnavailable)
	}
	if findings[0].Severity != diagnostic.SeverityError {
		t.Errorf("severity = %q, want %q", findings[0].Severity, diagnostic.SeverityError)
	}
	if !strings.Contains(findings[0].Message, "cpu") {
		t.Errorf("message %q does not name missing cpu controller", findings[0].Message)
	}

	// All required controllers present: healthy.
	if err := os.WriteFile(filepath.Join(dir, "cgroup.controllers"), []byte("cpuset cpu io memory pids\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if findings := checkContainerCgroup(diagnostic.DoctorCheckContext{Tree: tree}); len(findings) != 0 {
		t.Fatalf("expected no finding with all controllers present, got %v", findings)
	}
}
