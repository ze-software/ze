// Design: docs/architecture/vpp-direct-start.md -- a VPP that an earlier ze left running: when Ze uses it, and when it ends it.
// Related: lifecycle.go -- adopts it, and ends it with the manager on a host without systemd
// Related: stopforcommit.go -- ends it for a commit
// Related: absentplugins.go -- the plugins that it lacks
// Related: startlock.go -- proves one that has no start record
package vpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/systemdunit"
)

const (
	// unusableVPPExitTimeout bounds the wait for the end of a VPP before another start.
	unusableVPPExitTimeout = 5 * time.Second

	// adoptedVPPExitTimeout bounds the wait for the end of a VPP that Ze used. It is as
	// long as the wait for the end of a unit.
	adoptedVPPExitTimeout = startupReadyTimeout

	vppExitPollInterval = 20 * time.Millisecond

	followVPPCommand = "ze show vpp"
)

// openProcessFn holds the process that has pid now. Its error matches errProcessEnded
// when there is none.
var openProcessFn = openProcess

var (
	errProcessEnded     = errors.New("vpp: captured Unix peer process exited")
	errRecordUnreadable = errors.New("the start record cannot be read")
)

// recordedVPP answers the process that the start record at path names, and nil when it
// runs no more. Its identity proves it, because Linux gives a PID again. The caller MUST
// release it. A record that cannot be read names nobody, and the error then matches
// errRecordUnreadable. Any other error says that Ze cannot tell whether that process runs.
func recordedVPP(path string) (*processWitness, StartRecord, error) {
	record, err := readStartRecord(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, StartRecord{}, nil
	}
	if err != nil {
		return nil, StartRecord{}, fmt.Errorf("%w: %w", errRecordUnreadable, err)
	}
	if record.PID <= 0 {
		return nil, record, nil
	}
	process, err := openProcessFn(record.PID)
	if errors.Is(err, errProcessEnded) {
		return nil, record, nil
	}
	if err != nil {
		return nil, record, fmt.Errorf("look for the process %d of the start record: %w", record.PID, err)
	}
	if process.identity.inode != record.PidfdInode {
		return nil, record, process.release()
	}
	return process, record, nil
}

// runningOwnVPP answers the process of Ze's VPP, and nil when none runs: the one of the
// start record at path, and else the one that holds the start lock. The second one still
// loads, or its record cannot be read. Its StartRecord holds the PID alone. The caller
// MUST release the process.
func runningOwnVPP(path string) (*processWitness, StartRecord, error) {
	process, record, recordErr := recordedVPP(path)
	unreadable := errors.Is(recordErr, errRecordUnreadable)
	if recordErr != nil && !unreadable {
		return nil, record, recordErr
	}
	if process != nil {
		return process, record, nil
	}
	process, pid, err := lockedVPP(path)
	if unreadable && err == nil && process == nil {
		// With a holder, unrecordedVPP says it once, and not at each try.
		logger().Warn("vpp: the start record cannot be read, and nobody holds the start lock, so no VPP of Ze runs",
			"code", codeDoctorVPPProcess, "fix", "sudo ls -l "+path, "error", recordErr)
	}
	return process, StartRecord{PID: pid}, err
}

// zeVPPUnitOf answers the ze-vpp@ unit that holds process, and "" when none does.
func zeVPPUnitOf(process *processWitness) (string, error) {
	cgroup, err := peerCgroupFn(process)
	if err != nil {
		return "", err
	}
	return zeVPPUnitOfCgroup(cgroup), nil
}

func zeVPPUnitOfCgroup(cgroup string) string {
	unit, inUnit := systemdunit.UnitFromCgroupPath(cgroup)
	if inUnit && strings.HasPrefix(unit, "ze-vpp@") {
		return unit
	}
	return ""
}

func processGone(process *processWitness) bool {
	proof, err := process.exit()
	return err == nil && proof != nil
}

// oldVPP is a VPP that an earlier ze started and that runs when this one looks for it.
type oldVPP struct {
	process *processWitness
	record  StartRecord
	// unit is the ze-vpp@ unit that holds the process, and "" when none does.
	unit string
}

// recorded says that the start record names the process. Without it only the start lock
// does.
func (o oldVPP) recorded() bool { return o.record.PidfdInode == o.process.identity.inode }

