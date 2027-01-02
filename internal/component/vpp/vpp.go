// Design: docs/research/vpp-deployment-reference.md -- VPP process lifecycle and production values
// Detail: config.go -- VPPSettings parsed from YANG config
// Detail: startupconf.go -- startup.conf generation
// Detail: dpdk.go -- DPDK NIC driver binding
// Detail: conn.go -- GoVPP connection management

package vpp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/host"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/ze"
)

// loggerPtr is the package-level logger, disabled by default.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
	setGovppLoggers(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

// setVPPLogger sets the package-level logger for the VPP component.
func setVPPLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
		setGovppLoggers(l)
	}
}

// eventBusMu guards eventBusRef.
var (
	eventBusMu  sync.Mutex
	eventBusRef ze.EventBus
)

// setVPPEventBus sets the package-level EventBus reference.
// MUST be called before VPPManager.Run starts.
func setVPPEventBus(eb ze.EventBus) {
	eventBusMu.Lock()
	defer eventBusMu.Unlock()
	eventBusRef = eb
}

func getEventBus() ze.EventBus {
	eventBusMu.Lock()
	defer eventBusMu.Unlock()
	return eventBusRef
}

// connectorMu guards the package-level connector reference.
var (
	connectorMu  sync.Mutex
	connectorRef *Connector
)

// GetActiveConnector returns the GoVPP connector from the running VPP Manager.
// Dependent plugins (fibvpp, ifacevpp) call this to get API channels.
// Returns nil if the VPP component is not running.
func GetActiveConnector() *Connector {
	connectorMu.Lock()
	defer connectorMu.Unlock()
	return connectorRef
}

func setActiveConnector(c *Connector) {
	connectorMu.Lock()
	defer connectorMu.Unlock()
	connectorRef = c
}

// StartMethod identifies how the active VPP Manager starts VPP.
type StartMethod string

const (
	// StartMethodNone indicates no VPP Manager is currently active.
	StartMethodNone StartMethod = ""
	// StartMethodExec indicates Ze runs VPP directly as a managed child process.
	StartMethodExec StartMethod = "exec"
	// StartMethodSystemd indicates Ze starts and supervises VPP through ze-vpp@<release>.service.
	StartMethodSystemd StartMethod = "systemd"
)

// activeLCP holds the LCP settings of the running VPP Manager so dependent
// plugins (ifacevpp) can read the configured netns and enabled flag when
// creating Linux Control Plane pairs. Guarded by connectorMu since it is set
// and cleared alongside the connector in Run.
var (
	activeLCP            LCPSettings
	activeLCPSet         bool
	activeVPPStartMethod StartMethod
)

// GetActiveLCPSettings returns the LCP settings of the running VPP Manager and
// whether they are available. Returns ok=false when the VPP component is not
// running, so callers treat LCP as unavailable rather than assuming defaults.
func GetActiveLCPSettings() (LCPSettings, bool) {
	connectorMu.Lock()
	defer connectorMu.Unlock()
	return activeLCP, activeLCPSet
}

// GetActiveVPPStartMethod reports the start method of the running VPP Manager
// and whether a VPP Manager is active. Returns (StartMethodNone, false) when
// no VPP Manager is running.
func GetActiveVPPStartMethod() (StartMethod, bool) {
	connectorMu.Lock()
	defer connectorMu.Unlock()
	return activeVPPStartMethod, activeVPPStartMethod != StartMethodNone
}

func setActiveLCPSettings(lcp LCPSettings, ok bool) {
	connectorMu.Lock()
	defer connectorMu.Unlock()
	activeLCP = lcp
	activeLCPSet = ok
}

func setActiveVPPStartMethod(method StartMethod) {
	connectorMu.Lock()
	defer connectorMu.Unlock()
	activeVPPStartMethod = method
}

// IfaceStatsReader is the subset of the VPP stats provider that dependent
// plugins (ifacevpp) need to read per-interface counters.
type IfaceStatsReader interface {
	GetInterfaceStats(*api.InterfaceStats) error
}

var (
	statsProviderMu  sync.Mutex
	statsProviderRef IfaceStatsReader
)

// GetActiveStatsProvider returns the VPP stats reader from the running VPP
// Manager. Dependent plugins (ifacevpp) call this to read per-interface
// counters. Returns nil if the VPP component has no stats connection.
func GetActiveStatsProvider() IfaceStatsReader {
	statsProviderMu.Lock()
	defer statsProviderMu.Unlock()
	return statsProviderRef
}

func setActiveStatsProvider(sp IfaceStatsReader) {
	statsProviderMu.Lock()
	defer statsProviderMu.Unlock()
	statsProviderRef = sp
}

