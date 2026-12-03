// Design: docs/architecture/config/system-update.md -- package-managed backend selection and refusal tests
// Related: backend_package.go, backend.go

package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
)

func withRunningBinary(t *testing.T, binaryPath string) {
	t.Helper()
	prev := resolveRunningBinary
	resolveRunningBinary = func() (string, error) {
		return binaryPath, nil
	}
	t.Cleanup(func() { resolveRunningBinary = prev })
}

func stageVersionedBinary(t *testing.T, prefix, release string) string {
	t.Helper()
	verDir := installlayout.VersionDir(prefix, release)
	require.NoError(t, os.MkdirAll(verDir, 0o755))
	binPath := filepath.Join(verDir, installlayout.BinaryName)
	require.NoError(t, os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755))
	return binPath
}

func writeInstallMethodMarker(t *testing.T, prefix, content string) string {
	t.Helper()
	markerPath := installlayout.InstallMethodPath(prefix)
	require.NoError(t, os.MkdirAll(filepath.Dir(markerPath), 0o755))
	require.NoError(t, os.WriteFile(markerPath, []byte(content), 0o644))
	return markerPath
}

// VALIDATES: spec-release-build AC-21 and AC-23 -- NewBackend selects the
// package-managed backend whenever <prefix>/share/ze/install-method holds deb,
// rpm, or homebrew, refuses every update operation with an opererr.Error naming
// the install method and upgrade path (and a populated FirmwareResult that never
// falls back to gokrazy wording), keeps StatusText and Message non-empty,
// selects ze-self-update when no marker exists, and keeps gokrazy-ab on gokrazy.
// PREVENTS: packaged or Homebrew installs attempting self-update or reporting
// "not configured" / "updates managed by gokrazy" when update-check url is unset.
func TestNewBackendSelectsPackageManaged(t *testing.T) {
	cases := []struct {
		name         string
		platform     host.PlatformType
		prefixRel    string
		marker       string
		wantMethod   string
		wantWhyParts []string
		wantFix      string
	}{
		{
			name:         "deb",
			platform:     host.PlatformSystemd,
			prefixRel:    "usr",
			marker:       "deb\n",
			wantMethod:   installlayout.InstallMethodDeb,
			wantWhyParts: []string{"release page", releasePageURL},
			wantFix:      fixUpgradeDeb,
		},
		{
			name:         "rpm",
			platform:     host.PlatformPlainLinux,
			prefixRel:    "usr",
			marker:       "rpm\n",
			wantMethod:   installlayout.InstallMethodRPM,
			wantWhyParts: []string{"release page", releasePageURL},
			wantFix:      fixUpgradeRPM,
		},
		{
			name:         "homebrew",
			platform:     host.PlatformDarwin,
			prefixRel:    filepath.Join("opt", "homebrew", "Cellar", "ze", "26.11.28"),
			marker:       "homebrew\n",
			wantMethod:   installlayout.InstallMethodHomebrew,
			wantWhyParts: []string{"Homebrew"},
			wantFix:      fixUpgradeHomebrew,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prefix := filepath.Join(t.TempDir(), tc.prefixRel)
			binPath := stageVersionedBinary(t, prefix, "26.11.28")
			writeInstallMethodMarker(t, prefix, tc.marker)
			withRunningBinary(t, binPath)

			backend, err := NewBackend(tc.platform, UpdateCheckConfig{}, BackendOptions{})
			require.NoError(t, err)
			require.Equal(t, BackendPackageManaged, backend.Name())

			st := backend.Status()
			assert.Equal(t, BackendPackageManaged, st.Backend)
			assert.NotEmpty(t, st.StatusText)
			assert.Contains(t, st.StatusText, tc.wantMethod)
			assert.NotEmpty(t, st.Message)
			assert.Contains(t, st.Message, tc.wantMethod)
			assert.Contains(t, st.Message, tc.wantFix)

			checkSt, checkErr := backend.Check(context.Background())
			assert.Equal(t, BackendPackageManaged, checkSt.Backend)
			assertPackageManagedOperErr(t, checkErr, tc.wantMethod, tc.wantWhyParts, tc.wantFix)

			mutating := []struct {
				op string
				fn func() (FirmwareResult, error)
			}{
				{op: "download", fn: func() (FirmwareResult, error) { return backend.Download(context.Background()) }},
				{op: "apply", fn: func() (FirmwareResult, error) { return backend.Apply(context.Background()) }},
				{op: "restart", fn: backend.Restart},
				{op: "rollback", fn: backend.Rollback},
			}
			for _, m := range mutating {
				res, opErr := m.fn()
				assert.Equal(t, BackendPackageManaged, res.Backend, m.op)
				assert.Equal(t, statusUnsupported, res.Status, m.op)
				assert.NotEmpty(t, res.Message, m.op)
				assert.NotContains(t, res.Message, "gokrazy", m.op)
				assertPackageManagedOperErr(t, opErr, tc.wantMethod, tc.wantWhyParts, tc.wantFix)
			}

			backend.Start(context.Background())
			backend.Stop()
			assert.Nil(t, backend.History())
		})
	}

	t.Run("absent-marker-selects-self-update", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr", "local")
		binPath := stageVersionedBinary(t, prefix, "26.11.28")
		withRunningBinary(t, binPath)

		backend, err := NewBackend(host.PlatformSystemd, UpdateCheckConfig{}, BackendOptions{})
		require.NoError(t, err)
		assert.Equal(t, BackendZeSelfUpdate, backend.Name())
	})

	t.Run("gokrazy-ignores-marker", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.11.28")
		writeInstallMethodMarker(t, prefix, "deb\n")
		withRunningBinary(t, binPath)

		backend, err := NewBackend(host.PlatformGokrazy, UpdateCheckConfig{}, BackendOptions{})
		require.NoError(t, err)
		assert.Equal(t, BackendGokrazyAB, backend.Name())
	})
}

