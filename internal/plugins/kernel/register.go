// Design: docs/architecture/core-design.md -- plugin registration

package kernel

import (
	"context"
	"net"
	"sync"

	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/slogutil"
	kernelevents "github.com/ze-software/ze/internal/plugins/kernel/events"
	kernelyang "github.com/ze-software/ze/internal/plugins/kernel/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func kernelSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: kernelevents.Namespace + ":" + redistevents.EventType},
	}
}

const pluginName = "kernel"

var sourcesOnce sync.Once

func registerKernelSources() {
	sourcesOnce.Do(func() {
		_ = redistribute.RegisterSource(redistribute.RouteSource{
			Name:        pluginName,
			Protocol:    pluginName,
			Description: "externally-installed kernel routes (DHCP, PPP, manual)",
		})
	})
}

func init() {
	// Register the redistribute source at init (not only in runKernelPlugin) so
	// `import kernel` resolves during `ze config validate`, which imports plugins
	// but does not start their engines. sync.Once keeps the run-time call idempotent.
	registerKernelSources()

	reg := registry.Registration{
		Name:        pluginName,
		Description: "Kernel routes: redistribute externally-installed kernel routes into BGP",
		Features:    "yang",
		YANG:        kernelyang.ZeKernelConf,
		ConfigRoots: []string{pluginName},
		Sends:       kernelSends(),
		RunEngine:   runKernelPlugin,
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
		panic("BUG: kernel: registration failed: " + err.Error())
	}
}

func runKernelPlugin(conn net.Conn) int {
	p := sdk.NewWithConn(pluginName, conn)
	defer func() { _ = p.Close() }()

	registerKernelSources()

	bus := getEventBus()
	obs := newRouteObserver(bus)

	ctx, cancel := sdk.SignalContext()
	var (
		importer sync.WaitGroup
		issues   *issuequeue.Queue
	)
	// The event loop has ended by then, whether the engine said bye or closed the
	// connection. The engine takes this function's return for the end of the plugin,
	// and may start it again, so the importer MUST have withdrawn what it announced
	// before that. The bus is the engine's own and does not end with the plugin.
	// The report queue stops after the importer, which reports through it.
	defer func() {
		cancel()
		importer.Wait()
		issues.Stop()
	}()

	// The faults are held in this process, which may be a forked one.
	p.OnDoctorCheck(obs.answerDoctorCheck)

	p.OnStarted(func(ctx context.Context) error {
		issues = issuequeue.Start(p)
		obs.issues = issues
		importer.Go(func() { obs.run(ctx) })
		return nil
	})

	// The kernel container is empty: the plugin keeps WantsConfig so the root
	// autoloads it and counts it as a consumer, and a reload has nothing for it
	// to apply.
	p.DeclareAppliesNothing("its config container holds no leaf")

	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{pluginName},
		Sends:        kernelSends(),
		DoctorChecks: []rpc.DoctorCheckDecl{routeImportCheckDecl},
	}); err != nil {
		logger().Error("kernel plugin failed", "error", err)
		return 1
	}
	return 0
}
