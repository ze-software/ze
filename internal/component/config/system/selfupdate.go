//go:build ze_distro

// Design: docs/architecture/appliance/self-update.md -- download, verify, stage, restart logic

package system

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/diskspace"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/fetch"
	"github.com/ze-software/ze/internal/core/identity"
	"github.com/ze-software/ze/internal/core/installlayout"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/pkg/zefs"
)

const (
	reportFieldAction     = "action"
	reportFieldNewVersion = "new-ver"
)

const (
	selfUpdateSource  = "system"
	selfUpdateSubject = "firmware"

	updateHistoryPersistFix    = "ze show data check"
	updateHistoryPersistWindow = time.Minute
	fixRollback                = "update system firmware rollback"

	downloadMaxBytes = 500 << 20 // 500 MB hard cap
	historyMaxEvents = 20
	drainDelay       = 5 * time.Second

	statusStaged             = "staged"
	statusComplete           = "complete"
	statusWaitingMaintenance = "waiting for maintenance window"
	statusChecksumMismatch   = "error: checksum mismatch"

	updateResultSuccess            = "success"
	updateResultFail               = "failed-signature"
	updateResultFailedDownload     = "failed-download"
	updateResultFailedChecksum     = "failed-checksum"
	updateResultFailedStage        = "failed-stage"
	updateResultConfigIncompatible = "failed-config-incompatible"
	updateResultBlockedMinVersion  = "blocked-minimum-version"
)

// updateConfigAuthority holds the daemon's active configuration authority for
// pre-upgrade validation of a staged release binary.
type updateConfigAuthority struct {
	configFilePath  string
	readConfigBytes func() ([]byte, error)
	configDir       string
	cliPlugins      []string
}

// selfUpdater extends UpdateChecker with signed download/verify/stage/restart logic.
type selfUpdater struct {
	url      string
	interval time.Duration
	client   *http.Client
	running  string
	flavor   string

	cfg SelfUpdateConfig

	mu               sync.RWMutex
	status           UpdateStatus
	downloadStatus   string
	downloadSHA256   string
	stagedVersion    string
	stagedPath       string
	serverPaused     bool
	heldVersion      string
	verifiedTempPath string

	spreadDelay     map[string]time.Duration
	spreadFirstSeen map[string]time.Time

	history   []UpdateEvent
	historyMu sync.Mutex

	targetPath   string
	zeHome       string
	launcherPath string
	identity     string

	cancel context.CancelFunc
	done   chan struct{}

	store              identity.Storage
	configAuthority    updateConfigAuthority
	restartFunc        func(launcherPath string, environ []string) error
	verifyBinaryFunc   func(ctx context.Context, binPath, expectedRelease string) error
	validateConfigFunc func(ctx context.Context, stagedBin, expectedRelease string) error
	unpackVPPFunc      func(ctx context.Context, stagedBin, stagingDir, expectedRelease string) error
	nowFunc            func() time.Time
	identityFunc       func() string
	restartDrainDelay  time.Duration
}

// newSelfUpdater creates a self-updater. Call Start to begin.
// sourceAddress must be an IP address or "auto" matching the URL host family.
// The opts parameter supplies optional identity storage and active
// configuration authority for pre-upgrade validation.
func newSelfUpdater(url, sourceAddress string, intervalSecs uint32, cfg SelfUpdateConfig, opts BackendOptions) (*selfUpdater, error) {
	client, err := newUpdateClientFrom(url, sourceAddress)
	if err != nil {
		return nil, err
	}
	return &selfUpdater{
		url:              url,
		interval:         time.Duration(intervalSecs) * time.Second,
		client:           client,
		cfg:              cfg,
		done:             make(chan struct{}),
		spreadDelay:      make(map[string]time.Duration),
		spreadFirstSeen:  make(map[string]time.Time),
		restartFunc:      defaultRestart,
		verifyBinaryFunc: defaultVerifyStagedBinary,
		nowFunc:          time.Now,
		store:            opts.IdentityStore,
		configAuthority: updateConfigAuthority{
			configFilePath:  opts.ConfigFilePath,
			readConfigBytes: opts.ReadConfigBytes,
			configDir:       opts.ConfigDir,
			cliPlugins:      slices.Clone(opts.CLIPlugins),
		},
		restartDrainDelay: drainDelay,
	}, nil
}

func defaultRestart(launcherPath string, environ []string) error {
	argv := make([]string, len(os.Args))
	copy(argv, os.Args)
	if len(argv) > 0 {
		argv[0] = launcherPath
	} else {
		argv = []string{launcherPath}
	}
	return crashlog.Exec(launcherPath, argv, environ)
}

// Start begins the periodic check loop.
func (su *selfUpdater) Start(ctx context.Context) {
	ctx, su.cancel = context.WithCancel(ctx)
	su.resolveTarget()
	su.resolveIdentity()
	su.cleanStaleTempFiles()
	su.loadHistory()
	go su.run(ctx)
}

// Stop halts the updater and waits for the goroutine to exit.
func (su *selfUpdater) Stop() {
	if su.cancel != nil {
		su.cancel()
	}
	<-su.done
}

