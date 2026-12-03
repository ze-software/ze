// Design: docs/architecture/api/process-protocol.md -- per-peer OPEN-policy lifecycle test plugin
// Related: fakeopenpolicy.go -- capability declaration, validate-open handler, and exit trigger
// Related: ../all/all.go -- zetest composition root linking this test plugin

package fakeopenpolicy

import (
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

func init() {
	reg := registry.Registration{
		Name:        Name,
		Description: "Test-only per-peer OPEN-policy validator declaring failure-policy ignore and Role capability code 9",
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