// VPPManager is the self-contained VPP lifecycle manager.
// It owns startup, health monitoring, crash recovery, and clean shutdown.
// Call Run(ctx) to start the lifecycle loop. Run blocks until ctx is canceled.
type VPPManager struct {
	settings        *VPPSettings
	dpdk            *DPDKBinder
	connector       *Connector
	confDir         string               // directory to write startup.conf
	vppCommand      []string             // the program and its arguments, up to the option before the path of startup.conf
	unitName        string               // systemd template instance (ze-vpp@<release>.service) on systemd hosts
	manifestSHA256  string               // expected SHA-256 of bundle manifest.json for start-record identity checks
	startRecordPath string               // path to /run/ze-vpp/start-record
	hasRunOnce      bool                 // tracks first vs subsequent starts for connected/reconnected events
	ready           bool                 // this manager currently owns one published readiness lifetime
	startup         chan<- startupSignal // configured before Run; one buffered startup receipt
	loggedRefusal   string               // the last refused start in the log, so that a retry does not repeat it
	// startFiles is where the start command and this manager store what VPP was
	// given and what it loaded. It is nil only for a manager whose VPP the start
	// command did not start, which is one of a test: nothing is checked then.
	startFiles *vppStartFiles
	// startsFromMemory asks whether the host lets VPP start from memory. It is nil
	// for a VPP that starts from files.
	startsFromMemory func() error
	// startClock tells the lifecycle whether the time that passes belongs to the VPP of
	// an earlier ze (true) or to the start of this manager's own (false). It may be nil.
	startClock chan<- bool
	// lcpOff says that the VPP in use lacks the LCP plugin that the settings enable.
	lcpOff bool
	// requirements holds the messages every VPP of this manager must answer
	// for. The lifecycle can replace its content while Run is active.
	requirements         *startupRequirements
	linkHold             *LinkHold
	history              *lifecycleHistory
	unitTracker          *systemdUnitTracker
	rmemWriteGuardMu     sync.Mutex
	removeRmemWriteGuard func()
	// outputNotCut says that the last limitVPPOutput failed, so that the log says it once.
	outputNotCut atomic.Bool
}

// NewVPPManager creates a VPP lifecycle manager from parsed settings.
// confDir is the directory where startup.conf will be written.
// vppBinary is the path to a VPP executable, which takes startup.conf after -c.
func NewVPPManager(settings *VPPSettings, confDir, vppBinary string) *VPPManager {
	var command []string
	if strings.TrimSpace(vppBinary) != "" {
		command = []string{vppBinary, "-c"}
	}
	return NewVPPManagerCommand(settings, confDir, command)
}

// NewVPPManagerCommand creates a VPP lifecycle manager from parsed settings,
// writing startup.conf under confDir and running command with the path of that file
// as its last argument. command holds the option before it, because the start
// command takes --config and VPP takes -c.
func NewVPPManagerCommand(settings *VPPSettings, confDir string, command []string) *VPPManager {
	conn := NewConnector(settings.APISocket)
	conn.SetRecoverySettings(settings.Recovery)
	m := &VPPManager{
		settings:     settings,
		dpdk:         newDPDKBinder(),
		connector:    conn,
		confDir:      confDir,
		vppCommand:   slices.Clone(command),
		requirements: newStartupRequirements(settings),
		linkHold:     ActiveLinkHold(),
		history:      &lifecycleHistory{},
		unitTracker:  newSystemdUnitTracker(),
	}
	conn.afterAnswer = m.limitVPPOutput
	return m
}

func (m *VPPManager) activeLinkHold() *LinkHold {
	if m.linkHold != nil {
		return m.linkHold
	}
	return ActiveLinkHold()
}

// maxRestartBackoff caps the exponential backoff for VPP crash restarts (B-7/D-6).
const maxRestartBackoff = 60 * time.Second

// Run is the self-contained lifecycle loop. It blocks until ctx is canceled.
//
// Sequence: generate startup.conf, bind DPDK NICs, run the D-4/D-5/D-6/D-8
// lifecycle state machine (starting VPP by the detected method, handling
// late probes within alive-time, form-1 adoption inside verify-time, pidfd
// kill + restart after verify-time, withdrawal past deadline or crash-loop
// count, and automatic return), and restore NIC drivers on exit.
func (m *VPPManager) Run(ctx context.Context) (failure error) {
	return m.runWithOps(ctx, managerRunOps{bindAll: m.dpdk.BindAll, unbindAll: m.dpdk.UnbindAll})
}

// managerRunOps fixes the native run and restoration boundaries for one run.
// All callbacks MUST belong to the same manager and MUST be nonnil.
type managerRunOps struct {
	bindAll   func([]DPDKInterface) error
	runOnce   func(context.Context, string) error
	unbindAll func() error
}

