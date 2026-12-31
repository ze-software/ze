// Design: docs/research/vpp-deployment-reference.md -- unit tests for VPP systemd template unit and polkit readiness checks.

package vpp

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/systemdunit"
)

func setupSystemdDoctorTestRoot(t *testing.T, withUnit, withRule bool, polkitVer string, polkitErr error) {
	t.Helper()
	root := t.TempDir()
	prevMode := forcedVPPSystemdModeFn
	prevRoot := forcedVPPSystemdRootFn
	forcedVPPSystemdModeFn = func() string { return "on" }
	forcedVPPSystemdRootFn = func() string { return root }
	t.Cleanup(func() {
		forcedVPPSystemdModeFn = prevMode
		forcedVPPSystemdRootFn = prevRoot
	})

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

	t.Run("unreadable polkit rules directory falls back to systemctl probe", func(t *testing.T) {
		setupSystemdDoctorTestRoot(t, true, false, "pkcheck version 124\n", nil)
		prevStat := unitSetupStatFn
		prevProbe := polkitUnitControlProbeFn
		t.Cleanup(func() {
			unitSetupStatFn = prevStat
			polkitUnitControlProbeFn = prevProbe
		})

		unitSetupStatFn = func(path string) (os.FileInfo, error) {
			if strings.HasSuffix(path, filepath.Join("etc", "polkit-1", "rules.d", vppPolkitRuleFile)) {
				return nil, &os.PathError{Op: "stat", Path: path, Err: fs.ErrPermission}
			}
			return nil, os.ErrNotExist
		}

		polkitUnitControlProbeFn = func() error { return nil }
		if diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree}); len(diags) != 0 {
			t.Fatalf("authorized polkit probe returned unexpected diagnostics: %+v", diags)
		}

		polkitUnitControlProbeFn = func() error { return errors.New("Interactive authentication required") }
		diags := chk.Check(diagnostic.DoctorCheckContext{Tree: tree})
		if len(diags) != 1 || diags[0].Code != doctorVPPUnitControlCode {
			t.Fatalf("denied polkit probe got %+v, want %q", diags, doctorVPPUnitControlCode)
		}
		if diags[0].Fix != vppInstallFix {
			t.Fatalf("Fix = %q, want %q", diags[0].Fix, vppInstallFix)
		}
	})
}

// VALIDATES: AC-1 -- start method follows host platform and systemd presence,
// and commit refuses an enabled VPP on systemd when the unit is absent.
// PREVENTS: silent fallback to unmanaged VPP or running child exec on systemd hosts.
func TestStartMethodFollowsTheHost(t *testing.T) {
	prevMode := forcedVPPSystemdModeFn
	prevRoot := forcedVPPSystemdRootFn
	prevGOOS := vppHostGOOS
	prevDetect := detectVPPPlatformFn
	prevStat := vppStatFn
	prevLookPath := systemdLookPathFn
	prevPolkit := polkitVersionFn
	t.Cleanup(func() {
		forcedVPPSystemdModeFn = prevMode
		forcedVPPSystemdRootFn = prevRoot
		vppHostGOOS = prevGOOS
		detectVPPPlatformFn = prevDetect
		vppStatFn = prevStat
		systemdLookPathFn = prevLookPath
		polkitVersionFn = prevPolkit
	})

	forcedVPPSystemdModeFn = func() string { return "" }
	vppHostGOOS = "linux"

	systemdHostRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(systemdHostRoot, "run", "systemd", "system"), 0o750); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name        string
		platform    host.PlatformType
		hasRunDir   bool
		hasSystemcl bool
		wantSystemd bool
	}{
		{
			name:        "linux host with systemd selects systemd",
			platform:    host.PlatformSystemd,
			hasRunDir:   true,
			hasSystemcl: true,
			wantSystemd: true,
		},
		{
			name:        "appliance selects exec",
			platform:    host.PlatformGokrazy,
			hasRunDir:   true,
			hasSystemcl: true,
			wantSystemd: false,
		},
		{
			name:        "container selects exec",
			platform:    host.PlatformContainer,
			hasRunDir:   true,
			hasSystemcl: true,
			wantSystemd: false,
		},
		{
			name:        "host without /run/systemd/system selects exec",
			platform:    host.PlatformPlainLinux,
			hasRunDir:   false,
			hasSystemcl: true,
			wantSystemd: false,
		},
		{
			name:        "host without systemctl selects exec",
			platform:    host.PlatformPlainLinux,
			hasRunDir:   true,
			hasSystemcl: false,
			wantSystemd: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			forcedVPPSystemdRootFn = func() string { return systemdHostRoot }
			detectVPPPlatformFn = func() (*host.PlatformInfo, error) {
				return &host.PlatformInfo{Type: tc.platform}, nil
			}
			vppStatFn = func(string) (os.FileInfo, error) {
				if !tc.hasRunDir {
					return nil, os.ErrNotExist
				}
				return os.Stat(systemdHostRoot)
			}
			systemdLookPathFn = func(bin string) (string, error) {
				if !tc.hasSystemcl {
					return "", errors.New("not found")
				}
				return "/usr/bin/" + bin, nil
			}

			if got := vppUsesSystemdUnit(); got != tc.wantSystemd {
				t.Fatalf("vppUsesSystemdUnit() = %v, want %v", got, tc.wantSystemd)
			}
		})
	}

	t.Run("systemd host without unit refuses commit naming unit and sudo ze install systemd", func(t *testing.T) {
		emptyRoot := t.TempDir()
		forcedVPPSystemdRootFn = func() string { return emptyRoot }
		detectVPPPlatformFn = func() (*host.PlatformInfo, error) {
			return &host.PlatformInfo{Type: host.PlatformSystemd}, nil
		}
		vppStatFn = func(string) (os.FileInfo, error) { return os.Stat(emptyRoot) }
		systemdLookPathFn = func(bin string) (string, error) { return "/usr/bin/" + bin, nil }

		err := checkVPPStartMethodForCommit(&VPPSettings{Enabled: true})
		if err == nil {
			t.Fatal("expected refusal on systemd host without ze-vpp@.service")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("error = %T (%v), want *opererr.Error", err, err)
		}
		if !strings.Contains(opErr.Problem(), vppUnitTemplateFile) {
			t.Errorf("Problem() = %q, want %q", opErr.Problem(), vppUnitTemplateFile)
		}
		if opErr.Fix() != vppInstallFix {
			t.Errorf("Fix() = %q, want %q", opErr.Fix(), vppInstallFix)
		}
	})
}