// settleOldVPP decides what happens to the VPP that an earlier ze left running, before
// VPP is started. It answers true when Ze uses that VPP: the connector is then connected.
// Otherwise nothing is left of it and the caller starts VPP. On an error no VPP may be
// started.
//
// The start record and the start lock find that VPP, and not the API socket, because a VPP
// that loads or hangs answers on no socket.
func (m *VPPManager) settleOldVPP(ctx context.Context) (bool, error) {
	m.requirements.setAbsent(nil)
	if m.manifestSHA256 == "" {
		return false, nil // Nothing here can prove which VPP is Ze's own.
	}
	process, record, err := runningOwnVPP(m.effectiveStartRecordPath())
	if err != nil {
		return false, unknownOldVPP(err)
	}
	if process == nil {
		return false, nil
	}
	defer func() { _ = process.release() }()
	m.holdStartClock(true)
	defer m.holdStartClock(false)

	old := oldVPP{process: process, record: record}
	if m.unitName != "" {
		old.unit, err = zeVPPUnitOf(process)
		if processGone(process) {
			return false, nil
		}
		if err != nil {
			return false, unknownOldVPP(err)
		}
	}
	if !old.recorded() {
		answered, err := m.awaitStartRecord(ctx, &old)
		if err != nil {
			return false, err
		}
		if !old.recorded() {
			return answered, nil // The identity check after this refuses one without a record.
		}
	}
	if old.record.ManifestSHA256 != m.manifestSHA256 {
		return false, m.replaceOtherRelease(ctx, old)
	}
	absent, known, err := m.pluginsNotGiven(old.record.PidfdInode)
	if err != nil {
		return false, err
	}
	if known {
		if needed := m.settings.neededPlugins(absent); len(needed) != 0 {
			return false, m.replaceForPlugins(ctx, old, needed)
		}
		// Before the connection: from then on others can send this VPP a command.
		m.requirements.setAbsent(absent)
		m.publishLCP()
	}
	answered, err := m.reachOldVPP(ctx, old, func() bool { return false })
	if err != nil {
		return false, err
	}
	if !answered {
		m.requirements.setAbsent(nil) // The next VPP gets every enabled plugin.
		return false, nil
	}
	peer, err := m.connector.currentPeerWitness()
	if err != nil {
		m.connector.Close()
		return false, unknownOldVPP(err)
	}
	if peer.identity != process.identity {
		return true, nil // Another VPP has the socket. The identity check after this reports it.
	}
	if !known {
		absent, err = m.pluginsNotAnswering(ctx)
		if err != nil {
			m.connector.Close()
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return false, unknownOldVPP(err)
		}
		if needed := m.settings.neededPlugins(absent); len(needed) != 0 {
			return false, m.replaceForPlugins(ctx, old, needed)
		}
		m.requirements.setAbsent(absent)
		m.publishLCP()
	}
	logger().Info("vpp: using the VPP that an earlier ze started", "pid", old.record.PID)
	return true, nil
}

// awaitStartRecord waits for the start record of a VPP that only the start lock proves. A
// start command writes it when VPP is loaded, and the limits of reachOldVPP hold until
// then. A VPP whose record cannot be read answers meanwhile, and is not ended.
func (m *VPPManager) awaitStartRecord(ctx context.Context, old *oldVPP) (answered bool, failure error) {
	recorded := func() bool {
		record, err := readStartRecord(m.effectiveStartRecordPath())
		// refuse-by-default: guards awaitStartRecord -- without a record that can be read, the wait goes on to its limit
		if err != nil {
			return false
		}
		if record.PidfdInode != old.process.identity.inode {
			return false
		}
		old.record = record
		return true
	}
	if recorded() {
		return false, nil
	}
	answered, failure = m.reachOldVPP(ctx, *old, recorded)
	if answered {
		recorded() // VPP can have got its record between two looks.
	}
	return answered, failure
}

// holdStartClock tells the lifecycle that the time which passes now belongs to an old
// VPP, and not to the start of the new one.
func (m *VPPManager) holdStartClock(held bool) {
	if m.startClock == nil {
		return
	}
	select {
	case m.startClock <- held:
	default: // Nobody waits for this start any more.
	}
}

