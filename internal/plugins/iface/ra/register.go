// Design: docs/features/interfaces.md -- iface-ra plugin registration
// Related: sender_linux.go -- the sender this factory starts
// Related: ifacera.go -- the counters ConfigureMetrics binds

//go:build linux

package ifacera

import (
	"log/slog"
	"net"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// loggerPtr holds the engine logger. It starts as a discard logger so a send
// loop that runs before the engine configures logging still has somewhere to
// write.
var loggerPtr atomic.Pointer[slog.Logger]

// discardLogger is the logger before the first sender starts.
var discardLogger = slogutil.DiscardLogger()

// startLogger gives the senders their logger. The first sender calls it, because init is
// too early to know the log levels of the configuration. It makes one logger only: a
// second one of the same name would take the runtime changes of the level.
func startLogger() {
	if loggerPtr.Load() == discardLogger {
		loggerPtr.CompareAndSwap(discardLogger, slogutil.Logger("iface.ra"))
	}
}

func init() {
	loggerPtr.Store(discardLogger)

	// Hand the interface component a way to start senders without importing
	// this package. Removing this plugin leaves the factory unset, and
	// reconcileRA becomes a no-op.
	iface.SetRASenderFactory(newSenderFromFactory)

	reg := registry.Registration{
		Name:         "iface-ra",
		Description:  "Router Advertisement sender: advertises IPv6 prefixes, flags, and resolvers on a LAN (RFC 4861)",
		Dependencies: []string{"interface"},
		RunEngine:    runRAPlugin,
		// The senders run in the interface plugin, which starts them through the
		// factory set above. A forked copy holds no sender.
		RunsInProcessOnly: true,
	}
	reg.ConfigureEngineLogger = func(loggerName string) {
		if l := slogutil.Logger(loggerName); l != nil {
			loggerPtr.Store(l)
		}
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: iface-ra: registration failed: " + err.Error())
	}
	// The senders run in the interface plugin, and nothing starts the engine of this
	// one unless the operator names it. So the metrics hook of the registration would
	// not reach them in an ordinary configuration.
	registry.InjectPluginMetrics("iface-ra", SetMetricsRegistry)

	// The forwarding warning belongs to the package that owns the dependency,
	// so removing this plugin removes the check with it.
	if err := diagnostic.RegisterDoctorCheck(raForwardingDoctorCheck); err != nil {
		panic("BUG: iface-ra: doctor check registration failed: " + err.Error())
	}
}

// newSenderFromFactory starts one sender, bridging the interface component's
// factory callback to this package's concrete type.
func newSenderFromFactory(spec iface.RASenderSpec) (iface.RASender, error) {
	startLogger()
	return NewSender(spec, loggerPtr.Load())
}

// runRAPlugin is the engine-mode entry point.
func runRAPlugin(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("iface-ra plugin starting")

	p := sdk.NewWithConn("iface-ra", conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{}); err != nil {
		log.Error("iface-ra plugin failed", "error", err)
		return 1
	}
	return 0
}
