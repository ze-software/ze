// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-filter-family.
// Related: filter_family.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: config.go -- explicit family-filter chain reference collection.
// Related: register_doctor_codes.go -- codeDoctorBGPFilterFamilyNoInstance registration.

package filter_family

import (
	"strconv"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// filterFamilyInstancesDoctorName names the Stage 1 runtime doctor check for bgp-filter-family.
	filterFamilyInstancesDoctorName = "bgp-filter-family-instances"

	filterFamilySeverityError = "error"
	fixFilterFamilyShowDoctor = "ze show doctor"
)

// filterFamilyDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-filter-family.
func filterFamilyDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  filterFamilyInstancesDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPFilterFamilyNoInstance},
	}}
}

// answerDoctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-filter-family.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func answerDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != filterFamilyInstancesDoctorName {
		return nil, opererr.New(
			"bgp-filter-family has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-filter-family.",
			fixFilterFamilyShowDoctor,
		)
	}
	return runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports every family-filter name referenced by BGP filter
// chains for which instancesByName holds no loaded instance (AC-41).
// Safe for concurrent use.
func runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	refsP := referencedFilters.Load()
	if refsP == nil {
		return nil
	}
	refs := *refsP
	if len(refs) == 0 {
		return nil
	}
	instP := instancesByName.Load()

	// refs is already sorted by (filter, scope), so grouping contiguous entries
	// produces deterministic findings ordered by filter name.
	var findings []rpc.DoctorCheckDiagnostic
	for i := 0; i < len(refs); {
		name := refs[i].filter
		j := i + 1
		for j < len(refs) && refs[j].filter == name {
			j++
		}
		if instP != nil {
			if _, ok := (*instP)[name]; ok {
				i = j
				continue
			}
		}
		scopes := make([]string, 0, j-i)
		for k := i; k < j; k++ {
			scopes = append(scopes, refs[k].scope)
		}
		var tb textbuf.Buffer
		tb.Str("BGP family-filter ").Quoted(name).Str(" is referenced by ").
			Str(textbuf.Join(scopes, ", ")).
			Str(", but bgp-filter-family holds no loaded instance for it; every route evaluated by this filter is rejected fail-closed.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPFilterFamilyNoInstance,
			Severity: filterFamilySeverityError,
			Message:  tb.String(),
			Fix:      fixShowFamilyFilter,
		})
		i = j
	}
	return findings
}
