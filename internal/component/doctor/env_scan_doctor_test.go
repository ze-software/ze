// Design: docs/architecture/doctor-and-health-checks.md -- boot env scan and doctor env-values reporting
// Related: checks_env_values.go -- checkEnvValues
// Related: internal/component/config/config_path_override.go -- ScanEnvironmentFindings, ReportBootEnvironmentScan

package doctor

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/config/system/yang" // registers ze-system-conf.yang
	_ "github.com/ze-software/ze/internal/component/doctor/yang"        // registers ze-doctor-cmd.yang (config false show/doctor)
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
)

// VALIDATES: AC-4, AC-7 -- boot-time env scan logs WARN lines with registered
// doctor codes and `ze doctor` env-values check reports doctor-env-unknown-key
// (with closest suggestion), doctor-env-non-overridable (for config false and
// non-presence container paths), doctor-env-key-overlap, and
// doctor-env-invalid-value, while ignoring le.* harness variables and emitting
// zero WARN/doctor findings for normal cross-layer overrides.
// PREVENTS: silent typos in ze.*/ZE_* variables, false warnings on le.*, or
// missing Fix lines on doctor rows.
func TestBootEnvScanWarnsAndDoctorReportsUnknownAndNonOverridable(t *testing.T) {
	t.Cleanup(env.ClearCLI)
	t.Cleanup(env.ResetCache)
	env.ClearCLI()

	// Offending variables covering all four finding classes plus ignored le.*.
	t.Setenv("ZE_SYSTEM_DOES_NOT_EXIST", "1")
	t.Setenv("ze.system.dns.timeot", "5")
	t.Setenv("ze.log.nonexistent", "debug")
	t.Setenv("ze.show.doctor", "true")
	t.Setenv("ze.system.dns", "5")
	t.Setenv("ZE_SYSTEM_DNS_TIMEOUT", "9")
	t.Setenv("ze.system.dns.timeout", "5")
	t.Setenv("ze.system.dns.cache-size", "not-a-number")
	t.Setenv("le.test.no.build", "true")
	env.ResetCache()

	var logBuf bytes.Buffer
	bootLog := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	config.ReportBootEnvironmentScan(bootLog, nil)

	logged := logBuf.String()
	for _, wantCode := range []string{
		diagnostic.CodeDoctorEnvUnknownKey,
		diagnostic.CodeDoctorEnvNonOverridable,
		diagnostic.CodeDoctorEnvKeyOverlap,
		diagnostic.CodeDoctorEnvInvalidValue,
	} {
		if !strings.Contains(logged, wantCode) {
			t.Errorf("boot scan log missing code %q:\n%s", wantCode, logged)
		}
	}
	if strings.Contains(logged, "le.test.no.build") {
		t.Errorf("boot scan must ignore le.* variables:\n%s", logged)
	}

	diags := checkEnvValues(diagnostic.DoctorCheckContext{})
	byCode := make(map[string][]diagnostic.Diagnostic)
	for _, d := range diags {
		byCode[d.Code] = append(byCode[d.Code], d)
		if d.Fix == "" {
			t.Errorf("doctor finding %s missing Fix: %+v", d.Code, d)
		}
		if strings.Contains(d.Message, "le.test.no.build") {
			t.Errorf("doctor finding must not flag le.* variable: %+v", d)
		}
	}

	// Unknown keys: ZE_SYSTEM_DOES_NOT_EXIST, ze.system.dns.timeot (suggesting ze.system.dns.timeout), ze.log.nonexistent.
	unknowns := byCode[diagnostic.CodeDoctorEnvUnknownKey]
	if len(unknowns) < 3 {
		t.Fatalf("expected at least 3 %s findings, got %d: %+v", diagnostic.CodeDoctorEnvUnknownKey, len(unknowns), unknowns)
	}
	var sawTypoSuggestion, sawUnknownLog bool
	for _, d := range unknowns {
		if strings.Contains(d.Message, "ze.system.dns.timeot") && strings.Contains(d.Message, "ze.system.dns.timeout") {
			sawTypoSuggestion = true
		}
		if strings.Contains(d.Message, "ze.log.nonexistent") {
			sawUnknownLog = true
		}
	}
	if !sawTypoSuggestion {
		t.Errorf("expected closest-key suggestion ze.system.dns.timeout for ze.system.dns.timeot, got %+v", unknowns)
	}
	if !sawUnknownLog {
		t.Errorf("expected unknown-key finding for ze.log.nonexistent, got %+v", unknowns)
	}

	// Non-overridable: ze.show.doctor (config false) and ze.system.dns (container without value).
	nonOverridable := byCode[diagnostic.CodeDoctorEnvNonOverridable]
	var sawReadOnly, sawContainer bool
	for _, d := range nonOverridable {
		if strings.Contains(d.Message, "ze.show.doctor") {
			sawReadOnly = true
		}
		if strings.Contains(d.Message, "ze.system.dns") {
			sawContainer = true
		}
	}
	if !sawReadOnly {
		t.Errorf("expected non-overridable finding for config false ze.show.doctor, got %+v", nonOverridable)
	}
	if !sawContainer {
		t.Errorf("expected non-overridable finding for container ze.system.dns, got %+v", nonOverridable)
	}

	// Overlap: ze.system.dns.timeout + ZE_SYSTEM_DNS_TIMEOUT.
	overlaps := byCode[diagnostic.CodeDoctorEnvKeyOverlap]
	if len(overlaps) == 0 {
		t.Fatalf("expected %s finding, got none", diagnostic.CodeDoctorEnvKeyOverlap)
	}

	// Invalid value: ze.system.dns.cache-size=not-a-number.
	invalids := byCode[diagnostic.CodeDoctorEnvInvalidValue]
	var sawInvalidCache bool
	for _, d := range invalids {
		if strings.Contains(d.Message, "ze.system.dns.cache-size") {
			sawInvalidCache = true
		}
	}
	if !sawInvalidCache {
		t.Errorf("expected invalid-value finding for ze.system.dns.cache-size, got %+v", invalids)
	}
}