// VALIDATES: spec-release-build AC-22 -- an unknown install-method value or an
// unreadable marker file selects package-managed fail-closed and refuses every
// update operation with an opererr.Error naming the marker file path and its
// unexpected value or read error, plus a repair fix.
// PREVENTS: a corrupt or unreadable install-method marker falling back to
// self-update on a package-managed host.
func TestPackageManagedRefusesUnknownMethod(t *testing.T) {
	t.Run("unknown-value", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.11.28")
		markerPath := writeInstallMethodMarker(t, prefix, "snap\n")
		withRunningBinary(t, binPath)

		backend, err := NewBackend(host.PlatformPlainLinux, UpdateCheckConfig{}, BackendOptions{})
		require.NoError(t, err)
		require.Equal(t, BackendPackageManaged, backend.Name())

		st := backend.Status()
		assert.NotEmpty(t, st.StatusText)
		assert.NotEmpty(t, st.Message)
		assert.Contains(t, st.Message, markerPath)
		assert.Contains(t, st.Message, "snap")

		_, checkErr := backend.Check(context.Background())
		opErr, ok := errors.AsType[*opererr.Error](checkErr)
		require.True(t, ok, "expected *opererr.Error, got %T: %v", checkErr, checkErr)
		assert.Contains(t, opErr.Problem(), markerPath)
		assert.Contains(t, opErr.Problem(), "snap")
		assert.Contains(t, opErr.Fix(), markerPath)

		res, applyErr := backend.Apply(context.Background())
		assert.Equal(t, BackendPackageManaged, res.Backend)
		assert.Equal(t, statusUnsupported, res.Status)
		assert.NotContains(t, res.Message, "gokrazy")
		applyOpErr, ok := errors.AsType[*opererr.Error](applyErr)
		require.True(t, ok, "expected *opererr.Error, got %T: %v", applyErr, applyErr)
		assert.Contains(t, applyOpErr.Problem(), markerPath)
	})

	t.Run("unreadable-marker", func(t *testing.T) {
		prefix := filepath.Join(t.TempDir(), "usr")
		binPath := stageVersionedBinary(t, prefix, "26.11.28")
		// Placing a directory at the marker path guarantees os.ReadFile fails
		// with EISDIR even when tests run as root.
		markerPath := installlayout.InstallMethodPath(prefix)
		require.NoError(t, os.MkdirAll(markerPath, 0o755))
		withRunningBinary(t, binPath)

		backend, err := NewBackend(host.PlatformSystemd, UpdateCheckConfig{}, BackendOptions{})
		require.NoError(t, err)
		require.Equal(t, BackendPackageManaged, backend.Name())

		_, checkErr := backend.Check(context.Background())
		opErr, ok := errors.AsType[*opererr.Error](checkErr)
		require.True(t, ok, "expected *opererr.Error, got %T: %v", checkErr, checkErr)
		assert.Contains(t, opErr.Problem(), markerPath)
		assert.NotNil(t, opErr.Unwrap())
		assert.Contains(t, opErr.Error(), markerPath)
		assert.Contains(t, opErr.Fix(), markerPath)

		res, dlErr := backend.Download(context.Background())
		assert.Equal(t, BackendPackageManaged, res.Backend)
		assert.Equal(t, statusUnsupported, res.Status)
		_, ok = errors.AsType[*opererr.Error](dlErr)
		assert.True(t, ok, "expected *opererr.Error, got %T: %v", dlErr, dlErr)
	})

	t.Run("binary-resolution-error-fails-closed", func(t *testing.T) {
		prev := resolveRunningBinary
		resolveRunningBinary = func() (string, error) {
			return "", errors.New("procfs unavailable")
		}
		t.Cleanup(func() { resolveRunningBinary = prev })

		backend, err := NewBackend(host.PlatformPlainLinux, UpdateCheckConfig{}, BackendOptions{})
		require.NoError(t, err)
		require.Equal(t, BackendPackageManaged, backend.Name())

		_, applyErr := backend.Apply(context.Background())
		opErr, ok := errors.AsType[*opererr.Error](applyErr)
		require.True(t, ok, "expected *opererr.Error, got %T: %v", applyErr, applyErr)
		assert.Contains(t, opErr.Error(), "procfs unavailable")
	})
}

func assertPackageManagedOperErr(t *testing.T, err error, method string, whyParts []string, wantFix string) {
	t.Helper()
	require.Error(t, err)
	assert.False(t, errors.Is(err, ErrFirmwareUnsupported), "package-managed refusal must stay an opererr.Error rather than falling through ErrFirmwareUnsupported")
	opErr, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "expected *opererr.Error, got %T: %v", err, err)
	assert.Contains(t, opErr.Problem(), method)
	for _, part := range whyParts {
		assert.Contains(t, opErr.Why(), part)
	}
	assert.Equal(t, wantFix, opErr.Fix())
}
