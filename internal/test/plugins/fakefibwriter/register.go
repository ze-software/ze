// Design: docs/architecture/testing/runner-architecture.md -- a plugin that is down on demand
// Related: fakefibwriter.go -- the engine this registration runs

// Package fakefibwriter registers fib-fake, a test-only FIB writer that
// programs nothing and whose next start can be made to fail.
//
// A plugin that is configured and down, with no process, is a state no real
// FIB writer reaches on demand: a configuration one of them refuses at its
// start is refused at commit as well. fib-fake accepts `refuse-start true` at
// commit and refuses it at Stage 2, so a restart leaves it in that state. It
// is a FIB writer because a reload judges a down FIB writer on a path of its
// own (judgeReloadWriters, internal/component/plugin/server).
package fakefibwriter

import (
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/slogutil"
	fakefibwriteryang "github.com/ze-software/ze/internal/test/plugins/fakefibwriter/yang"
)

const (
	// Name is the plugin's registry name.
	Name = "fib-fake"
	// configRoot is the section the plugin owns, beside the real writers'.
	configRoot = "fib/fake"
)

func init() {
	reg := registry.Registration{
		Name:         Name,
		Description:  "Test-only FIB writer that programs nothing and can refuse its next start (harmless unless `fib { fake { } }` is configured)",
		Features:     "yang",
		YANG:         fakefibwriteryang.ZeFakefibwriterConf,
		ConfigRoots:  []string{configRoot},
		Dependencies: []string{"rib"},
		// No DataPlane, as fib-p4: the block is the choice of writer, and this
		// plugin never answers a route producer that needs one.
		ProgramsFIB: true,
		RunEngine:   runPlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		return cli.RunPlugin(cli.BaseConfig(&reg), args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: fakefibwriter: registration failed: " + err.Error())
	}
}