// runWithOps runs the same lifecycle through its captured operation boundaries.
// The caller MUST supply complete operations before starting this serial run.
func (m *VPPManager) runWithOps(ctx context.Context, ops managerRunOps) (failure error) {
	defer func() { m.notifyStartup(failure) }()
	lg := logger()

	if !m.settings.Enabled {
		lg.Info("vpp: disabled, exiting")
		<-ctx.Done()
		return nil
	}

	if err := m.settings.Validate(); err != nil {
		return fmt.Errorf("vpp: config validation: %w", err)
	}

	confPath := filepath.Join(m.confDir, vppStartupConfFile)
	if err := checkManagedStartupCLI(m.settings, openStartupCLIFile); err != nil {
		return err
	}
	if err := m.writeStartupConf(confPath); err != nil {
		return fmt.Errorf("vpp: write startup.conf: %w", err)
	}
	lg.Info("vpp: startup.conf written", "path", confPath)

	claimedNUMA, numaErr := m.ensureNUMABalancingClaim()
	if numaErr != nil {
		lg.Warn("vpp: failed to claim kernel.numa_balancing=0 via sysctl",
			"code", doctorVPPNUMAAlignmentCode, "fix", vppNUMABalancingFix, "error", numaErr)
	}
	var claimedFloor bool
	var floorErr error
	if m.settings.LCP.Enabled {
		claimedFloor, floorErr = m.ensureSysctlFloor()
	}
	if claimedNUMA || claimedFloor {
		defer m.releaseVPPSysctlClaims()
	}
	if floorErr != nil {
		return floorErr
	}

	startMethod := StartMethodExec
	if m.unitName == "" {
		if err := ops.bindAll(m.settings.DPDK.Interfaces); err != nil {
			failure := fmt.Errorf("vpp: dpdk bind: %w", err)
			if len(m.dpdk.savedDrivers) != 0 {
				return m.retainNativeCleanup(failure, nil, ops.unbindAll)
			}
			return failure
		}
		lg.Info("vpp: DPDK NICs bound", "count", len(m.settings.DPDK.Interfaces))
	} else {
		startMethod = StartMethodSystemd
		if err := m.syncCardsFile(); err != nil {
			return fmt.Errorf("vpp: write cards file: %w", err)
		}
		defer func() { _ = m.removeCardsFile() }()
	}

	// Register connector so dependent plugins can access it via GetActiveConnector().
	setActiveConnector(m.connector)
	defer setActiveConnector(nil)

	// Publish the start method and LCP settings so ifacevpp can create Linux
	// Control Plane pairs in the configured netns and honor supervision mode.
	setActiveVPPStartMethod(startMethod)
	defer setActiveVPPStartMethod(StartMethodNone)
	setActiveLCPSettings(m.settings.LCP, true)
	defer setActiveLCPSettings(LCPSettings{}, false)

	defer func() {
		if m.unitName != "" {
			return
		}
		var childFailure error
		if _, ok := errors.AsType[nativeCleanupError](failure); ok {
			childFailure = failure
		}
		if err := ops.unbindAll(); err != nil {
			lg.Error("vpp: dpdk unbind failed", "code", doctorVPPDPDKLeftBoundCode, "error", err)
			failure = m.retainNativeCleanup(errors.Join(failure, fmt.Errorf("vpp: dpdk unbind: %w", err)), childFailure, ops.unbindAll)
		} else if childFailure != nil {
			failure = m.retainNativeCleanup(failure, childFailure, ops.unbindAll)
		}
	}()

	if ops.runOnce == nil {
		err := m.runLifecycle(ctx, confPath)
		if ctx.Err() != nil {
			lg.Info("vpp: shutdown requested")
			m.connector.Close()
			if err == nil {
				m.notifyStartup(ctx.Err())
				return nil
			}
			if err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err identity is a clean shutdown; a joined cleanup cause must survive.
				m.notifyStartup(err)
				return nil
			}
			return err
		}
		m.connector.Close()
		return err
	}

	backoff := time.Second
	var firstExit time.Time
	var restarts int
	for {
		err := ops.runOnce(ctx, confPath)
		if ctx.Err() != nil {
			clearRecoveryDoctorStatus()
			lg.Info("vpp: shutdown requested")
			m.connector.Close()
			if err == nil {
				m.notifyStartup(ctx.Err())
				return nil
			}
			if err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err identity is a clean shutdown; a joined cleanup cause must survive.
				m.notifyStartup(err)
				return nil
			}
			return err
		}
		if _, ok := errors.AsType[nativeCleanupError](err); ok {
			m.connector.Close()
			return err
		}
		if err == nil {
			m.notifyStartupRetry(errors.New(vppProcessExitedMsg))
		} else {
			m.notifyStartupRetry(err)
		}

		now := recoveryDoctorNowFn()
		if firstExit.IsZero() {
			firstExit = now
		}
		restarts++
		cause := vppevents.LossCauseProcessExit
		if err != nil {
			cause = vppevents.LossCauseProcessExit + ": " + err.Error()
		}
		setRecoveryDoctorStatus(recoveryDoctorStatus{
			state:            LifecycleBackoff,
			lossCause:        cause,
			since:            firstExit,
			nextStep:         lifecycleDoctorNextStep(LifecycleBackoff),
			restartsInWindow: restarts,
			nextAttempt:      now.Add(backoff),
		})
		lg.Error(vppProcessExitedMsg, "code", doctorVPPRecoveryCode, "error", err, "backoff", backoff)

		select {
		case <-time.After(backoff):
			backoff = min(backoff*2, maxRestartBackoff)
		case <-ctx.Done():
			clearRecoveryDoctorStatus()
			return nil
		}
	}
}

