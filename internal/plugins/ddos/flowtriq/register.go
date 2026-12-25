// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- ddos-flowtriq plugin registration and lifecycle
// Related: reporter.go -- incident state the detector events drive

package flowtriq

import (
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/slogutil"
	flowtriqyang "github.com/ze-software/ze/internal/plugins/ddos/flowtriq/yang"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// newReporterClient builds the API client a configuration asks for. Production
// always uses newClient. A test replaces it to post to an httptest server,
// which verify refuses as an api-base because it is not https, and restores it
// in its cleanup.
var newReporterClient = newClient

func init() {
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "ddos-flowtriq-source-address",
		Path:    configRoot,
		Service: "ddos flowtriq",
		Feature: "the Flowtriq reporter",
		Effect:  flowtriqClosedEffect,
		Target: func(node *config.Tree, _ string) string {
			base, _ := node.Get("api-base")
			return apiBaseTargetHost(base)
		},
		Required: func(node *config.Tree, _ string) bool {
			base, _ := node.Get("api-base")
			return base != ""
		},
	}); err != nil {
		panic("BUG: ddos-flowtriq: source-address registration failed: " + err.Error())
	}
	if err := config.RegisterClosedBlock(configRoot+"/api-base", "ddos flowtriq", flowtriqClosedEffect); err != nil {
		panic("BUG: ddos-flowtriq: api-base closed block registration failed: " + err.Error())
	}
	if err := config.RegisterScopedTreeValidator("ddos-flowtriq-api-base", configRoot+"/api-base", validateFlowtriqAPIBaseTree); err != nil {
		panic("BUG: ddos-flowtriq: api-base validator registration failed: " + err.Error())
	}
	reg := registry.Registration{
		Name:        Name,
		Description: "DDoS incident reporter for Flowtriq cloud API",
		Features:    "yang",
		YANG:        flowtriqyang.ZeDdosFlowtriqConf,
		ConfigRoots: []string{configRoot},
		// The detector's events reach the reporter only as declared receptions,
		// delivered over the plugin protocol in the daemon and when forked alike.
		Receives:  ddosevent.DetectorReceives(),
		RunEngine: runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = reg.YANG.SourceText
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: ddos-flowtriq: registration failed: " + err.Error())
	}
}

func runEngine(conn net.Conn) int {
	log := logger()
	log.Debug("ddos-flowtriq plugin starting")

	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	var (
		rep                reporter
		unsubDetected      func()
		unsubCharacterized func()
		unsubOngoing       func()
		unsubCleared       func()
	)

	// bus is the plugin's own dispatch of the detector's events, for its whole
	// run. The daemon delivers each declared event over the plugin protocol,
	// whether the plugin runs in the daemon or as its own process, and OnEvent
	// re-emits it here (ddosevent.Deliver). The daemon's EventBus is a Go value
	// a forked plugin never holds, so subscribing on it left a forked reporter
	// unable to start.
	bus := ddosevent.NewLocalBus()

	parseSectionsRaw := func(sections []sdk.ConfigSection) (*Config, error) {
		for _, s := range sections {
			if s.Root != configRoot {
				continue
			}
			cfg, err := ParseConfig(s.Data)
			if err != nil {
				return nil, fmt.Errorf("ddos-flowtriq config: %w", err)
			}
			return cfg, nil
		}
		return DefaultConfig(), nil
	}

	parseSectionsStrict := func(sections []sdk.ConfigSection) (*Config, error) {
		cfg, err := parseSectionsRaw(sections)
		if err != nil {
			return nil, err
		}
		if err := cfg.Validate(); err != nil {
			return nil, fmt.Errorf("ddos-flowtriq config: %w", err)
		}
		return cfg, nil
	}

	// The four handles are written here and read by unsubscribe, and both run
	// on the SDK's reader goroutine (OnConfigure, OnConfigApply, and the tail of
	// this function once Run has returned). The incident state the callbacks
	// share with the delivering goroutine lives in reporter, which guards it.
	subscribe := func() {
		unsubDetected = ddosevent.Detected.Subscribe(bus, rep.onDetected)
		unsubCharacterized = ddosevent.Characterized.Subscribe(bus, rep.onCharacterized)
		unsubOngoing = ddosevent.Ongoing.Subscribe(bus, rep.onOngoing)
		unsubCleared = ddosevent.Cleared.Subscribe(bus, rep.onCleared)
	}

	unsubscribe := func() {
		if unsubDetected != nil {
			unsubDetected()
		}
		if unsubCharacterized != nil {
			unsubCharacterized()
		}
		if unsubOngoing != nil {
			unsubOngoing()
		}
		if unsubCleared != nil {
			unsubCleared()
		}
	}

	var pendingCfg *Config

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, err := parseSectionsRaw(sections)
		if err != nil {
			return err
		}
		if !cfg.Enabled {
			return nil
		}
		if !cfg.readyForReporting() {
			// Startup keeps closed api-base and source-address leaves in the
			// tree and reports them under doctor-service-not-started. Run
			// without posting incidents until a commit supplies both.
			log.Info("ddos-flowtriq: enabled without usable api-base or source-address; running without posting incidents")
			return nil
		}
		cl, err := newReporterClient(cfg.APIBase, cfg.APIKey, cfg.NodeUUID, cfg.parsedSource)
		if err != nil {
			return fmt.Errorf("ddos-flowtriq config: %w", err)
		}
		rep.swapClient(cl)
		subscribe()
		log.Info("ddos-flowtriq: enabled, reporting to Flowtriq API")
		return nil
	})

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, err := parseSectionsStrict(sections)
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
		// pendingCfg needs no lock: OnConfigVerify writes it and this reads it,
		// and both are SDK callbacks the one reader goroutine runs in sequence.
		// The incident state is the part a delivery also touches, and
		// swapClient is what orders this apply against a delivery in flight.
		unsubscribe()
		if !cfg.Enabled {
			rep.swapClient(nil)
			return nil
		}
		cl, err := newReporterClient(cfg.APIBase, cfg.APIKey, cfg.NodeUUID, cfg.parsedSource)
		if err != nil {
			return fmt.Errorf("ddos-flowtriq config: %w", err)
		}
		rep.swapClient(cl)
		subscribe()
		return nil
	})

	p.OnConfigRollback(func(_ string) error { return nil })

	// The detector's events arrive over the plugin protocol on both transports,
	// enveloped so the four events can be told apart (ddosevent.Deliver). With
	// reporting disabled nothing is subscribed, and a delivered event reaches
	// nobody.
	p.SetEnvelope(true)
	p.OnEvent(func(text string) error {
		if err := ddosevent.Deliver(bus, text); err != nil {
			return fmt.Errorf("ddos-flowtriq: %w", err)
		}
		return nil
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRoot},
		Receives:     ddosevent.DetectorReceives(),
		VerifyBudget: 2,
		// 20 rather than 10 because an apply now waits for a delivery already
		// inside a callback before it takes the lock, and a callback holds it
		// across one API post, which the HTTP client caps at 10 seconds
		// (newClient, client.go). The apply's own resolveIncident post is a
		// second one, so the budget covers two.
		ApplyBudget: 20,
	}); err != nil {
		log.Error("ddos-flowtriq plugin failed", "error", err)
		unsubscribe()
		rep.swapClient(nil)
		return 1
	}

	unsubscribe()
	rep.swapClient(nil)
	log.Info("ddos-flowtriq plugin stopped")
	return 0
}
