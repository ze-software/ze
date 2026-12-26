// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- non-Linux stub for kernel log

//go:build !linux

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func registerShowKernelLog() {
	registerKernelLogMetadata()
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-host:show-system-kernel-log", Handler: handleShowSystemKernelLog},
	)
}

// handleShowSystemKernelLog answers that this platform has no kernel log. The
// dispatcher judges every word typed after the command (show_kernel_log.go),
// so the handler reads none.
func handleShowSystemKernelLog(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusError, Error: "not available on this platform"}, nil
}