// GetConnector returns the GoVPP connector for dependent plugins.
// Dependents call connector.NewChannel() to get API channels.
func (m *VPPManager) GetConnector() *Connector {
	return m.connector
}

// IsConnected returns whether the GoVPP connection is established.
func (m *VPPManager) IsConnected() bool {
	return m.connector.IsConnected()
}

// runOnce starts VPP, connects GoVPP, and blocks until the VPP process exits
// or ctx is canceled.
// Expected original-child shutdown returns the exact ctx.Err value. Native
// cleanup failures retain their separate cause and prevent another child run.
func (m *VPPManager) runOnce(ctx context.Context, confPath string) (failure error) {
	if m.unitName != "" {
		return m.runOnceSystemdUnit(ctx)
	}
	lg := logger()

	if err := checkManagedStartupCLI(m.settings, openStartupCLIFile); err != nil {
		return err
	}
	if len(m.vppCommand) == 0 {
		return errors.New("start vpp: no program command resolved")
	}
	argv := make([]string, 0, len(m.vppCommand))
	argv = append(argv, m.vppCommand[1:]...)
	argv = append(argv, confPath)
	cmd := exec.CommandContext(ctx, m.vppCommand[0], argv...) //nolint:gosec // vppCommand comes from validated programbundle resolution or caller
	configureManagedChildProcessGroup(cmd)
	stop := trackManagedChildStop(cmd)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	child, err := startManagedProcess(cmd)
	if err != nil {
		if cmd.Process == nil {
			if err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err identity with no started child proves clean pre-start cancellation; a wrapped or joined startup or cleanup cause must survive.
				return err
			}
		}
		return fmt.Errorf("start vpp: %w", err)
	}
	defer func() {
		if err := child.release(); err != nil {
			failure = errors.Join(failure, nativeCleanupError{cause: fmt.Errorf("vpp: release child witness: %w", err)})
		}
	}()
	lg.Info("vpp: process started", "pid", cmd.Process.Pid)

	// Give VPP time to initialize and create the API socket.
	connectCtx, connectCancel := context.WithTimeout(ctx, 30*time.Second)
	defer connectCancel()

	if err := m.connector.Connect(connectCtx, 10, time.Second); err != nil {
		cleanup := stopVPPChildWithStop(ctx, cmd, stop)
		m.connector.Close()
		if cleanup == nil {
			if err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err identity is clean cancellation; a joined connect or cleanup cause must survive.
				return err
			}
		}
		return errors.Join(fmt.Errorf("vpp: connect: %w", err), cleanup)
	}
	lg.Info("vpp: GoVPP connected", "socket", m.settings.APISocket)
	owned, err := m.connector.bindManagedProcess(ctx, child)
	if err != nil {
		cleanup := stopVPPChildWithStop(ctx, cmd, stop)
		m.connector.Close()
		if cleanup == nil {
			return err
		}
		return errors.Join(err, cleanup)
	}

	// Counters serve runtime consumers as well as optional telemetry. Publish
	// their owned connection (or its failure) before any readiness observer.
	statsGeneration, statsGenerationErr := m.connector.ConnectionGeneration()
	stats, err := m.activateManagedRuntime(ctx, owned, func(path string) (runtimeStatsClient, error) {
		if statsGenerationErr != nil {
			return nil, statsGenerationErr
		}
		return connectStats(path, m.connector, statsGeneration)
	})
	if err != nil {
		cleanup := stopVPPChildWithStop(ctx, cmd, stop)
		// Join the exact child before closing its matched transport. Its
		// retained physical observer alone publishes process death.
		m.connector.retireManagedConnection(owned)
		if cleanup == nil {
			return err
		}
		return errors.Join(err, cleanup)
	}
	defer m.retireReadiness()

	loss, err := m.connector.ConnectionLoss()
	if err == nil {
		err = waitVPPConnectionWithStop(ctx, cmd, loss, stop)
	} else {
		err = errors.Join(err, stopVPPChildWithStop(ctx, cmd, stop))
	}
	if stats != nil {
		stats.Close()
	}
	// waitVPPConnection joins cmd.Wait on process exit, API loss and
	// shutdown. The physical observer independently proves process death.
	m.connector.retireManagedConnection(owned)
	if err != nil {
		if err == ctx.Err() { //nolint:errorlint // Only exact ctx.Err identity is clean cancellation; a joined exit or cleanup cause must survive.
			return err
		}
	}
	if err == nil {
		return errors.New("vpp process exited")
	}
	return fmt.Errorf("vpp process exited: %w", err)
}

