//go:build linux

package ifacedhcp

import (
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/component/config/system"
	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/health"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

func ifaceDHCPSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventDHCPAcquired},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventDHCPRenewed},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventDHCPExpired},
		{Message: ifaceevents.Namespace + ":" + ifaceevents.EventDHCPHeld},
	}
}

// The DHCP lease origins of resolv.conf. Their ranks keep DHCPv4 servers
// before DHCPv6 servers; a lease protocol registered later ranks after both
// unless it declares otherwise (system.RegisterResolverOrigin).
var (
	dhcpv4ResolverOrigin = system.RegisterResolverOrigin("dhcpv4", 100)
	dhcpv6ResolverOrigin = system.RegisterResolverOrigin("dhcpv6", 200)
)

func init() {
	loggerPtr.Store(discardLogger)

	// Register the DHCP client factory so the interface plugin can
	// create clients without importing this package directly.
	iface.SetDHCPClientFactory(newDHCPClientFromFactory)

	reg := registry.Registration{
		Name:         "iface-dhcp",
		Description:  "DHCP client: DHCPv4/DHCPv6 lease acquisition and renewal",
		Dependencies: []string{"interface"},
		ApplyStage:   registry.ApplyStageInterface,
		Sends:        ifaceDHCPSends(),
		RunEngine:    runDHCPPlugin,
		// The clients run in the interface plugin, which starts them through the
		// factory set above. A forked copy holds no client.
		RunsInProcessOnly: true,
	}
	reg.ConfigureEngineLogger = func(loggerName string) {
		l := slogutil.Logger(loggerName)
		if l != nil {
			loggerPtr.Store(l)
		}
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: iface-dhcp: registration failed: " + err.Error())
	}
	// The clients run in the interface plugin, and nothing starts the engine of this
	// one unless the operator names it. So neither the metrics hook nor the logger
	// hook of the registration reaches them in an ordinary configuration.
	registry.InjectPluginMetrics("iface-dhcp", addressGauge.bind)
	health.RegisterWhen("dhcp-client", addressGauge.any, report.HealthProbeDegraded(codeDoctorIfaceDHCPNoAddress))
}

// discardLogger is the logger before the first client starts.
var discardLogger = slogutil.DiscardLogger()

// startLogger gives the clients their logger. The first client calls it, because init is
// too early to know the log levels of the configuration. It makes one logger only: a
// second one of the same name would take the runtime changes of the level.
func startLogger() {
	if loggerPtr.Load() == discardLogger {
		loggerPtr.CompareAndSwap(discardLogger, slogutil.Logger("iface.dhcp"))
	}
}

// newDHCPClientFromFactory creates and starts a DHCPClient, returning it as
// a dhcpStopper interface. This bridges the iface package's factory callback
// to the ifacedhcp package's concrete type.
func newDHCPClientFromFactory(ifaceName, unit string, eb ze.EventBus, v4, v6 bool, hostname, clientID string, pdRequested bool, pdLength int, duid, duidDevice string, routeMetric int) (iface.DHCPStopper, error) {
	startLogger()
	cfg := dHCPConfig{
		Hostname:    hostname,
		ClientID:    clientID,
		PDRequested: pdRequested,
		PDLength:    pdLength,
		DUID:        duid,
		DUIDDevice:  duidDevice,
		Resolvers:   system.ProcessResolvers(),
		RouteMetric: routeMetric,
	}
	client, err := newDHCPClient(ifaceName, unit, eb, v4, v6, cfg, clock.RealClock{})
	if err != nil {
		return nil, err
	}
	if err := client.Start(); err != nil {
		return nil, fmt.Errorf("iface dhcp: start: %w", err)
	}
	return client, nil
}

// runDHCPPlugin is the engine-mode entry point for the DHCP plugin.
func runDHCPPlugin(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("iface-dhcp plugin starting")

	p := sdk.NewWithConn("iface-dhcp", conn)
	defer func() { _ = p.Close() }()

	// The DHCP clients run inside the interface plugin's process, created
	// through iface.SetDHCPClientFactory, and register their leases with its
	// address reconcile by a plain call (iface.RegisterLeasedAddresses). An
	// external iface-dhcp process holds neither the clients nor that registry,
	// so it refuses to start rather than run as a process that does nothing.
	if !p.IsInternal() {
		log.Error("iface-dhcp: refusing to start as an external plugin process -- DHCP clients run inside the interface plugin and register their leases with its address registry (iface.RegisterLeasedAddresses), a same-process call; remove the external iface-dhcp plugin block so it runs internal")
		return 1
	}

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		Sends: ifaceDHCPSends(),
	}); err != nil {
		log.Error("iface-dhcp plugin failed", "error", err)
		return 1
	}

	return 0
}