// Status returns the current update status (compatible with UpdateChecker).
func (su *selfUpdater) Status() UpdateStatus {
	su.mu.RLock()
	defer su.mu.RUnlock()
	return su.status
}

// extendedStatus returns the full self-update status.
func (su *selfUpdater) extendedStatus() ExtendedUpdateStatus {
	su.mu.RLock()
	defer su.mu.RUnlock()
	return ExtendedUpdateStatus{
		UpdateStatus:   su.status,
		DownloadStatus: su.downloadStatus,
		DownloadSHA256: su.downloadSHA256,
		StagedVersion:  su.stagedVersion,
		StagedPath:     su.stagedPath,
		RestartPolicy:  su.restartPolicy(),
		ServerPaused:   su.serverPaused,
		HeldVersion:    su.heldVersion,
	}
}

// History returns the update event history.
func (su *selfUpdater) History() []UpdateEvent {
	su.historyMu.Lock()
	defer su.historyMu.Unlock()
	out := make([]UpdateEvent, len(su.history))
	copy(out, su.history)
	return out
}

func (su *selfUpdater) restartPolicy() string {
	if su.cfg.RestartImmediate {
		return "immediate"
	}
	if su.cfg.RestartTime != "" {
		var tb textbuf.Buffer
		return tb.Str("time ").Str(su.cfg.RestartTime).String()
	}
	return "manual"
}

func (su *selfUpdater) run(ctx context.Context) {
	defer close(su.done)
	su.check(ctx)

	ticker := time.NewTicker(su.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			report.ClearWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject)
			report.ClearWarning(selfUpdateSource, codeUpdateSignatureInvalid, selfUpdateSubject)
			return
		case <-ticker.C:
			su.check(ctx)
		}
	}
}

// envRunningVersion lets a functional test drive the updater on an unstamped
// daemon. The suite's DUT build carries no version ldflags on purpose (`ze
// show version` prints "ze dev", internal/le/test/functional/binaries.go), and
// isNewerRelease refuses every comparison against "dev", so without this
// override no event is ever recorded and the history consumer cannot be
// observed.
const envRunningVersion = "ze.test.update.running.version"

var _ = env.MustRegister(env.EnvEntry{Key: envRunningVersion, Type: "string", Description: "Override the running release the self-updater compares against (tests)"})

func (su *selfUpdater) runningVersion() string {
	if su.running != "" {
		return su.running
	}
	if v := env.Get(envRunningVersion); v != "" {
		return v
	}
	return version.Release()
}

func (su *selfUpdater) runningFlavor() string {
	if su.flavor != "" {
		return su.flavor
	}
	return version.Flavor()
}

func (su *selfUpdater) check(ctx context.Context) {
	logger := slogutil.Logger("update.apply")
	running := su.runningVersion()

	verified, errKind, err := su.fetchManifest(ctx)
	if err != nil {
		if errKind == manifestErrSignature {
			logger.Warn("manifest signature verification failed",
				"code", codeUpdateSignatureInvalid, "url", redact.URL(su.url), "error", err)
			su.recordEvent(running, "", updateResultFail)
			report.ClearWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject)
			raiseSignatureInvalidWarning(err)
		} else {
			logger.Warn("fetch failed",
				"code", codeUpdateCheckUnreachable, "url", redact.URL(su.url), "error", err)
		}
		su.mu.Lock()
		su.status = UpdateStatus{
			LastCheck:      su.nowFunc(),
			RunningVersion: running,
			LastError:      err.Error(),
		}
		su.downloadStatus = ""
		su.mu.Unlock()
		return
	}

	report.ClearWarning(selfUpdateSource, codeUpdateSignatureInvalid, selfUpdateSubject)
	stmt := verified.statement
	available := isNewerRelease(stmt.Version, running)

	su.mu.Lock()
	su.status = UpdateStatus{
		LastCheck:             su.nowFunc(),
		RunningVersion:        running,
		RemoteVersion:         stmt.Version,
		UpdateAvailable:       available,
		SigningKeyFingerprint: verified.signer.Fingerprint(),
	}
	su.serverPaused = verified.paused
	su.mu.Unlock()

	if !available {
		report.ClearWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject)
		su.mu.Lock()
		su.downloadStatus = ""
		su.mu.Unlock()
		return
	}

	if verified.paused {
		su.mu.Lock()
		su.downloadStatus = "paused by server"
		su.mu.Unlock()
		report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
			"update available ("+stmt.Version+"), paused by server",
			map[string]any{reportFieldRemoteVersion: stmt.Version, reportFieldRunningVersion: running, "paused": true})
		return
	}

	if !su.cfg.AutoApply {
		report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
			"newer firmware available: "+stmt.Version+" (running "+running+")",
			map[string]any{reportFieldRemoteVersion: stmt.Version, reportFieldRunningVersion: running})
		return
	}

	if stmt.MinimumVersion != "" && isNewerRelease(stmt.MinimumVersion, running) {
		su.mu.Lock()
		var tb textbuf.Buffer
		su.downloadStatus = tb.Str("error: upgrade requires intermediate version ").Str(stmt.MinimumVersion).String()
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, updateResultBlockedMinVersion)
		report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
			"upgrade to "+stmt.Version+" requires intermediate version "+stmt.MinimumVersion+" first",
			map[string]any{reportFieldRemoteVersion: stmt.Version, reportFieldRunningVersion: running, "minimum": stmt.MinimumVersion})
		return
	}

	su.mu.RLock()
	heldVer := su.heldVersion
	heldTemp := su.verifiedTempPath
	su.mu.RUnlock()

	if heldVer == stmt.Version && heldTemp != "" {
		if fileExists(heldTemp) {
			su.attemptStage(ctx, verified, running)
			return
		}
		su.mu.Lock()
		su.heldVersion = ""
		su.verifiedTempPath = ""
		su.mu.Unlock()
	}

	if heldVer != "" && heldVer != stmt.Version && heldTemp != "" {
		os.Remove(heldTemp) //nolint:errcheck // best-effort cleanup of superseded temp
		su.mu.Lock()
		su.heldVersion = ""
		su.verifiedTempPath = ""
		su.downloadStatus = ""
		su.mu.Unlock()
	}

	if su.cfg.Spread > 0 {
		delay := su.computeSpreadDelay(stmt.Version)
		firstSeen := su.getFirstSeen(stmt.Version)
		elapsed := su.nowFunc().Sub(firstSeen)
		if elapsed < delay {
			su.mu.Lock()
			su.downloadStatus = "waiting for spread"
			su.mu.Unlock()
			report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
				"update available ("+stmt.Version+"), waiting for spread delay",
				map[string]any{reportFieldRemoteVersion: stmt.Version, reportFieldRunningVersion: running})
			return
		}
	}

	su.download(ctx, verified, running)
}

