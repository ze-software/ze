// Design: docs/architecture/core-design.md -- Traffic component reactor
// Related: backend.go -- Backend interface consumed by OnConfigure/OnConfigApply
// Related: config.go -- ParseTrafficConfig called from parseTrafficSections
// Related: reapply.go -- engineState and ReapplyBackend
// Related: leave.go -- putBack and emptyBackend, which undo a commit and leave a backend

package traffic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	trafficyang "github.com/ze-software/ze/internal/component/traffic/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	errTrafficControlNoBackendConfiguredAnd = diagnostic.HostVerdict(errors.New("traffic-control: no backend configured and no OS default available"))
	errTrafficControlConfigApplyNoBackend   = errors.New("traffic-control config apply: no backend available")
)

// configRootTraffic is the nested YANG config path that the traffic plugin
// owns (traffic/control). The plugin-server ExtractConfigSubtree helper wraps
// the delivered section as {"traffic":{"control":{...}}}. This string, the
// ConfigRoots/WantsConfig entries, and the YANG container path MUST match.
const configRootTraffic = "traffic/control"

// backendLeafPath is the YANG path of this component's declared data-plane
// selector leaf.
const backendLeafPath = "/traffic/control/backend"

// vppPlugin is the registration name of the VPP component
// (internal/component/vpp), which the VPP traffic backend drives. backendVPP
// is the backend leaf value that selects that backend
// (internal/plugins/traffic/vpp). The two spellings match, but they are two
// facts: one names a plugin, the other a value of the leaf. The config need
// built from them pulls the component only when the leaf selects vpp, and
// refuses that value in a build without ze_vpp at validate, commit and boot,
// before LoadBackend would fail at apply.
const (
	vppPlugin           = "vpp"
	backendVPP          = "vpp"
	trafficKeyControl   = "control"
	trafficKeyBackend   = "backend"
	trafficKeyInterface = "interface"
	trafficKeyQdisc     = "qdisc"
	trafficKeyRate      = "rate"
)

// trafficConfig is the parsed, in-memory view of the traffic-control section.
// Held between OnConfigVerify and OnConfigApply.
type trafficConfig struct {
	Backend    string
	Interfaces map[string]InterfaceQoS
}

// parseTrafficSections extracts the traffic-control section from the SDK
// payload and returns a trafficConfig. Absent sections yield the default
// backend and an empty interface map so callers need not special-case the
// "no traffic-control configured" path.
func parseTrafficSections(sections []sdk.ConfigSection) (*trafficConfig, error) {
	for _, s := range sections {
		if s.Root != configRootTraffic {
			continue
		}
		return parseTrafficSectionData(s.Data)
	}
	return &trafficConfig{Backend: defaultBackendName, Interfaces: map[string]InterfaceQoS{}}, nil
}

// parseTrafficSectionData parses the raw JSON string delivered to the plugin.
// ParseTrafficConfig ignores the `backend` leaf, so we extract it directly
// here from the same JSON; the existing parser produces the per-interface QoS
// map. Single unmarshal, two outputs.
func parseTrafficSectionData(data string) (*trafficConfig, error) {
	cfg := &trafficConfig{Backend: defaultBackendName, Interfaces: map[string]InterfaceQoS{}}

	if strings.TrimSpace(data) == "" {
		return cfg, nil
	}

	var root map[string]any
	if err := json.Unmarshal([]byte(data), &root); err != nil {
		return nil, fmt.Errorf("traffic-control config: unmarshal: %w", err)
	}
	// Section is wrapped by ExtractConfigSubtree as {"traffic":{"control":{...}}}.
	if tcMap := controlSubtree(root); tcMap != nil {
		if b, ok := tcMap[trafficKeyBackend].(string); ok && b != "" {
			cfg.Backend = b
		}
	}

	ifaces, err := parseTrafficConfig(data)
	if err != nil {
		return nil, err
	}
	cfg.Interfaces = ifaces
	return cfg, nil
}

// setLogger stores the engine-provided logger for package-level use.
// It writes to the shared loggerPtr declared in backend.go.
func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

