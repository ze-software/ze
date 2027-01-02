// Design: docs/research/vpp-deployment-reference.md -- VPP systemd peer identity verification and outside-unit pidfd retirement.

package vpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/systemdunit"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type peerIdentityVerdict uint8

const (
	peerIdentityInUnit peerIdentityVerdict = iota + 1
	peerIdentityOutsideUnit
	peerIdentityOtherRelease
	peerIdentityNotOurs
	// peerIdentityUnrecorded is Ze's own VPP by the start lock, with a start record that
	// cannot be read. Ze does not use it, and does not end it.
	peerIdentityUnrecorded
)

type peerIdentityClassification struct {
	verdict   peerIdentityVerdict
	record    StartRecord
	otherUnit string
	pid       int
	cgroup    string
}

var (
	errManifestDigestMismatch = errors.New("start record bundle manifest digest does not match this Ze build")
	classifyPeerIdentityFn    = classifyPeerIdentity
	peerInUnitFn              = defaultPeerInSystemdUnit
	peerOtherReleaseUnitFn    = defaultPeerInOtherReleaseUnit
	peerCgroupFn              = bestEffortPeerCgroup
	terminateWitnessFn        = terminateWitnessByPidfd
	startVPPUnitFn            = defaultStartVPPUnit
	stopVPPUnitFn             = defaultStopVPPUnit
	connectVPPOnceFn          = connectVPPOnce
)

