// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- non-Linux stub for socket state
// Overview: sockets_linux.go -- Linux implementation
//
//go:build !linux

package show

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-cmd:show-system-sockets", Handler: handleShowSystemSockets},
	)
}

func handleShowSystemSockets(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusError, Error: msgPlatformUnsupported}, nil
}
