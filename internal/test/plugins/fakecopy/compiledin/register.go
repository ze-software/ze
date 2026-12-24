// Design: docs/architecture/testing/runner-architecture.md -- a plugin that says which process answered
// Related: ../fakecopy.go -- the SDK-only plugin this registers
// Related: ../dependency/register.go -- the two plugins it depends on

// Package compiledin registers fakecopy with ze, as a plugin compiled into a
// test ze. It holds the only code of the plugin that reaches past the SDK, so
// the ze-fakecopy program links the plugin without a registration.
package compiledin

import (
	"log/slog"
	"net"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/plugins/fakecopy"
	"github.com/ze-software/ze/internal/test/plugins/fakecopy/dependency"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// loggerPtr holds the logger the engine hands the plugin. Safe for concurrent use.
var loggerPtr atomic.Pointer[slog.Logger]

func logger() *slog.Logger {
	if l := loggerPtr.Load(); l != nil {
		return l
	}
	return slog.Default()
}

// init registers the plugin. The registration has no YANG field: the modules
// register themselves when internal/test/plugins/all links the yang package.
func init() {
	reg := registry.Registration{
		Name:         fakecopy.Name,
		Description:  "Test-only plugin that answers show fakecopy with its network instance and its word (harmless unless `fakecopy { }` is configured)",
		ConfigRoots:  []string{fakecopy.Name},
		Dependencies: []string{dependency.Provider, dependency.Shared},
		Commands:     fakecopy.Commands(fakecopy.Name),
		RunEngine:    runEngine,
		ConfigureEngineLogger: func(loggerName string) {
			loggerPtr.Store(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		return cli.RunPlugin(cli.BaseConfig(&reg), args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + fakecopy.Name + " registration failed: " + err.Error())
	}
}

// runEngine serves the connection the daemon gives the plugin, until the
// daemon stops it.
func runEngine(conn net.Conn) int {
	p := sdk.NewWithConn(fakecopy.Name, conn)
	defer func() { _ = p.Close() }() // Teardown: the result of Run is what the plugin reports.

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := fakecopy.Run(ctx, p, fakecopy.Name, fakecopy.Declaration(fakecopy.Name)); err != nil {
		logger().Warn("fakecopy stopped on an error", "error", err)
		return 1
	}
	return 0
}