// VALIDATES: AC-1 -- exec mode requires CAP_NET_ADMIN and CAP_NET_RAW, names
// privilege.CapabilityRemedy plus --cap-add on refusal, and ignores missing
// CAP_IPC_LOCK alone.
// PREVENTS: starting direct child VPP without network privileges or refusing
// deployments without CAP_IPC_LOCK.
func TestStartMethodRefusedWithoutCapability(t *testing.T) {
	prevMode := forcedVPPSystemdModeFn
	prevGOOS := vppHostGOOS
	prevPriv := checkVPPPrivilegesFn
	t.Cleanup(func() {
		forcedVPPSystemdModeFn = prevMode
		vppHostGOOS = prevGOOS
		checkVPPPrivilegesFn = prevPriv
	})
	t.Cleanup(privilege.SetServiceMembershipForTest(privilege.MembershipOther, nil))

	forcedVPPSystemdModeFn = func() string { return "off" }
	vppHostGOOS = "linux"

	refusedCases := []struct {
		name    string
		missing []privilege.Capability
		names   []string
	}{
		{
			name:    "missing CAP_NET_ADMIN",
			missing: []privilege.Capability{{Name: "CAP_NET_ADMIN"}},
			names:   []string{"CAP_NET_ADMIN"},
		},
		{
			name:    "missing CAP_NET_RAW",
			missing: []privilege.Capability{{Name: "CAP_NET_RAW"}},
			names:   []string{"CAP_NET_RAW"},
		},
		{
			name:    "missing CAP_NET_ADMIN and CAP_NET_RAW",
			missing: []privilege.Capability{{Name: "CAP_NET_ADMIN"}, {Name: "CAP_NET_RAW"}},
			names:   []string{"CAP_NET_ADMIN", "CAP_NET_RAW"},
		},
	}

	for _, tc := range refusedCases {
		t.Run(tc.name, func(t *testing.T) {
			checkVPPPrivilegesFn = func() ([]privilege.Capability, error) {
				return tc.missing, nil
			}
			err := checkVPPStartMethodForCommit(&VPPSettings{Enabled: true})
			if err == nil {
				t.Fatal("expected capability refusal")
			}
			opErr, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("error = %T (%v), want *opererr.Error", err, err)
			}
			for _, capName := range tc.names {
				if !strings.Contains(opErr.Problem(), capName) {
					t.Errorf("Problem() = %q, want %q", opErr.Problem(), capName)
				}
			}
			wantRemedy := privilege.CapabilityRemedy(tc.names...)
			if !strings.Contains(opErr.Fix(), wantRemedy) {
				t.Errorf("Fix() = %q, want capability remedy %q", opErr.Fix(), wantRemedy)
			}
			if !strings.Contains(opErr.Fix(), "--cap-add") {
				t.Errorf("Fix() = %q, want --cap-add container hint", opErr.Fix())
			}
		})
	}

	t.Run("missing only CAP_IPC_LOCK is accepted", func(t *testing.T) {
		checkVPPPrivilegesFn = func() ([]privilege.Capability, error) {
			return []privilege.Capability{{Name: "CAP_IPC_LOCK"}}, nil
		}
		if err := checkVPPStartMethodForCommit(&VPPSettings{Enabled: true}); err != nil {
			t.Fatalf("unexpected refusal when only CAP_IPC_LOCK is missing: %v", err)
		}
	})

	t.Run("all capabilities present is accepted", func(t *testing.T) {
		checkVPPPrivilegesFn = func() ([]privilege.Capability, error) {
			return nil, nil
		}
		if err := checkVPPStartMethodForCommit(&VPPSettings{Enabled: true}); err != nil {
			t.Fatalf("unexpected refusal when all capabilities are present: %v", err)
		}
	})
}