func (su *selfUpdater) download(ctx context.Context, verified verifiedManifest, running string) {
	logger := slogutil.Logger("update.apply")
	stmt := verified.statement

	su.mu.Lock()
	su.downloadStatus = "downloading"
	su.mu.Unlock()

	downloadURL, err := su.resolveDownloadURL(verified.downloadURL)
	if err != nil {
		logger.Warn("download URL error", "code", codeUpdateCheckUnreachable, "error", err)
		su.mu.Lock()
		var tb textbuf.Buffer
		su.downloadStatus = tb.Str("error: ").Err(err).String()
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, updateResultFailedDownload)
		return
	}

	if err := su.checkDiskSpace(stmt.Size); err != nil {
		logger.Warn("disk space check failed", "code", codeUpdateCheckUnreachable, "error", err)
		su.mu.Lock()
		var tb textbuf.Buffer
		su.downloadStatus = tb.Str("error: ").Err(err).String()
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, updateResultFailedDownload)
		return
	}

	tempPath, actualHash, err := su.downloadArchive(ctx, downloadURL, stmt.Size)
	if err != nil {
		if isUnwritableError(err) {
			logger.Warn("download failed", "code", codeZeHomeNotWritable, "url", redact.URL(downloadURL), "error", err)
		} else {
			logger.Warn("download failed", "code", codeUpdateCheckUnreachable, "url", redact.URL(downloadURL), "error", err)
		}
		su.mu.Lock()
		// The status names the reason, a refused redirect or unwritable Ze home
		// included: an operator reading `show system update` sees no log line.
		var tb textbuf.Buffer
		su.downloadStatus = tb.Str("error: download failed: ").Err(err).String()
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, updateResultFailedDownload)
		return
	}

	su.mu.Lock()
	su.downloadStatus = "verifying"
	su.mu.Unlock()

	if !strings.EqualFold(actualHash, stmt.SHA256) {
		os.Remove(tempPath) //nolint:errcheck // best-effort cleanup on mismatch
		logger.Warn("checksum mismatch", "code", codeUpdateSignatureInvalid, "expected", stmt.SHA256, "actual", actualHash)
		su.mu.Lock()
		su.downloadStatus = statusChecksumMismatch
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, updateResultFailedChecksum)
		return
	}

	su.mu.Lock()
	su.heldVersion = stmt.Version
	su.verifiedTempPath = tempPath
	su.downloadStatus = statusComplete
	su.downloadSHA256 = actualHash
	su.mu.Unlock()

	su.attemptStage(ctx, verified, running)
}

