// Design: docs/architecture/doctor-and-health-checks.md -- appliance kernel provenance doctor check tests
// Related: kernel_audit_doctor.go -- host-kernel-audit doctor check implementation
// Related: register_doctor_codes.go -- diagnostic code metadata and check registration

package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

func kernelAuditAnswers(t *testing.T, fn func() (*host.KernelAudit, error)) {
	t.Helper()
	prev := detectKernelAudit
	detectKernelAudit = fn
	t.Cleanup(func() { detectKernelAudit = prev })
}

// VALIDATES: spec-show-system-kernel AC-10, AC-11, and AC-12 (Wiring Test row 6)
// -- `host-kernel-audit` registers in `DoctorPhasePreConfig` for the `gokrazy`
// appliance platform with both diagnostic codes (`doctor-host-kernel-manifest-malformed`
// and `doctor-host-kernel-discrepancy`), warns with actionable `Fix` commands on
// malformed manifests and running-versus-manifest discrepancies, stays silent on
// verified appliances and `host-managed` hosts, and is reached by `doctor.Answer`.
// PREVENTS: silent malformed manifests or rollback discrepancies on appliances,
// false manifest warnings on externally managed Linux hosts, or unregistered
// doctor codes.
func TestKernelAuditDoctorCheck(t *testing.T) {
	t.Run("registered in pre-config phase for gokrazy with both diagnostic codes", func(t *testing.T) {
		checks := diagnostic.DoctorChecksForPhase(diagnostic.DoctorPhasePreConfig)
		at := slices.IndexFunc(checks, func(got diagnostic.DoctorCheck) bool {
			return got.Name == "host-kernel-audit"
		})
		require.GreaterOrEqual(t, at, 0, "registry must hold host-kernel-audit in DoctorPhasePreConfig")

		check := checks[at]
		assert.Equal(t, "host-cmd", check.Component)
		assert.Equal(t, []string{host.PlatformGokrazy.String()}, check.Platforms)
		assert.Equal(t, []string{codeDoctorHostKernelManifestMalformed, codeDoctorHostKernelDiscrepancy}, check.Codes)

		assert.True(t, diagnostic.DoctorCheckSupportsPlatform(check, &host.PlatformInfo{Type: host.PlatformGokrazy}))
		for _, platform := range []host.PlatformType{
			host.PlatformUnknown, host.PlatformSystemd, host.PlatformContainer, host.PlatformPlainLinux, host.PlatformDarwin,
		} {
			assert.False(t, diagnostic.DoctorCheckSupportsPlatform(check, &host.PlatformInfo{Type: platform}),
				"host-kernel-audit must not run on non-appliance platform %s", platform)
		}
		assert.False(t, diagnostic.DoctorCheckSupportsPlatform(check, nil))

		for _, code := range []string{codeDoctorHostKernelManifestMalformed, codeDoctorHostKernelDiscrepancy} {
			meta := diagnostic.Lookup(code)
			require.NotNil(t, meta, "diagnostic code %q must be registered", code)
			assert.NotEmpty(t, meta.Title)
			assert.NotEmpty(t, meta.Description)
			assert.NotEmpty(t, meta.Examples)
		}
	})

	t.Run("malformed manifest on appliance emits doctor-host-kernel-manifest-malformed", func(t *testing.T) {
		det := buildSyntheticKernelFixture(t, syntheticKernelFixtureOpts{malformedManifest: true})
		kernelAuditAnswers(t, det.DetectKernelAudit)

		diags := checkKernelAudit()
		require.Len(t, diags, 1)
		got := diags[0]
		assert.Equal(t, codeDoctorHostKernelManifestMalformed, got.Code)
		assert.Equal(t, diagnostic.SeverityWarning, got.Severity)
		assert.Equal(t, host.KernelManifestPath, got.Path)
		assert.Equal(t, fixKernelAuditProvenance, got.Fix)
		assert.Contains(t, got.Message, "invalid kernel manifest JSON")
	})

	t.Run("discrepancy on appliance emits doctor-host-kernel-discrepancy naming mismatched fields", func(t *testing.T) {
		det := buildSyntheticKernelFixture(t, syntheticKernelFixtureOpts{
			manifestReleaseOverride: "7.3.0-ze",
			manifestBuildIDOverride: testKernelMismatchID,
		})
		kernelAuditAnswers(t, det.DetectKernelAudit)

		diags := checkKernelAudit()
		require.Len(t, diags, 1)
		got := diags[0]
		assert.Equal(t, codeDoctorHostKernelDiscrepancy, got.Code)
		assert.Equal(t, diagnostic.SeverityWarning, got.Severity)
		assert.Equal(t, host.KernelManifestPath, got.Path)
		assert.Equal(t, fixKernelAuditVerification, got.Fix)
		assert.Contains(t, got.Message, kernelFieldRelease)
		assert.Contains(t, got.Message, kernelFieldBuildID)
	})

	t.Run("verified appliance emits zero diagnostics", func(t *testing.T) {
		det := buildSyntheticKernelFixture(t, syntheticKernelFixtureOpts{})
		kernelAuditAnswers(t, det.DetectKernelAudit)

		assert.Empty(t, checkKernelAudit())
	})

	t.Run("host-managed Linux host with absent manifest emits zero diagnostics", func(t *testing.T) {
		det := buildSyntheticKernelFixture(t, syntheticKernelFixtureOpts{
			omitManifest: true,
			platform:     host.PlatformPlainLinux,
		})
		kernelAuditAnswers(t, det.DetectKernelAudit)

		assert.Empty(t, checkKernelAudit())
	})

	t.Run("unsupported non-Linux host emits zero diagnostics", func(t *testing.T) {
		kernelAuditAnswers(t, func() (*host.KernelAudit, error) {
			return nil, host.ErrUnsupported
		})

		assert.Empty(t, checkKernelAudit())
	})

	t.Run("unexpected inspection error emits warning with show system kernel fix", func(t *testing.T) {
		kernelAuditAnswers(t, func() (*host.KernelAudit, error) {
			return nil, errors.New("read /proc/sys/kernel/osrelease: permission denied")
		})

		diags := checkKernelAudit()
		require.Len(t, diags, 1)
		assert.Equal(t, codeDoctorHostKernelDiscrepancy, diags[0].Code)
		assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
		assert.Equal(t, fixKernelAuditShow, diags[0].Fix)
		assert.Contains(t, diags[0].Message, "permission denied")
	})

	t.Run("doctor runner invokes host-kernel-audit on gokrazy and skips plain-linux", func(t *testing.T) {
		det := buildSyntheticKernelFixture(t, syntheticKernelFixtureOpts{
			manifestBuildIDOverride: testKernelMismatchID,
		})
		kernelAuditAnswers(t, det.DetectKernelAudit)
		t.Cleanup(func() {
			if err := env.Set(doctorPlatformEnv, ""); err != nil {
				t.Errorf("clear %s: %v", doctorPlatformEnv, err)
			}
		})

		cfgPath := filepath.Join(t.TempDir(), "ze.conf")
		require.NoError(t, os.WriteFile(cfgPath, []byte("# empty config\n"), 0o600))

		require.NoError(t, env.Set(doctorPlatformEnv, "gokrazy"))
		applianceCodes := doctorCodesForConfig(t, cfgPath)
		assert.Contains(t, applianceCodes, codeDoctorHostKernelDiscrepancy)

		require.NoError(t, env.Set(doctorPlatformEnv, "plain-linux"))
		hostCodes := doctorCodesForConfig(t, cfgPath)
		assert.NotContains(t, hostCodes, codeDoctorHostKernelDiscrepancy)
		assert.NotContains(t, hostCodes, codeDoctorHostKernelManifestMalformed)
	})
}