func unknownOldVPP(cause error) *bundleRefusalError {
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP is not used: Ze cannot tell what the VPP that an earlier ze started is doing",
		Why:     "Ze leaves that VPP as it is, starts no second one, and goes on trying (" + cause.Error() + ")",
		Fix:     processReportFix,
		Cause:   cause,
	}
}

// reachOldVPP connects to old. One that gives no answer within the limits that hold for
// a running VPP, alive-time and then verify-time, is ended. One try has alive-time, because
// a running VPP may take as long for one answer. stop ends the wait early and leaves old
// as it is.
func (m *VPPManager) reachOldVPP(ctx context.Context, old oldVPP, stop func() bool) (bool, error) {
	if m.connector.IsConnected() {
		return true, nil
	}
	timing := timingFromRecovery(m.settings.Recovery)
	limit := timing.aliveTime + timing.verifyTime
	err := m.connectVPPWithin(ctx, limit,
		func(ctx context.Context) error { return m.connector.connectOnce(ctx, timing.aliveTime) },
		func(context.Context) bool { return processGone(old.process) || stop() })
	if err == nil {
		return true, nil
	}
	m.connector.Close()
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if processGone(old.process) {
		return false, m.awaitOldUnit(ctx, old)
	}
	if stop() {
		return false, nil
	}
	if !provesSilence(err) {
		return false, unknownOldVPP(err)
	}
	logger().Warn("vpp: the VPP that an earlier ze started (process "+strconv.Itoa(old.record.PID)+") did not answer on "+
		m.settings.APISocket+" within "+strconv.Itoa(int(limit/time.Second))+" seconds", "code", codeDoctorVPPProcess,
		"why", "Ze ends it and starts VPP again, as it does with a running VPP that stops answering. Traffic through VPP stops until it is back",
		"follow", followVPPCommand, "error", err)
	if err := endVPPProcess(ctx, old.process.kill, old.process.exit, unusableVPPExitTimeout); err != nil {
		return false, old.cannotEnd(ctx, err)
	}
	return false, m.awaitOldUnit(ctx, old)
}

// provesSilence says that VPP did not answer for the whole limit. One try that failed in
// Ze itself leaves that open: VPP could have answered it.
func provesSilence(err error) bool {
	unanswered, ok := errors.AsType[*unansweredError](err)
	return ok && unanswered.silent
}

// failuresOfVPP are what a try meets when nobody listens, when the socket is not there, and
// when VPP closes the connection before it answered.
var failuresOfVPP = []error{
	syscall.ECONNREFUSED, os.ErrNotExist,
	io.EOF, io.ErrUnexpectedEOF, syscall.ECONNRESET, syscall.EPIPE,
}

// comesFromVPP says that VPP caused err, the failure of one try to connect: one of
// failuresOfVPP, or the end of the time. Any other failure can be one of Ze itself, such as
// too many open files, and says nothing about VPP.
func comesFromVPP(err error) bool {
	// Linux answers EAGAIN when VPP has accepted no connection for so long that its queue
	// is full, and Go counts that as a timeout too.
	if timed, ok := errors.AsType[net.Error](err); ok && timed.Timeout() {
		return true
	}
	return slices.ContainsFunc(failuresOfVPP, func(failure error) bool { return errors.Is(err, failure) })
}

// unrecordedVPP is the refusal beside Ze's own VPP when only the start lock proves it. Ze
// leaves it as it is: without the record nobody can say of which release it is.
func (m *VPPManager) unrecordedVPP(found peerIdentityClassification, cause error) *bundleRefusalError {
	fix := vppRestartCommand(m.unitName)
	if m.unitName != "" && zeVPPUnitOfCgroup(found.cgroup) != m.unitName {
		fix = moveIntoUnitCommand(found.pid, found.cgroup, m.unitName)
	}
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP is not used: Ze cannot read the start record of its own VPP (process " + strconv.Itoa(found.pid) + ")",
		Why: "The record says of which release that VPP is (" + cause.Error() +
			"). Ze leaves that VPP as it is, starts no second one, and goes on trying. A restart of VPP writes a new record, and stops its traffic until VPP is back",
		Fix:   fix,
		Cause: cause,
	}
}

