// Design: docs/research/l2tpv2-ze-integration.md -- l2tp-shaper plugin lifecycle
// Related: doctor.go -- the runtime check runPlugin declares and answers

package l2tpshaper

import (
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/l2tp/plugins/shaper/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

// configRootL2TP is the YANG container this plugin reads.
const configRootL2TP = "l2tp"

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
		ConfigRoots: []string{configRootL2TP},
		// StartAfter, never a load: the shaper listens for the RADIUS rate
		// change l2tp-auth-radius emits, and shapes at the configured rate
		// without it (./le plugin coupling check).
		StartAfter:              []string{"l2tp-auth-radius"},
		InProcessConfigVerifier: verifyShaperConfig,
		RunEngine:               runPlugin,
		Commands:                commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			shaperInstance.setEventBus(eb)
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + Name + ": registration failed: " + err.Error())
	}
	// show l2tp shaper and request l2tp shaper rate are declared in
	// ze-l2tp-shaper-cmd.yang, so the dispatcher judges the words typed after
	// each against its node, on every route (cmd_proxy.go).
	pluginserver.RegisterRPCs(commandRPCs()...)
	// The daemon serves this plugin's commands through builtin proxies whether
	// or not the plugin has run, so their answer shapes are declared here too,
	// from the same commandDecls() Stage 1 sends: the Stage 1 restatement is
	// equal and changes nothing, and the plugin stopping leaves them in place.
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: " + Name + ": answer shapes: " + err.Error())
	}
}

func verifyShaperConfig(sections []sdk.ConfigSection) error {
	for _, sec := range sections {
		if sec.Root != configRootL2TP {
			continue
		}
		if _, _, err := parseShaperConfig(sec.Data); err != nil {
			return err
		}
	}
	return nil
}

func runPlugin(conn net.Conn) int {
	logger().Debug(Name + " plugin starting (RPC)")

	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	// The shaper's warnings live in this process, internal or forked, so its
	// runtime check is answered here (doctor.go, checkShaperHealth).
	p.OnDoctorCheck(checkShaperHealth)
	p.OnConfigVerify(verifyShaperConfig)

	var pending *shaperConfig

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		for _, sec := range sections {
			if sec.Root != configRootL2TP {
				continue
			}
			cfg, found, err := parseShaperConfig(sec.Data)
			if err != nil {
				return err
			}
			if found {
				pending = cfg
			}
		}
		if pending != nil {
			shaperInstance.cfgPtr.Store(pending)
			logger().Info("l2tp-shaper: configured",
				"qdisc", pending.QdiscType,
				"download-rate", pending.DefaultRate,
				"upload-rate", pending.uploadRateOrDefault())
			pending = nil
		}
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		if pending != nil {
			shaperInstance.cfgPtr.Store(pending)
			logger().Info("l2tp-shaper: configured",
				"qdisc", pending.QdiscType,
				"download-rate", pending.DefaultRate,
				"upload-rate", pending.uploadRateOrDefault())
			pending = nil
		}
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		pending = nil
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
		WantsConfig:  []string{configRootL2TP},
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
		{
			Name:      rateCommand,
			ShortHelp: "Prepare, apply or restore a subscriber rate transaction.",
			Args:      []string{"transaction"},
			Hidden:    true,
		},
		{
			Name:      cmdShowShaper,
			ShortHelp: "Show each shaped subscriber session with its download and upload rate.",
			Shape:     rpc.AnswerTypeTable,
			Columns: []string{
				"subscriber-id", "access-type", "interface", "download-rate-bps", "upload-rate-bps",
				"tunnel-id", "session-id", "applied-at",
			},
		},
	}
}
