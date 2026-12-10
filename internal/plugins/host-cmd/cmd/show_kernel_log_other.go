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

func handleShowSystemKernelLog(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if refusal := refuseKernelLogPositionalArgs(validated.Tokens()); refusal != nil {
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	return &plugin.Response{Status: plugin.StatusError, Error: "not available on this platform"}, nil
}