// awaitOldUnit waits until systemd reports the end of the unit that held old, so that
// its card steps are over.
func (m *VPPManager) awaitOldUnit(ctx context.Context, old oldVPP) error {
	if old.unit == "" {
		return nil
	}
	if err := awaitVPPUnitEnd(ctx, old.unit); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &bundleRefusalError{
			Code:    codeDoctorVPPProcess,
			Message: "VPP cannot start: " + old.unit + ", which held the VPP of an earlier ze, did not end",
			Fix:     "systemctl status " + old.unit,
			Cause:   err,
		}
	}
	return nil
}

// replaceOtherRelease ends the VPP of another Ze release. A host with systemd proves such
// a VPP by its unit, and a host without it by the start record, which only Ze writes.
func (m *VPPManager) replaceOtherRelease(ctx context.Context, old oldVPP) error {
	m.connector.Close() // The wait for a start record can have connected.
	if m.unitName != "" && old.unit == "" {
		cgroup, _ := peerCgroupFn(old.process) //nolint:errcheck // It only completes the message.
		found := peerIdentityClassification{verdict: peerIdentityNotOurs, record: old.record, pid: old.record.PID, cgroup: cgroup}
		msg, fix, _ := formatNotOursDiagnostic(found, m.settings.APISocket, m.effectiveStartRecordPath(), m.unitName, errManifestDigestMismatch)
		return &bundleRefusalError{Code: doctorVPPNotOursCode, Message: msg, Fix: fix, Cause: errManifestDigestMismatch}
	}
	logger().Info("vpp: stopping the VPP of another Ze release", "pid", old.record.PID)
	return m.stopOldVPP(ctx, old)
}

func (m *VPPManager) replaceForPlugins(ctx context.Context, old oldVPP, needed []neededPlugin) error {
	m.connector.Close()
	for _, need := range needed {
		logger().Warn("vpp: the VPP that an earlier ze started (process "+strconv.Itoa(old.record.PID)+") runs without "+
			need.plugin+", which "+need.neededBy+" needs", "code", doctorVPPModuleMissingCode,
			"why", "VPP loads a plugin only when it starts, and Ze does not run VPP without this one. Ze ends this VPP and starts it again with the plugin. Traffic through VPP stops until it is back",
			"follow", followVPPCommand)
	}
	return m.stopOldVPP(ctx, old)
}

// stopOldVPP ends old as a commit does: its unit where one holds it, and else the process.
func (m *VPPManager) stopOldVPP(ctx context.Context, old oldVPP) error {
	var err error
	if old.unit != "" {
		err = stopVPPUnit(ctx, old.unit, vppReadsAtStart)
	}
	if err == nil {
		err = endVPPProcess(ctx, old.process.kill, old.process.exit, unusableVPPExitTimeout)
	}
	if err != nil {
		return old.cannotEnd(ctx, err)
	}
	return nil
}

// cannotEnd is the refusal beside an old VPP that Linux does not let Ze end. Like the one of
// unrecordedVPP it needs a person.
func (o oldVPP) cannotEnd(ctx context.Context, cause error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	pid := strconv.Itoa(o.record.PID)
	reason := singleLineReason(cause)
	why := "Ze starts no second VPP beside it, and goes on trying"
	if reason != "" {
		r, size := utf8.DecodeRuneInString(reason)
		why = string(unicode.ToUpper(r)) + reason[size:] + ". " + why
	}
	fix := "sudo kill -KILL " + pid
	if o.unit != "" {
		fix = "systemctl status " + o.unit
	}
	return &bundleRefusalError{
		Code:    codeDoctorVPPProcess,
		Message: "VPP cannot start: Ze cannot end the VPP that an earlier ze left running (process " + pid + ")",
		Why:     why,
		Fix:     fix,
		Cause:   cause,
	}
}

func singleLineReason(err error) string {
	if err == nil {
		return ""
	}
	if opErr, isOper := errors.AsType[*opererr.Error](err); isOper {
		reason := strings.TrimSpace(opErr.Problem())
		if inner := opErr.Unwrap(); inner != nil {
			if detail := singleLineError(inner); detail != "" {
				if reason != "" {
					return reason + ": " + detail
				}
				return detail
			}
		}
		return reason
	}
	return singleLineError(err)
}

func singleLineError(err error) string {
	if err == nil {
		return ""
	}
	return strings.Join(strings.Fields(err.Error()), " ")
}

