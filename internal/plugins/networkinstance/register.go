// Design: docs/architecture/cli/command-namespacing.md -- network-instance plugin registration
// Related: validate.go -- the config tree validator registered here
// Related: reference.go -- the reference source registered here
// Related: cmd_show.go -- the command registered here

package networkinstance

import (
	"net"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	niyang "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

const pluginName = "network-instance"

func init() {
	yang.RegisterReferenceSource(referenceSourceName, networkInstanceReference)

	// The validator is not scoped, so a start refuses a config it refuses. A
	// scoped one would let the start drop the block and run without it.
	if err := config.RegisterTreeValidator(pluginName, validateNetworkInstanceTree); err != nil {
		panic("BUG: network-instance: tree validator registration failed: " + err.Error())
	}
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codeConfigNetworkInstance,
		Title: "Network instance refused",
		Description: "The config declares a network instance that Ze refuses. The finding names the instance, the reason " +
			"and the command that corrects it: a reserved name, a name an interface has, a table or an interface that " +
			"two instances use, or a correct instance, because this version of Ze runs only the default one.",
		Examples: []string{"ze show config validation ze.conf '|' json", "ze show diagnostic " + codeConfigNetworkInstance},
	}); err != nil {
		panic("BUG: network-instance: diagnostic code registration failed: " + err.Error())
	}

	command.RegisterChildBoundary(cmdShowNetworkInstance)
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod:    wireShowNetworkInstance,
			Handler:       forwardShowNetworkInstance,
			PluginCommand: cmdShowNetworkInstance,
		},
	)

	// The tree validator above is the one config check. An
	// InProcessConfigVerifier would report each refusal a second time.
	reg := registry.Registration{
		Name:        pluginName,
		Description: "Network instance names, kernel tables and interfaces",
		Features:    "yang",
		YANG:        niyang.ZeNetworkInstanceConf,
		ConfigRoots: []string{ni.ConfigRoot},
		Commands:    commandDecls(),
		Pipes:       pipeDecls(),
		RunEngine:   runNetworkInstancePlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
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
		panic("BUG: network-instance: registration failed: " + err.Error())
	}

	// A router with no `network` block does not run this plugin and still
	// answers its command, so the answer shape, the `| limit` keys and the
	// default selector are declared here as well as at Stage 1.
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: network-instance: answer shapes: " + err.Error())
	}
	if err := command.RegisterDeclaredPipes(commandDecls(), pipeDecls()); err != nil {
		panic("BUG: network-instance: pipe operations: " + err.Error())
	}
	if err := command.RegisterDeclaredCommandDeclarations(commandDecls()); err != nil {
		panic("BUG: network-instance: default selector: " + err.Error())
	}
}

// parseNetworkInstanceSections reads the `network` section of one delivery.
func parseNetworkInstanceSections(sections []sdk.ConfigSection) (*ni.Registry, bool, error) {
	for _, section := range sections {
		if section.Root != ni.ConfigRoot {
			continue
		}
		instances, err := ni.ParseConfig(section.Data)
		if err != nil {
			return nil, true, err
		}
		return instances, true, nil
	}
	return nil, false, nil
}

// installNetworkInstances publishes the instances of an accepted config in
// this process.
func installNetworkInstances(instances *ni.Registry) error {
	ni.SetRegistry(instances)
	logger().Info("network instances loaded", "named", len(instances.Named()))
	return nil
}

func runNetworkInstancePlugin(conn net.Conn) int {
	logger().Debug("network-instance plugin starting")

	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	var unconfigured *ni.Registry
	sdk.NewConfigTx(unconfigured, parseNetworkInstanceSections, installNetworkInstances).Register(p)

	p.OnExecuteCommand(func(_, cmdName string, _ []string, _ string, pipe []sdk.PipeOperation) (string, any, error) {
		return handleCommand(ni.GetRegistry(), cmdName, pipe)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{ni.ConfigRoot},
		VerifyBudget: 1,
		ApplyBudget:  2,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
	})
	if err != nil {
		logger().Error("network-instance plugin failed", "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return 1
	}
	return 0
}
