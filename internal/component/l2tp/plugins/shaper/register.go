// Design: docs/research/l2tpv2-ze-integration.md -- l2tp-shaper plugin lifecycle
// Related: doctor.go -- the runtime check runPlugin declares and answers

package l2tpshaper

import (
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/l2tp/plugins/shaper/yang"
	"github.com/ze-software/ze/internal/component/l2tp/subscriber"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/traffic"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func init() {
	registerDoctorCodes()
	// The shaper reaches every session through the subscriber namespace
	// (setEventBus), the one route by which both transports' sessions are
	// shaped.
	reg := registry.Registration{
		Name:        Name,
		Description: "Traffic shaping for L2TP subscriber sessions",
		Features:    "yang",
		YANG:        yang.ZeL2TPShaperConf,
		ConfigRoots: []string{configRootPolicyShaper, configRootL2TP, configRootPPPoE},
		// StartAfter, never a load: the shaper listens for the RADIUS rate
		// change l2tp-auth-radius emits and observes traffic.RegisterBackendObserver
		// / reads traffic.GetBackend, working without either (./le plugin coupling check).
		StartAfter:              []string{"l2tp-auth-radius", "traffic"},
		InProcessConfigVerifier: verifyShaperConfig,
		// Every rate goes through the traffic backend the daemon loaded
		// (traffic.GetBackend). A process of its own loads none, so it would
		// shape no session.
		RunsInProcessOnly: true,
		RunEngine:         runPlugin,
		Commands:          commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			shaperInstance.setEventBus(eb)
		},
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + Name + ": registration failed: " + err.Error())
	}
	// The traffic engine closes and loads its backend on its own: the shaper then
	// applies the limits of the live sessions again.
	traffic.RegisterBackendObserver(shaperInstance.applyOwnedRates)
	// show l2tp shaper and request l2tp shaper rate are declared in
	// ze-l2tp-shaper-cmd.yang, so the dispatcher judges the words typed after
	// each against its node, on every route (cmd_proxy.go).
	plugindispatch.RegisterRPCs(commandRPCs()...)
	// The daemon serves this plugin's commands through builtin proxies whether
	// or not the plugin has run, so their answer shapes are declared here too,
	// from the same commandDecls() Stage 1 sends: the Stage 1 restatement is
	// equal and changes nothing, and the plugin stopping leaves them in place.
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: " + Name + ": answer shapes: " + err.Error())
	}
}

func verifyShaperConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseShaperSections(nil, sections)
	return err
}

// useConfig makes cfg the settings of the sessions that start from now on. A session
// that is up keeps the rate it was given.
func (s *shaperPlugin) useConfig(cfg *shaperConfig) {
	s.cfgPtr.Store(cfg)
	if cfg == nil {
		coreshaper.Replace(nil)
		logger().Info("l2tp-shaper: no shaper block, so new sessions get no rate limit")
		return
	}
	coreshaper.Replace(cfg.Policies)
	if pol, ok := cfg.policyFor(subscriber.AccessL2TP, ""); ok {
		logger().Info("l2tp-shaper: configured",
			"policy", cfg.L2TPRef,
			"mode", pol.Mode.String(),
			"download-rate", pol.DownloadRate,
			"upload-rate", pol.UploadRateOrDefault())
		return
	}
	logger().Info("l2tp-shaper: configured", "policies", len(cfg.Policies))
}

func runPlugin(conn net.Conn) int {
	logger().Debug(Name + " plugin starting (RPC)")

	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	// The running shaper raises its warnings itself, so its runtime check is
	// answered here (doctor.go, checkShaperHealth).
	p.OnDoctorCheck(checkShaperHealth)

	// current tracks the committed shaper configuration so partial candidate
	// reloads merge against the active sections; verified holds the pending
	// verify candidate until OnConfigCommitted installs it.
	var current *shaperConfig
	var verified *shaperConfig

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		cfg, _, err := parseShaperSections(nil, sections)
		if err != nil {
			return err
		}
		current = cfg
		shaperInstance.useConfig(cfg)
		return nil
	})

	p.OnConfigVerify(func(sections []sdk.ConfigSection) error {
		cfg, _, err := parseShaperSections(current, sections)
		if err != nil {
			return err
		}
		verified = cfg
		return nil
	})

	// A session that comes up before the commit gets the settings in force. The refused
	// ones would stay on it, because no rollback changes the limit of a session.
	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error { return nil })

	// The SDK calls this only after an apply that was not rolled back.
	p.OnConfigCommitted(func(_ string) error {
		current = verified
		shaperInstance.useConfig(verified)
		return nil
	})

	p.OnExecuteCommand(func(_, command string, args []string, peer string, _ []sdk.PipeOperation) (string, any, error) {
		if command == rateCommand {
			data, err := shaperInstance.executeRate(args, peer)
			if err != nil {
				return "error", nil, err
			}
			return "done", data, nil
		}
		if command == cmdShowShaper {
			return "done", shaperInstance.showSessions(), nil
		}
		return "error", "", fmt.Errorf("unknown command: %s", command)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootPolicyShaper, configRootL2TP, configRootPPPoE},
		VerifyBudget: 1,
		ApplyBudget:  1,
		Commands:     commandDecls(),
		DoctorChecks: []rpc.DoctorCheckDecl{shaperHealthDeclaration()},
	}); err != nil {
		logger().Error(Name+" plugin failed", "error", err)
		return 1
	}
	return 0
}

// commandDecls names the commands this plugin serves and states what each
// answer holds (pkg/plugin/rpc/types.go, CommandDecl).
//
// It has two readers and MUST stay one function. init() puts it on the
// registry.Registration, which anything linking the composition root reads
// without starting an engine, and the runner sends it in the Stage 1
// registration message, which a running daemon reads.
func commandDecls() []sdk.CommandDecl {
	return []sdk.CommandDecl{
		// Hidden by the ze:hidden its node carries (ze-l2tp-shaper-cmd.yang).
		{Name: rateCommand},
		{
			Name:  cmdShowShaper,
			Shape: rpc.AnswerTypeTable,
			Columns: []string{
				"subscriber-id", "access-type", "interface", "download-rate-bps", "upload-rate-bps",
				"tunnel-id", "session-id", "applied-at",
			},
		},
	}
}