// endVPPProcess ends a VPP through its pidfd and waits until the kernel proves its end. A
// process that ended already gets no signal.
func endVPPProcess(ctx context.Context, kill func() error, exit func() (ProcessExit, error), limit time.Duration) error {
	bounded, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	killed := false
	// limit ends this loop.
	for {
		proof, err := exit()
		if err != nil {
			return err
		}
		if proof != nil {
			return nil
		}
		if !killed {
			if err := kill(); err != nil && !errors.Is(err, syscall.ESRCH) {
				return fmt.Errorf("linux refused the signal: %w", err)
			}
			killed = true
		}
		if err := realWaitDuration(bounded, vppExitPollInterval); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("the process did not end within " + limit.String())
		}
	}
}

// endAdoptedVPP ends a VPP that Ze used and that is no child of it. The manager ends, so
// its context is over already and the wait has a limit of its own. Until that VPP is
// proven gone, nothing may be started in its place.
func endAdoptedVPP(ctx context.Context, lease *ProcessLease) error {
	err := endVPPProcess(context.WithoutCancel(ctx), lease.Kill, lease.Exit, adoptedVPPExitTimeout)
	if err == nil {
		return nil
	}
	return nativeCleanupError{cause: opererr.Wrap(err, "Ze cannot stop the VPP that it used",
		"The next start needs the sockets of this one.", processReportFix)}
}

// endRecordedVPP ends Ze's VPP for a commit, on a host without systemd. The manager ended
// the one that it used, so this one is a VPP that it did not use, as when VPP was disabled
// when this ze started.
func endRecordedVPP(ctx context.Context) error { return endOwnVPP(ctx, vppReadsAtStart) }

// vppStopsWithZe is why a stop of ze ends VPP.
const vppStopsWithZe = "VPP stops when Ze stops. This one runs on without Ze, and the next ze uses it or ends it."

// endVPPLeftByManager ends, when ze stops, the VPP that its manager left: the one in its
// systemd unit, and without systemd the one that the manager did not use yet, because it
// still waited for it or was adopting it. The manager MUST have ended.
//
// restarts says that ze announced a planned restart. Then a VPP in its unit forwards on
// until the next ze takes it over. Every other end of ze stops VPP, also one that was not
// announced, because nobody would control a VPP that is left. ze stops, so ctx is over
// already and each wait has a limit of its own.
func endVPPLeftByManager(restarts func() bool) vppStop {
	return func(ctx context.Context) error {
		ctx = context.WithoutCancel(ctx)
		if !vppUsesSystemdUnit() {
			return endOwnVPP(ctx, vppStopsWithZe)
		}
		if restarts() {
			return nil
		}
		return endVPPOfUnit(ctx)
	}
}

var expectedManifestSHA256Fn = defaultExpectedManifestSHA256

func defaultExpectedManifestSHA256() (string, error) {
	bundle, err := resolveVPPSource()
	if err != nil {
		return "", err
	}
	return bundle.manifestDigest()
}

func isOtherReleaseOutsideUnit(record StartRecord) (bool, error) {
	if record.ManifestSHA256 == "" {
		return false, nil
	}
	expected, err := expectedManifestSHA256Fn()
	if err != nil {
		return false, err
	}
	if expected == "" {
		return false, errors.New("expected VPP bundle manifest digest is empty")
	}
	return record.ManifestSHA256 != expected, nil
}

