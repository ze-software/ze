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
)

type peerIdentityVerdict uint8

const (
	peerIdentityInUnit peerIdentityVerdict = iota + 1
	peerIdentityOutsideUnit
	peerIdentityOtherRelease
	peerIdentityNotOurs
)

type peerIdentityClassification struct {
	verdict   peerIdentityVerdict
	record    StartRecord
	otherUnit string
	pid       int
	cgroup    string
}

var (
	classifyUnitPeerFn     = classifyUnitPeer
	classifyPeerIdentityFn = classifyPeerIdentity
	peerInUnitFn           = defaultPeerInSystemdUnit
	peerOtherReleaseUnitFn = defaultPeerInOtherReleaseUnit
	peerCgroupFn           = bestEffortPeerCgroup
	terminateWitnessFn     = terminateWitnessByPidfd
	startVPPUnitFn         = defaultStartVPPUnit
	stopVPPUnitFn          = defaultStopVPPUnit
	connectVPPOnceFn       = connectVPPOnce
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

func classifyUnitPeer(peer *processWitness, startRecordPath, expectedManifestSHA256, expectedUnit string) (peerIdentityVerdict, StartRecord, error) {
	classification, err := classifyPeerIdentity(peer, startRecordPath, expectedManifestSHA256, expectedUnit)
	return classification.verdict, classification.record, err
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
		return peerIdentityClassification{
			verdict: peerIdentityNotOurs,
			pid:     peerPID,
			cgroup:  peerCG,
		}, err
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
		}, errors.New("start record bundle manifest digest does not match this Ze build")
	}
	if rec.ManifestSHA256 != expectedManifestSHA256 {
		if expectedUnit != "" {
			if otherUnit, isOther, otherErr := peerOtherReleaseUnitFn(peer, rec, expectedUnit); otherErr == nil && isOther {
				return peerIdentityClassification{
					verdict:   peerIdentityOtherRelease,
					record:    rec,
					otherUnit: otherUnit,
					pid:       peerPID,
					cgroup:    peerCG,
				}, nil
			}
		}
		return peerIdentityClassification{
			verdict: peerIdentityNotOurs,
			record:  rec,
			pid:     peerPID,
			cgroup:  peerCG,
		}, errors.New("start record bundle manifest digest does not match this Ze build")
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

	verdict, _, classifyErr := classifyUnitPeerFn(peer, m.effectiveStartRecordPath(), m.manifestSHA256, m.unitName)
	switch verdict {
	case peerIdentityNotOurs:
		msg := vppNotOursTitle
		fix := "Stop the foreign VPP listening on " + m.settings.APISocket + " and restart " + m.unitName
		errDetail := ""
		if classifyErr != nil {
			errDetail = classifyErr.Error()
		}
		report.RaiseWarningFix(processReportSource, doctorVPPNotOursCode, componentVPP,
			msg, fix, map[string]any{reportDetailErrorKey: errDetail})
		lg.Warn("vpp: refusing foreign VPP on API socket",
			"code", doctorVPPNotOursCode, "fix", fix, "socket", m.settings.APISocket, "error", classifyErr)
		m.connector.Close()
		return &bundleRefusalError{
			Code:    doctorVPPNotOursCode,
			Message: msg,
			Fix:     fix,
			Cause:   classifyErr,
		}
	case peerIdentityOutsideUnit:
		msg := "Ze's VPP process is running outside " + m.unitName
		fix := "Restart VPP through systemd: sudo systemctl restart " + m.unitName
		errDetail := ""
		if classifyErr != nil {
			errDetail = classifyErr.Error()
		}
		report.RaiseWarningFix(processReportSource, doctorVPPOutsideUnitCode, componentVPP,
			msg, fix, map[string]any{reportDetailErrorKey: errDetail})
		lg.Warn("vpp: Ze VPP running outside expected systemd unit, using until failure",
			"code", doctorVPPOutsideUnitCode, "fix", fix, "unit", m.unitName)
	case peerIdentityInUnit, peerIdentityOtherRelease:
		report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
		report.ClearWarning(processReportSource, doctorVPPOutsideUnitCode, componentVPP)
	default:
		report.ClearWarning(processReportSource, doctorVPPNotOursCode, componentVPP)
		report.ClearWarning(processReportSource, doctorVPPOutsideUnitCode, componentVPP)
	}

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
