package detect

import (
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/trafficfeature"
	"github.com/ze-software/ze/internal/core/anomalyevent"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	detectyang "github.com/ze-software/ze/internal/plugins/anomaly/detect/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	eventBusPtr atomic.Pointer[ze.EventBus]
	loggerPtr   atomic.Pointer[slog.Logger]
)

// The registration names of the two providers the config need lists. Only
// flow-export feeds the detector: its conntrack worker is the one publisher of
// the flow records trafficfeature keeps. traffic-usage counts bytes per address,
// which trafficfeature drops, and is listed so that the need pulls neither
// (ConfigNeeds below).
const (
	flowExportPlugin   = "flow-export"
	trafficUsagePlugin = "traffic-usage"
)

// Shared anomaly-detect configuration keys and boolean string value.
const (
	rootAnomaly   = "anomaly"
	sectionDetect = "detect"
	enabledLeaf   = "enabled"
	boolTrue      = "true"
)

func setLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

func logger() *slog.Logger {
	if l := loggerPtr.Load(); l != nil {
		return l
	}
	return slog.Default()
}

func loadBus() (ze.EventBus, error) {
	p := eventBusPtr.Load()
	if p == nil {
		return nil, fmt.Errorf("anomaly-detect: event bus not configured")
	}
	return *p, nil
}

func anomalyDetectSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: anomalyevent.Namespace + ":anomaly-detected"},
		{Message: anomalyevent.Namespace + ":anomaly-ongoing"},
		{Message: anomalyevent.Namespace + ":anomaly-cleared"},
	}
}

func init() {
	reg := registry.Registration{
		Name:        Name,
		Description: "Behavioral anomaly detector (report-only): per-entity pattern-of-life over trafficfeature",
		Features:    "yang",
		YANG:        detectyang.ZeAnomalyDetectConf,
		ConfigRoots: []string{configRoot},
		// A build that carries neither provider refuses `anomaly detect enabled
		// true`. Enabling detection MUST load no flow source by itself, and a
		// need that names one provider pulls it (ConfigNeed.PullsProvider), so
		// the need names two: flow-export loads from its own config root.
		// traffic-usage cannot feed the detector, so a build that carries it
		// and not flow-export accepts a detector that reports no incident. The
		// anomaly-detect-feature-source doctor warning below covers that build
		// and a build with flow-export where conntrack is not enabled.
		OptionalDependencies: []string{flowExportPlugin, trafficUsagePlugin},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{rootAnomaly, sectionDetect, enabledLeaf},
			Value:     boolTrue,
			Providers: []string{flowExportPlugin, trafficUsagePlugin},
		}},
		Sends:     anomalyDetectSends(),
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
			Name:         "anomaly-detect-feature-source",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        770,
			Dependencies: []string{"config-loaded"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorAnomalyDetectNoFeatureSource},
			Check:        checkFeatureSource,
		}},
		// The detector reads the trafficfeature service, which the flow source
		// feeds inside the daemon. A forked copy holds an empty one.
		RunsInProcessOnly: true,
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: anomaly-detect: registration failed: " + err.Error())
	}
}

func runEngine(conn net.Conn) int {
	log := logger()
	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	var (
		stopCh chan struct{}
		tfID   int
		wg     sync.WaitGroup
	)

	startTicker := func(d *detector) {
		svc := trafficfeature.EnsureGlobal()
		if svc == nil {
			log.Warn("anomaly-detect: trafficfeature service unavailable; detector idle")
			return
		}
		tfID = svc.Attach()
		stopCh = make(chan struct{})
		ch := stopCh
		wg.Go(func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ch:
					return
				case <-ticker.C:
					d.onTick(svc.Snapshot())
				}
			}
		})
	}

	stopTicker := func() {
		if stopCh != nil {
			close(stopCh)
			wg.Wait()
			stopCh = nil
		}
		if tfID != 0 {
			if svc := trafficfeature.Global(); svc != nil {
				svc.Detach(tfID)
			}
			tfID = 0
		}
	}

	apply := func(cfg *Config) error {
		bus, err := loadBus()
		if err != nil {
			return err
		}
		stopTicker()
		d := newDetector(cfg, bus)
		setGlobalDetector(d)
		if cfg.Enabled {
			startTicker(d)
			log.Info("anomaly-detect: enabled, consuming trafficfeature")
		}
		return nil
	}

	parse := func(sections []sdk.ConfigSection) (*Config, error) {
		for _, s := range sections {
			if s.Root != configRoot {
				continue
			}
			cfg, err := ParseConfig(s.Data)
			if err != nil {
				return nil, fmt.Errorf("anomaly-detect config: %w", err)
			}
			if err := cfg.Validate(); err != nil {
				return nil, fmt.Errorf("anomaly-detect config: %w", err)
			}
			return cfg, nil
		}
		return DefaultConfig(), nil
	}

	var pendingCfg *Config

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parse(sections)
		if err != nil {
			return err
		}
		return apply(cfg)
	})
	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parse(sections)
		if err != nil {
			return err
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
		return apply(cfg)
	})
	p.OnConfigRollback(func(_ string) error { return nil })

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		Sends:        anomalyDetectSends(),
		VerifyBudget: 2,
		ApplyBudget:  10,
	}); err != nil {
		log.Error("anomaly-detect plugin failed", "error", err)
		stopTicker()
		return 1
	}

	stopTicker()
	log.Info("anomaly-detect plugin stopped")
	return 0
}
