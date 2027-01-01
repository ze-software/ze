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

// codeTableIDMissing names a writer IP table that is absent from VPP ip_table_dump.
const codeTableIDMissing = "doctor-fib-vpp-table-missing"

// tableIDCheckDecl declares the runtime check in fib-vpp's Stage 1
// registration, so `show doctor` asks fib-vpp's process for it.
var tableIDCheckDecl = rpc.DoctorCheckDecl{
	Name:  tableIDCheckName,
	Phase: rpc.DoctorPhaseRuntime,
	Codes: []string{codeTableIDPending, codeTableIDMissing},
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

// tableIDMissingCodeMeta is the explanation `ze show diagnostic` prints for
// codeTableIDMissing.
var tableIDMissingCodeMeta = diagnostic.CodeMeta{
	Code:  codeTableIDMissing,
	Title: "The configured VPP IP table is missing in VPP",
	Description: "The FIB writer's `fib vpp table-id` table was not found in VPP `ip_table_dump`. Rather than " +
		"mis-sweeping or discarding tracked routes on a missing-table error, fib-vpp skips stale-route removal and " +
		"keeps tracked routes until VPP holds the table. The finding clears once VPP reports the table.",
	Examples: []string{exampleShowDoctor, "ze show diagnostic doctor-fib-vpp-table-missing"},
}

// tableIDDoctorFindings answers the fib-vpp-table-id check: one warning while
// the writer f programs another table than committed, and one error when
// VPP ip_table_dump does not report a non-zero writer table. With no writer there
// is no table in use, and the next writer opens with the committed one.
//
// Safe for concurrent use: it holds f.mu until VPP answered, which orders its
// request against the writer's on their one channel. GoVPP gives a reply to
// whoever reads the channel first, so without the lock a route or label request
// beside this one takes its reply: one of the two fails, and the other waits for
// the whole reply bound.
func tableIDDoctorFindings(f *fibVPP, committed uint32) []rpc.DoctorCheckDiagnostic {
	// refuse-by-default: guards runFibVPPWithOpener -- no writer programs a table, and the vpp component reports why VPP is unreachable
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ipTableID, retired, routes := f.ipTableID, f.retired, f.routes

	var findings []rpc.DoctorCheckDiagnostic
	if ipTableID != committed {
		var message textbuf.Buffer
		message.Str("fib-vpp: the configuration sets `fib vpp table-id` to ").Uint(uint64(committed)).
			Str(", and Ze still programs its routes into VPP table ").Uint(uint64(ipTableID)).
			Str(". Ze uses the new table when VPP next connects or when Ze restarts")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Severity: string(diagnostic.SeverityWarning),
			Code:     codeTableIDPending,
			Message:  message.String(),
			Fix:      privilege.RestartRemedy(),
		})
	}
	if !retired && ipTableID != 0 && routes != nil && routes.ch != nil {
		exists, err := hasIPTable(routes.ch, ipTableID)
		if err == nil && !exists {
			var message, fix textbuf.Buffer
			message.Str("fib-vpp: VPP IP table ").Uint(uint64(ipTableID)).
				Str(" does not exist in VPP `ip_table_dump`, so stale-route sweep is paused and tracked routes are kept")
			fix.Str("Create VPP IP table ").Uint(uint64(ipTableID)).
				Str(" or configure a table id that exists in VPP")
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Severity: string(diagnostic.SeverityError),
				Code:     codeTableIDMissing,
				Message:  message.String(),
				Fix:      fix.String(),
			})
		}
	}
	return findings
}
