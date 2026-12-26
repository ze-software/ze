package healthcheck

import (
	"github.com/ze-software/ze/internal/component/bgp/plugins/healthcheck/yang"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func healthcheckBusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: events.NamespaceCLI + ":request bgp watchdog announce"},
		{Message: events.NamespaceCLI + ":request bgp watchdog withdraw"},
	}
}

func init() {
	pluginSetup()
}

func pluginSetup() {
	reg := registry.Registration{
		Name:         "bgp-healthcheck",
		Description:  "Service healthcheck plugin with watchdog route control",
		ConfigRoots:  []string{configRootBGP + "/healthcheck"},
		Dependencies: []string{configRootBGP, "bgp-watchdog"},
		Features:     "yang",
		YANG:         yang.ZeHealthcheckConf,
		RunEngine:    runHealthcheckPlugin,
		Commands:     commandDecls(),
		Pipes:        pipeDecls(),
		Sends:        healthcheckBusSends(),
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         healthcheckConfigDoctorName,
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        2140,
			Dependencies: []string{"config-tree"},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorBGPHealthcheckGroupUnused},
			Check:        checkHealthcheckGroupsConfig,
		}},
		ConfigureEngineLogger: func(loggerName string) {
			SetLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			SetLogger(slogutil.PluginLogger(reg.Name, level))
		}
		cfg.RunEngine = runHealthcheckPlugin
		return cli.RunPlugin(cfg, args)
	}
	// show and clear bgp healthcheck are declared in ze-healthcheck-cmd.yang,
	// so the dispatcher judges the words typed after each against its node:
	// it binds clear's probe name to its leaf and refuses a word after it.
	plugindispatch.RegisterRPCs(showCommandRPC(), clearCommandRPC())
	if err := registry.Register(reg); err != nil {
		panic("BUG: bgp-healthcheck: registration failed: " + err.Error())
	}
}
