// Design: docs/research/vpp-deployment-reference.md -- VPP component registration
// Overview: vpp.go -- VPPManager lifecycle

package vpp

import (
	"context"
	"net"
	"path/filepath"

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
	if runner == nil {
		repair := &bundleRepairState{}
		runner = func(runCtx context.Context, settings *VPPSettings, requirements *startupRequirements,
			reconnected bool, receipt chan<- error) error {
			return runConfiguredVPPWithRepair(runCtx, settings, requirements, reconnected, receipt, repair)
		}
	}
	runtime := newVPPLifecycle(ctx, runner)
	cfgTx := newVPPConfigTx(runtime)
	cfgTx.Register(p)
	registerVPPVerifyWarnings(p, cfgTx)
	if checkLiveStartMethod {
		p.OnConfigVerifyWithContext(liveVPPConfigVerifyHandler(cfgTx))
	}
	registerVPPOperationCallbacks(p, cfgTx)
	p.OnStarted(func(context.Context) error { return runtime.Start() })
	rc := 0
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:      startupConfigRoots(),
		ConfigOperations: vppOperationDecls(),
		Sends:            vppSends(),
		// Candidate startup and restoration each have a 45-second bound.
		// The remaining allowance covers their cancellation and joined stops.
		ApplyBudget: 120,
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

func runConfiguredVPPWithRepair(ctx context.Context, settings *VPPSettings, requirements *startupRequirements,
	reconnected bool, receipt chan<- error, repair *bundleRepairState) error {
	var command []string
	var unitName string
	var manifestSHA string
	effective := *settings
	if vppUsesSystemdUnit() {
		if uErr := checkVPPUnitSetup(); uErr != nil {
			if receipt != nil {
				receipt <- uErr
			}
			return uErr
		}
		resolvedUnit, unitErr := resolveVPPUnitName()
		if unitErr != nil {
			refusal := &bundleRefusalError{
				Code:    doctorVPPUnitControlCode,
				Message: unitErr.Error(),
				Fix:     vppInstallFix,
				Cause:   unitErr,
			}
			if receipt != nil {
				receipt <- refusal
			}
			return refusal
		}
		unitName = resolvedUnit
	}
	resolved, err := resolveVPPBundle(ctx, &effective, repair)
	if err != nil {
		if receipt != nil {
			receipt <- err
		}
		return err
	}
	if resolved.Found.Manifest.PluginDir != "" {
		effective.PluginDir = filepath.Join(resolved.Found.Dir, filepath.FromSlash(resolved.Found.Manifest.PluginDir))
	}
	command = append([]string{resolved.Command}, resolved.Args...)
	sha, shaErr := manifestFileSHA256(resolved.Found)
	if shaErr != nil {
		if unitName != "" {
			refusal := &bundleRefusalError{
				Code:    doctorVPPBundleDamagedCode,
				Message: "cannot compute VPP manifest digest: " + shaErr.Error(),
				Fix:     bundleDoctorFixCommand,
				Cause:   shaErr,
			}
			if receipt != nil {
				receipt <- refusal
			}
			return refusal
		}
	} else {
		manifestSHA = sha
	}

	manager := NewVPPManagerCommand(&effective, vppRunDir(), command)
	manager.requirements = requirements
	manager.hasRunOnce = reconnected
	manager.startup = receipt
	manager.unitName = unitName
	manager.manifestSHA256 = manifestSHA
	manager.startRecordPath = filepath.Join(vppRunDir(), vppStartRecordFile)
	if hist, ok := ctx.Value(lifecycleHistoryContextKey{}).(*lifecycleHistory); ok && hist != nil {
		manager.history = hist
	}
	return manager.Run(ctx)
}
