// Design: docs/architecture/api/process-protocol.md -- a plugin only an optional dependency loads
// Related: register.go -- the registration that runs this engine

package provider

import (
	"errors"
	"log/slog"
	"net"
	"sync/atomic"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// ErrRefuses is the provider's answer to every configuration, so its startup
// handshake fails at Stage 2 every time it is started.
var ErrRefuses = errors.New("fake-optional-provider refuses every configuration: " +
	"it is a test plugin whose start always fails, to prove how ze treats a plugin that cannot start; " +
	"remove the fake-optional-owner and fake-optional-provider sections from the configuration")

// pluginLogger holds the logger the engine hands the provider
// (Registration.ConfigureEngineLogger). Safe for concurrent use.
type pluginLogger struct {
	ptr atomic.Pointer[slog.Logger]
}

// set stores l, ignoring nil.
func (pl *pluginLogger) set(l *slog.Logger) {
	if l != nil {
		pl.ptr.Store(l)
	}
}

// get answers the stored logger, or slog's default before the engine set one.
func (pl *pluginLogger) get() *slog.Logger {
	if l := pl.ptr.Load(); l != nil {
		return l
	}
	return slog.Default()
}

var providerLog pluginLogger

// runProvider runs the provider, whose start fails at Stage 2 because
// RefuseConfiguration refuses what it is sent. The engine logs the refusal
// too, naming the plugin and its stage, as "plugin startup failed".
func runProvider(conn net.Conn) int {
	p := sdk.NewWithConn(Name, conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	defer cancel()

	p.OnConfigure(RefuseConfiguration)
	if err := p.Run(ctx, &sdk.Registration{WantsConfig: []string{Name}}); err != nil {
		providerLog.get().Warn("fake-optional-provider did not start, as it is built to", "error", err)
		return 1
	}
	return 0
}

// RefuseConfiguration is the provider's Stage 2 handler. It refuses every
// configuration, its own section present or absent, so the provider fails in
// both of the configs the test drives and only the boot rule tells them apart.
func RefuseConfiguration([]sdk.ConfigSection) error {
	return ErrRefuses
}
