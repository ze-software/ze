// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- runtime doctor check for orphaned Ze NAT44 mappings in VPP
// Related: register_doctor_codes.go -- registers codeDoctorFirewallVPPOrphanNAT
// Related: register_linux.go -- registers firewallVPPOrphanNATDoctorCheck
// Related: backend_linux.go -- records and clears orphanNATMappings on reconcileWithOps

//go:build linux

package firewallvpp

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	firewallVPPOrphanNATCheckName = "firewall-vpp-orphan-nat"
	orphanNATFindingsMax          = 5
)

func firewallVPPOrphanNATDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         firewallVPPOrphanNATCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        840,
		Component:    "firewall-vpp",
		Dependencies: []string{"vpp"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorFirewallVPPOrphanNAT},
		Check:        checkFirewallVPPOrphanNAT,
	}
}

func checkFirewallVPPOrphanNAT(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	b := activeFirewallVPP.Load()
	// refuse-by-default: guards firewallVPPOrphanNATDoctorCheck -- no active VPP firewall backend holds NAT orphans
	if b == nil {
		return nil
	}
	// refuse-by-default: guards firewallVPPOrphanNATDoctorCheck -- disconnected VPP is owned by doctor-vpp-unreachable
	if !b.isConnected() {
		return nil
	}
	orphans := b.orphanNATMappingsSnapshot()
	// refuse-by-default: guards firewallVPPOrphanNATDoctorCheck -- zero surviving Ze NAT44 orphans means clean state
	if len(orphans) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("firewall-vpp: ").Int(int64(len(orphans))).Str(" Ze NAT44 static mapping")
	if len(orphans) != 1 {
		tb.Byte('s')
	}
	tb.Str(" remained in VPP after orphan cleanup failed (")
	shown := min(len(orphans), orphanNATFindingsMax)
	for i, tag := range orphans[:shown] {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(tag)
	}
	if rest := len(orphans) - shown; rest > 0 {
		tb.Str(", and ").Int(int64(rest)).Str(" more")
	}
	tb.Byte(')')
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorFirewallVPPOrphanNAT,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      privilege.RestartRemedy(),
	}}
}
