// Design: docs/architecture/host/inventory.md -- non-Linux stub for FD limit adjustment

//go:build !linux

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func registerSetFD() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-host:set-system-file-descriptors",
			Handler:    handleSetSystemFD,
		},
	)
}

func handleSetSystemFD(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{
		Status: plugin.StatusError,
		Error:  "set system file-descriptors is only supported on Linux",
	}, nil
}
