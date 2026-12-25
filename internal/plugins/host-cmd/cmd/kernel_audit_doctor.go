// Design: docs/architecture/doctor-and-health-checks.md -- appliance kernel provenance and discrepancy check
// Related: register_doctor_codes.go -- doctor code metadata and check registration
// Related: show_system_kernel.go -- operational command inspecting kernel audit details

package cmd

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	fixKernelAuditShow         = cmdShowSystemKernel
	fixKernelAuditProvenance   = cmdShowSystemKernel + " | " + kernelFieldProvenance
	fixKernelAuditVerification = cmdShowSystemKernel + " | " + kernelFieldVerification
)

// detectKernelAudit is the seam doctor tests replace. The check is registered
// here rather than in internal/component/host because internal/core/diagnostic
// imports internal/component/host for PlatformType, so registering in host
// would form an import cycle.
var detectKernelAudit = func() (*host.KernelAudit, error) {
	return host.DefaultKernelAuditDetector().DetectKernelAudit()
}

// kernelAuditDoctorCheck registers the appliance kernel provenance and
// running-versus-installed discrepancy check in the pre-config phase so it
// runs in both local `ze doctor` and daemon `show doctor` without config.
var kernelAuditDoctorCheck = diagnostic.DoctorCheck{
	Name:         "host-kernel-audit",
	Phase:        diagnostic.DoctorPhasePreConfig,
	Order:        145,
	Component:    "host-cmd",
	Dependencies: []string{"kernel-manifest"},
	Platforms:    []string{host.PlatformGokrazy.String()},
	Codes:        []string{codeDoctorHostKernelManifestMalformed, codeDoctorHostKernelDiscrepancy},
	Check:        doctorCheckKernelAudit,
}

func doctorCheckKernelAudit(diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	return checkKernelAudit()
}

// checkKernelAudit reports malformed kernel build manifests and
// running-versus-manifest discrepancies on Ze appliances. Externally managed
// Linux hosts (`host-managed`) and verified appliances produce no findings.
//
// An unexpected inspection error is reported as a warning rather than a healthy
// empty answer so unreadable runtime or manifest state is never hidden.
func checkKernelAudit() []diagnostic.Diagnostic {
	audit, err := detectKernelAudit()
	if errors.Is(err, host.ErrUnsupported) {
		return nil
	}
	if err != nil {
		var tb textbuf.Buffer
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorHostKernelDiscrepancy,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.Str("cannot inspect the running kernel or root-slot manifest, so kernel provenance cannot be verified: ").Err(err).String(),
			Fix:      fixKernelAuditShow,
		}}
	}
	if audit == nil {
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorHostKernelDiscrepancy,
			Severity: diagnostic.SeverityWarning,
			Message:  "kernel audit inspection returned no data, so kernel provenance cannot be verified",
			Fix:      fixKernelAuditShow,
		}}
	}
	if audit.InstallationMode != host.KernelInstallModeAppliance {
		return nil
	}

	manifestPath := audit.Provenance.ManifestPath
	if manifestPath == "" {
		manifestPath = host.KernelManifestPath
	}

	if audit.Provenance.Status == host.KernelProvenanceMalformed {
		var tb textbuf.Buffer
		tb.Str("appliance kernel build manifest ").Str(manifestPath).
			Str(" is malformed, so running kernel provenance cannot be verified")
		if audit.Provenance.Reason != "" {
			tb.Str(": ").Str(audit.Provenance.Reason)
		}
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorHostKernelManifestMalformed,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
			Path:     manifestPath,
			Fix:      fixKernelAuditProvenance,
		}}
	}

	if audit.Verification.Status == host.KernelVerifyMismatch {
		var tb textbuf.Buffer
		tb.Str("running Linux kernel does not match the installed appliance kernel manifest")
		if fields := formatKernelDiscrepancyFields(audit.Verification.Discrepancies); fields != "" {
			tb.Str(" (mismatched fields: ").Str(fields).Byte(')')
		}
		tb.Str(", which indicates a root-slot rollback or partial kernel update")
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorHostKernelDiscrepancy,
			Severity: diagnostic.SeverityWarning,
			Message:  tb.String(),
			Path:     manifestPath,
			Fix:      fixKernelAuditVerification,
		}}
	}

	return nil
}

func formatKernelDiscrepancyFields(discrepancies []host.KernelDiscrepancy) string {
	fields := make([]string, 0, len(discrepancies))
	for i := range discrepancies {
		field := discrepancies[i].Field
		if field == "" {
			continue
		}
		if slices.Contains(fields, field) {
			continue
		}
		fields = append(fields, field)
	}
	return textbuf.Join(fields, ", ")
}
