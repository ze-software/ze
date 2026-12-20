//go:build linux

// Design: docs/architecture/container/runtime.md -- host post-config doctor checks for privilege and init binary sealing

package container

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestContainerHostDoctorChecksAreRegistered proves init() registers
// container-privilege and container-seal in the post-config phase declaring
// their diagnostic codes.
func TestContainerHostDoctorChecksAreRegistered(t *testing.T) {
	want := map[string]string{
		"container-privilege": codeNotPrivileged,
		"container-seal":      codeSealCopiesBinary,
	}
	checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig)
	found := map[string]bool{}
	for _, check := range checks {
		wantCode, tracked := want[check.Name]
		if !tracked {
			continue
		}
		if !slices.Contains(check.Codes, wantCode) {
			t.Fatalf("%s declares codes %v, want %s", check.Name, check.Codes, wantCode)
		}
		if !slices.Contains(check.Platforms, diagnostic.DoctorPlatformAny) {
			t.Fatalf("%s declares platforms %v, want %s", check.Name, check.Platforms, diagnostic.DoctorPlatformAny)
		}
		found[check.Name] = true
	}
	for name := range want {
		if !found[name] {
			t.Errorf("post-config doctor check %s is not registered", name)
		}
	}
}

// TestContainerPrivilegeDoctorCheck validates:
//   - no container or disabled-only container produces no finding even as non-root,
//   - enabled container as non-root produces error codeNotPrivileged naming the judged user and fix,
//   - enabled container as root produces no finding.
func TestContainerPrivilegeDoctorCheck(t *testing.T) {
	savedEuid := currentEuid
	savedUser := currentUsername
	t.Cleanup(func() {
		currentEuid = savedEuid
		currentUsername = savedUser
	})

	currentEuid = func() int { return 1001 }
	currentUsername = func(_ int) string { return "operator" }

	empty := config.NewTree()
	if findings := checkContainerPrivilegeDoctor(diagnostic.DoctorCheckContext{Tree: empty}); len(findings) != 0 {
		t.Fatalf("expected no finding with no container, got %v", findings)
	}

	disabled := config.NewTree()
	disabledInst := config.NewTree()
	disabledInst.Set(leafEnabled, boolFalse)
	disabled.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", disabledInst)
	if findings := checkContainerPrivilegeDoctor(diagnostic.DoctorCheckContext{Tree: disabled}); len(findings) != 0 {
		t.Fatalf("expected no finding with disabled-only container, got %v", findings)
	}

	enabled := config.NewTree()
	enabled.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", config.NewTree())
	findings := checkContainerPrivilegeDoctor(diagnostic.DoctorCheckContext{Tree: enabled})
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %v", findings)
	}
	if findings[0].Code != codeNotPrivileged {
		t.Errorf("code = %q, want %q", findings[0].Code, codeNotPrivileged)
	}
	if findings[0].Severity != diagnostic.SeverityError {
		t.Errorf("severity = %q, want %q", findings[0].Severity, diagnostic.SeverityError)
	}
	if !strings.Contains(findings[0].Message, "operator") {
		t.Errorf("message %q does not name judged user operator", findings[0].Message)
	}
	if findings[0].Fix == "" {
		t.Error("finding has no fix")
	}

	currentEuid = func() int { return 0 }
	if findings := checkContainerPrivilegeDoctor(diagnostic.DoctorCheckContext{Tree: enabled}); len(findings) != 0 {
		t.Fatalf("expected no finding as root, got %v", findings)
	}
}

// TestContainerSealDoctorCheck validates:
//   - no container produces no finding even when the seal probe fails,
//   - non-root produces no redundant seal warning (container-privilege owns it),
//   - root with an enabled container and failing seal probe emits warning codeSealCopiesBinary,
//   - root with an enabled container and succeeding seal probe emits no finding.
func TestContainerSealDoctorCheck(t *testing.T) {
	savedEuid := currentEuid
	savedProbe := initSealProbe
	t.Cleanup(func() {
		currentEuid = savedEuid
		initSealProbe = savedProbe
	})

	initSealProbe = func() error { return errors.New("fsopen overlay: operation not permitted") }

	empty := config.NewTree()
	currentEuid = func() int { return 0 }
	if findings := checkContainerSeal(diagnostic.DoctorCheckContext{Tree: empty}); len(findings) != 0 {
		t.Fatalf("expected no finding with no container, got %v", findings)
	}

	enabled := config.NewTree()
	enabled.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", config.NewTree())

	currentEuid = func() int { return 1001 }
	if findings := checkContainerSeal(diagnostic.DoctorCheckContext{Tree: enabled}); len(findings) != 0 {
		t.Fatalf("expected no seal warning as non-root, got %v", findings)
	}

	currentEuid = func() int { return 0 }
	findings := checkContainerSeal(diagnostic.DoctorCheckContext{Tree: enabled})
	if len(findings) != 1 {
		t.Fatalf("expected 1 finding, got %v", findings)
	}
	if findings[0].Code != codeSealCopiesBinary {
		t.Errorf("code = %q, want %q", findings[0].Code, codeSealCopiesBinary)
	}
	if findings[0].Severity != diagnostic.SeverityWarning {
		t.Errorf("severity = %q, want %q", findings[0].Severity, diagnostic.SeverityWarning)
	}
	if !strings.Contains(findings[0].Message, "fsopen overlay") {
		t.Errorf("message %q does not include probe cause", findings[0].Message)
	}
	if findings[0].Fix == "" {
		t.Error("finding has no fix")
	}

	initSealProbe = func() error { return nil }
	if findings := checkContainerSeal(diagnostic.DoctorCheckContext{Tree: enabled}); len(findings) != 0 {
		t.Fatalf("expected no finding when overlay sealing works, got %v", findings)
	}
}
