// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- non-Linux stub for show system memory (OS view)
// Overview: memory_map_linux.go -- Linux implementation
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
		plugindispatch.RPCRegistration{WireMethod: "ze-cmd:show-system-memory-map", Handler: handleShowSystemMemoryMap},
	)
}

func handleShowSystemMemoryMap(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusError, Error: msgPlatformUnsupported}, nil
}
