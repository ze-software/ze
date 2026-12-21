//go:build linux

// Design: docs/architecture/container/runtime.md -- host post-config doctor checks for privilege, init binary sealing, and data-directory project quotas

package container

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/projquota"
)

// TestContainerHostDoctorChecksAreRegistered proves init() registers
// container-privilege, container-seal, and container-storage-quota in the
// post-config phase declaring their orders and diagnostic codes.
func TestContainerHostDoctorChecksAreRegistered(t *testing.T) {
	type wantCheck struct {
		order int
		codes []string
	}
	want := map[string]wantCheck{
		"container-privilege":     {order: 787, codes: []string{codeNotPrivileged}},
		"container-seal":          {order: 788, codes: []string{codeSealCopiesBinary}},
		"container-storage-quota": {order: 792, codes: []string{codeStorageQuotaUnavailable, codeStorageQuotaUnknown}},
	}
	checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePostConfig)
	found := map[string]bool{}
	for _, check := range checks {
		wc, tracked := want[check.Name]
		if !tracked {
			continue
		}
		if check.Order != wc.order {
			t.Fatalf("%s order = %d, want %d", check.Name, check.Order, wc.order)
		}
		for _, wantCode := range wc.codes {
			if !slices.Contains(check.Codes, wantCode) {
				t.Fatalf("%s declares codes %v, want %s", check.Name, check.Codes, wantCode)
			}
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

// TestContainerStorageQuotaDoctorCheck proves container-storage-quota skips
// empty and disabled-only configs, maps every projquota.State accurately,
// refuses an empty data directory without probing ".", and walks missing
// children up to the nearest existing ancestor.
func TestContainerStorageQuotaDoctorCheck(t *testing.T) {
	savedDir := storageQuotaDataDir
	savedProbe := storageQuotaProbe
	t.Cleanup(func() {
		storageQuotaDataDir = savedDir
		storageQuotaProbe = savedProbe
	})

	dir := t.TempDir()
	enabled := config.NewTree()
	enabled.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", config.NewTree())

	storageQuotaDataDir = func() string { return "" }
	storageQuotaProbe = func(string) projquota.Status {
		t.Fatal("probe must not run when no container is enabled")
		return projquota.Status{}
	}

	if findings := checkContainerStorageQuota(diagnostic.DoctorCheckContext{Tree: config.NewTree()}); len(findings) != 0 {
		t.Fatalf("expected no finding with no container, got %v", findings)
	}
	disabled := config.NewTree()
	disabledInst := config.NewTree()
	disabledInst.Set(leafEnabled, boolFalse)
	disabled.GetOrCreateContainer(configRoot).AddListEntry(listInstance, "web", disabledInst)
	if findings := checkContainerStorageQuota(diagnostic.DoctorCheckContext{Tree: disabled}); len(findings) != 0 {
		t.Fatalf("expected no finding with disabled-only container, got %v", findings)
	}

	t.Run("enforced emits no finding", func(t *testing.T) {
		var probed string
		storageQuotaDataDir = func() string { return dir }
		storageQuotaProbe = func(p string) projquota.Status {
			probed = p
			return projquota.Status{State: projquota.StateEnforced}
		}
		if findings := checkContainerStorageQuota(diagnostic.DoctorCheckContext{Tree: enabled}); len(findings) != 0 {
			t.Fatalf("got findings %v, want none", findings)
		}
		if probed != dir {
			t.Errorf("probed %q, want %q", probed, dir)
		}
	})

	for _, tc := range []struct {
		name   string
		status projquota.Status
		want   string
	}{
		{
			name:   "not-enforced is error",
			status: projquota.Status{State: projquota.StateNotEnforced},
			want:   "not-enforced",
		},
		{
			name:   "no-feature is error",
			status: projquota.Status{State: projquota.StateNoFeature},
			want:   "no-feature",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			storageQuotaDataDir = func() string { return dir }
			storageQuotaProbe = func(string) projquota.Status { return tc.status }
			findings := checkContainerStorageQuota(diagnostic.DoctorCheckContext{Tree: enabled})
			if len(findings) != 1 {
				t.Fatalf("got %d findings, want 1: %v", len(findings), findings)
			}
			f := findings[0]
			if f.Code != codeStorageQuotaUnavailable {
				t.Errorf("code = %q, want %q", f.Code, codeStorageQuotaUnavailable)
			}
			if f.Severity != diagnostic.SeverityError {
				t.Errorf("severity = %q, want %q", f.Severity, diagnostic.SeverityError)
			}
			if !strings.Contains(f.Message, tc.want) {
				t.Errorf("message %q missing %q", f.Message, tc.want)
			}
			if !strings.Contains(f.Fix, "ZE_DATA_DIR") {
				t.Errorf("fix %q missing ZE_DATA_DIR", f.Fix)
			}
		})
	}

	t.Run("unknown preserves reason", func(t *testing.T) {
		const rawReason = "projquota: quotactl_fd failed: permission denied"
		storageQuotaDataDir = func() string { return dir }
		storageQuotaProbe = func(string) projquota.Status {
			return projquota.Status{State: projquota.StateUnknown, Reason: rawReason}
		}
		findings := checkContainerStorageQuota(diagnostic.DoctorCheckContext{Tree: enabled})
		if len(findings) != 1 {
			t.Fatalf("got %d findings, want 1: %v", len(findings), findings)
		}
		f := findings[0]
		if f.Code != codeStorageQuotaUnknown || f.Severity != diagnostic.SeverityWarning {
			t.Errorf("got code=%q severity=%q, want %q %q", f.Code, f.Severity, codeStorageQuotaUnknown, diagnostic.SeverityWarning)
		}
		if !strings.Contains(f.Message, rawReason) {
			t.Errorf("message %q does not preserve %q", f.Message, rawReason)
		}
		if !strings.Contains(f.Fix, "ZE_DATA_DIR") {
			t.Errorf("fix %q missing ZE_DATA_DIR", f.Fix)
		}
	})

	t.Run("unspecified is warning", func(t *testing.T) {
		storageQuotaDataDir = func() string { return dir }
		storageQuotaProbe = func(string) projquota.Status {
			return projquota.Status{State: projquota.StateUnspecified}
		}
		findings := checkContainerStorageQuota(diagnostic.DoctorCheckContext{Tree: enabled})
		if len(findings) != 1 {
			t.Fatalf("got %d findings, want 1: %v", len(findings), findings)
		}
		f := findings[0]
		if f.Code != codeStorageQuotaUnknown || f.Severity != diagnostic.SeverityWarning {
			t.Errorf("got code=%q severity=%q, want %q %q", f.Code, f.Severity, codeStorageQuotaUnknown, diagnostic.SeverityWarning)
		}
		if !strings.Contains(f.Message, "unspecified") {
			t.Errorf("message %q does not describe unspecified state", f.Message)
		}
		if !strings.Contains(f.Fix, "ZE_DATA_DIR") {
			t.Errorf("fix %q missing ZE_DATA_DIR", f.Fix)
		}
	})

	t.Run("empty dataDir warns without probing", func(t *testing.T) {
		called := false
		storageQuotaDataDir = func() string { return "" }
		storageQuotaProbe = func(string) projquota.Status {
			called = true
			return projquota.Status{State: projquota.StateEnforced}
		}
		findings := checkContainerStorageQuota(diagnostic.DoctorCheckContext{Tree: enabled})
		if called {
			t.Fatal("probe was called for an empty data directory; must never probe '.'")
		}
		if len(findings) != 1 {
			t.Fatalf("got %d findings, want 1: %v", len(findings), findings)
		}
		f := findings[0]
		if f.Code != codeStorageQuotaUnknown || f.Severity != diagnostic.SeverityWarning {
			t.Errorf("got code=%q severity=%q, want %q %q", f.Code, f.Severity, codeStorageQuotaUnknown, diagnostic.SeverityWarning)
		}
		if !strings.Contains(f.Fix, "ZE_DATA_DIR") {
			t.Errorf("fix %q missing ZE_DATA_DIR", f.Fix)
		}
	})

	t.Run("missing child walks up to existing parent", func(t *testing.T) {
		nested := filepath.Join(dir, "missing", "child")
		var probed string
		storageQuotaDataDir = func() string { return nested }
		storageQuotaProbe = func(p string) projquota.Status {
			probed = p
			return projquota.Status{State: projquota.StateEnforced}
		}
		if findings := checkContainerStorageQuota(diagnostic.DoctorCheckContext{Tree: enabled}); len(findings) != 0 {
			t.Fatalf("got findings %v, want none", findings)
		}
		if probed != dir {
			t.Errorf("probed %q, want existing ancestor %q", probed, dir)
		}
	})
}
