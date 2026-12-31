// Design: docs/architecture/traffic/fw-7-traffic-vpp.md -- runtime doctor check for orphaned Ze policers and classify tables
// Related: register_doctor_codes.go -- registers codeDoctorTrafficVPPOrphan
// Related: register_linux.go -- registers trafficVPPOrphanDoctorCheck
// Related: backend_linux.go -- records surviving orphanPolicers and orphanClassifyTables

//go:build linux

package trafficvpp

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	trafficVPPOrphanCheckName = "traffic-vpp-orphan"
	orphanTrafficFindingsMax  = 5
)

var activeTrafficVPP atomic.Pointer[backend]

func trafficVPPOrphanDoctorCheck() diagnostic.DoctorCheck {
	return diagnostic.DoctorCheck{
		Name:         trafficVPPOrphanCheckName,
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        845,
		Component:    "traffic-vpp",
		Dependencies: []string{"vpp"},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorTrafficVPPOrphan},
		Check:        checkTrafficVPPOrphan,
	}
}

func checkTrafficVPPOrphan(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	b := activeTrafficVPP.Load()
	// refuse-by-default: guards trafficVPPOrphanDoctorCheck -- no active VPP traffic backend holds orphan state
	if b == nil {
		return nil
	}
	// refuse-by-default: guards trafficVPPOrphanDoctorCheck -- disconnected VPP is owned by doctor-vpp-unreachable
	if !b.isConnected() {
		return nil
	}
	policers, tables := b.orphanStateSnapshot()
	// refuse-by-default: guards trafficVPPOrphanDoctorCheck -- zero surviving Ze policers and classify tables means clean state
	if len(policers) == 0 && len(tables) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	tb.Str("traffic-vpp: ")
	if len(policers) > 0 {
		appendOrphanPolicers(&tb, policers)
	}
	if len(policers) > 0 && len(tables) > 0 {
		tb.Str(" and ")
	}
	if len(tables) > 0 {
		appendOrphanTables(&tb, tables)
	}
	tb.Str(" remained in VPP")
	return []diagnostic.Diagnostic{{
		Code:     codeDoctorTrafficVPPOrphan,
		Severity: diagnostic.SeverityWarning,
		Message:  tb.String(),
		Fix:      privilege.RestartRemedy(),
	}}
}

func appendOrphanPolicers(tb *textbuf.Buffer, policers []string) {
	tb.Int(int64(len(policers))).Str(" Ze policer")
	if len(policers) != 1 {
		tb.Byte('s')
	}
	tb.Str(" (")
	shown := min(len(policers), orphanTrafficFindingsMax)
	for i, name := range policers[:shown] {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(name)
	}
	if rest := len(policers) - shown; rest > 0 {
		tb.Str(", and ").Int(int64(rest)).Str(" more")
	}
	tb.Byte(')')
}

func appendOrphanTables(tb *textbuf.Buffer, tables []uint32) {
	tb.Int(int64(len(tables))).Str(" Ze classify table")
	if len(tables) != 1 {
		tb.Byte('s')
	}
	tb.Str(" (")
	shown := min(len(tables), orphanTrafficFindingsMax)
	for i, id := range tables[:shown] {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Uint32(id)
	}
	if rest := len(tables) - shown; rest > 0 {
		tb.Str(", and ").Int(int64(rest)).Str(" more")
	}
	tb.Byte(')')
}
