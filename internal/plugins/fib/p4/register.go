package fibp4

import (
	"context"
	"fmt"
	"maps"
	"net"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	fibp4yang "github.com/ze-software/ze/internal/plugins/fib/p4/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func fibP4Sends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: sysribevents.Namespace + ":" + sysribevents.EventReplayRequest},
	}
}

func init() {
	reg := registry.Registration{
		Name:         "fib-p4",
		Description:  "FIB P4: programs P4 switch forwarding entries from system RIB via gRPC/P4Runtime",
		Features:     "yang",
		ConfigRoots:  []string{"fib/p4"},
		Dependencies: []string{"rib"},
		// ProgramsFIB with no DataPlane: `fib { p4 { } }` IS the operator's
		// data-plane choice, so the engine adds no writer beside it, and this
		// plugin is never the ANSWER to a route producer that needs one. The
		// P4Runtime gRPC client is not written, so it holds the routes it
		// would program and reaches no switch
		// (plan/immediate/spec-fib-p4-leaves-reach-a-noop-backend.md), and
		// auto-loading it would answer a producer's need with silence.
		ProgramsFIB: true,
		YANG:        fibp4yang.ZeFibP4Conf,
		Sends:       fibP4Sends(),
		RunEngine:   runFIBP4Plugin,
		Commands:    commandDecls(),
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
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
		panic("BUG: fib-p4: registration failed: " + err.Error())
	}
	// The command is declared in YANG, so the dispatcher judges the words typed
	// after it against its node (cmd_show.go).
	plugindispatch.RegisterRPCs(showP4RPC())
	// The daemon serves this plugin's commands through builtin proxies whether
	// or not the plugin has run, so their answer shapes are declared here too,
	// from the same commandDecls() Stage 1 sends: the Stage 1 restatement is
	// equal and changes nothing, and the plugin stopping leaves them in place.
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: fib-p4: answer shapes: " + err.Error())
	}
}

func runFIBP4Plugin(conn net.Conn) int {
	logger().Debug("fib-p4 plugin starting (RPC)")

	p := sdk.NewWithConn("fib-p4", conn)
	defer func() { _ = p.Close() }()

	backend := newBackend("", 0)
	f := newFIBP4(backend)

	var activeJournal *sdk.Journal

	p.OnConfigVerify(func(_ []sdk.ConfigSection) error {
		return nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		j := sdk.NewJournal()
		activeJournal = j
		logger().Info("fib-p4 config applied via transaction")
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		j := activeJournal
		activeJournal = nil
		if j == nil {
			return nil
		}
		if errs := j.Rollback(); len(errs) > 0 {
			return fmt.Errorf("fib-p4 rollback: %d errors", len(errs))
		}
		logger().Info("fib-p4 config rolled back")
		return nil
	})

	p.OnStarted(func(ctx context.Context) error {
		go f.run(ctx, false)
		return nil
	})

	p.OnExecuteCommand(func(_, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		if command == cmdShowP4 {
			data := f.showInstalled()
			return "done", data, nil
		}
		return "error", "", opererr.New("unknown command: "+command,
			"the fib-p4 plugin serves "+cmdShowP4+" alone", "ze "+cmdShowP4)
	})

	p.OnDoctorCheck(func(name string) ([]rpc.DoctorCheckDiagnostic, error) {
		return answerDoctorCheck(name, f)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, engineRegistration())
	if err != nil {
		logger().Error("fib-p4 plugin failed", "error", err)
		return 1
	}

	if err := backend.close(); err != nil {
		logger().Warn("fib-p4: backend close failed", "error", err)
	}

	return 0
}

// engineRegistration is the Stage 1 registration the runner sends: the config
// it wants, the command it serves and the runtime doctor check it answers.
func engineRegistration() *sdk.Registration {
	return &sdk.Registration{
		WantsConfig:  []string{"fib/p4"},
		VerifyBudget: 1,
		ApplyBudget:  1,
		Commands:     commandDecls(),
		Sends:        fibP4Sends(),
		DoctorChecks: []rpc.DoctorCheckDecl{refusedRoutesCheckDecl},
	}
}

// answerDoctorCheck answers the runtime doctor check named name from f, and
// refuses a name fib-p4 did not declare.
func answerDoctorCheck(name string, f *fibP4) ([]rpc.DoctorCheckDiagnostic, error) {
	if name != refusedRoutesCheckName {
		return nil, opererr.New("fib-p4 has no doctor check named "+name,
			"it answers "+refusedRoutesCheckName+" alone", showDoctor)
	}
	f.mu.RLock()
	refused := maps.Clone(f.refused)
	f.mu.RUnlock()
	return refused.findings(), nil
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
			Name:          cmdShowP4,
			Shape:         rpc.AnswerTypeTable,
			Columns:       []string{"prefix", "next-hop"},
			AddressFields: []string{"prefix", "next-hop"},
		},
	}
}