func init() {
	reg := registry.Registration{
		Name:                 trafficReportSource,
		Description:          "Traffic control qdisc, class, and filter management",
		Features:             "yang",
		YANG:                 trafficyang.ZeTrafficControlConf,
		ConfigRoots:          []string{configRootTraffic},
		OptionalDependencies: []string{vppPlugin},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{trafficReportSource, trafficKeyControl, trafficKeyBackend},
			Value:     backendVPP,
			Providers: []string{vppPlugin},
		}},
		DataPlaneSelector: &registry.DataPlaneSelector{
			LeafPath:           backendLeafPath,
			Roots:              []string{configRootTraffic},
			RegisteredBackends: RegisteredBackends,
		},
		InProcessConfigVerifier: verifyTrafficConfig,
		RunEngine:               runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		// The engine loads the traffic backend every other component of the daemon
		// reads through GetBackend.
		RunsInProcessOnly: true,
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: traffic: registration failed: " + err.Error())
	}
	registerQdiscMetricsCollector()
	registerReapplyCode()
	registerPendingCode()
	registerLeftBehindCode()
	registerMissingCode()
	registerRefusedCode()
}

func verifyTrafficConfig(sections []sdk.ConfigSection) error {
	_, err := parseAndVerifyTrafficSections(sections)
	return err
}

func parseAndVerifyTrafficSections(sections []sdk.ConfigSection) (*trafficConfig, error) {
	cfg, err := parseTrafficSections(sections)
	if err != nil {
		return nil, fmt.Errorf("traffic-control config: %w", err)
	}
	// A reload that drops the traffic-control section is a valid state
	// (operator removed QoS). Accept it without a backend-gate call;
	// OnConfigApply will apply the empty desired state.
	if !hasTrafficSection(sections) {
		return cfg, nil
	}
	if cfg.Backend == "" {
		return nil, errTrafficControlNoBackendConfiguredAnd
	}
	if err := RunVerifier(cfg.Backend, cfg.Interfaces); err != nil {
		return nil, fmt.Errorf("traffic-control backend %q: %w", cfg.Backend, err)
	}
	return cfg, nil
}

