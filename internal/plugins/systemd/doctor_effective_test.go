// Design: docs/features/ai-first.md -- effective systemd unit readiness checks.
// Detail: doctor.go -- checkServiceInstall, systemctlShowUnit, parseServiceUnitInto.

package systemd

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

const serviceQueryHelperEnv = "ZE_TEST_SERVICE_QUERY_HELPER_MODE"

type fakeServiceFileInfo struct {
	name  string
	mode  fs.FileMode
	isDir bool
}

func (f fakeServiceFileInfo) Name() string       { return f.name }
func (f fakeServiceFileInfo) Size() int64        { return 0 }
func (f fakeServiceFileInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeServiceFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeServiceFileInfo) IsDir() bool        { return f.isDir }
func (f fakeServiceFileInfo) Sys() any           { return nil }

// TestHelperServiceQueryProcess is the subprocess entry point spawned by
// buildHelperQueryCmd to simulate bounded, oversized, failing, and slow
// systemctl output.
//
// test-asserts-nothing: subprocess helper entry point;
// TestDoctorServiceQueryFailures asserts its stdout cap, stderr diagnostics,
// and timeout handling.
func TestHelperServiceQueryProcess(t *testing.T) {
	mode := os.Getenv(serviceQueryHelperEnv)
	if mode == "" {
		return
	}
	switch mode {
	case "exact-cap":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("a"), serviceQueryMaxBytes))
	case "over-cap":
		_, _ = os.Stdout.Write(bytes.Repeat([]byte("a"), serviceQueryMaxBytes+1))
	case "fail-stderr":
		_, _ = os.Stderr.WriteString("Failed to connect to system scope bus\n")
		os.Exit(1)
	case "sleep":
		time.Sleep(5 * time.Second)
	}
	os.Exit(0)
}

func buildHelperQueryCmd(mode string) func(context.Context) *exec.Cmd {
	return func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperServiceQueryProcess$")
		cmd.Env = append(os.Environ(), serviceQueryHelperEnv+"="+mode)
		return cmd
	}
}

func validEffectiveProperties(fragmentPath, dropInPaths, execStart, userName, groupName string) string {
	return strings.Join([]string{
		"LoadState=loaded",
		"FragmentPath=" + fragmentPath,
		"DropInPaths=" + dropInPaths,
		"ExecStart=" + execStart,
		"User=" + userName,
		"Group=" + groupName,
		"TimeoutStopUSec=1min 30s",
		"KillMode=mixed",
		"Restart=on-failure",
		"SuccessExitStatus=75",
		"RestartForceExitStatus=75",
		"RestartPreventExitStatus=",
	}, "\n") + "\n"
}

