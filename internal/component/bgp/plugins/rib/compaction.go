// Design: docs/architecture/pool-architecture.md — Design decisions: a released value waits, and one worker of the process shortens the queues
// Overview: rib.go — RIB plugin lifecycle
// Related: rib_vrf_runtime.go — ribPlugin, which starts and stops the worker
// Related: doctor_runtime.go — runtimeHealthDoctorCheck, which shows the finding

package rib

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// longTableRead is the read that keeps released attributes from being freed, nil
// while there is none. It is one for the process, as the tables are.
var longTableRead atomic.Pointer[attrtable.LongRead]

// longReadSubject names the report in the daemon's store, so that one report is
// raised and the same one is cleared.
const longReadSubject = "attribute tables"

// startTableWorker starts the worker that frees what the routes of every network
// instance released. The caller MUST stop it after the last store released its
// routes, because it works on what those releases leave, and after every other
// worker, because those read the stores.
func startTableWorker(issues *issuequeue.Queue, clk clock.Clock) (*attrtable.Worker, error) {
	return pool.StartWorker(attrtable.WorkerConfig{
		Clock:         clk,
		LongRead:      func(long attrtable.LongRead) { reportLongRead(issues, long) },
		LongReadEnded: func() { clearLongRead(issues) },
	})
}

// reportLongRead logs and reports a read that lasts too long.
func reportLongRead(issues *issuequeue.Queue, long attrtable.LongRead) {
	longTableRead.Store(&long)
	message := longReadMessage(&long)
	reportErr := issues.RaiseWarning(codeDoctorBGPRIBLongRead, longReadSubject,
		fitReportText(message, rpc.ReportMessageMax), fixRestartConfiguredPlugin, logLongReadReportFailure)
	logger().Warn(message, "code", codeDoctorBGPRIBLongRead, "fix", fixRestartConfiguredPlugin,
		"waiting", long.Waiting, issuequeue.Outcome(reportErr))
}

// clearLongRead takes the report back.
func clearLongRead(issues *issuequeue.Queue) {
	longTableRead.Store(nil)
	if err := issues.ClearWarning(codeDoctorBGPRIBLongRead, longReadSubject, logLongReadReportFailure); err != nil {
		logLongReadReportFailure(err)
	}
	logger().Info("bgp-rib frees the attributes of withdrawn routes again")
}

func logLongReadReportFailure(err error) {
	logger().Warn("bgp-rib: failed to change the report of a long read in the daemon",
		"code", codeDoctorBGPRIBLongRead, "fix", fixShowErrors, "error", err)
}

// longReadMessage names what reads, and what it costs.
func longReadMessage(long *attrtable.LongRead) string {
	var text textbuf.Buffer
	text.Str("bgp-rib cannot free the attributes of withdrawn routes, because one read has lasted for more than 30 seconds (")
	for i, kind := range long.Kinds {
		if i > 0 {
			text.Str(", ")
		}
		text.Str(kind.String())
	}
	text.Str("); ").Int(int64(long.Waiting)).
		Str(" values wait, and memory grows while routes change. Routes stay correct. The report goes when the read ends.")
	return text.String()
}

// longReadDiagnostics is the finding about a read that lasts too long. The tables
// belong to the process, so the default network instance alone reports it.
func (r *RIBManager) longReadDiagnostics() []rpc.DoctorCheckDiagnostic {
	if r.networkInstance != "" {
		return nil
	}
	long := longTableRead.Load()
	if long == nil {
		return nil
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeDoctorBGPRIBLongRead,
		Severity: doctorSeverityWarning,
		Message:  longReadMessage(long),
		Fix:      fixRestartConfiguredPlugin,
	}}
}
