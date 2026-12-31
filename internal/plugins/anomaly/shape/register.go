// Design: docs/architecture/anomaly/anomaly-2-shape.md -- anomaly-shape plugin registration and config transaction
// Related: config.go -- section parsing, address-group resolution, and scoped tree validation

package shape

import (
	"fmt"
	"net"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/anomalyevent"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	shapeyang "github.com/ze-software/ze/internal/plugins/anomaly/shape/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var eventBusPtr atomic.Pointer[ze.EventBus]

func loadBus() (ze.EventBus, error) {
	p := eventBusPtr.Load()
	if p == nil {
		return nil, fmt.Errorf("anomaly-shape: event bus not configured")
	}
	return *p, nil
}

// globalResponder lets the in-process show handler read responder status.
var globalResponder atomic.Pointer[responder]

func setGlobalResponder(r *responder) { globalResponder.Store(r) }
func loadGlobalResponder() *responder { return globalResponder.Load() }

func init() {
	reg := registry.Registration{
		Name:                    Name,
		Description:             "Shadow-first autonomous anomaly responder: per-source rate-limit with arm/auto-revert/kill-switch",
		Features:                "yang",
		YANG:                    shapeyang.ZeAnomalyShapeConf,
		ConfigRoots:             []string{configRoot},
		ConfigReads:             []string{policy.RootName},
		InProcessConfigVerifier: verifyShapeConfig,
		Dependencies:            []string{"firewall"},
		DataPlaneFeatures: []registry.DataPlaneFeature{{
			ConfigPath:      configRoot,
			Why:             "anomaly shaping registers firewall tables",
			FollowsSelector: "firewall",
			InUseKind:       registry.DataPlaneInUseConfigRoot,
		}},
		RunEngine: runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			eventBusPtr.Store(&eb)
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			bindMetrics(reg)
		},
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         "anomaly-shape-firewall",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        780,
			Dependencies: []string{"config-loaded"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorAnomalyShapeArmedNoFirewall},
			Check:        checkFirewall,
		}, {
			Name:         "anomaly-shape-detector",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        781,
			Dependencies: []string{"config-loaded"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorAnomalyShapeNoDetector},
			Check:        checkDetector,
		}},
		// The responder registers its tables in the daemon's firewall table registry
		// (firewall.ApplyTables), and the daemon answers the
		// show command from this package's globalResponder.
		RunsInProcessOnly: true,
	}

	if err := config.RegisterServiceBlock(configRoot, "anomaly shaping"); err != nil {
		panic("BUG: anomaly-shape: service block registration: " + err.Error())
	}
	if err := config.RegisterScopedTreeValidator("anomaly-shape-config", configRoot, validateShapeTree); err != nil {
		panic("BUG: anomaly-shape: scoped tree validator registration: " + err.Error())
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: anomaly-shape: registration failed: " + err.Error())
	}
}

func verifyShapeConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseShapeSections(sections)
	return err
}

func runEngine(conn net.Conn) int {
	log := logger()
	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	var (
		resp                         *responder
		unsubDet, unsubOng, unsubClr func()
	)

	unsubscribe := func() {
		for _, u := range []func(){unsubDet, unsubOng, unsubClr} {
			if u != nil {
				u()
			}
		}
		unsubDet, unsubOng, unsubClr = nil, nil, nil
	}

	// stopResponder reverts all armed actions (AC-9), and answers what the kernel did
	// not confirm removed. The next responder adopts that. When the plugin ends there
	// is none, and the next reconcile of any firewall owner removes the rules.
	stopResponder := func() owedRules {
		unsubscribe()
		var owed owedRules
		if resp != nil {
			resp.Stop()
			owed = resp.release()
			resp = nil
		}
		setGlobalResponder(nil)
		return owed
	}

	activate := func(cfg *Config) error {
		if cfg == nil {
			if resp != nil {
				unsubscribe()
				resp.Stop()
				if !resp.settled() {
					return nil // It stays, retired, to try the removal again.
				}
			}
			stopResponder()
			return nil
		}
		bus, err := loadBus()
		if err != nil {
			return err
		}
		owed := stopResponder()
		cfgCopy := *cfg
		resp = newResponder(&cfgCopy)
		resp.adopt(owed)
		setGlobalResponder(resp)

		// One empty reconcile while the one-time removal of the tables an older
		// ze build wrote is still pending. This responder's own tables are two
		// of them, and a box that never arms one gets no other reconcile that
		// could reach them (internal/component/firewall/legacy_tables.go).
		if firewall.LegacySweepPending() {
			if err := applyAll(); err != nil {
				log.Warn("anomaly-shape: the one-time removal of an older ze build's tables did not run", "error", err)
			}
		}
		unsubDet = anomalyevent.Detected.Subscribe(bus, resp.onDetected)
		unsubOng = anomalyevent.Ongoing.Subscribe(bus, resp.onOngoing)
		unsubClr = anomalyevent.Cleared.Subscribe(bus, resp.onCleared)
		if cfgCopy.KillSwitch {
			resp.killSwitch() // forces shadow, and reverts anything an earlier instance left registered
		}
		log.Info("anomaly-shape: configured", fieldMode, cfgCopy.Mode, fieldAction, cfgCopy.Action)
		return nil
	}

	tx := sdk.NewConfigTx((*Config)(nil), parseShapeSections, activate)
	tx.Register(p)
	p.OnDoctorCheck(func(name string) ([]sdk.DoctorCheckDiagnostic, error) {
		return answerRulesCheck(name, loadGlobalResponder())
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		DoctorChecks: []sdk.DoctorCheckDecl{rulesCheckDecl},
		VerifyBudget: 2,
		ApplyBudget:  10,
	}); err != nil {
		log.Error("anomaly-shape plugin failed", "error", err)
		stopResponder()
		return 1
	}

	stopResponder()
	log.Info("anomaly-shape plugin stopped")
	return 0
}