func (su *selfUpdater) attemptStage(ctx context.Context, verified verifiedManifest, running string) {
	stmt := verified.statement
	if su.cfg.MaintenanceStart != "" && su.cfg.MaintenanceEnd != "" {
		if !su.inMaintenanceWindow() {
			su.mu.Lock()
			su.downloadStatus = statusWaitingMaintenance
			su.mu.Unlock()
			report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
				"update downloaded, waiting for maintenance window",
				map[string]any{reportFieldRemoteVersion: stmt.Version, reportFieldRunningVersion: running})
			return
		}
	}

	su.mu.RLock()
	tempPath := su.verifiedTempPath
	su.mu.RUnlock()

	if tempPath == "" {
		return
	}

	// Re-hash the held archive immediately before unpacking so a file modified
	// on disk during the maintenance-window wait is never unpacked (AC-46).
	actualHash, hashErr := hashFile(tempPath)
	if hashErr != nil {
		os.Remove(tempPath) //nolint:errcheck // best-effort cleanup of unreadable held archive
		slogutil.Logger("update.apply").Warn("held archive re-hash failed before staging",
			"code", codeUpdateSignatureInvalid, "error", hashErr)
		su.mu.Lock()
		su.downloadStatus = statusChecksumMismatch
		su.heldVersion = ""
		su.verifiedTempPath = ""
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, updateResultFailedChecksum)
		return
	}
	if !strings.EqualFold(actualHash, stmt.SHA256) {
		os.Remove(tempPath) //nolint:errcheck // best-effort cleanup of tampered held archive
		slogutil.Logger("update.apply").Warn("held archive checksum mismatch before staging",
			"code", codeUpdateSignatureInvalid, "expected", stmt.SHA256, "actual", actualHash)
		su.mu.Lock()
		su.downloadStatus = statusChecksumMismatch
		su.heldVersion = ""
		su.verifiedTempPath = ""
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, updateResultFailedChecksum)
		return
	}

	installedDir, err := su.stageVersionDirectory(ctx, tempPath, stmt.Version)
	if err != nil {
		os.Remove(tempPath) //nolint:errcheck // best-effort cleanup of rejected held archive
		result := updateResultFailedStage
		switch {
		case errors.Is(err, errConfigIncompatible):
			result = updateResultConfigIncompatible
			slogutil.Logger("update.apply").Warn("stage blocked by incompatible configuration", "code", codeUpdateConfigIncompatible, "error", err)
		case isUnwritableError(err):
			slogutil.Logger("update.apply").Warn("stage failed", "code", codeZeHomeNotWritable, "error", err)
		default:
			slogutil.Logger("update.apply").Warn("stage failed", "code", codeUpdateSignatureInvalid, "error", err)
		}
		su.mu.Lock()
		var tb textbuf.Buffer
		su.downloadStatus = tb.Str("error: stage failed: ").Err(err).String()
		su.heldVersion = ""
		su.verifiedTempPath = ""
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, result)
		return
	}

	su.mu.Lock()
	su.stagedVersion = stmt.Version
	su.stagedPath = installedDir
	su.downloadStatus = statusStaged
	su.heldVersion = ""
	su.verifiedTempPath = ""
	su.mu.Unlock()

	su.recordEvent(running, stmt.Version, updateResultSuccess)

	report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
		"update staged: "+stmt.Version+" (restart to activate)",
		map[string]any{reportFieldRemoteVersion: stmt.Version, reportFieldRunningVersion: running, "staged": true})

	su.handleRestart(ctx, stmt.Version)
}

func (su *selfUpdater) restart() error {
	_, launcherPath, err := su.resolveLayout()
	if err != nil {
		return err
	}
	return su.restartFunc(launcherPath, envWithoutVersion(os.Environ()))
}

func (su *selfUpdater) handleRestart(ctx context.Context, newVer string) {
	logger := slogutil.Logger("update.apply")

	if su.cfg.RestartImmediate {
		logger.Info("restarting in 5 seconds", reportFieldNewVersion, newVer)
		report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
			"restarting into "+newVer+" in 5 seconds",
			map[string]any{reportFieldNewVersion: newVer, reportFieldAction: "restart-immediate"})

		if su.restartDrainDelay > 0 {
			select {
			case <-time.After(su.restartDrainDelay):
			case <-ctx.Done():
				return
			}
		}

		if err := su.restart(); err != nil {
			logger.Warn("exec failed", "code", codeZeHomeNotWritable, "error", err)
		}
		return
	}

	if su.cfg.RestartTime != "" {
		go su.waitForRestartTime(ctx, newVer)
		return
	}

	report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
		"update staged, restart to activate ("+newVer+")",
		map[string]any{reportFieldNewVersion: newVer, reportFieldAction: "manual-restart-required"})
}

func (su *selfUpdater) waitForRestartTime(ctx context.Context, newVer string) {
	logger := slogutil.Logger("update.apply")
	target, err := parseHHMM(su.cfg.RestartTime)
	if err != nil {
		logger.Warn("invalid restart time", "code", selfUpdateCode, "time", su.cfg.RestartTime, "error", err)
		return
	}

	now := su.nowFunc()
	next := time.Date(now.Year(), now.Month(), now.Day(), target.hour, target.minute, 0, 0, now.Location())
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}

	delay := next.Sub(now)
	logger.Info("scheduled restart", "at", next.Format("15:04"), "in", delay.Truncate(time.Second))

	select {
	case <-time.After(delay):
		logger.Info("restarting (scheduled)", reportFieldNewVersion, newVer)
		report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
			"restarting into "+newVer+" (scheduled)",
			map[string]any{reportFieldNewVersion: newVer, reportFieldAction: "restart-scheduled"})
		if err := su.restart(); err != nil {
			logger.Warn("exec failed", "code", codeZeHomeNotWritable, "error", err)
		}
	case <-ctx.Done():
	}
}

