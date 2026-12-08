// Design: docs/functional-tests.md -- zetest-only fault-injection plugin for smoke selftest
// Related: fakecrash.go -- fault modes and SDK lifecycle
// Related: ../all/all.go -- zetest composition root linking this test plugin
package fakecrash

import (
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// EnvModeKey is the Ze environment key selecting the fault mode fakecrash
// injects during `./le test smoke selftest`.
const EnvModeKey = "ze.test.fakecrash.mode"

var _ = env.MustRegister(env.EnvEntry{
	Key:         EnvModeKey,
	Type:        env.TypeString,
	Default:     ModeClean,
	Private:     true,
	Description: "Fault mode for the zetest-only fakecrash smoke-selftest plugin",
})

func init() {
	reg := registry.Registration{
		Name:        Name,
		Description: "Test-only plugin injecting controlled panic, race, refusal, and exit faults for le test smoke selftest",
		RunEngine:   runPlugin,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
	}
	reg.CLIHandler = func(args []string) int {
		return cli.RunPlugin(cli.BaseConfig(&reg), args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + Name + " registration failed: " + err.Error())
	}
}
