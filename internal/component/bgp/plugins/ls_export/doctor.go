// Design: docs/architecture/doctor-and-health-checks.md -- runtime doctor check for bgp-ls-export.
// Related: export_plugin.go -- Stage 1 DoctorChecks declaration and OnDoctorCheck wiring.
// Related: export_state.go -- per-domain, snapshot-request, and per-peer error tracking.
// Related: register_doctor_codes.go -- codeDoctorBGPLSExportStale registration.

package ls_export

import (
	"cmp"
	"maps"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// lsExportStateDoctorName names the Stage 1 runtime doctor check for bgp-ls-export.
	lsExportStateDoctorName = "bgp-ls-export-state"

	lsExportSeverityWarning = "warning"

	fixLSExportShowDoctor = "ze show doctor"
	// fixLSExportShowConfig shows the domain mapping, and nothing when the block is empty.
	fixLSExportShowConfig = "ze show config running | get bgp.ls-export"
	// fixLSExportShowLog shows the failed request. It is logged, as a warning or an error,
	// and not raised on the report bus that `ze show errors` reads.
	fixLSExportShowLog = "ze show log recent"
)

type namedExportError struct {
	name   string
	reason string
}

// fixLSExportResetPeer returns the command that resets the session of peer,
// alone on one line. A new session gets the whole topology again.
func fixLSExportResetPeer(peer string) string {
	var tb textbuf.Buffer
	return tb.Str("ze request peer ").Str(peer).Str(" teardown 4").String()
}

// lsExportDoctorDeclarations returns the Stage 1 runtime doctor checks declared by bgp-ls-export.
func lsExportDoctorDeclarations() []rpc.DoctorCheckDecl {
	return []rpc.DoctorCheckDecl{{
		Name:  lsExportStateDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPLSExportStale},
	}}
}

// doctorCheck dispatches Stage 1 declared runtime doctor checks for bgp-ls-export.
// Safe for concurrent use; checks read in-memory state and make no engine RPCs.
func (e *topologyExporter) doctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != lsExportStateDoctorName {
		return nil, opererr.New(
			"BGP-LS export has no doctor check named "+strconv.Quote(name),
			"The requested check is not declared by bgp-ls-export.",
			fixLSExportShowDoctor,
		)
	}
	return e.runtimeDoctorCheck(), nil
}

// runtimeDoctorCheck reports live bgp-ls-export runtime health findings for
// snapshot request failures, refused topology snapshots per native domain, and failed
// BGP-LS peer advertisements (AC-40). Safe for concurrent use.
func (e *topologyExporter) runtimeDoctorCheck() []rpc.DoctorCheckDiagnostic {
	reqErr, sourceErrs, peerErrs := e.snapshotExportErrors()
	total := len(sourceErrs) + len(peerErrs)
	if reqErr != "" {
		total++
	}
	if total == 0 {
		return nil
	}

	findings := make([]rpc.DoctorCheckDiagnostic, 0, total)
	if reqErr != "" {
		var tb textbuf.Buffer
		tb.Str("BGP-LS topology snapshot request failed (").Str(reqErr).
			Str("), so exported link-state data may be incomplete or out of date.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPLSExportStale,
			Severity: lsExportSeverityWarning,
			Message:  tb.String(),
			Fix:      fixLSExportShowLog,
		})
	}
	for _, se := range sourceErrs {
		var tb textbuf.Buffer
		tb.Str("BGP-LS topology snapshot from source ").Str(se.name).
			Str(" was refused (").Str(se.reason).
			Str("), so the link-state data exported for it is stale.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPLSExportStale,
			Severity: lsExportSeverityWarning,
			Message:  tb.String(),
			Fix:      fixLSExportShowConfig,
		})
	}
	for _, pe := range peerErrs {
		var tb textbuf.Buffer
		tb.Str("BGP-LS topology advertisement to peer ").Str(pe.name).
			Str(" failed (").Str(pe.reason).
			Str("), so the peer's link-state view is stale.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPLSExportStale,
			Severity: lsExportSeverityWarning,
			Message:  tb.String(),
			Fix:      fixLSExportResetPeer(pe.name),
		})
	}
	return findings
}

func (e *topologyExporter) snapshotExportErrors() (string, []namedExportError, []namedExportError) {
	e.mu.Lock()
	defer e.mu.Unlock()

	reqErr := e.snapshotRequestErr
	sources := make([]namedExportError, 0, len(e.sourceErrors))
	for _, key := range slices.SortedFunc(maps.Keys(e.sourceErrors), compareExportDomains) {
		sources = append(sources, namedExportError{name: exportDomainName(key), reason: e.sourceErrors[key]})
	}
	peers := make([]namedExportError, 0, len(e.peerErrors))
	for _, peer := range slices.Sorted(maps.Keys(e.peerErrors)) {
		peers = append(peers, namedExportError{name: peer, reason: e.peerErrors[peer]})
	}
	return reqErr, sources, peers
}

// exportDomainName names a refused native domain with the leaf names of a
// `bgp ls-export domain` entry, so the operator can match it with the config.
// A snapshot that named no domain is named by its source alone.
func exportDomainName(key exportDomainKey) string {
	if key.domain == (linkstateevents.Domain{}) {
		return key.source
	}
	var tb textbuf.Buffer
	return tb.Str(key.source).
		Str(" domain protocol-id ").Uint(uint64(key.domain.Protocol)).
		Str(" native-instance ").Uint(key.domain.Instance).
		Str(" native-area ").Uint(uint64(key.domain.Area)).String()
}

func compareExportDomains(a, b exportDomainKey) int {
	return cmp.Or(
		cmp.Compare(a.source, b.source),
		cmp.Compare(a.domain.Protocol, b.domain.Protocol),
		cmp.Compare(a.domain.Instance, b.domain.Instance),
		cmp.Compare(a.domain.Area, b.domain.Area),
		cmp.Compare(a.domain.Identifier, b.domain.Identifier),
	)
}