// manualCheck triggers an immediate check.
func (su *selfUpdater) manualCheck(ctx context.Context) {
	su.check(ctx)
}

// downloadAndVerifyManual runs the shared signed-manifest verification,
// release ordering check, bounded download, and SHA-256 verification for both
// manualDownload and manualApply. No unverified fallback path exists.
func (su *selfUpdater) downloadAndVerifyManual(ctx context.Context, running string) (verifiedManifest, string, error) {
	verified, errKind, err := su.fetchManifest(ctx)
	if err != nil {
		if errKind == manifestErrSignature {
			su.recordEvent(running, "", updateResultFail)
			raiseSignatureInvalidWarning(err)
		}
		return verifiedManifest{}, "", err
	}

	report.ClearWarning(selfUpdateSource, codeUpdateSignatureInvalid, selfUpdateSubject)
	stmt := verified.statement

	if !isNewerRelease(stmt.Version, running) {
		return verifiedManifest{}, "", notNewerReleaseError(stmt.Version, running)
	}

	if stmt.MinimumVersion != "" && isNewerRelease(stmt.MinimumVersion, running) {
		su.recordEvent(running, stmt.Version, updateResultBlockedMinVersion)
		return verifiedManifest{}, "", opererr.New(
			"upgrade to "+stmt.Version+" requires intermediate version "+stmt.MinimumVersion+" first",
			"the signed statement requires an intermediate release before upgrading directly",
			"upgrade to "+stmt.MinimumVersion+" first, then run update system firmware apply",
		)
	}

	downloadURL, err := su.resolveDownloadURL(verified.downloadURL)
	if err != nil {
		return verifiedManifest{}, "", err
	}

	tempPath, actualHash, err := su.downloadArchive(ctx, downloadURL, stmt.Size)
	if err != nil {
		su.recordEvent(running, stmt.Version, updateResultFailedDownload)
		return verifiedManifest{}, "", err
	}

	if !strings.EqualFold(actualHash, stmt.SHA256) {
		os.Remove(tempPath) //nolint:errcheck // best-effort cleanup on mismatch
		su.recordEvent(running, stmt.Version, updateResultFailedChecksum)
		return verifiedManifest{}, "", opererr.New(
			"downloaded archive checksum mismatch for version "+stmt.Version,
			"the downloaded bytes do not match the signed SHA-256 digest",
			fixSignBinary,
		)
	}

	su.mu.Lock()
	su.status.RunningVersion = running
	su.status.RemoteVersion = stmt.Version
	su.status.SigningKeyFingerprint = verified.signer.Fingerprint()
	su.status.LastError = ""
	su.downloadSHA256 = actualHash
	su.heldVersion = stmt.Version
	su.verifiedTempPath = tempPath
	su.downloadStatus = statusComplete
	su.mu.Unlock()

	return verified, tempPath, nil
}

// manualDownload triggers an immediate signed download bypassing pause, spread,
// and maintenance window.
func (su *selfUpdater) manualDownload(ctx context.Context) (string, error) {
	running := su.runningVersion()
	verified, _, err := su.downloadAndVerifyManual(ctx, running)
	if err != nil {
		return "", err
	}
	return verified.statement.Version, nil
}

// manualApply triggers the full signed update cycle bypassing all scheduling.
func (su *selfUpdater) manualApply(ctx context.Context) (string, error) {
	logger := slogutil.Logger("update.apply")
	running := su.runningVersion()
	verified, tempPath, err := su.downloadAndVerifyManual(ctx, running)
	if err != nil {
		return "", err
	}
	stmt := verified.statement

	installedDir, err := su.stageVersionDirectory(ctx, tempPath, stmt.Version)
	if err != nil {
		os.Remove(tempPath) //nolint:errcheck // best-effort cleanup on stage failure
		result := updateResultFailedStage
		if errors.Is(err, errConfigIncompatible) {
			result = updateResultConfigIncompatible
			slogutil.Logger("update.apply").Warn("manual apply blocked by incompatible configuration", "code", codeUpdateConfigIncompatible, "error", err)
		}
		su.mu.Lock()
		su.heldVersion = ""
		su.verifiedTempPath = ""
		su.mu.Unlock()
		su.recordEvent(running, stmt.Version, result)
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			return "", opErr
		}
		return "", fmt.Errorf("stage: %w", err)
	}

	su.mu.Lock()
	su.stagedVersion = stmt.Version
	su.stagedPath = installedDir
	su.downloadStatus = statusStaged
	su.heldVersion = ""
	su.verifiedTempPath = ""
	su.mu.Unlock()

	su.recordEvent(running, stmt.Version, updateResultSuccess)

	logger.Info("manual apply: restarting", reportFieldNewVersion, stmt.Version)
	report.RaiseWarning(selfUpdateSource, selfUpdateCode, selfUpdateSubject,
		"restarting into "+stmt.Version,
		map[string]any{reportFieldNewVersion: stmt.Version, reportFieldAction: "manual-apply"})

	if su.restartDrainDelay > 0 {
		select {
		case <-time.After(su.restartDrainDelay):
		case <-ctx.Done():
			return stmt.Version, ctx.Err()
		}
	}

	if err := su.restart(); err != nil {
		return stmt.Version, fmt.Errorf("exec: %w", err)
	}
	return stmt.Version, nil
}