// runEngine is the engine-mode entry point for the traffic plugin. It uses
// the SDK 5-stage protocol to receive configuration and drives the active
// backend's Apply call on startup and each reload.
func runEngine(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("traffic plugin starting")

	p := sdk.NewWithConn("traffic", conn)
	defer func() { _ = p.Close() }()

	// ownsBackend records whether this run loaded a traffic backend in
	// OnConfigure or OnConfigApply. CloseBackend restores every root qdisc this
	// plugin replaced, so it MUST run on post-load failure exits too, while a
	// Stage 1 abort (or a run that never loaded a backend) MUST NOT close a
	// backend owned by another live instance.
	var ownsBackend atomic.Bool
	state := &engineState{}
	defer func() {
		if !ownsBackend.Load() {
			return
		}
		closeErr := CloseBackend()
		reportUnrestored(state.loaded, closeErr)
		if closeErr == nil {
			log.Info("traffic backend closed")
		}
		// What the observers applied went with the backend. At daemon stop that is
		// expected, and each of them would report every limit it lost.
		if !registry.DaemonStopping() {
			clearPendingTraffic()
			notifyBackendObservers()
		}
	}()

	// A dataplane restart can have a reapply in progress when the engine ends.
	// Deferred calls run last to first: runCtx is canceled, stop waits for that
	// reapply, and only then does the function above close the backend.
	defer state.stop()

	// runCtx is the plugin-lifetime context captured by the OnConfigure /
	// OnConfigApply closures and threaded into backend.Apply. The SDK's
	// OnConfigApply does not carry a ctx, so we synthesize one from
	// sdk.SignalContext: on SIGINT/SIGTERM runCtx cancels and any in-flight
	// Apply's WaitConnected (trafficvpp) unblocks immediately. Internal
	// (goroutine) plugins still get the right behavior -- ze's own signal
	// handler closes the SDK pipe which returns p.Run; runCtx cancellation
	// in that case is a no-op belt-and-braces safety net.
	runCtx, stopSignalNotify := sdk.SignalContext()
	defer stopSignalNotify()

	// pendingCfg carries the verified reload config from OnConfigVerify into
	// OnConfigApply. Cleared when OnConfigApply consumes it.
	var pendingCfg *trafficConfig

	// activeCfg tracks the config that is to run, so OnConfigApply can diff
	// against it and OnConfigRollback can restore it: the last one applied, or
	// the one before a commit that was refused, stored before the undo applies
	// it. It is no proof that the dataplane holds that config. Initialized
	// from OnConfigure so the first reload rollback restores startup state.
	// A backend whose dataplane restarted applies it again (ReapplyBackend),
	// which state.mu keeps apart from the handlers below.
	state.ctx = runCtx
	activeCfg := &state.active
	var activeJournal *sdk.Journal

	// loadBackend replaces the loaded backend, which LoadBackend closes. The
	// caller MUST hold state.mu.
	//
	// unrestored is the error of that close, nil when the backend left nothing in
	// its dataplane. The caller reports it, unless the backend comes back.
	var unrestored error
	// leftoversOwed is set until the loaded backend took a config, because only then
	// can Ze release what an earlier one left limited in its dataplane.
	leftoversOwed := false
	// observersOwed is set when the loaded backend took its first config, until
	// notifyOwed runs the callbacks. state.mu protects it.
	observersOwed := false
	loadBackend := func(name string) error {
		closeErr, err := replaceBackend(name)
		if err != nil {
			return fmt.Errorf("traffic-control backend %q: %w", name, err)
		}
		unrestored = closeErr
		leftoversOwed = true
		ownsBackend.Store(true)
		state.loaded = name
		log.Info("traffic-control backend loaded", "backend", name)
		return nil
	}

	// releaseLeftovers runs restoreLeftovers once for each backend loaded. The caller
	// MUST hold state.mu, and the loaded backend MUST have taken a config, so that it
	// knows the interfaces that config still names.
	releaseLeftovers := func() {
		if !leftoversOwed {
			return
		}
		leftoversOwed = false
		restoreLeftovers(runCtx, GetBackend(), state.loaded)
		observersOwed = true
	}

	// notifyOwed runs the callbacks of RegisterBackendObserver when a handler left
	// them owed. A handler MUST defer it before it takes state.mu: deferred calls run
	// last to first, so the callbacks run with the lock released.
	notifyOwed := func() {
		state.mu.Lock()
		owed := observersOwed
		observersOwed = false
		state.mu.Unlock()
		if owed {
			notifyBackendObservers()
		}
	}

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		defer notifyOwed()
		state.mu.Lock()
		defer state.mu.Unlock()
		// Published here and not at the start of the run: an engine refused at
		// Stage 1 MUST NOT take the place of the live one.
		runningEngine.Store(state)
		cfg, err := parseTrafficSections(sections)
		if err != nil {
			return fmt.Errorf("traffic-control config: %w", err)
		}

		// No traffic-control section in the payload: operator has no QoS
		// configured. Remain idle -- no backend load, no Apply call.
		if !hasTrafficSection(sections) {
			log.Debug("traffic-control: no configuration, plugin idle")
			activeCfg.Store(cfg)
			return nil
		}

		if cfg.Backend == "" {
			return errTrafficControlNoBackendConfiguredAnd
		}

		if err := loadBackend(cfg.Backend); err != nil {
			return err
		}

		if err := applyPresent(runCtx, GetBackend(), cfg.Interfaces); err != nil {
			if errors.Is(err, ErrBackendNotReady) {
				activeCfg.Store(cfg)
				raisePendingTraffic(cfg.Backend)
				log.Info("traffic-control config recorded while backend is not connected",
					"backend", cfg.Backend, "interfaces", len(cfg.Interfaces))
				return nil
			}
			return fmt.Errorf("traffic-control config apply: %w", outsideCommit(err))
		}
		releaseLeftovers()
		activeCfg.Store(cfg)
		clearReapplyFailure()
		clearPendingTraffic()
		log.Info("traffic-control config applied", "interfaces", len(cfg.Interfaces))
		return nil
	})

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseAndVerifyTrafficSections(sections)
		if err != nil {
			return err
		}
		pendingCfg = cfg
		if !hasTrafficSection(sections) {
			log.Debug("traffic-control config verified: no traffic-control section")
			return nil
		}
		log.Debug("traffic-control config verified", "backend", cfg.Backend)
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		defer notifyOwed()
		state.mu.Lock()
		defer state.mu.Unlock()
		cfg := pendingCfg
		pendingCfg = nil
		if cfg == nil {
			log.Warn("traffic-control config apply: no pending config (verify not called?)")
			// Nothing of this transaction to undo. The SDK runs the rollback
			// handler after any accepted apply, so an undo set kept from an
			// earlier, committed apply would otherwise be replayed.
			activeJournal = nil
			return nil
		}

		// Counted from here, so the time spent on emptying the backend this commit
		// leaves comes off that of the next one (applyWithin). An undo runs after
		// this handler returned, and takes a bound of its own.
		started := time.Now()

		// The undo set kept from the last commit undoes that commit, not this one.
		activeJournal = nil
		previousCfg := activeCfg.Load()
		previous := interfacesOf(previousCfg)

		// Pick the backend to program: explicit config wins, then the
		// previously-applied backend, finally the OS default.
		desiredBackend := cfg.Backend
		if desiredBackend == "" && previousCfg != nil {
			desiredBackend = previousCfg.Backend
		}
		if desiredBackend == "" {
			desiredBackend = defaultBackendName
		}
		if desiredBackend == "" {
			return errTrafficControlConfigApplyNoBackend
		}

		// leaveToRollback ends a commit that failed with cause, and makes undo what
		// the transaction rollback runs. undo MUST NOT run here: the interface
		// component applied first, so the config names still select the devices of
		// the refused commit, and a device that commit deleted is not back. Its own
		// undo restores both before the rollback reaches this plugin.
		leaveToRollback := func(cause error, undo func() error) error {
			owed := sdk.NewJournal()
			if err := owed.Record(func() error { return nil }, undo); err != nil {
				return errors.Join(cause, err)
			}
			activeJournal = owed
			return &undoOwedError{cause: cause}
		}

		j := sdk.NewJournal()

		// replaced is the backend this commit takes the place of, empty when the
		// commit keeps the loaded backend or loads the first one. Leaving it is a
		// step of its own: undoing the commit loads it again and gives it the
		// previous config, which the new backend cannot hold.
		replaced := ""
		leaving := state.loaded
		if leaving != desiredBackend {
			replaced = leaving
		}
		unrestored = nil
		restorePrevious := func() error {
			// Before the attempt: this commit is refused, so a dataplane that
			// restarts after a failed attempt MUST NOT get its config.
			activeCfg.Store(previousCfg)
			if state.loaded != replaced {
				abandoned := state.loaded
				if err := loadBackend(replaced); err != nil {
					return fmt.Errorf("traffic-control rollback: %w", err)
				}
				reportUnrestored(abandoned, unrestored)
			}
			if err := applyAgain(runCtx, GetBackend(), previous); err != nil {
				if errors.Is(err, ErrBackendNotReady) {
					raisePendingTraffic(replaced)
					return nil
				}
				return fmt.Errorf("traffic-control rollback to backend %q: %w", replaced, err)
			}
			releaseLeftovers()
			clearReapplyFailure()
			clearPendingTraffic()
			return nil
		}

		// unreached is why the replaced backend could not be emptied, nil when it
		// was.
		var unreached error
		if replaced != "" {
			var err error
			unreached, err = emptyBackend(runCtx, GetBackend())
			if err != nil {
				err = fmt.Errorf("traffic-control: remove the config from backend %q: %w", replaced, err)
				if !errors.Is(err, sdk.ErrRunningConfigLost) {
					// The backend put its config back itself (Backend.Apply).
					return err
				}
				return leaveToRollback(err, restorePrevious)
			}
			if err := j.Record(func() error { return loadBackend(desiredBackend) }, restorePrevious); err != nil {
				return leaveToRollback(err, restorePrevious)
			}
		} else if GetBackend() == nil || state.loaded == "" {
			// Never over itself: a new instance reads what the old one stored
			// before the Close of the old one removes it.
			if err := loadBackend(desiredBackend); err != nil {
				return err
			}
		}

		b := GetBackend()

		// undoProgram undoes this commit on the backend it programmed. The
		// interfaces only this commit has are released first, because the kernel
		// Apply leaves an interface it is not given as it is. With no previous
		// config, that and an empty Apply leave nothing of the commit. A backend
		// this commit loaded in place of another is emptied: restorePrevious then
		// gives the previous config to the one it belongs to.
		undoProgram := func() error {
			if replaced != "" {
				abandonBackend(runCtx, b, desiredBackend)
				return nil
			}
			// Before the attempt, as in restorePrevious. A later reload measures
			// against this config too.
			activeCfg.Store(previousCfg)
			if err := putBack(runCtx, b, cfg.Interfaces, previous); err != nil {
				if errors.Is(err, ErrBackendNotReady) {
					raisePendingTraffic(desiredBackend)
					return nil
				}
				return fmt.Errorf("traffic-control rollback: %w", err)
			}
			// Owed still when the undone commit loaded the first backend and failed.
			releaseLeftovers()
			clearReapplyFailure()
			clearPendingTraffic()
			return nil
		}

		var pending bool
		err := j.Record(
			func() error {
				err := applyWithin(runCtx, b, started, func(ctx context.Context) error { return b.Apply(ctx, cfg.Interfaces) })
				if errors.Is(err, ErrBackendNotReady) {
					pending = true
					return nil
				}
				if err != nil {
					return fmt.Errorf("traffic-control reload: %w", err)
				}
				// Last, because the Apply can still find an interface that does not
				// exist, and such a commit MUST NOT change anything.
				if err := releaseInterfaces(runCtx, b, previous, cfg.Interfaces); err != nil {
					return fmt.Errorf("traffic-control reload: %w", err)
				}
				return nil
			},
			undoProgram,
		)
		if err != nil {
			// The journal keeps no undo for a step that failed, so each case below
			// names its own. A backend that restores the original state of an
			// interface leaves a failed Apply half done. Any other one undid it,
			// unless its error says it could not (Backend.Apply).
			lost := errors.Is(err, sdk.ErrRunningConfigLost)
			if replaced != "" {
				return leaveToRollback(err, func() error {
					// Here and not before the answer of this commit: the dataplane has
					// emptyTimeout for it, which the apply budget does not hold.
					if lost {
						abandonBackend(runCtx, b, desiredBackend)
					}
					return restorePrevious()
				})
			}
			if _, halfDone := b.(OriginalStateRestorer); halfDone {
				return leaveToRollback(err, undoProgram)
			}
			if !lost {
				return err
			}
			// The backend starts from nothing at its next Apply, which the
			// rollback makes.
			return leaveToRollback(err, undoProgram)
		}
		if unreached != nil {
			reportLeftBehind(replaced, unreached)
		}
		reportUnrestored(leaving, unrestored)
		activeCfg.Store(cfg)
		activeJournal = j
		if pending {
			raisePendingTraffic(desiredBackend)
			log.Info("traffic-control config recorded while backend is not connected",
				"backend", desiredBackend, "interfaces", len(cfg.Interfaces))
			return nil
		}
		clearReapplyFailure()
		clearPendingTraffic()
		clearLeftOut(nil, nil) // the commit limits every interface it names
		releaseLeftovers()
		log.Info("traffic-control config reloaded", "interfaces", len(cfg.Interfaces))
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		defer notifyOwed()
		state.mu.Lock()
		defer state.mu.Unlock()
		j := activeJournal
		activeJournal = nil
		// refuse-by-default: guards runEngine -- with no undo set, this transaction changed nothing that is still in force
		if j == nil {
			return nil
		}
		if errs := j.Rollback(); len(errs) > 0 {
			return fmt.Errorf("traffic-control rollback: %d errors: %w", len(errs), errors.Join(errs...))
		}
		log.Info("traffic-control config rolled back")
		return nil
	})

	ctx := context.Background()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootTraffic},
		VerifyBudget: 2,
		ApplyBudget:  int(applyBudget / time.Second),
	}); err != nil {
		log.Error("traffic plugin failed", "error", err)
		return 1
	}

	return 0
}

// hasTrafficSection reports whether the SDK delivered a traffic-control
// section in this payload. Used so the reactor can distinguish "config
// genuinely carries no traffic-control block" from "config has the block
// but no interfaces underneath" -- the latter still demands a gate call.
func hasTrafficSection(sections []sdk.ConfigSection) bool {
	for _, s := range sections {
		if s.Root == configRootTraffic {
			return true
		}
	}
	return false
}
