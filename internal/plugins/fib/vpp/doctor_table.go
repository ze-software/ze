// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- a committed table-id waits for the next writer
// Related: register.go -- runFibVPPWithOpener, which stores the committed table
// Related: register_doctor.go -- registers the explanation of the code this check reports
//
// The fib-vpp-table-id check reports a committed `fib vpp table-id` that the
// current writer does not use yet. It runs in the runtime phase through
// fib-vpp's own doctor callback, because both tables live in fib-vpp's process.
package fibvpp

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// tableIDCheckName is the runtime doctor check for the table fib-vpp programs.
const tableIDCheckName = "fib-vpp-table-id"

// codeTableIDPending names a committed table-id no writer uses yet.
const codeTableIDPending = "doctor-fib-vpp-table-id-pending"

// tableIDCheckDecl declares the runtime check in fib-vpp's Stage 1
// registration, so `show doctor` asks fib-vpp's process for it.
var tableIDCheckDecl = rpc.DoctorCheckDecl{
	Name:  tableIDCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeTableIDPending},
}

// tableIDCodeMeta is the explanation `ze show diagnostic` prints for
// codeTableIDPending.
var tableIDCodeMeta = diagnostic.CodeMeta{
	Code:  codeTableIDPending,
	Title: "A committed fib vpp table-id is not in use yet",
	Description: "A commit that changes `fib vpp table-id` stores the new table and moves no route. Ze opens its " +
		"VPP writer with the stored table when VPP next connects or when Ze restarts, and until then it still " +
		"programs the routes of the main table into the old VPP table. This WARNING means the two tables differ " +
		"now. Remedy: restart Ze, which programs those routes into the new table and removes the IP routes it " +
		"left in the old one. A route of a network instance stays in the VPP table of the instance's number. The " +
		"finding's fix gives the restart for this process: a systemd command only when ze runs under ze.service, " +
		"otherwise the steps for a ze started another way. The finding also clears when a commit sets the old " +
		"table again.",
	Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-fib-vpp-table-id-pending"},
}

// tableIDDoctorFindings answers the fib-vpp-table-id check: one warning while
// the writer f programs another table than committed. With no writer there is
// no table in use, and the next writer opens with the committed one.
func tableIDDoctorFindings(f *fibVPP, committed uint32) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards runFibVPPWithOpener -- no writer programs a table, and the vpp component reports why VPP is unreachable
	if f == nil {
		return nil
	}
	if f.ipTableID == committed {
		return nil
	}
	var message textbuf.Buffer
	message.Str("fib-vpp: the configuration sets `fib vpp table-id` to ").Uint(uint64(committed)).
		Str(", and Ze still programs its routes into VPP table ").Uint(uint64(f.ipTableID)).
		Str(". Ze uses the new table when VPP next connects or when Ze restarts")
	return []rpc.DoctorCheckDiagnostic{{
		Severity: string(diagnostic.SeverityWarning),
		Code:     codeTableIDPending,
		Message:  message.String(),
		Fix:      privilege.RestartRemedy(),
	}}
}