// VALIDATES: spec-release-package-lifecycle AC-3 -- checkServiceInstall
// discovers a vendor /usr/lib/systemd/system/ze.service unit and ordered
// drop-ins in one bounded systemctl show call, merges unit directives with
// systemd clear-on-empty semantics, respects LoadState=masked and not-found,
// preserves KernelModuleLoadCommand pre-steps, and emits a warning-only finding
// when /usr/local/bin/ze shadows /usr/bin/ze.
// PREVENTS: doctor missing vendor units when /etc/systemd/system/ze.service is
// absent, ignoring drop-in overrides, unmasking a masked service, or failing on
// /usr/local/bin/ze shadow warnings.
func TestDoctorServiceEffectiveUnitWiring(t *testing.T) {
	t.Run("vendor-unit-ordered-dropins-and-single-query", func(t *testing.T) {
		tmpDir := t.TempDir()
		preBin := filepath.Join(tmpDir, "ze-pre")
		mainBin := filepath.Join(tmpDir, "ze-main")
		reloadBin := filepath.Join(tmpDir, "ze-reload")
		for _, p := range []string{preBin, mainBin, reloadBin} {
			require.NoError(t, os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755))
		}

		dropIn1 := "/etc/systemd/system/ze.service.d/10-override.conf"
		dropIn2 := "/run/systemd/system/ze.service.d/20-final.conf"
		files := map[string]string{
			vendorUnitPath: strings.Join([]string{
				"[Unit]",
				"Description=Ze Vendor Unit",
				"[Service]",
				"User=missing-vendor-user",
				"Group=missing-vendor-group",
				"ExecStartPre=+/missing/vendor-pre kernel module load",
				"ExecStart=/bin/sh -c 'trap \"\" HUP; exec /missing/vendor-ze start'",
				"ExecReload=+/missing/vendor-reload",
				"WorkingDirectory=/etc/ze",
				"Environment=ZE_CONFIG_DIR=/etc/ze",
				"ReadWritePaths=/var/lib/old",
			}, "\n") + "\n",
			dropIn1: strings.Join([]string{
				"[Service]",
				"User=wrong-intermediate-user",
				"Group=wrong-intermediate-group",
				"ExecStartPre=",
				"ExecStartPre=+" + preBin + " kernel module load",
				"ExecStart=",
				"ExecStart=/bin/sh -c 'trap \"\" HUP; exec " + mainBin + " start'",
				"ReadWritePaths=",
				"ReadWritePaths=/var/lib/ze",
			}, "\n") + "\n",
			dropIn2: strings.Join([]string{
				"[Service]",
				"ExecReload=",
				"ExecReload=" + reloadBin + " -HUP $MAINPID",
				"WorkingDirectory=/var/lib/ze",
				"Environment=",
				"Environment=ZE_CONFIG_DIR=/var/lib/ze",
			}, "\n") + "\n",
		}

		prevRead := readServiceUnitFile
		readServiceUnitFile = func(path string) ([]byte, error) {
			content, ok := files[path]
			if !ok {
				return nil, os.ErrNotExist
			}
			return []byte(content), nil
		}
		t.Cleanup(func() { readServiceUnitFile = prevRead })

		prevUser, prevGroup := lookupServiceUser, lookupServiceGroup
		lookupServiceUser = func(name string) (*user.User, error) {
			if name == "ze-effective" {
				return &user.User{Username: name}, nil
			}
			return nil, errors.New("unexpected user " + name)
		}
		lookupServiceGroup = func(name string) (*user.Group, error) {
			if name == "ze-effective" {
				return &user.Group{Name: name}, nil
			}
			return nil, errors.New("unexpected group " + name)
		}
		t.Cleanup(func() {
			lookupServiceUser = prevUser
			lookupServiceGroup = prevGroup
		})

		queryCalls := 0
		prevShow := showServiceUnit
		showServiceUnit = func() ([]byte, error) {
			queryCalls++
			return []byte(validEffectiveProperties(
				vendorUnitPath,
				dropIn1+" "+dropIn2,
				`{ path=/bin/sh ; argv[]=/bin/sh -c trap "" HUP; exec `+mainBin+` start ; ignore_errors=no ; start_time=[n/a] }`,
				"ze-effective",
				"ze-effective",
			)), nil
		}
		t.Cleanup(func() { showServiceUnit = prevShow })

		diags := checkServiceInstall(diagnostic.DoctorCheckContext{})
		assert.Equal(t, 1, queryCalls, "effective unit check must perform one single systemctl show call")
		assert.Empty(t, diags, "expected clean effective vendor unit + drop-ins, got: %+v", diags)

		// Also verify merged parseServiceUnitInto preserves WorkingDirectory, ZE_CONFIG_DIR, and ReadWritePaths.
		var merged serviceUnitInfo
		parseServiceUnitInto(&merged, []byte(files[vendorUnitPath]))
		parseServiceUnitInto(&merged, []byte(files[dropIn1]))
		parseServiceUnitInto(&merged, []byte(files[dropIn2]))
		assert.Equal(t, []string{preBin}, merged.execStartPre)
		assert.Equal(t, mainBin, merged.execStart)
		assert.Equal(t, []string{reloadBin}, merged.execReload)
		assert.Equal(t, []string{"/var/lib/ze"}, merged.readWritePaths)
		assert.Equal(t, "/var/lib/ze", merged.workingDir)
		assert.Equal(t, "/var/lib/ze", merged.configDir)
		assert.Equal(t, "wrong-intermediate-user", merged.user)
		assert.Equal(t, "wrong-intermediate-group", merged.group)
	})

	t.Run("packaged-kernel-module-prestep-preserved", func(t *testing.T) {
		binPath := filepath.Join(t.TempDir(), "ze")
		require.NoError(t, os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755))

		pkgUnit := BuildUnitFile(UnitSpec{
			BinaryPath:               binPath,
			ConfigDir:                "/etc/ze",
			LoadKernelModulesPreStep: true,
		})

		prevRead := readServiceUnitFile
		readServiceUnitFile = func(path string) ([]byte, error) {
			if path == vendorUnitPath {
				return []byte(pkgUnit), nil
			}
			return nil, os.ErrNotExist
		}
		t.Cleanup(func() { readServiceUnitFile = prevRead })

		prevUser, prevGroup := lookupServiceUser, lookupServiceGroup
		lookupServiceUser = func(string) (*user.User, error) { return &user.User{Username: serviceUser}, nil }
		lookupServiceGroup = func(string) (*user.Group, error) { return &user.Group{Name: serviceGroup}, nil }
		t.Cleanup(func() {
			lookupServiceUser = prevUser
			lookupServiceGroup = prevGroup
		})

		prevShow := showServiceUnit
		showServiceUnit = func() ([]byte, error) {
			return []byte(validEffectiveProperties(
				vendorUnitPath,
				"",
				`{ path=/bin/sh ; argv[]=/bin/sh -c trap "" HUP; exec `+binPath+` start ; ignore_errors=no }`,
				serviceUser,
				serviceGroup,
			)), nil
		}
		t.Cleanup(func() { showServiceUnit = prevShow })

		assert.Empty(t, checkServiceInstall(diagnostic.DoctorCheckContext{}))
	})

	t.Run("dropin-broken-exec-and-stop-restart-policy", func(t *testing.T) {
		dropIn := "/etc/systemd/system/ze.service.d/override.conf"
		files := map[string]string{
			vendorUnitPath: BuildUnitFile(UnitSpec{BinaryPath: "/usr/bin/ze", ConfigDir: "/etc/ze"}),
			dropIn:         "[Service]\nExecStart=\nExecStart=/missing/dropin/ze start\nUser=\nGroup=\n",
		}
		prevRead := readServiceUnitFile
		readServiceUnitFile = func(path string) ([]byte, error) {
			content, ok := files[path]
			if !ok {
				return nil, os.ErrNotExist
			}
			return []byte(content), nil
		}
		t.Cleanup(func() { readServiceUnitFile = prevRead })

		prevStat := statServiceExecutable
		statServiceExecutable = func(path string) (os.FileInfo, error) {
			if path == execStartShell {
				return fakeServiceFileInfo{name: "sh", mode: 0o755}, nil
			}
			return nil, os.ErrNotExist
		}
		t.Cleanup(func() { statServiceExecutable = prevStat })

		prevShow := showServiceUnit
		showServiceUnit = func() ([]byte, error) {
			return []byte(strings.Join([]string{
				"LoadState=loaded",
				"FragmentPath=" + vendorUnitPath,
				"DropInPaths=" + dropIn,
				"ExecStart={ path=/missing/dropin/ze ; argv[]=/missing/dropin/ze start }",
				"User=",
				"Group=",
				"TimeoutStopUSec=30s",
				"KillMode=mixed",
				"Restart=on-failure",
				"SuccessExitStatus=75",
				"RestartForceExitStatus=",
				"RestartPreventExitStatus=",
			}, "\n") + "\n"), nil
		}
		t.Cleanup(func() { showServiceUnit = prevShow })

		diags := checkServiceInstall(diagnostic.DoctorCheckContext{})
		codes := codesOf(diags)
		assert.Equal(t, diagnostic.SeverityError, codes[codeDoctorServiceExecutable])
		assert.Equal(t, diagnostic.SeverityWarning, codes[codeDoctorServiceStop])
		assert.Equal(t, diagnostic.SeverityWarning, codes[codeDoctorServiceRestart])
		assert.NotContains(t, codes, codeDoctorServiceUser, "cleared User= in drop-in must skip user check")
		assert.NotContains(t, codes, codeDoctorServiceGroup, "cleared Group= in drop-in must skip group check")
	})

	t.Run("masked-and-not-found-are-silent", func(t *testing.T) {
		prevRead := readServiceUnitFile
		readServiceUnitFile = func(path string) ([]byte, error) {
			return nil, errors.New("unexpected unit read for " + path)
		}
		t.Cleanup(func() { readServiceUnitFile = prevRead })

		prevShow := showServiceUnit
		t.Cleanup(func() { showServiceUnit = prevShow })

		showServiceUnit = func() ([]byte, error) {
			return []byte("LoadState=masked\nFragmentPath=/dev/null\nDropInPaths=\n"), nil
		}
		assert.Empty(t, checkServiceInstall(diagnostic.DoctorCheckContext{}))

		showServiceUnit = func() ([]byte, error) {
			return []byte("LoadState=not-found\nFragmentPath=\nDropInPaths=\n"), nil
		}
		assert.Empty(t, checkServiceInstall(diagnostic.DoctorCheckContext{}))
	})

	t.Run("local-bin-shadow-emits-warning-only", func(t *testing.T) {
		files := map[string]string{
			vendorUnitPath: "[Service]\nExecStart=/bin/sh -c 'trap \"\" HUP; exec /usr/bin/ze start'\n",
		}
		prevRead := readServiceUnitFile
		readServiceUnitFile = func(path string) ([]byte, error) {
			content, ok := files[path]
			if !ok {
				return nil, os.ErrNotExist
			}
			return []byte(content), nil
		}
		t.Cleanup(func() { readServiceUnitFile = prevRead })

		prevStatExec, prevStatShadow := statServiceExecutable, statLocalShadow
		statServiceExecutable = func(path string) (os.FileInfo, error) {
			if path == packageBinPath {
				return fakeServiceFileInfo{name: "ze", mode: 0o755}, nil
			}
			return nil, os.ErrNotExist
		}
		statLocalShadow = func(path string) (os.FileInfo, error) {
			if path == localShadowBinPath {
				return fakeServiceFileInfo{name: "ze", mode: 0o755}, nil
			}
			return nil, os.ErrNotExist
		}
		t.Cleanup(func() {
			statServiceExecutable = prevStatExec
			statLocalShadow = prevStatShadow
		})

		prevShow := showServiceUnit
		showServiceUnit = func() ([]byte, error) {
			return []byte(validEffectiveProperties(
				vendorUnitPath,
				"",
				`{ path=/bin/sh ; argv[]=/bin/sh -c trap "" HUP; exec /usr/bin/ze start }`,
				"",
				"",
			)), nil
		}
		t.Cleanup(func() { showServiceUnit = prevShow })

		diags := checkServiceInstall(diagnostic.DoctorCheckContext{})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorServiceExecutable, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Equal(t, localShadowBinPath, diags[0].Path)
		assert.Equal(t, "which -a ze", diags[0].Fix)
		assert.Contains(t, diags[0].Message, localShadowBinPath)
		assert.Contains(t, diags[0].Message, packageBinPath)

		// Non-executable shadow file produces no warning.
		statLocalShadow = func(string) (os.FileInfo, error) {
			return fakeServiceFileInfo{name: "ze", mode: 0o644}, nil
		}
		assert.Empty(t, checkServiceInstall(diagnostic.DoctorCheckContext{}))
	})

	t.Run("service-query-env-seam", func(t *testing.T) {
		tmpDir := t.TempDir()
		binPath := filepath.Join(tmpDir, "ze")
		require.NoError(t, os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755))

		unitPath := filepath.Join(tmpDir, "ze.service")
		require.NoError(t, os.WriteFile(unitPath, []byte("[Service]\nExecStart="+binPath+" start\n"), 0o644))

		dropInPath := filepath.Join(tmpDir, "10-override.dropin")
		require.NoError(t, os.WriteFile(dropInPath, []byte("[Service]\nWorkingDirectory="+tmpDir+"\n"), 0o644))

		queryPath := filepath.Join(tmpDir, "service-query.txt")
		require.NoError(t, os.WriteFile(queryPath, []byte(validEffectiveProperties(
			unitPath,
			dropInPath,
			"{ path="+binPath+" ; argv[]="+binPath+" start }",
			"",
			"",
		)), 0o644))

		t.Cleanup(env.ResetCache)
		t.Setenv(doctorServiceQueryEnv, queryPath)
		env.ResetCache()

		assert.Empty(t, checkServiceInstall(diagnostic.DoctorCheckContext{}))
	})
}