// manualRestart restarts through the prefix launcher into a staged version.
func (su *selfUpdater) manualRestart() error {
	su.mu.RLock()
	staged := su.stagedVersion
	su.mu.RUnlock()

	if staged == "" {
		return opererr.New(
			"no staged version is ready to activate",
			"manual restart requires a newly installed version directory staged by self-update",
			"update system firmware apply",
		)
	}

	slogutil.Logger("update.apply").Info("manual restart", "staged-ver", staged)
	return su.restart()
}

// Rollback refuses in-place rollback and returns the exact three-step rollback
// sequence for versioned installs: stop the service, remove the running
// release directory, and start the service (AC-47).
func (su *selfUpdater) Rollback() error {
	running := su.runningVersion()
	if running == "" {
		running = "<release>"
	}
	uninstallCmd := "ze uninstall version " + running

	var why textbuf.Buffer
	why.Str("versioned installs keep prior releases beside the running one and never maintain a .prev backup; ")
	why.Str("a running daemon cannot remove the version directory it runs from. Roll back with: ")
	why.Str("1) sudo systemctl stop ze.service; ")
	why.Str("2) ").Str(uninstallCmd).Str("; ")
	why.Str("3) sudo systemctl start ze.service")

	var fix textbuf.Buffer
	fix.Str("sudo systemctl stop ze.service && ").Str(uninstallCmd).Str(" && sudo systemctl start ze.service")

	return opererr.New(
		"in-place firmware rollback is not supported on versioned installs",
		why.String(),
		fix.String(),
	)
}

// --- manifest fetch ---

func (su *selfUpdater) fetchManifest(ctx context.Context) (verifiedManifest, manifestErrorKind, error) {
	return fetchAndVerifyManifest(ctx, su.client, su.url, su.cfg.TrustedKeys, su.runningFlavor())
}

// --- download URL ---

func (su *selfUpdater) resolveDownloadURL(manifestDownloadURL string) (string, error) {
	if manifestDownloadURL != "" {
		if err := ValidateUpdateCheckURL(manifestDownloadURL); err != nil {
			return "", fmt.Errorf("download-url validation: %w", err)
		}
		return manifestDownloadURL, nil
	}

	idx := strings.LastIndex(su.url, "/")
	if idx < 0 {
		return "", errors.New("cannot derive download URL from config URL")
	}
	var tb textbuf.Buffer
	return tb.Str(su.url[:idx+1]).Str(runtime.GOOS).Byte('/').Str(runtime.GOARCH).String(), nil
}

// --- release archive download ---

func (su *selfUpdater) downloadArchive(ctx context.Context, downloadURL string, expectedSize int64) (string, string, error) {
	if expectedSize < 1 {
		var tb textbuf.Buffer
		return "", "", opererr.New(
			tb.Str("signed update statement has invalid archive size ").Int(expectedSize).String(),
			"release archive downloads require a positive signed byte length",
			fixSignBinary,
		)
	}
	if expectedSize > downloadMaxBytes {
		var tb textbuf.Buffer
		return "", "", opererr.New(
			tb.Str("signed update statement size ").Int(expectedSize).Str(" exceeds 500 MB limit").String(),
			"Ze refuses release archive downloads larger than 500 MB",
			fixSignBinary,
		)
	}

	zeHome, _, err := su.resolveLayout()
	if err != nil {
		return "", "", err
	}

	tmpFile, err := os.CreateTemp(zeHome, archiveTempPrefix+"*")
	if err != nil {
		if isUnwritableError(err) {
			return "", "", zeHomeUnwritableError(zeHome, err)
		}
		var problem textbuf.Buffer
		problem.Str("cannot create temporary archive file in ").Str(zeHome)
		return "", "", opererr.Wrap(
			err,
			problem.String(),
			"self-update downloads signed release archives into a dot-prefixed file inside the Ze home",
			"ze doctor",
		)
	}
	tempPath := tmpFile.Name()

	cleanup := func() {
		tmpFile.Close()     //nolint:errcheck // best-effort close in cleanup
		os.Remove(tempPath) //nolint:errcheck // best-effort cleanup of temp file
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, http.NoBody)
	if err != nil {
		cleanup()
		return "", "", redact.URLError(err)
	}
	req.Header.Set("User-Agent", version.HTTPHeader())

	// The download URL comes from whichever server answered the manifest, so
	// it is no more trusted than the configured one and carries userinfo the
	// same way. The client follows a redirect only within its scheme and host
	// (newUpdateClient).
	resp, err := su.client.Do(req)
	if err != nil {
		cleanup()
		return "", "", binaryFetchError(err, downloadURL, su.url)
	}
	defer resp.Body.Close() //nolint:errcheck // best-effort close on read path

	if resp.StatusCode != http.StatusOK {
		cleanup()
		var msg textbuf.Buffer
		return "", "", errors.New(msg.Str("HTTP ").Int(int64(resp.StatusCode)).Str(" from ").Str(redact.URL(downloadURL)).String())
	}

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, expectedSize+1)
	n, err := io.Copy(io.MultiWriter(tmpFile, hasher), limited)
	if err != nil {
		cleanup()
		return "", "", fmt.Errorf("download write: %w", err)
	}
	if n > expectedSize {
		cleanup()
		var tb textbuf.Buffer
		return "", "", opererr.New(
			tb.Str("downloaded archive from ").Str(redact.URL(downloadURL)).
				Str(" exceeds signed size of ").Int(expectedSize).Str(" bytes").String(),
			"Ze stops reading past the signed statement size to reject oversized or modified payloads",
			fixSignBinary,
		)
	}

	if syncErr := tmpFile.Sync(); syncErr != nil {
		cleanup()
		return "", "", fmt.Errorf("sync temp: %w", syncErr)
	}
	if err = tmpFile.Close(); err != nil {
		os.Remove(tempPath) //nolint:errcheck // best-effort cleanup of temp file
		return "", "", fmt.Errorf("close temp: %w", err)
	}

	return tempPath, hex.EncodeToString(hasher.Sum(nil)), nil
}