// bindUnitProcess matches the current connected Unix socket peer against
// expectedIdentity captured during connection setup.
func (c *Connector) bindUnitProcess(ctx context.Context, expectedIdentity processIdentity) (managedConnection, error) {
	if ctx == nil {
		return managedConnection{}, errors.New("vpp: unit peer check requires a context")
	}
	if err := ctx.Err(); err != nil {
		return managedConnection{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	peer, err := c.processForGenerationLocked(c.generation)
	if err != nil {
		return managedConnection{}, err
	}
	if peer.identity != expectedIdentity {
		return managedConnection{}, errors.New("vpp: API socket peer changed before binding")
	}
	if err := peer.alive(); err != nil {
		return managedConnection{}, err
	}
	return managedConnection{connector: c.identity, generation: c.generation, physical: peer.identity}, nil
}

func (c *Connector) currentPeerWitness() (*processWitness, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.processForGenerationLocked(c.generation)
}

func (c *Connector) retainCurrentPeer() (*ProcessLease, *processWitness, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	peer, err := c.processForGenerationLocked(c.generation)
	if err != nil {
		return nil, nil, err
	}
	lease, err := peer.retain()
	if err != nil {
		return nil, nil, err
	}
	return lease, peer, nil
}

func classifyPeerIdentity(peer *processWitness, startRecordPath, expectedManifestSHA256, expectedUnit string) (peerIdentityClassification, error) {
	if peer == nil {
		return peerIdentityClassification{verdict: peerIdentityNotOurs}, errors.New("API peer has no retained pidfd witness")
	}
	peerPID := 0
	if pid, pidErr := peer.pid(); pidErr == nil && pid > 0 {
		peerPID = pid
	}
	peerCG, _ := peerCgroupFn(peer)
	rec, err := readStartRecord(startRecordPath)
	if err != nil {
		return classifyWithoutRecord(peer, startRecordPath, peerIdentityClassification{
			verdict: peerIdentityNotOurs,
			pid:     peerPID,
			cgroup:  peerCG,
		}, err)
	}
	if peerPID <= 0 {
		peerPID = rec.PID
	}
	if rec.PidfdInode == 0 {
		return peerIdentityClassification{
			verdict: peerIdentityNotOurs,
			record:  rec,
			pid:     peerPID,
			cgroup:  peerCG,
		}, fmt.Errorf("peer pidfd inode %d does not match start record %d", peer.identity.inode, rec.PidfdInode)
	}
	if rec.PidfdInode != peer.identity.inode {
		return peerIdentityClassification{
			verdict: peerIdentityNotOurs,
			record:  rec,
			pid:     peerPID,
			cgroup:  peerCG,
		}, fmt.Errorf("peer pidfd inode %d does not match start record %d", peer.identity.inode, rec.PidfdInode)
	}
	if strings.TrimSpace(expectedManifestSHA256) == "" {
		return peerIdentityClassification{
			verdict: peerIdentityNotOurs,
			record:  rec,
			pid:     peerPID,
			cgroup:  peerCG,
		}, errManifestDigestMismatch
	}
	if rec.ManifestSHA256 != expectedManifestSHA256 {
		if expectedUnit == "" {
			// Without systemd the record alone proves it: only `ze vpp bundle exec` writes
			// the identity of its own process there.
			return peerIdentityClassification{
				verdict: peerIdentityOtherRelease,
				record:  rec,
				pid:     peerPID,
				cgroup:  peerCG,
			}, nil
		}
		if otherUnit, isOther, otherErr := peerOtherReleaseUnitFn(peer, rec, expectedUnit); otherErr == nil && isOther {
			return peerIdentityClassification{
				verdict:   peerIdentityOtherRelease,
				record:    rec,
				otherUnit: otherUnit,
				pid:       peerPID,
				cgroup:    peerCG,
			}, nil
		}
		return peerIdentityClassification{
			verdict: peerIdentityNotOurs,
			record:  rec,
			pid:     peerPID,
			cgroup:  peerCG,
		}, errManifestDigestMismatch
	}
	if expectedUnit == "" {
		return peerIdentityClassification{
			verdict: peerIdentityInUnit,
			record:  rec,
			pid:     peerPID,
			cgroup:  peerCG,
		}, nil
	}
	inUnit, cgroup, err := peerInUnitFn(peer, expectedUnit)
	if err != nil {
		return peerIdentityClassification{
			verdict: peerIdentityOutsideUnit,
			record:  rec,
			pid:     peerPID,
			cgroup:  cgroup,
		}, err
	}
	if !inUnit {
		return peerIdentityClassification{
			verdict: peerIdentityOutsideUnit,
			record:  rec,
			pid:     peerPID,
			cgroup:  cgroup,
		}, nil
	}
	return peerIdentityClassification{
		verdict: peerIdentityInUnit,
		record:  rec,
		pid:     peerPID,
		cgroup:  cgroup,
	}, nil
}

// classifyWithoutRecord answers found, which is not Ze's, unless peer holds the start lock:
// only a start command of Ze takes it. unreadable says why there is no start record, and is
// a part of every answer.
func classifyWithoutRecord(peer *processWitness, startRecordPath string, found peerIdentityClassification,
	unreadable error) (peerIdentityClassification, error) {
	holder, pid, err := lockedVPP(startRecordPath)
	if err != nil {
		return found, fmt.Errorf("%w, and Ze cannot tell who holds the start lock: %w", unreadable, err)
	}
	if holder == nil {
		return found, unreadable
	}
	if holder.identity == peer.identity {
		found.verdict, found.pid = peerIdentityUnrecorded, pid
	}
	if err := holder.release(); err != nil {
		return found, errors.Join(unreadable, err)
	}
	return found, unreadable
}

func defaultStartVPPUnit(ctx context.Context, unitName string) error {
	return systemdunit.Start(ctx, unitName)
}

func defaultStopVPPUnit(ctx context.Context, unitName string) error {
	return systemdunit.Stop(ctx, unitName)
}

func terminateWitnessByPidfd(w *processWitness) error {
	if w == nil {
		return errors.New("vpp: process witness is nil")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.references == 0 {
		return io.ErrClosedPipe
	}
	return terminatePeerDescriptor(w.descriptor)
}

func appendPeerCgroupOrUnit(tb *textbuf.Buffer, c peerIdentityClassification) {
	if c.otherUnit != "" {
		tb.Str(", unit ").Str(c.otherUnit)
		if c.cgroup != "" {
			tb.Str(" (cgroup ").Str(c.cgroup).Byte(')')
		}
		return
	}
	if c.cgroup == "" {
		return
	}
	tb.Str(", cgroup ").Str(c.cgroup)
	if unit, ok := systemdunit.UnitFromCgroupPath(c.cgroup); ok && unit != "" {
		tb.Str(" (unit ").Str(unit).Byte(')')
	}
}

func formatOutsideUnitDiagnostic(c peerIdentityClassification, unitName, apiSocket string, cause error) (msg, fix string, detail map[string]any) {
	var tb textbuf.Buffer
	tb.Str("Ze's VPP process")
	if c.pid > 0 {
		tb.Str(" (PID ").Int(int64(c.pid)).Byte(')')
	}
	if strings.TrimSpace(apiSocket) != "" {
		tb.Str(" on ").Str(apiSocket)
	}
	tb.Str(" matches Ze's start-record and bundle manifest digest")
	appendPeerCgroupOrUnit(&tb, c)
	tb.Str(", outside expected unit ").Str(unitName).
		Str("; its running configuration may be out of date, and Ze uses it while healthy and will terminate it via retained pidfd on failure to start ").
		Str(unitName)

	fix = moveIntoUnitCommand(c.pid, c.cgroup, unitName)
	errDetail := ""
	if cause != nil {
		errDetail = cause.Error()
	}
	detail = map[string]any{
		reportDetailErrorKey: errDetail,
		"unit":               unitName,
	}
	if c.pid > 0 {
		detail["pid"] = c.pid
	}
	if c.cgroup != "" {
		detail["cgroup"] = c.cgroup
	}
	return tb.String(), fix, detail
}

func formatNotOursDiagnostic(c peerIdentityClassification, apiSocket, startRecordPath, unitName string, cause error) (msg, fix string, detail map[string]any) {
	var tb textbuf.Buffer
	tb.Str(vppNotOursTitle)
	if c.pid > 0 {
		tb.Str(" (PID ").Int(int64(c.pid)).Byte(')')
	}
	if strings.TrimSpace(apiSocket) != "" {
		tb.Str(" on ").Str(apiSocket)
	}
	appendPeerCgroupOrUnit(&tb, c)
	if strings.TrimSpace(startRecordPath) != "" {
		tb.Str(", start-record ").Str(startRecordPath)
		if c.record.ManifestSHA256 == "" {
			tb.Str(" unavailable or mismatched")
		} else {
			tb.Str(" (manifest digest ").Str(c.record.ManifestSHA256).Byte(')')
		}
	}
	tb.Str("; the VPP backend is paused and Ze never programs or signals a foreign VPP")

	var fixBuf textbuf.Buffer
	if unit, ok := systemdunit.UnitFromCgroupPath(c.cgroup); ok && unit != "" {
		fixBuf.Str("sudo systemctl stop ").Str(unit)
		if strings.TrimSpace(unitName) != "" {
			fixBuf.Str(" && sudo systemctl restart ").Str(unitName)
		}
	} else {
		fixBuf.Str("Stop the foreign VPP process")
		if c.pid > 0 {
			fixBuf.Str(" (PID ").Int(int64(c.pid)).Byte(')')
		}
		if strings.TrimSpace(apiSocket) != "" {
			fixBuf.Str(" listening on ").Str(apiSocket)
		}
		if strings.TrimSpace(unitName) != "" {
			fixBuf.Str(" and restart ").Str(unitName)
		}
	}

	errDetail := ""
	if cause != nil {
		errDetail = cause.Error()
	}
	detail = map[string]any{
		reportDetailErrorKey: errDetail,
		"socket":             apiSocket,
	}
	if c.pid > 0 {
		detail["pid"] = c.pid
	}
	if c.cgroup != "" {
		detail["cgroup"] = c.cgroup
	}
	if strings.TrimSpace(startRecordPath) != "" {
		detail["start-record"] = startRecordPath
	}
	return tb.String(), fixBuf.String(), detail
}

func (m *VPPManager) effectiveStartRecordPath() string {
	if strings.TrimSpace(m.startRecordPath) != "" {
		return m.startRecordPath
	}
	return filepath.Join(m.confDir, vppStartRecordFile)
}

func (m *VPPManager) runOnceSystemdUnit(ctx context.Context) error {
	lg := logger()
	startedByUs := false
	var probeErr error
	if _, statErr := os.Stat(m.settings.APISocket); statErr == nil {
		probeCtx, probeCancel := context.WithTimeout(ctx, 2*time.Second)
		probeErr = m.connector.Connect(probeCtx, 1, 200*time.Millisecond)
		probeCancel()
	} else {
		probeErr = statErr
	}
	if probeErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := startVPPUnitFn(ctx, m.unitName); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("start VPP systemd unit %s: %w", m.unitName, err)
		}
		startedByUs = true
		connectCtx, connectCancel := context.WithTimeout(ctx, 30*time.Second)
		defer connectCancel()
		if err := m.connector.Connect(connectCtx, 10, time.Second); err != nil {
			cleanup := stopVPPUnitFn(context.Background(), m.unitName)
			m.connector.Close()
			if cleanup == nil && err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err identity is clean cancellation.
				return err
			}
			return errors.Join(fmt.Errorf("connect: %w", err), cleanup)
		}
	}

	peer, err := m.connector.currentPeerWitness()
	if err != nil {
		if startedByUs {
			_ = stopVPPUnitFn(context.Background(), m.unitName)
		}
		m.connector.Close()
		return err
	}

	classification, classifyErr := classifyPeerIdentityFn(peer, m.effectiveStartRecordPath(), m.manifestSHA256, m.unitName)
	switch classification.verdict {
	case peerIdentityNotOurs:
		msg, fix, detail := formatNotOursDiagnostic(classification, m.settings.APISocket, m.effectiveStartRecordPath(), m.unitName, classifyErr)
		report.RaiseWarningFix(processReportSource, doctorVPPNotOursCode, componentVPP, msg, fix, detail)
		lg.Warn("vpp: refusing foreign VPP on API socket",
			"code", doctorVPPNotOursCode, "fix", fix, "socket", m.settings.APISocket, "pid", classification.pid, "error", classifyErr)
		m.connector.Close()
		return &bundleRefusalError{
			Code:    doctorVPPNotOursCode,
			Message: msg,
			Fix:     fix,
			Cause:   classifyErr,
		}
	case peerIdentityUnrecorded:
		m.connector.Close()
		refusal := m.unrecordedVPP(classification, classifyErr)
		raiseBundleRefusalReport(refusal)
		return refusal
	case peerIdentityOutsideUnit:
		msg, fix, detail := formatOutsideUnitDiagnostic(classification, m.unitName, m.settings.APISocket, classifyErr)
		report.RaiseWarningFix(processReportSource, doctorVPPOutsideUnitCode, componentVPP, msg, fix, detail)
		lg.Warn("vpp: Ze VPP running outside expected systemd unit, using until failure",
			"code", doctorVPPOutsideUnitCode, "fix", fix, "unit", m.unitName, "pid", classification.pid, "cgroup", classification.cgroup)
	case peerIdentityInUnit, peerIdentityOtherRelease:
		report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
		report.ClearWarning(processReportSource, doctorVPPOutsideUnitCode, componentVPP)
	default:
		report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
		report.ClearWarning(processReportSource, doctorVPPOutsideUnitCode, componentVPP)
	}

	verdict := classification.verdict
	lg.Info("vpp: GoVPP connected", "socket", m.settings.APISocket, "unit", m.unitName)
	owned, err := m.connector.bindUnitProcess(ctx, peer.identity)
	if err != nil {
		if verdict == peerIdentityInUnit {
			_ = stopVPPUnitFn(context.Background(), m.unitName)
		}
		m.connector.Close()
		return err
	}

	statsGeneration, statsGenerationErr := m.connector.ConnectionGeneration()
	stats, err := m.activateManagedRuntime(ctx, owned, func(path string) (runtimeStatsClient, error) {
		if statsGenerationErr != nil {
			return nil, statsGenerationErr
		}
		return connectStats(path, m.connector, statsGeneration)
	})
	if err != nil {
		var cleanup error
		if verdict == peerIdentityInUnit {
			cleanup = stopVPPUnitFn(context.Background(), m.unitName)
		}
		m.connector.retireManagedConnection(owned)
		if cleanup == nil {
			return err
		}
		return errors.Join(err, cleanup)
	}
	defer m.retireReadiness()

	loss, lossErr := m.connector.ConnectionLoss()
	var waitErr error
	if lossErr != nil {
		waitErr = lossErr
	} else {
		waitErr = waitVPPConnection(ctx, nil, loss)
	}
	if stats != nil {
		stats.Close()
	}

	var stopErr error
	if ctx.Err() == nil {
		if verdict == peerIdentityOutsideUnit {
			stopErr = terminateWitnessFn(peer)
			if stopErr == nil {
				waitPeerExited(peer, 2*time.Second)
			}
		} else {
			stopErr = stopVPPUnitFn(context.Background(), m.unitName)
		}
	}
	m.connector.retireManagedConnection(owned)
	if stopErr != nil {
		return errors.Join(waitErr, stopErr)
	}
	if waitErr == ctx.Err() { //nolint:errorlint // Only exact ctx.Err identity is clean cancellation.
		return waitErr
	}
	if waitErr == nil {
		return errors.New("vpp unit connection ended")
	}
	return fmt.Errorf("vpp unit exited: %w", waitErr)
}

func waitPeerExited(peer *processWitness, timeout time.Duration) {
	if peer == nil {
		return
	}
	deadline := time.Now().Add(timeout)
	for {
		proof, err := peer.exit()
		if err != nil {
			return
		}
		if proof != nil {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
