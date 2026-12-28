// Design: docs/architecture/doctor-and-health-checks.md -- what the kernel route importer reports
// Overview: kernel.go -- the importer
// Related: follow.go -- the reads and events that set and clear a fault
// Related: register_doctor_codes.go -- the codes, and the check findings answers

package kernel

import (
	"errors"
	"maps"
	"slices"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// lossEventInterval is the least time between two reports of lost events. The
	// daemon's error ring is shared by every owner.
	lossEventInterval = 10 * time.Minute
	// subjectEventsLost is the one report-bus subject of lost events.
	subjectEventsLost = "main routing table"

	fixEventsLost    = "ze show errors"
	fixUndelivered   = "ze show doctor"
	fixNoKernelTable = "delete kernel"
	fixImporterDown  = "ze request plugin restart " + pluginName
	fixUnknownCause  = "ze show log recent | limit level warn | limit component " + pluginName
	fixMemory        = "free -m"
	fixFileTable     = "sudo sysctl -w fs.file-max=9223372036854775807"
	fixFileLimit     = "raise the open-file limit of whatever starts ze to 65536 " +
		"(ulimit -n 65536 in the shell that starts it, LimitNOFILE=65536 in another unit), then restart ze"
)

// importFault is why the routes imported of a family can be out of date. It does
// not change once made, so both families can share one.
type importFault struct {
	code     string
	severity diagnostic.Severity
	problem  string
	cause    error
	fix      string
	since    time.Time
	// final says that the importer does not try again.
	final bool
}

func tableSubject(tableID uint32) string {
	if tableID == networkinstance.DefaultTableID {
		return subjectEventsLost
	}
	var tb textbuf.Buffer
	return tb.Str("routing table ").Uint32(tableID).String()
}

// noteFollowFaultFor records that tableID is not followed. final says that the
// importer does not try again. It answers the fault, for the log.
func (o *routeObserver) noteFollowFaultFor(tableID uint32, cause error, final bool) *importFault {
	o.mu.Lock()
	defer o.mu.Unlock()
	tf := o.tableFollowerLocked(tableID)
	fault := &importFault{
		code: codeRoutewatchDown, severity: diagnostic.SeverityError,
		problem: "Ze cannot follow the " + tableSubject(tableID) + " of the kernel",
		cause:   cause, fix: causeFix(cause), since: time.Now(), final: final,
	}
	if final {
		fault.problem = "This system has no kernel routing table that Ze can follow"
		fault.fix = fixNoKernelTable
	}
	for _, earlier := range []*importFault{tf.faults.v4, tf.faults.v6} {
		if earlier != nil && earlier.since.Before(fault.since) {
			fault.since = earlier.since
		}
	}
	tf.faults.v4, tf.faults.v6 = fault, fault
	return fault
}

// noteReadFaultFor records that a read of a family in tableID failed. first is
// false when the one before it failed too. The caller MUST hold mu.
func (o *routeObserver) noteReadFaultFor(tableID uint32, v6 bool, cause error) (fault *importFault, first bool) {
	tf := o.tableFollowerLocked(tableID)
	earlier := tf.faults.of(v6)
	fault = &importFault{
		code: codeRoutesUnreadable, severity: diagnostic.SeverityWarning,
		problem: "Ze cannot read the " + tableSubject(tableID) + " of the kernel",
		cause:   cause, fix: causeFix(cause), since: time.Now(),
	}
	first = true
	if *earlier != nil {
		fault.since = (*earlier).since
		first = (*earlier).code != codeRoutesUnreadable
	}
	*earlier = fault
	return fault, first
}

// findings answers the kernel-route-import check with the faults that stand now.
// An importer that does not run knows nothing of the kernel's routes, so it
// answers an error, which the daemon reports as a check that failed.
func (o *routeObserver) findings() ([]rpc.DoctorCheckDiagnostic, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.running {
		return nil, opererr.New("the kernel route importer is not running",
			"Ze imports no kernel routes until it runs, and cannot tell whether it could", fixImporterDown)
	}
	var found []rpc.DoctorCheckDiagnostic
	for _, tableID := range slices.Sorted(maps.Keys(o.tableFollowers)) {
		tf := o.tableFollowers[tableID]
		v4, v6 := tf.faults.v4, tf.faults.v6
		if v4 == v6 {
			if v4 != nil {
				found = append(found, v4.finding("IPv4 and IPv6"))
			}
			continue
		}
		if v4 != nil {
			found = append(found, v4.finding("IPv4"))
		}
		if v6 != nil {
			found = append(found, v6.finding("IPv6"))
		}
	}
	return found, nil
}

// answerDoctorCheck answers the daemon's request for the check called name.
func (o *routeObserver) answerDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != routeImportCheckName {
		return nil, opererr.New("the kernel plugin has no doctor check "+name,
			"it answers "+routeImportCheckName+" alone", fixUndelivered)
	}
	return o.findings()
}

func (f *importFault) finding(families string) rpc.DoctorCheckDiagnostic {
	var message textbuf.Buffer
	message.Str(f.problem)
	if f.final {
		message.Str(", so it imports no kernel routes")
	} else {
		message.Str(", so the ").Str(families).Str(" routes it imports can be out of date since ").
			Str(f.since.UTC().Format(time.RFC3339)).
			Str(". The routes it announced stay announced, and it tries again by itself")
	}
	message.Str(". Cause: ").Err(f.cause)
	return rpc.DoctorCheckDiagnostic{
		Code: f.code, Severity: string(f.severity), Message: message.String(), Fix: f.fix,
	}
}

// causeFix is what clears the cause of a fault. The importer tries again by
// itself, so a cause Ze does not know gets the command that lists each attempt.
func causeFix(cause error) string {
	if errors.Is(cause, syscall.EMFILE) {
		return privilege.ServiceRemedy(privilege.DaemonCapabilitiesFix, fixFileLimit)
	}
	if errors.Is(cause, syscall.ENFILE) {
		return fixFileTable
	}
	if errors.Is(cause, syscall.ENOMEM) {
		return fixMemory
	}
	if errors.Is(cause, syscall.ENOBUFS) {
		return fixMemory
	}
	return fixUnknownCause
}

// reportLostEventsFor counts one loss of events on tableID, and reports it on
// the daemon's report bus and in the log unless one was reported less than
// lossEventInterval ago. The caller MUST hold mu.
func (o *routeObserver) reportLostEventsFor(tableID uint32) {
	tf := o.tableFollowerLocked(tableID)
	tf.losses++
	now := time.Now()
	if tf.losses > 1 && now.Sub(tf.lossReported) < lossEventInterval {
		return
	}
	tf.lossReported = now

	subject := tableSubject(tableID)
	var message textbuf.Buffer
	message.Str("The kernel dropped route events that Ze had not read yet, so the kernel routes Ze imports " +
		"can be out of date until it has read the ").Str(subject).Str(" again, which it does by itself. " +
		"Times this happened since the importer started: ").Uint(tf.losses)
	undelivered := func(err error) {
		logger().Warn("kernel: the daemon did not take the report of lost route events, so show errors does not list it",
			"code", codeRouteEventsLost, "table", tableID, "error", err, "fix", fixUndelivered)
	}
	err := o.issues.RaiseError(codeRouteEventsLost, subject,
		report.FitMessage(message.String()), fixEventsLost, undelivered)
	logger().Warn("kernel: route events were lost, so imported routes can be out of date; reading the table again",
		"code", codeRouteEventsLost, "table", tableID, "losses", tf.losses, "fix", fixEventsLost, issuequeue.Outcome(err))
}
