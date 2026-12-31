// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- runtime doctor check when fib-vpp has no VPP writer
// Related: register.go -- answerDoctorCheck calls noWriterDoctorFindings and engineRegistration declares noWriterCheckDecl
// Related: register_doctor.go -- registers the explanation of codeNoWriter

package fibvpp

import (
	"errors"
	"strings"

	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// noWriterCheckName is the runtime doctor check reported when fib-vpp has no
// active VPP writer for non-socket, non-FIB-source causes.
const noWriterCheckName = "fib-vpp-no-writer"

// codeNoWriter names a started fib-vpp plugin that has no open VPP writer.
const codeNoWriter = "doctor-fib-vpp-no-writer"

// noWriterCheckDecl declares the runtime check in fib-vpp's Stage 1
// registration so `show doctor` queries fib-vpp's live writer state.
var noWriterCheckDecl = rpc.DoctorCheckDecl{
	Name:  noWriterCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeNoWriter},
}

// noWriterCodeMeta is the explanation `ze show diagnostic` prints for
// codeNoWriter.
var noWriterCodeMeta = diagnostic.CodeMeta{
	Code:  codeNoWriter,
	Title: "fib-vpp has no open VPP FIB writer",
	Description: "The fib-vpp plugin started, but could not open or keep a GoVPP channel to program routes into VPP " +
		"(for example because the vpp component did not start or the plugin lacks an event bus), even though the VPP API socket " +
		"check did not isolate the cause. No IP or labeled route from sysrib is reaching VPP until a writer opens. " +
		"Run the fix command to inspect VPP health or restart Ze so fib-vpp opens its writer again; the finding clears " +
		"as soon as VPP connects and the writer opens.",
	Examples: []string{exampleShowDoctor, "ze show fib vpp", "ze show diagnostic " + codeNoWriter},
}

// noWriterDoctorFindings reports why fib-vpp has no VPP writer when the cause
// belongs to fib-vpp rather than an unreachable VPP socket or a refused FIB source.
func noWriterDoctorFindings(f *fibVPP, unreachable error) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards answerDoctorCheck -- an open writer exists, so no missing-writer defect holds
	if f != nil {
		return nil
	}
	// refuse-by-default: guards answerDoctorCheck -- startup has not opened a writer yet
	if unreachable == nil {
		return nil
	}
	// refuse-by-default: guards answerDoctorCheck -- FIB-source refusals are reported by fib-vpp-stale-routes
	if errors.Is(unreachable, errFibSource) {
		return nil
	}
	// refuse-by-default: guards answerDoctorCheck -- disconnected VPP API socket is owned by doctor-vpp-unreachable
	if errors.Is(unreachable, core.ErrNotConnected) {
		return nil
	}
	fix := privilege.RestartRemedy()
	if errors.Is(unreachable, errFibVPPNoConnector) {
		fix = "ze doctor"
	}
	var tb textbuf.Buffer
	tb.Str("fib-vpp: ").Str(noWriterCause(unreachable))
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeNoWriter,
		Severity: string(diagnostic.SeverityError),
		Message:  tb.String(),
		Fix:      fix,
	}}
}

func noWriterCause(unreachable error) string {
	if errors.Is(unreachable, errFibVPPNoConnector) {
		return "the vpp component is not running, so there is no GoVPP connection to program routes through"
	}
	cause := failureCause(unreachable)
	cause = strings.TrimPrefix(cause, "fib-vpp: ")
	if head, _, found := strings.Cut(cause, "; run '"); found {
		cause = head
	}
	if head, _, found := strings.Cut(cause, "; configure '"); found {
		cause = head
	}
	return strings.TrimSpace(cause)
}
