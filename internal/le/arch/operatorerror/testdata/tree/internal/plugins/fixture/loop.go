// Fixture: a registration built in a loop, its wire method computed.
package fixture

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func registerLoop(names []string) {
	regs := make([]plugindispatch.RPCRegistration, 0, len(names))
	for _, name := range names {
		section := name
		regs = append(regs, plugindispatch.RPCRegistration{
			WireMethod: "ze-fixture:loop-" + section,
			Handler: func(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
				return dispatchSection(section)
			},
		})
	}
	plugindispatch.RegisterRPCs(regs...)
}

func dispatchSection(_ string) (*plugin.Response, error) {
	return nil, nil
}
