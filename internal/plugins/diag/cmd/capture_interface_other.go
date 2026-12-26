// Design: docs/architecture/diagnostics/packet-capture.md -- platform stub (non-Linux)

//go:build !linux

package cmd

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
)

func handleCaptureInterface(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return plugin.OperatorErrorResponse(opererr.New(
		cmdCaptureInterface+": not available on this platform",
		"a live capture reads AF_PACKET sockets, which only Linux provides; "+
			"the capture of the protocol messages Ze exchanges works here",
		"show capture raw start")), nil
}
