// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- non-Linux stub for kernel log

//go:build !linux

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func registerShowKernelLog() {
	registerKernelLogMetadata()
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-host:show-system-kernel-log", Handler: handleShowSystemKernelLog},
	)
}

// handleShowSystemKernelLog answers that this platform has no kernel log. The
// dispatcher judges every word typed after the command (show_kernel_log.go),
// so the handler reads none.
func handleShowSystemKernelLog(_ *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusError, Error: "not available on this platform"}, nil
}
