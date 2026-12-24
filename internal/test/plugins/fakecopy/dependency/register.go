// Design: docs/architecture/testing/runner-architecture.md -- a plugin that says which process answered
// Related: ../compiledin/register.go -- the plugin that depends on both

// Package dependency registers the two test-only plugins that fakecopy depends
// on. They declare nothing and do nothing, so a test of the start order has
// something to wait for: one for a plugin that will run once for each network
// instance, and one for a plugin that all instances share.
package dependency

import (
	"net"

	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// Provider is the dependency that will get a copy for each instance.
	Provider = "fakecopy-provider"
	// Shared is the dependency that keeps one process for all instances.
	Shared = "fakecopy-shared"
)

func init() {
	register(Provider, "Test-only plugin that does nothing, on which each copy of fakecopy depends")
	register(Shared, "Test-only plugin that does nothing, on which all copies of fakecopy depend")
}

func register(name, description string) {
	reg := registry.Registration{
		Name:        name,
		Description: description,
		RunEngine:   func(conn net.Conn) int { return run(name, conn) },
	}
	reg.CLIHandler = func(args []string) int {
		return cli.RunPlugin(cli.BaseConfig(&reg), args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + name + " registration failed: " + err.Error())
	}
}

// run passes the five stages and waits until Ze stops the plugin.
func run(name string, conn net.Conn) int {
	p := sdk.NewWithConn(name, conn)
	defer func() { _ = p.Close() }() // Teardown: the result of Run is what the plugin reports.

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{}); err != nil {
		return 1
	}
	return 0
}
