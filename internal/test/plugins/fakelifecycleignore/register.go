// Design: docs/architecture/api/process-protocol.md -- failure-policy ignore lifecycle test plugin
// Related: fakelifecycleignore.go -- runtime handler and generation counter
// Related: ../all/all.go -- zetest composition root linking this test plugin

package fakelifecycleignore

import (
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

func init() {
	reg := registry.Registration{
		Name:        Name,
		Description: "Test-only plugin declaring failure-policy ignore and status/exit commands",
		RunEngine:   runPlugin,
		Commands:    commandDecls(),
	}
	reg.CLIHandler = func(args []string) int {
		return cli.RunPlugin(cli.BaseConfig(&reg), args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: " + Name + " registration failed: " + err.Error())
	}
}