// VALIDATES: AC-24: commit verification on a systemd host refuses enabling VPP
// when ze-vpp@<release>.service runs as another user (so pidfd kill would be
// refused) or when signal-0 on the running VPP peer returns EPERM.
// PREVENTS: committing VPP on a host where Ze lacks kill permission over its unit.
func TestSystemdCommitVerifyRefusesUnpermittedSignal(t *testing.T) {
	setupSystemdDoctorTestRoot(t, true, true, "pkcheck version 124\n", nil)

	prevHostGOOS := vppHostGOOS
	prevForcedUnit := forcedVPPUnitNameFn
	prevShow := showVPPUnitPropsFn
	prevEuid := vppEuidFn
	prevUser := vppCurrentUserFn
	t.Cleanup(func() {
		vppHostGOOS = prevHostGOOS
		forcedVPPUnitNameFn = prevForcedUnit
		showVPPUnitPropsFn = prevShow
		vppEuidFn = prevEuid
		vppCurrentUserFn = prevUser
	})

	vppHostGOOS = "linux"
	forcedVPPUnitNameFn = func() string { return "ze-vpp@26.50.32.service" }
	vppEuidFn = func() int { return 1000 }
	vppCurrentUserFn = func() (string, error) { return "ze", nil }

	t.Run("unit User mismatch refuses commit", func(t *testing.T) {
		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			return systemdunit.ParseProperties([]byte("LoadState=loaded\nUser=root\n")), nil
		}
		err := checkVPPStartMethodForCommit(&VPPSettings{Enabled: true})
		if err == nil {
			t.Fatal("expected refusal when unit User=root != ze")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("err = %T (%v), want *opererr.Error", err, err)
		}
		if !strings.Contains(opErr.Problem(), "User=root") || opErr.Fix() != vppInstallFix {
			t.Fatalf("unexpected opererr: problem=%q fix=%q", opErr.Problem(), opErr.Fix())
		}
	})

	t.Run("matching unit User passes", func(t *testing.T) {
		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			return systemdunit.ParseProperties([]byte("LoadState=loaded\nUser=ze\n")), nil
		}
		if err := checkVPPStartMethodForCommit(&VPPSettings{Enabled: true}); err != nil {
			t.Fatalf("unexpected refusal when unit User=ze: %v", err)
		}
	})

	t.Run("running peer signal-0 EPERM refuses commit", func(t *testing.T) {
		showVPPUnitPropsFn = func(context.Context, string, ...string) (systemdunit.Properties, error) {
			return systemdunit.ParseProperties([]byte("LoadState=loaded\nUser=ze\n")), nil
		}
		desc := &signalTestDescriptor{identity: processIdentity{device: 1, inode: 9501}, probeErr: syscall.EPERM}
		w, err := newProcessWitness(desc)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = w.release() })
		c := NewConnector("unused")
		c.mu.Lock()
		c.conn, c.connected, c.generation = &identityWitnessedConnection{peer: w}, true, 1
		c.mu.Unlock()
		setActiveConnector(c)
		t.Cleanup(func() { setActiveConnector(nil) })

		err = checkVPPStartMethodForCommit(&VPPSettings{Enabled: true})
		if err == nil {
			t.Fatal("expected refusal when live peer signal-0 fails with EPERM")
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("err = %T (%v), want *opererr.Error", err, err)
		}
		if opErr.Fix() != vppInstallFix {
			t.Fatalf("Fix() = %q, want %q", opErr.Fix(), vppInstallFix)
		}
	})
}
