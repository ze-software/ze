package trafficusage

import (
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	trafficusageyang "github.com/ze-software/ze/internal/plugins/trafficusage/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	reg := registry.Registration{
		Name:        Name,
		Description: "eBPF TCX per-port and per-IP byte accounting",
		Features:    "yang",
		YANG:        trafficusageyang.ZeTrafficUsageConf,
		ConfigRoots: []string{configRoot},
		// The poller and the snapshot-driven interface lifecycle run off the
		// iface rate tracker's per-second callback (RegisterCollectNotify),
		// which only runs when an interface{} section is present. Declaring the
		// dependency makes configuring traffic-usage alone enough to start it.
		Dependencies: []string{dependencyInterface},
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath:   "traffic usage",
			Why:          "traffic usage attaches Linux kernel eBPF TCX programs that see none of the traffic VPP forwards",
			Planes:       []string{"kernel"},
			InUseKind:    registry.DataPlaneInUsePredicate,
			InUse:        trafficUsageDataPlaneInUse,
			DisablePaths: []string{configRoot},
		}},
		RunEngine: runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			BindMetrics(reg)
		},
		// The poller runs off iface.SubscribeCollectNotify, a subscriber list the
		// daemon holds.
		RunsInProcessOnly: true,
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: traffic-usage: registration failed: " + err.Error())
	}
	registerTrafficUsageDiagnosticCodes()
}

// trafficUsageDataPlaneInUse reports whether tree enables eBPF TCX byte
// accounting (`traffic usage enabled true`), which attaches to Linux kernel
// interfaces only. An absent `enabled` leaf keeps its YANG default (`false`).
func trafficUsageDataPlaneInUse(tree map[string]any) registry.DataPlaneFeatureUse {
	tu := configvalue.Section(configRoot, tree)
	if tu == nil {
		return registry.DataPlaneFeatureUse{}
	}
	if enabled, ok := configvalue.Bool(tu["enabled"]); ok {
		if enabled {
			return registry.DataPlaneFeatureUse{
				InUse:     true,
				SecondFix: "set traffic usage enabled false",
			}
		}
	}
	return registry.DataPlaneFeatureUse{}
}

// registerTrafficUsageDiagnosticCodes publishes the codes doctor.go declares,
// so `ze show diagnostic <code>` explains them. They register from here and
// never from the always-on code table: a build without the plugin holds none
// of them. It runs once, from init, so a refusal is a Ze defect.
func registerTrafficUsageDiagnosticCodes() {
	for _, meta := range trafficUsageDiagnosticCodes {
		if err := diagnostic.Register(meta); err != nil {
			panic("BUG: traffic-usage: diagnostic code " + meta.Code + " registration failed: " + err.Error())
		}
	}
}

func runEngine(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("traffic-usage plugin starting")

	// Nothing is probed here: whether eBPF can run is asked by the monitor
	// only when the configuration enables an interface to attach
	// (Monitor.reconcileLocked), so a disabled traffic-usage checks nothing.
	att := newAttacher()

	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	// iface.SubscribeCollectNotify below registers a callback into iface's
	// package-level subscriber list as a plain Go function call, not through
	// DirectBridge/DispatchCommand -- that only reaches the engine's real
	// rate tracker (internal/component/iface's own background collect loop)
	// when this plugin shares process memory with it. It is the monitor's
	// only attach/detach mechanism, so an external traffic-usage would
	// silently never attach to any interface, with ze_traffic_usage_*
	// permanently empty and no error anywhere. Refuse to start rather than
	// degrade silently.
	if !p.IsInternal() {
		log.Error("traffic-usage: refusing to start as an external plugin process -- the interface rate-tracker subscription (iface.SubscribeCollectNotify) is a same-process call and would silently no-op across a process boundary; configure traffic-usage to run internal")
		return 1
	}

	mon := newMonitor(att, resolveBinding)

	var (
		initialized  bool
		collectSubID int
	)
	defer func() {
		if !initialized {
			return
		}
		if collectSubID != 0 {
			iface.UnsubscribeCollectNotify(collectSubID)
		}
		activeMonitor.CompareAndSwap(mon, nil)
		mon.Stop()
	}()

	ensureInit := func() {
		if initialized {
			return
		}
		initialized = true
		activeMonitor.Store(mon)

		// The iface rate tracker delivers a ~1 Hz interface snapshot; the monitor
		// uses it to (re)attach on interface up and detach on down/removal. The
		// tracker runs because of the "interface" dependency declared above.
		collectSubID = iface.SubscribeCollectNotify(mon.onSnapshot)

		// Start the metrics poller; it reads the maps and publishes ze_traffic_usage_*
		// every cfg.Interval (idle until interfaces are configured and attached).
		mon.Start()
	}

	// configure (re)builds the attached set and poller from a parsed config.
	// Shared by OnConfigure (boot) and OnConfigApply (reload). A nil/empty cfg
	// reconciles to an empty desired set, detaching everything.
	configure := func(cfg *Config) error {
		return mon.Reconcile(cfg)
	}

	parseSections := func(sections []sdk.ConfigSection) (*Config, error) {
		for _, s := range sections {
			if s.Root != configRoot {
				continue
			}
			cfg, err := ParseConfig(s.Data)
			if err != nil {
				return nil, fmt.Errorf("traffic-usage config: %w", err)
			}
			if err := cfg.Validate(); err != nil {
				return nil, fmt.Errorf("traffic-usage config: %w", err)
			}
			return cfg, nil
		}
		return &Config{}, nil
	}

	// pendingCfg carries the verified reload config from OnConfigVerify into
	// OnConfigApply, which receives only a diff. Config transactions are
	// serialized by the engine, so a plain captured variable is safe.
	var pendingCfg *Config

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseSections(sections)
		if err != nil {
			return err
		}
		ensureInit()
		return configure(cfg)
	})

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseSections(sections)
		if err != nil {
			return fmt.Errorf("traffic-usage config verify: %w", err)
		}
		pendingCfg = cfg
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		cfg := pendingCfg
		pendingCfg = nil
		if cfg == nil {
			return nil
		}
		ensureInit()
		return configure(cfg)
	})

	p.OnConfigRollback(func(_ string) error {
		return nil
	})

	// The traffic-usage-attach check reads the outcomes this process's monitor
	// recorded at startup, on reload and on each snapshot, so it is answered
	// here, through the doctor callback the daemon asks on show doctor.
	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		if name != attachCheckName {
			return nil, fmt.Errorf("unknown traffic-usage doctor check %s", name)
		}
		return mon.doctorFindings()
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		VerifyBudget: 2,
		ApplyBudget:  10,
		DoctorChecks: []rpc.DoctorCheckDecl{attachCheckDecl()},
	}); err != nil {
		log.Error("traffic-usage plugin failed", "error", err)
		return 1
	}

	log.Info("traffic-usage plugin stopped")
	return 0
}