// binaryFetchError is the error a failed archive request answers. A redirect
// fetch.SameOrigin refused becomes an operator error naming the redirect
// target and the fix; any other error keeps its text, with the URL net/http
// attaches to it redacted.
func binaryFetchError(err error, downloadURL, manifestURL string) error {
	var refused *fetch.RedirectRefused
	if !errors.As(err, &refused) {
		return redact.URLError(err)
	}
	return opererr.New(
		"the update binary at "+redact.URL(downloadURL)+" redirects to "+refused.Target()+
			", and Ze did not follow it",
		updateRedirectWhy(refused),
		binaryRedirectFix(refused, downloadURL, manifestURL))
}

// binaryRedirectFix names the manifest change that reaches the archive with no
// redirect. The archive's location is the manifest's download-url, or one
// derived from the configured url, so the fix is on the update server: a
// download-url over https names the target directly, and Ze refuses one over
// plain http to any host but this one (resolveDownloadURL).
func binaryRedirectFix(refused *fetch.RedirectRefused, downloadURL, manifestURL string) string {
	if refused.TargetScheme() == "https" {
		return "publish \"download-url\": \"" + refused.Target() + "\" in the manifest at " + redact.URL(manifestURL)
	}
	return "serve the binary at " + redact.URL(downloadURL) + " over https, with no redirect"
}

// --- disk space ---

func (su *selfUpdater) checkDiskSpace(archiveSize int64) error {
	zeHome, _, err := su.resolveLayout()
	if err != nil {
		return err
	}
	available, err := diskspace.Free(zeHome)
	if err != nil {
		// refuse-by-default: guards selfUpdater.download -- statfs is unsupported on some virtual filesystems; downloadArchive still bounds bytes written
		return nil //nolint:nilerr // skip check if statfs fails (unsupported FS)
	}
	needed := archiveSize * 2
	if needed < 0 {
		var tb textbuf.Buffer
		return errors.New(tb.Str("insufficient disk space: archive size ").Int(archiveSize).Str(" is out of range").String())
	}
	if available < uint64(needed) {
		var tb textbuf.Buffer
		return errors.New(tb.Str("insufficient disk space: need ").Int(needed).Str(" bytes, have ").Uint(available).String())
	}
	return nil
}

// --- spread ---

func (su *selfUpdater) computeSpreadDelay(ver string) time.Duration {
	if d, ok := su.spreadDelay[ver]; ok {
		return d
	}
	identity := su.resolvedIdentity()
	h := fnv.New64a()
	h.Write([]byte(identity))
	h.Write([]byte(ver))
	seed := h.Sum64()
	delaySecs := seed % uint64(su.cfg.Spread)
	d := time.Duration(delaySecs) * time.Second
	su.spreadDelay[ver] = d
	return d
}

func (su *selfUpdater) getFirstSeen(ver string) time.Time {
	if t, ok := su.spreadFirstSeen[ver]; ok {
		return t
	}
	t := su.nowFunc()
	su.spreadFirstSeen[ver] = t
	return t
}

// --- identity ---

func (su *selfUpdater) resolvedIdentity() string {
	if su.identity != "" {
		return su.identity
	}
	if su.identityFunc != nil {
		su.identity = su.identityFunc()
		return su.identity
	}
	su.identity = identity.Resolve(su.store)
	return su.identity
}

// --- target resolution ---

func (su *selfUpdater) setPrefix(prefix string) {
	su.zeHome = installlayout.ZeHome(prefix)
	su.launcherPath = installlayout.LauncherPath(prefix)
}

func (su *selfUpdater) resolveTarget() {
	if su.zeHome != "" {
		if su.launcherPath != "" {
			return
		}
	}
	exe, err := resolveRunningBinary()
	if err != nil {
		su.targetPath = os.Args[0]
		return
	}
	su.targetPath = exe
	prefix, _, ok := installlayout.PrefixFromBinary(exe)
	if !ok {
		return
	}
	su.setPrefix(prefix)
}