// waitVPPConnection owns one process-wait bridge for the supervised process
// lifetime. It MUST join that bridge before returning. When cmd is nil
// (systemd unit supervision), it waits for unit/API loss without manufacturing
// process-exit evidence.
func waitVPPConnection(ctx context.Context, cmd *exec.Cmd, loss <-chan error) error {
	return waitVPPConnectionWithStop(ctx, cmd, loss, nil)
}

func waitVPPConnectionWithStop(ctx context.Context, cmd *exec.Cmd, loss <-chan error, stop *managedChildStop) error {
	if cmd == nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-loss:
			return err
		}
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	var failure error
	select {
	case err := <-exited:
		if stop.confirmed() && expectedVPPKill(cmd, err) {
			return ctx.Err()
		}
		return managedVPPWaitResult(ctx, cmd, err)
	case <-ctx.Done():
		failure = ctx.Err()
	case failure = <-loss:
	}
	// The API may be lost while its VPP process is still alive. Reap that
	// exact owned child before restarting; a changed PID or socket is no proof.
	killErr := cmd.Process.Kill()
	waitErr := <-exited
	cleanup := managedChildCleanup(ctx, cmd, killErr, waitErr, stop.confirmed())
	if cleanup == nil {
		return failure
	}
	return errors.Join(failure, cleanup)
}

// writeStartupConf generates and writes the VPP startup.conf file. The host CPU
// inventory is read here, so the worker core list names the CPUs this machine
// isolated rather than the ones a config author guessed at. Over-maximum DPDK
// queue directives are skipped on a copy with a warning before BindAll runs. The
// file appears whole, because a start command can read it at the same time.
func (m *VPPManager) writeStartupConf(path string) error {
	inv, err := hostCPUInventory()
	if err != nil {
		return fmt.Errorf("read host CPU inventory: %w", err)
	}
	effective := clampDPDKQueuesForStartup(m.settings, logger())
	var text bytes.Buffer
	if err := GenerateStartupConf(&text, effective, inv); err != nil {
		return err
	}
	return publishRunFile(path, text.Bytes())
}

// clampDPDKQueuesForStartup returns a shallow copy of settings whose
// over-maximum DPDK queue directives (relative to readable kernel NIC channel
// bounds) are cleared before startup.conf generation and DPDKBinder.BindAll,
// logging a warning without mutating settings in place.
func clampDPDKQueuesForStartup(settings *VPPSettings, lg *slog.Logger) *VPPSettings {
	if settings == nil {
		return nil
	}
	if len(settings.DPDK.Interfaces) == 0 {
		return settings
	}
	cloned := *settings
	cloned.DPDK.Interfaces = slices.Clone(settings.DPDK.Interfaces)

	for i := range cloned.DPDK.Interfaces {
		iface := &cloned.DPDK.Interfaces[i]
		hasRx := iface.RxQueues != nil && *iface.RxQueues > 0
		hasTx := iface.TxQueues != nil && *iface.TxQueues > 0
		if !hasRx && !hasTx {
			continue
		}

		probe := probeDPDKQueueBounds(iface.PCIAddress)
		if probe.state == dpdkBoundVFIO {
			continue
		}
		if probe.probeErr != nil {
			continue
		}

		if hasRx && probe.bounds.MaxRx > 0 && int(*iface.RxQueues) > probe.bounds.MaxRx {
			if lg != nil {
				lg.Warn("vpp: skipping over-maximum DPDK rx-queues directive in startup.conf",
					"code", doctorVPPDPDKQueuesSkippedCode,
					"pci", iface.PCIAddress,
					"netdev", probe.netdev,
					"requested", *iface.RxQueues,
					"max", probe.bounds.MaxRx,
					"fix", "set vpp dpdk interface "+iface.PCIAddress+" rx-queues "+strconv.Itoa(probe.bounds.MaxRx),
				)
			}
			iface.RxQueues = nil
		}
		if hasTx && probe.bounds.MaxTx > 0 && int(*iface.TxQueues) > probe.bounds.MaxTx {
			if lg != nil {
				lg.Warn("vpp: skipping over-maximum DPDK tx-queues directive in startup.conf",
					"code", doctorVPPDPDKQueuesSkippedCode,
					"pci", iface.PCIAddress,
					"netdev", probe.netdev,
					"requested", *iface.TxQueues,
					"max", probe.bounds.MaxTx,
					"fix", "set vpp dpdk interface "+iface.PCIAddress+" tx-queues "+strconv.Itoa(probe.bounds.MaxTx),
				)
			}
			iface.TxQueues = nil
		}
	}
	return &cloned
}

