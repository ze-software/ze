// Design: docs/architecture/api/architecture.md -- gNMI show command handler

package gnmi

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdShowGNMI = "show gnmi"

func init() {
	command.RegisterShape([]string{cmdShowGNMI}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowGNMI})
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-gnmi:show-gnmi",
			Handler:    handleShowGNMI,
		},
	)
}

func handleShowGNMI(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	srv := LookupServer()
	if srv == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   ServerStatus{Enabled: false},
		}, nil
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   srv.Status(),
	}, nil
}
