// Design: docs/architecture/diagnostics/procfs-diagnostics.md -- non-Linux stub for FD inspection
// Overview: fd_linux.go -- Linux implementation
//
//go:build !linux

package show

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// msgPlatformUnsupported is what every non-Linux stub in this package returns.
// It is declared here because the three stub files share one build constraint.
const msgPlatformUnsupported = "not available on this platform"

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-cmd:show-system-file-descriptors", Handler: handleShowSystemFD},
	)
}

func handleShowSystemFD(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusError, Error: msgPlatformUnsupported}, nil
}