const (
	sysctlKeyNUMABalancing = "kernel.numa_balancing"
	vppNUMABalancingFix    = "set sysctl setting kernel.numa_balancing value 0"
	vppRmemWriteGuardName  = "vpp-rmem-max"
)

// ensureNUMABalancingClaim requests kernel.numa_balancing=0 through sysctl when
// running managed VPP on a multi-node NUMA host whose kernel exposes the
// procfs knob. Single-node and CONFIG_NUMA_BALANCING=n hosts stay untouched.
func (m *VPPManager) ensureNUMABalancingClaim() (bool, error) {
	root := vppHostRoot()
	cpuInfo, err := (&host.Detector{Root: root}).DetectCPU()
	if err != nil {
		if errors.Is(err, host.ErrUnsupported) {
			// refuse-by-default: guards VPPManager.Run -- non-Linux hosts carry no Linux NUMA topology
			return false, nil
		}
		return false, err
	}
	if len(cpuInfo.NUMANodes) <= 1 {
		return false, nil
	}
	procPath := filepath.Join(root, "proc", "sys", "kernel", "numa_balancing")
	if _, statErr := os.Stat(procPath); statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			// refuse-by-default: guards VPPManager.Run -- CONFIG_NUMA_BALANCING=n kernels omit proc/sys/kernel/numa_balancing
			return false, nil
		}
		return false, statErr
	}

	err = sysctlreg.SetDefaultNow(sysctlKeyNUMABalancing, "0", componentVPP)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, sysctlreg.ErrDefaultNowNotRegistered) {
		return emitVPPSysctlDefault(sysctlKeyNUMABalancing, "0", false)
	}
	return false, err
}

// ensureSysctlFloor claims the net.core.rmem_max >= NLRxBufferSize() floor
// before managed VPP with LCP enabled executes, verifies procfs readback when
// present, and installs a runtime write guard rejecting lower sysctl writes.
func (m *VPPManager) ensureSysctlFloor() (bool, error) {
	floorStr := strconv.Itoa(nlRxBufferSize)
	claimed := true
	err := sysctlreg.SetFloorDefaultNow(sysctlKeyRmemMax, floorStr, componentVPP)
	if errors.Is(err, sysctlreg.ErrDefaultNowNotRegistered) {
		claimed, err = emitVPPSysctlDefault(sysctlKeyRmemMax, floorStr, true)
	}
	if err != nil {
		claimed = false
		now, readErr := kernelRmemMax()
		if readErr != nil {
			return false, rmemMaxWriteRefused(err)
		}
		if now < int64(nlRxBufferSize) {
			return false, rmemMaxWriteRefused(err)
		}
		// In a container the host owns the value, and its operator has raised it.
		logger().Info("vpp: Ze may not set net.core.rmem_max, and its value is high enough", "value", now, "error", err)
	}

	if rerr := verifyProcRmemMaxFloor(); rerr != nil {
		return claimed, rerr
	}

	removeGuard, guardErr := sysctlreg.RegisterWriteGuard(vppRmemWriteGuardName, newVPPRmemWriteGuard())
	if guardErr != nil {
		return claimed, fmt.Errorf("vpp: register sysctl write guard %s: %w", vppRmemWriteGuardName, guardErr)
	}
	m.rmemWriteGuardMu.Lock()
	m.removeRmemWriteGuard = removeGuard
	m.rmemWriteGuardMu.Unlock()
	return true, nil
}

// rmemMaxHostCommand sets the floor on the host itself. In a container no command of Ze
// can, because the value belongs to the host.
func rmemMaxHostCommand() string {
	return "sudo sysctl -w " + sysctlKeyRmemMax + "=" + strconv.Itoa(nlRxBufferSize)
}

func kernelRmemMax() (int64, error) {
	data, err := os.ReadFile(procRmemMaxPath()) //nolint:gosec // procfs path or test fixture root
	if err != nil {
		return 0, err
	}
	return sysctlreg.ParseInteger(string(data))
}

