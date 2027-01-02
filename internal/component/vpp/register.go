// Design: docs/research/vpp-deployment-reference.md -- VPP component registration
// Overview: vpp.go -- VPPManager lifecycle

package vpp

import (
	"context"
	"net"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysctlevents "github.com/ze-software/ze/internal/component/sysctl/events"
	vppyang "github.com/ze-software/ze/internal/component/vpp/yang"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/programbundle"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func vppSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: vppevents.Namespace + ":" + vppevents.EventConnected},
		{Message: vppevents.Namespace + ":" + vppevents.EventReconnected},
		{Message: vppevents.Namespace + ":" + vppevents.EventDisconnected},
		{Message: vppevents.Namespace + ":" + vppevents.EventLost},
		{Message: vppevents.Namespace + ":" + vppevents.EventAdopted},
		{Message: vppevents.Namespace + ":" + vppevents.EventWithdrawn},
		{Message: vppevents.Namespace + ":" + vppevents.EventRecovered},
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventDefault},
		{Message: sysctlevents.Namespace + ":" + sysctlevents.EventClearSourceDefaults},
	}
}

const (
	componentVPP = "vpp"
	// dependencyKernel names the doctor check every VPP check runs behind.
	dependencyKernel = "kernel"
)

func init() {
	_ = events.RegisterNamespace(vppevents.Namespace,
		vppevents.EventConnected, vppevents.EventDisconnected, vppevents.EventReconnected,
		vppevents.EventLost, vppevents.EventAdopted, vppevents.EventWithdrawn, vppevents.EventRecovered,
	)
	config.MustRegisterDeletedLeaf(
		[]string{componentVPP},
		"external",
		"Ze starts VPP itself.",
		"Delete the external line from the vpp block, then run ze config validate <file>.",
	)

	reg := registry.Registration{
		Name:                    componentVPP,
		Description:             "VPP data plane lifecycle management",
		Features:                "yang",
		YANG:                    vppyang.ZeVPPConf,
		ConfigRoots:             []string{componentVPP},
		Dependencies:            []string{"sysctl"},
		InProcessConfigVerifier: verifyVPPConfig,
		Sends:                   vppSends(),
		RunEngine:               runVPPEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setVPPLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			setVPPMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setVPPEventBus(eb)
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			setVPPLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	// The registration is a compile-time value, so a refusal (a duplicate
	// name, a missing handler) is a Ze defect no config can reach.
	if err := registry.Register(reg); err != nil {
		panic("BUG: vpp: registration failed: " + err.Error())
	}
	if err := registerVPPOperations(); err != nil {
		panic("BUG: vpp: operation decomposer registration failed: " + err.Error())
	}
	if err := config.RegisterCandidateVerifier("vpp-interface-refs", verifyVPPInterfaceRefs); err != nil {
		panic("BUG: vpp: candidate verifier registration failed: " + err.Error())
	}
	if err := config.RegisterCandidateVerifier("vpp-sysctl-floors", verifyVPPSysctlFloors); err != nil {
		panic("BUG: vpp: candidate verifier registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(vppInterfaceInUseDoctorCheck()); err != nil {
		panic("BUG: vpp: doctor check registration failed: " + err.Error())
	}
	programbundle.MustRegister(programbundle.ProgramSpec{Name: componentVPP})
	if err := diagnostic.RegisterDoctorCheck(vppBundleDoctorCheck()); err != nil {
		panic("BUG: vpp: bundle doctor check registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(vppUnitDoctorCheck()); err != nil {
		panic("BUG: vpp: unit doctor check registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(vppRecoveryDoctorCheck()); err != nil {
		panic("BUG: vpp: recovery doctor check registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(vppStartMethodDoctorCheck()); err != nil {
		panic("BUG: vpp: start-method doctor check registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(vppPortAbsentDoctorCheck()); err != nil {
		panic("BUG: vpp: port-absent doctor check registration failed: " + err.Error())
	}
}

func verifyVPPConfig(sections []sdk.ConfigSection) error {
	parsed, err := ParseConfigSections(sections)
	if err != nil {
		return err
	}
	if err := parsed.Validate(); err != nil {
		return err
	}
	return verifyVPPDPDKQueues(parsed)
}

func liveVPPConfigVerifyHandler(cfgTx *sdk.ConfigTx[*VPPSettings]) sdk.ConfigVerifyWithContextHandler {
	base := vppConfigVerifyHandler(cfgTx)
	return func(sections []sdk.ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		warnings, err := base(sections, origin)
		if err != nil {
			return nil, err
		}
		settings, present, err := parseVPPTransaction(sections)
		if err != nil {
			return nil, err
		}
		// refuse-by-default: guards liveVPPConfigVerifyHandler -- absent VPP requires no host unit or capability check
		if !present {
			return warnings, nil
		}
		// refuse-by-default: guards liveVPPConfigVerifyHandler -- disabled VPP requires no host unit or capability check
		if !settings.Enabled {
			return warnings, nil
		}
		if err := checkVPPStartMethodForCommit(settings); err != nil {
			return nil, err
		}
		if err := checkVPPMemoryStartForCommit(settings); err != nil {
			return nil, err
		}
		return warnings, nil
	}
}

// refuseUnstoppableVPP refuses a commit that needs another VPP while the running one
// cannot be stopped for it, before any plugin applies a part of that commit. Install asks
// again, because VPP can move in between.
func refuseUnstoppableVPP(runtime *vppLifecycle, next sdk.ConfigVerifyWithContextHandler) sdk.ConfigVerifyWithContextHandler {
	return func(sections []sdk.ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		warnings, err := next(sections, origin)
		if err != nil {
			return nil, err
		}
		settings, present, err := parseVPPTransaction(sections)
		if err != nil {
			return nil, err
		}
		// refuse-by-default: guards runVPPEngineWithOptions -- a commit without VPP settings asks for no other VPP
		if !present {
			return warnings, nil
		}
		if err := runtime.CheckStop(settings); err != nil {
			return nil, err
		}
		return warnings, nil
	}
}

// runVPPEngine is the plugin RunEngine entry point.
// It binds one configuration transaction and starts its owned manager only
// from OnStarted. That callback waits until the actual API is ready.
func runVPPEngine(conn net.Conn) int {
	return runVPPEngineWithOptions(conn, nil, true)
}

func runVPPEngineWithOptions(conn net.Conn, runner vppRun, checkLiveStartMethod bool) int {
	lg := logger()
	lg.Debug("vpp plugin starting")

	p := sdk.NewWithConn(componentVPP, conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	ownRunner := runner == nil
	if ownRunner {
		runner = runConfiguredVPP
	}
	runtime := newVPPLifecycle(ctx, runner)
	// restarts is set when ze announces a planned restart, and never cleared: ze ends.
	var restarts atomic.Bool
	if ownRunner {
		runtime.prepareStop = prepareVPPStopForCommit
		runtime.endLeftVPP = endVPPLeftByManager(restarts.Load)
	}
	cfgTx := newVPPConfigTx(runtime)
	cfgTx.Register(p)
	registerVPPVerifyWarnings(p, cfgTx)
	if checkLiveStartMethod {
		p.OnConfigVerifyWithContext(refuseUnstoppableVPP(runtime, liveVPPConfigVerifyHandler(cfgTx)))
	}
	registerVPPOperationCallbacks(p, cfgTx)
	p.OnStarted(func(context.Context) error { return runtime.Start() })
	// VPP drains nothing. The drain is where ze says how it ends.
	p.OnDrain(func(_ context.Context, input rpc.DrainInput) error {
		if !input.IsInstanceScoped() {
			restarts.Store(input.Kind == rpc.DrainKindRestart)
		}
		return nil
	})
	rc := 0
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:      startupConfigRoots(),
		ConfigOperations: vppOperationDecls(),
		Sends:            vppSends(),
		// Candidate startup and restoration each have a 45-second bound, and so has
		// the stop of a VPP in its systemd unit before each of them. The remaining
		// allowance covers their cancellation and joined stops.
		ApplyBudget: 210,
		DrainBudget: 1,
	}); err != nil {
		lg.Error("vpp plugin failed", "code", diagnostic.CodeDoctorPluginStopped, "error", err)
		rc = 1
	}

	if err := runtime.Stop(); err != nil {
		report.RaiseWarningFix(processReportSource, codeDoctorVPPProcess, "manager-stop",
			"VPP manager cleanup failed", processReportFix, map[string]any{reportDetailErrorKey: err.Error()})
		lg.Error("vpp manager stopped with an error", "code", codeDoctorVPPProcess,
			"fix", processReportFix, "error", err)
		rc = 1
	}

	return rc
}

// runConfiguredVPP resolves where VPP comes from and runs its manager. Both start
// methods run `ze vpp bundle exec`: systemd through the unit, and Ze as its own
// child on a host without systemd.
func runConfiguredVPP(ctx context.Context, settings *VPPSettings, requirements *startupRequirements,
	reconnected bool, receipt chan<- startupSignal) (failure error) {
	sent := false
	defer func() {
		if failure != nil && !sent && receipt != nil {
			receipt <- startupFailed{err: failure}
		}
	}()
	unitName := ""
	if vppUsesSystemdUnit() {
		if uErr := checkVPPUnitSetup(); uErr != nil {
			return uErr
		}
		resolvedUnit, unitErr := resolveVPPUnitName()
		if unitErr != nil {
			return &bundleRefusalError{
				Code:    doctorVPPUnitControlCode,
				Message: unitErr.Error(),
				Fix:     vppInstallFix,
			}
		}
		unitName = resolvedUnit
	}
	bundle, err := resolveVPPBundle()
	if err != nil {
		return err
	}
	manifestSHA, err := bundle.manifestDigest()
	if err != nil {
		return &bundleRefusalError{
			Code:    doctorVPPBundleDamagedCode,
			Message: "cannot compute the digest of the VPP manifest",
			Fix:     bundleDoctorFixCommand,
			Cause:   err,
		}
	}
	// startup.conf carries the choice to the start command, which has another
	// environment in the unit of VPP.
	effective := *settings
	effective.PluginDir = bundle.pluginDir()

	files := vppStartFiles{dir: vppRunDir()}
	command := []string{ownProgramPath, componentVPP, vppRuntimeSub, vppRuntimeExecSub,
		"--start-record", files.path(vppStartRecordFile), "--config"}

	manager := NewVPPManagerCommand(&effective, files.dir, command)
	manager.requirements = requirements
	manager.hasRunOnce = reconnected
	manager.startup = receipt
	manager.unitName = unitName
	manager.manifestSHA256 = manifestSHA
	manager.startRecordPath = files.path(vppStartRecordFile)
	manager.startFiles = &files
	if bundle.fromMemory() {
		manager.startsFromMemory = func() error { return checkMemoryStart(bundle, &effective) }
	}
	if hist, ok := ctx.Value(lifecycleHistoryContextKey{}).(*lifecycleHistory); ok && hist != nil {
		manager.history = hist
	}
	if clock, ok := ctx.Value(startClockContextKey{}).(chan<- bool); ok {
		manager.startClock = clock
	}
	sent = true // From here on the manager owns the receipt.
	return manager.Run(ctx)
}