// endVPPOfUnit ends Ze's VPP on a host with systemd: through the unit that holds it, which
// after an upgrade can be the one of the release before, and through its process when no
// unit holds it. A VPP that is not Ze's own, or belongs to another Ze release outside a
// unit, is left alone.
func endVPPOfUnit(ctx context.Context) error {
	process, _, release, err := runningVPP()
	if err != nil {
		err = opererr.Wrap(err, "Ze cannot tell whether its VPP runs", vppStopsWithZe, processReportFix)
	}
	defer release()
	if process != nil {
		unit, cgroupErr := zeVPPUnitOf(process)
		if unit != "" {
			return stopVPPUnit(ctx, unit, vppStopsWithZe)
		}
		if !processGone(process) {
			startRecordPath := vppStartFiles{dir: vppRunDir()}.path(vppStartRecordFile)
			if record, recErr := readStartRecord(startRecordPath); recErr == nil &&
				record.PidfdInode == process.identity.inode {
				otherRelease, checkErr := isOtherReleaseOutsideUnit(record)
				if checkErr != nil {
					own, nameErr := resolveVPPUnitName()
					checkErr = opererr.Wrap(checkErr, "Ze cannot tell whether the outside-unit VPP belongs to this release", vppStopsWithZe, processReportFix)
					if nameErr != nil {
						return errors.Join(err, checkErr)
					}
					return errors.Join(err, checkErr, stopVPPUnit(ctx, own, vppStopsWithZe))
				}
				if otherRelease {
					own, nameErr := resolveVPPUnitName()
					cgroup, _ := peerCgroupFn(process) //nolint:errcheck // Best-effort diagnostic detail.
					pid := record.PID
					if p, pErr := process.pid(); pErr == nil && p > 0 {
						pid = p
					}
					found := peerIdentityClassification{
						verdict: peerIdentityNotOurs,
						record:  record,
						pid:     pid,
						cgroup:  cgroup,
					}
					msg, fix, detail := formatNotOursDiagnostic(found, "", startRecordPath, own, errManifestDigestMismatch)
					report.RaiseWarningFix(processReportSource, doctorVPPNotOursCode, componentVPP, msg, fix, detail)
					logger().Warn("vpp: leaving outside-unit VPP of another Ze release running on stop",
						"code", doctorVPPNotOursCode, "fix", fix, "pid", pid, "manifest", record.ManifestSHA256)
					if nameErr != nil {
						return err
					}
					return errors.Join(err, stopVPPUnit(ctx, own, vppStopsWithZe))
				}
			}
			if cgroupErr != nil {
				logger().Warn("vpp: Ze cannot read which unit holds its VPP, and ends the process",
					"code", codeDoctorVPPProcess, "fix", processReportFix, "error", cgroupErr)
			}
			return endOwnVPP(ctx, vppStopsWithZe)
		}
	}
	// A VPP that only begins to load has no record yet, and its unit ends it too.
	own, nameErr := resolveVPPUnitName()
	if nameErr != nil {
		return err // This ze started no unit.
	}
	return errors.Join(err, stopVPPUnit(ctx, own, vppStopsWithZe))
}

// endOwnVPP ends the VPP that runningOwnVPP finds, and answers once it is gone. why tells
// the operator what it means when that fails.
func endOwnVPP(ctx context.Context, why string) error {
	process, record, err := runningOwnVPP(vppStartFiles{dir: vppRunDir()}.path(vppStartRecordFile))
	if err != nil {
		return opererr.Wrap(err, "Ze cannot tell whether the VPP of an earlier ze still runs", why, processReportFix)
	}
	if process == nil {
		return nil
	}
	defer func() { _ = process.release() }()
	if err := endVPPProcess(ctx, process.kill, process.exit, adoptedVPPExitTimeout); err != nil {
		pid := strconv.Itoa(record.PID)
		return opererr.Wrap(err, "Ze cannot end the VPP that runs (process "+pid+")", why, "sudo kill -KILL "+pid)
	}
	return nil
}

// RestartCommand answers the command that restarts the VPP of this host, for a finding of a
// component that programs VPP. It reads the host and changes nothing. Safe for concurrent use.
func RestartCommand() string { return vppRestartCommand("") }

// vppRestartCommand answers the command that restarts VPP. unit is empty without systemd,
// and in ze doctor, whose own process has to ask the host.
func vppRestartCommand(unit string) string {
	if unit == "" {
		if !vppUsesSystemdUnit() {
			return "ze request restart"
		}
		resolved, err := resolveVPPUnitName()
		if err != nil {
			return "sudo systemctl restart 'ze-vpp@*.service'"
		}
		unit = resolved
	}
	return "sudo systemctl restart " + unit
}

// moveIntoUnitCommand answers the command that ends the VPP of pid, which runs outside
// unit, and then starts unit. To restart the unit alone would leave that VPP running
// beside the new one.
func moveIntoUnitCommand(pid int, cgroup, unit string) string {
	start := "sudo systemctl start " + unit
	if other := zeVPPUnitOfCgroup(cgroup); other != "" && other != unit {
		return "sudo systemctl stop " + other + " && " + start
	}
	if pid <= 0 {
		return start
	}
	number := strconv.Itoa(pid)
	return "sudo kill " + number + " && tail --pid=" + number + " -f /dev/null && " + start
}