// rmemMaxWriteRefused says what a refused write of net.core.rmem_max means for VPP.
func rmemMaxWriteRefused(cause error) error {
	floor := strconv.Itoa(nlRxBufferSize)
	found := " is"
	if now, err := kernelRmemMax(); err == nil {
		found = " is " + textbuf.StrInt("", now) + ","
	}
	return opererr.Wrap(cause,
		"VPP cannot start: kernel "+sysctlKeyRmemMax+found+" below VPP minimum floor "+floor+", and Ze could not raise it",
		"VPP linux-nl sets nl-rx-buffer-size to "+floor+" bytes while LCP is active, and a lower "+sysctlKeyRmemMax+
			" clamps VPP's netlink receive socket. In a container the value belongs to the host, so run the command on the host",
		rmemMaxHostCommand())
}

func procRmemMaxPath() string {
	root := vppHostRoot()
	if root == "/" {
		if sysctlRoot := forcedVPPSysctlRoot(); sysctlRoot != "" {
			return filepath.Join(sysctlRoot, "net", "core", "rmem_max")
		}
	}
	return filepath.Join(root, "proc", "sys", "net", "core", "rmem_max")
}

func verifyProcRmemMaxFloor() error {
	procPath := procRmemMaxPath()
	data, err := os.ReadFile(procPath) //nolint:gosec // procfs path or test fixture root
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// refuse-by-default: guards VPPManager.ensureSysctlFloor -- fixture roots without procfs skip kernel readback
			return nil
		}
		return opererr.Wrap(err,
			"cannot verify kernel "+sysctlKeyRmemMax+" floor before starting VPP",
			"VPP linux-nl sets nl-rx-buffer-size to "+strconv.Itoa(nlRxBufferSize)+" bytes; "+procPath+" could not be read to verify it is not clamped.",
			rmemMaxFloorFix(),
		)
	}
	val, err := sysctlreg.ParseInteger(string(data))
	if err != nil {
		return opererr.Wrap(err,
			"cannot parse kernel "+sysctlKeyRmemMax+" from "+procPath,
			"VPP linux-nl sets nl-rx-buffer-size to "+strconv.Itoa(nlRxBufferSize)+" bytes and could not verify the kernel receive buffer ceiling.",
			rmemMaxFloorFix(),
		)
	}
	if val < int64(nlRxBufferSize) {
		return opererr.New(
			"kernel "+sysctlKeyRmemMax+" is "+textbuf.StrInt("", val)+", below VPP minimum floor "+strconv.Itoa(nlRxBufferSize),
			"VPP linux-nl sets nl-rx-buffer-size to "+strconv.Itoa(nlRxBufferSize)+" bytes while LCP is active; starting VPP with a lower "+sysctlKeyRmemMax+" clamps VPP's netlink receive socket. In a container the value belongs to the host: run "+rmemMaxHostCommand()+" there.",
			rmemMaxFloorFix(),
		)
	}
	return nil
}

func newVPPRmemWriteGuard() sysctlreg.WriteGuard {
	floor := int64(nlRxBufferSize)
	floorStr := strconv.Itoa(nlRxBufferSize)
	return func(key, value string) error {
		if key != sysctlKeyRmemMax {
			if sysctlreg.Canonical(key) != sysctlKeyRmemMax {
				return nil
			}
		}
		val, err := sysctlreg.ParseInteger(value)
		if err != nil {
			return opererr.Wrap(err,
				"sysctl "+sysctlKeyRmemMax+" value "+strconv.Quote(value)+" cannot be checked against VPP floor "+floorStr,
				"VPP linux-nl sets nl-rx-buffer-size to "+floorStr+" bytes while LCP is active.",
				rmemMaxFloorFix(),
			)
		}
		if val < floor {
			return opererr.New(
				"cannot lower "+sysctlKeyRmemMax+" to "+textbuf.StrInt("", val)+" while VPP LCP requires at least "+floorStr,
				"VPP linux-nl sets nl-rx-buffer-size to "+floorStr+" bytes while LCP is active; lowering "+sysctlKeyRmemMax+" clamps VPP's netlink receive socket (or disable VPP LCP with set vpp lcp enabled false).",
				rmemMaxFloorFix(),
			)
		}
		return nil
	}
}

// releaseVPPSysctlClaims removes VPP's runtime sysctl write guard and
// withdraws VPP's sysctl default claims when VPP stops or is disabled.
func (m *VPPManager) releaseVPPSysctlClaims() {
	m.rmemWriteGuardMu.Lock()
	remove := m.removeRmemWriteGuard
	m.removeRmemWriteGuard = nil
	m.rmemWriteGuardMu.Unlock()
	if remove != nil {
		remove()
	}
	m.releaseVPPSysctlDefaults()
}

