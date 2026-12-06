// Design: docs/architecture/api/process-protocol.md -- a plugin only an optional dependency loads
// Related: register.go -- the registration that runs this engine

package optionalboot

import (
	"context"
	"log/slog"
	"net"
	"sync/atomic"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// ownerRunningMessage is the line the owner logs once it reached its running
// stage. test/plugin/optional-dependency-boot-failure.ci reads it as the proof
// that the owner runs while its provider is left out.
const ownerRunningMessage = "fake-optional-owner running"

// pluginLogger holds the logger the engine hands the owner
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

var ownerLog pluginLogger

// runOwner runs the owner until the daemon stops it. It does nothing but say
// it runs: what the test judges is whether it reaches its running stage.
func runOwner(conn net.Conn) int {
	p := sdk.NewWithConn(OwnerName, conn)
	defer func() { _ = p.Close() }()

	ctx, cancel := sdk.SignalContext()
	defer cancel()

	p.OnStarted(func(context.Context) error {
		ownerLog.get().Info(ownerRunningMessage)
		return nil
	})
	if err := p.Run(ctx, &sdk.Registration{WantsConfig: []string{OwnerName}}); err != nil {
		ownerLog.get().Error("fake-optional-owner stopped on an error", "error", err)
		return 1
	}
	return 0
}