func (su *selfUpdater) resolveLayout() (zeHome, launcherPath string, err error) {
	if su.zeHome == "" {
		su.resolveTarget()
	}
	if su.zeHome == "" {
		return "", "", opererr.New(
			"running binary "+su.targetPath+" is not in a versioned Ze installation layout",
			"self-update installs release directories into <prefix>/lib/ze beside the running version and restarts through <prefix>/bin/ze",
			"ze doctor",
		)
	}
	if su.launcherPath == "" {
		return "", "", opererr.New(
			"launcher path could not be resolved for Ze home "+su.zeHome,
			"self-update requires the prefix launcher at <prefix>/bin/ze to activate newly installed releases",
			"ze doctor",
		)
	}
	return su.zeHome, su.launcherPath, nil
}

func (su *selfUpdater) resolveIdentity() {
	su.identity = su.resolvedIdentity()
}

// --- stale temp cleanup ---

func (su *selfUpdater) cleanStaleTempFiles() {
	zeHome := su.zeHome
	if zeHome == "" {
		return
	}

	entries, err := os.ReadDir(zeHome)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, archiveTempPrefix) {
			os.Remove(filepath.Join(zeHome, name)) //nolint:errcheck // best-effort stale temp archive cleanup
			continue
		}
		if strings.HasPrefix(name, stagingDirPrefix) {
			os.RemoveAll(filepath.Join(zeHome, name)) //nolint:errcheck // best-effort stale staging dir cleanup
		}
	}
}

// --- maintenance window ---

func (su *selfUpdater) inMaintenanceWindow() bool {
	start, err := parseHHMM(su.cfg.MaintenanceStart)
	if err != nil {
		return true
	}
	end, err := parseHHMM(su.cfg.MaintenanceEnd)
	if err != nil {
		return true
	}

	now := su.nowFunc()
	nowMinutes := now.Hour()*60 + now.Minute()
	startMinutes := start.hour*60 + start.minute
	endMinutes := end.hour*60 + end.minute

	if startMinutes <= endMinutes {
		return nowMinutes >= startMinutes && nowMinutes < endMinutes
	}
	return nowMinutes >= startMinutes || nowMinutes < endMinutes
}

// --- history ---

func (su *selfUpdater) recordEvent(from, to, result string) {
	event := UpdateEvent{
		Timestamp:   su.nowFunc(),
		FromVersion: from,
		ToVersion:   to,
		Result:      result,
	}

	su.historyMu.Lock()
	su.history = append(su.history, event)
	if len(su.history) > historyMaxEvents {
		su.history = su.history[len(su.history)-historyMaxEvents:]
	}
	su.historyMu.Unlock()

	su.saveHistory()
}

// loadHistory restores the event history from the managed store
// (<config-dir>/database/) under the update-history key. Best-effort: a
// no-op when the store or key is absent, or the blob is malformed.
func (su *selfUpdater) loadHistory() {
	data, ok := statestore.Get(zefs.KeyConfigUpdateHistory.Pattern)
	if !ok {
		return
	}
	var events []UpdateEvent
	if err := json.Unmarshal(data, &events); err != nil {
		return
	}
	if len(events) > historyMaxEvents {
		events = events[len(events)-historyMaxEvents:]
	}
	su.historyMu.Lock()
	su.history = events
	su.historyMu.Unlock()
}

// saveHistory persists the event history into the shared zefs store under the
// update-history key. Best-effort: a no-op when no store exists (statestore
// never creates it); the next save retries.
func (su *selfUpdater) saveHistory() {
	su.historyMu.Lock()
	events := make([]UpdateEvent, len(su.history))
	copy(events, su.history)
	su.historyMu.Unlock()

	data, err := json.Marshal(events)
	if err != nil {
		return
	}

	if _, perr := statestore.Put(zefs.KeyConfigUpdateHistory.Pattern, data); perr != nil {
		key := zefs.KeyConfigUpdateHistory.Pattern
		slogutil.Logger("update.apply").Warn(
			"self-update history failed to persist; recent update events will not survive a daemon restart",
			"code", codeUpdateHistoryPersistFailed,
			"key", key,
			"fix", updateHistoryPersistFix,
			"error", perr,
		)
		var msg textbuf.Buffer
		msg.Str("self-update history failed to persist to ").Str(key).
			Str("; recent update events will not survive a daemon restart: ").Str(perr.Error())
		report.RaiseErrorFixOnce(
			selfUpdateSource,
			codeUpdateHistoryPersistFailed,
			key,
			report.FitMessage(msg.String()),
			updateHistoryPersistFix,
			updateHistoryPersistWindow,
		)
	}
}

// --- helpers ---

func notNewerReleaseError(remote, running string) *opererr.Error {
	return opererr.New(
		"the signed update offers "+remote+", which is not newer than the running "+running,
		"a signed old release could otherwise downgrade the router",
		fixRollback,
	)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: path is from our temp dir, not user input
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only file handle

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