// releaseVPPSysctlDefaults withdraws VPP's sysctl default claims when VPP
// stops or is disabled.
func (m *VPPManager) releaseVPPSysctlDefaults() {
	err := sysctlreg.ClearSourceDefaultsNow(componentVPP)
	if err == nil {
		return
	}
	if errors.Is(err, sysctlreg.ErrDefaultNowNotRegistered) {
		emitVPPSysctlClearSource()
		return
	}
	logger().Warn("vpp: failed to release VPP sysctl defaults",
		"code", doctorVPPNUMAAlignmentCode, "fix", vppNUMABalancingFix, "error", err)
}

func emitVPPSysctlDefault(key, value string, floor bool) (bool, error) {
	eb := getEventBus()
	if eb == nil {
		// refuse-by-default: guards VPPManager.runWithOps -- nil EventBus means no sysctl event was emitted
		return false, nil
	}
	payload, err := json.Marshal(struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Source string `json:"source"`
		Floor  bool   `json:"floor,omitempty"`
	}{Key: key, Value: value, Source: componentVPP, Floor: floor})
	if err != nil {
		return false, err
	}
	if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventDefault, string(payload)); err != nil {
		return false, err
	}
	return true, nil
}

func emitVPPSysctlClearSource() {
	eb := getEventBus()
	if eb == nil {
		return
	}
	payload, err := json.Marshal(struct {
		Source string `json:"source"`
	}{Source: componentVPP})
	if err != nil {
		return
	}
	if _, err := eb.Emit(sysctlevents.Namespace, sysctlevents.EventClearSourceDefaults, string(payload)); err != nil {
		logger().Warn("vpp: failed to emit sysctl clear-source-defaults for VPP",
			"code", doctorVPPNUMAAlignmentCode, "fix", vppNUMABalancingFix, "error", err)
	}
}

func (m *VPPManager) cardsFilePath() string {
	return filepath.Join(m.confDir, "cards")
}

func (m *VPPManager) syncCardsFile() error {
	if m.confDir == "" {
		return errors.New("vpp cards path directory is empty")
	}
	cardsPath := m.cardsFilePath()
	if info, err := os.Lstat(cardsPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing symlinked cards file %s", cardsPath)
	}
	if len(m.settings.DPDK.Interfaces) == 0 {
		return m.removeCardsFile()
	}
	if len(m.settings.DPDK.Interfaces) > 256 {
		return errors.New("too many VPP DPDK interfaces (max 256)")
	}
	var tb textbuf.Buffer
	for _, iface := range m.settings.DPDK.Interfaces {
		if err := validatePCIAddress(iface.PCIAddress); err != nil {
			return fmt.Errorf("dpdk card %q: %w", iface.PCIAddress, err)
		}
		tb.Str(iface.PCIAddress).Byte('\n')
	}
	if err := os.MkdirAll(m.confDir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(m.confDir, ".cards-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.WriteString(tb.String()); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o640); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, cardsPath); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}

func (m *VPPManager) removeCardsFile() error {
	if m.confDir == "" {
		return nil
	}
	cardsPath := m.cardsFilePath()
	if info, err := os.Lstat(cardsPath); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	err := os.Remove(cardsPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// emitEvent emits a VPP lifecycle event on the EventBus.
func (m *VPPManager) emitEvent(eventType string) {
	m.emitEventPayload(eventType, nil)
}

func (m *VPPManager) emitEventPayload(eventType string, payload any) {
	switch eventType {
	case vppevents.EventLost:
		if p, ok := payload.(vppevents.LostPayload); ok {
			recordVPPLossMetric(p.Cause)
		}
	case vppevents.EventAdopted:
		recordVPPAdoptionMetric()
	case vppevents.EventWithdrawn:
		if p, ok := payload.(vppevents.WithdrawnPayload); ok {
			recordVPPWithdrawalMetric(p.Reason)
		}
	}
	eb := getEventBus()
	if eb == nil {
		return
	}
	encoded := "{}"
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			logger().Error("vpp: marshal event payload failed", "code", codeDoctorVPPProcess, "event", eventType, "error", err)
			return
		}
		encoded = string(raw)
	}
	// Signal events must pass "{}" so both legacy events.AsString listeners
	// and JSON-enveloped bus endpoints (rpc.EventEnvelope) accept the payload.
	if _, err := eb.Emit(vppevents.Namespace, eventType, encoded); err != nil {
		logger().Error("vpp: emit event failed", "code", codeDoctorVPPProcess, "event", eventType, "error", err)
	}
}