// VALIDATES: spec-release-package-lifecycle AC-3 -- the single 12-property
// systemctl show query enforces a 2 s timeout and 64 KiB stdout cap (passing at
// 65536 bytes and failing at 65537 bytes) and emits registered
// doctor-service-query with an actionable Fix on non-zero exit, timeout, cap
// overflow, or missing systemctl with a unit file on disk.
// PREVENTS: runaway or stalled systemctl output blocking ze doctor or failing
// silently without doctor-service-query.
func TestDoctorServiceQueryFailures(t *testing.T) {
	assert.Equal(t, 2*time.Second, serviceQueryTimeout)
	assert.Equal(t, 64*1024, serviceQueryMaxBytes)

	cmd := systemctlCommand(context.Background())
	joined := strings.Join(cmd.Args, " ")
	for _, wantProp := range []string{
		"LoadState",
		"FragmentPath",
		"DropInPaths",
		"ExecStart",
		"User",
		"Group",
		"TimeoutStopUSec",
		"KillMode",
		"Restart",
		"SuccessExitStatus",
		"RestartForceExitStatus",
		"RestartPreventExitStatus",
		serviceName,
	} {
		assert.Contains(t, joined, wantProp)
	}

	t.Run("bounded-cap-65536-valid-vs-65537-overflow", func(t *testing.T) {
		exact, err := runBoundedCommand(5*time.Second, buildHelperQueryCmd("exact-cap"))
		require.NoError(t, err)
		assert.Len(t, exact, serviceQueryMaxBytes)

		over, err := runBoundedCommand(5*time.Second, buildHelperQueryCmd("over-cap"))
		assert.Nil(t, over)
		var capErr *serviceQueryCapError
		require.ErrorAs(t, err, &capErr)
		assert.Contains(t, capErr.Error(), "65536")

		prevCmd := systemctlCommand
		systemctlCommand = buildHelperQueryCmd("over-cap")
		t.Cleanup(func() { systemctlCommand = prevCmd })

		diags := checkServiceInstall(diagnostic.DoctorCheckContext{})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorServiceQuery, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "65536")
		assert.Contains(t, diags[0].Fix, "systemctl show")
		assert.Contains(t, diags[0].Fix, serviceName)
	})

	t.Run("nonzero-exit-captures-stderr", func(t *testing.T) {
		prevCmd := systemctlCommand
		systemctlCommand = buildHelperQueryCmd("fail-stderr")
		t.Cleanup(func() { systemctlCommand = prevCmd })

		diags := checkServiceInstall(diagnostic.DoctorCheckContext{})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorServiceQuery, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Contains(t, diags[0].Message, "Failed to connect to system scope bus")
		assert.Contains(t, diags[0].Fix, "systemctl show")
		assert.Contains(t, diags[0].Fix, serviceName)
	})

	t.Run("timeout-emits-doctor-service-query", func(t *testing.T) {
		_, err := runBoundedCommand(50*time.Millisecond, buildHelperQueryCmd("sleep"))
		require.ErrorIs(t, err, context.DeadlineExceeded)

		prevShow := showServiceUnit
		showServiceUnit = func() ([]byte, error) {
			return runBoundedCommand(50*time.Millisecond, buildHelperQueryCmd("sleep"))
		}
		t.Cleanup(func() { showServiceUnit = prevShow })

		diags := checkServiceInstall(diagnostic.DoctorCheckContext{})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorServiceQuery, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Contains(t, diags[0].Message, context.DeadlineExceeded.Error())
		assert.Contains(t, diags[0].Fix, "systemctl show")
		assert.Contains(t, diags[0].Fix, serviceName)
	})

	t.Run("missing-systemctl-absent-vs-present-unit", func(t *testing.T) {
		prevShow, prevStatUnit := showServiceUnit, statServiceUnit
		showServiceUnit = func() ([]byte, error) {
			return nil, &exec.Error{Name: "systemctl", Err: exec.ErrNotFound}
		}
		t.Cleanup(func() {
			showServiceUnit = prevShow
			statServiceUnit = prevStatUnit
		})

		statServiceUnit = func(string) (os.FileInfo, error) {
			return nil, os.ErrNotExist
		}
		assert.Empty(t, checkServiceInstall(diagnostic.DoctorCheckContext{}))

		statServiceUnit = func(path string) (os.FileInfo, error) {
			if path == vendorUnitPath {
				return fakeServiceFileInfo{name: serviceName, mode: 0o644}, nil
			}
			return nil, os.ErrNotExist
		}
		diags := checkServiceInstall(diagnostic.DoctorCheckContext{})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorServiceQuery, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Equal(t, vendorUnitPath, diags[0].Path)
		assert.Equal(t, "sudo rm "+vendorUnitPath, diags[0].Fix)
	})

	t.Run("service-query-seam-unreadable-and-over-cap", func(t *testing.T) {
		t.Cleanup(env.ResetCache)
		missingPath := filepath.Join(t.TempDir(), "does-not-exist")
		t.Setenv(doctorServiceQueryEnv, missingPath)
		env.ResetCache()

		diags := checkServiceInstall(diagnostic.DoctorCheckContext{})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorServiceQuery, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)

		overCapPath := filepath.Join(t.TempDir(), "oversize.txt")
		require.NoError(t, os.WriteFile(overCapPath, bytes.Repeat([]byte("x"), serviceQueryMaxBytes+1), 0o644))
		t.Setenv(doctorServiceQueryEnv, overCapPath)
		env.ResetCache()

		diags = checkServiceInstall(diagnostic.DoctorCheckContext{})
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorServiceQuery, diags[0].Code)
		assert.Contains(t, diags[0].Message, "65536")
	})

	t.Run("diagnostic-code-registered-for-show-diagnostic", func(t *testing.T) {
		diagnostic.RegisterBuiltinCodes()
		meta := diagnostic.Lookup(codeDoctorServiceQuery)
		require.NotNil(t, meta)
		assert.Equal(t, codeDoctorServiceQuery, meta.Code)
		assert.NotEmpty(t, meta.Title)
		assert.NotEmpty(t, meta.Description)
		assert.Contains(t, meta.Examples, "ze show diagnostic doctor-service-query")
	})
}
