// Design: docs/research/vpp-deployment-reference.md -- unit tests for VPP systemd template unit and polkit readiness checks.

package vpp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

func setupSystemdDoctorTestRoot(t *testing.T, withUnit, withRule bool, polkitVer string, polkitErr error) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("ZE_TEST_VPP_SYSTEMD", "on")
	t.Setenv("ZE_TEST_VPP_SYSTEMD_ROOT", root)
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	if withUnit {
		p := filepath.Join(root, "etc", "systemd", "system", vppUnitTemplateFile)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("[Unit]\nDescription=Ze VPP\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if withRule {
		p := filepath.Join(root, "etc", "polkit-1", "rules.d", vppPolkitRuleFile)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("polkit.addRule(function(){});\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prevPolkit := polkitVersionFn
	polkitVersionFn = func() (string, error) {
		return polkitVer, polkitErr
	}
	t.Cleanup(func() { polkitVersionFn = prevPolkit })
}

// VALIDATES: AC-30 and AC-31: VPP unit doctor check reports missing template
// unit, missing polkit rule, and polkit < 0.106 with their exact diagnostic
// codes and fixes, and passes when all three are satisfied.
// PREVENTS: silent startup failures when ze-vpp@.service or polkit rules are absent.
func TestVPPUnitDoctorChecks(t *testing.T) {
	for _, code := range []string{
		doctorVPPUnitMissingCode,
		doctorVPPUnitControlCode,
		doctorVPPOutsideUnitCode,
		doctorVPPNotOursCode,
	} {
		meta := diagnostic.Lookup(code)
		if meta == nil {
			t.Fatalf("diagnostic.Lookup(%q) = nil", code)
		}
		if meta.Title == "" || meta.Description == "" || len(meta.Examples) == 0 {
			t.Fatalf("incomplete diagnostic metadata for %s: %+v", code, meta)
		}
	}

	chk := vppUnitDoctorCheck()
	tree := enabledManagedVPPTree()

	t.Run("missing template unit reports doctor-vpp-unit-missing", func(t *testing.T) {
		setupSystemdDoctorTestRoot(t, false, false, "pkcheck version 124\n", nil)
		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1: %+v", len(diags), diags)
		}
		if diags[0].Code != doctorVPPUnitMissingCode {
			t.Fatalf("Code = %q, want %q", diags[0].Code, doctorVPPUnitMissingCode)
		}
		if diags[0].Fix != vppInstallFix {
			t.Fatalf("Fix = %q, want %q", diags[0].Fix, vppInstallFix)
		}
	})

	t.Run("missing polkit rule reports doctor-vpp-unit-control", func(t *testing.T) {
		setupSystemdDoctorTestRoot(t, true, false, "pkcheck version 124\n", nil)
		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 || diags[0].Code != doctorVPPUnitControlCode {
			t.Fatalf("got %+v, want %q", diags, doctorVPPUnitControlCode)
		}
		if diags[0].Fix != vppInstallFix {
			t.Fatalf("Fix = %q, want %q", diags[0].Fix, vppInstallFix)
		}
	})

	t.Run("polkit missing or older than 0.106 reports doctor-vpp-unit-control", func(t *testing.T) {
		setupSystemdDoctorTestRoot(t, true, true, "", errors.New("not found"))
		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 || diags[0].Code != doctorVPPUnitControlCode {
			t.Fatalf("missing polkit got %+v, want %q", diags, doctorVPPUnitControlCode)
		}

		setupSystemdDoctorTestRoot(t, true, true, "pkcheck version 0.105\n", nil)
		diags = chk.Check(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 || diags[0].Code != doctorVPPUnitControlCode {
			t.Fatalf("old polkit got %+v, want %q", diags, doctorVPPUnitControlCode)
		}
		if !strings.Contains(diags[0].Message, "0.106") {
			t.Fatalf("Message %q does not mention 0.106 requirement", diags[0].Message)
		}
	})

	t.Run("unit, rule, and modern polkit pass cleanly", func(t *testing.T) {
		for _, ver := range []string{"pkcheck version 0.106\n", "pkcheck version 124\n"} {
			setupSystemdDoctorTestRoot(t, true, true, ver, nil)
			if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
				t.Fatalf("ver=%q unexpected diagnostics: %+v", ver, diags)
			}
		}
	})
}
