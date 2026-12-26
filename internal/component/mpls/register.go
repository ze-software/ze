// Design: docs/architecture/mpls/mpls-kernel.md -- `show mpls forwarding` CLI (AC-7)
// Related: show_forwarding.go -- the handler this registers
// Related: forwarding_linux.go -- the kernel reader this registers

package mpls

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/mplsfib"
)

// kernelDataPlane is the name `interface { backend }` gives the Linux kernel,
// the data plane whose AF_MPLS table this package reads. fib-kernel declares
// the same name as its Registration.DataPlane.
const (
	kernelDataPlane       = "kernel"
	cmdShowMPLSForwarding = "show mpls forwarding"
	pipeOpFirst           = "first"
)

func init() {
	command.RegisterShape([]string{cmdShowMPLSForwarding}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowMPLSForwarding},
		command.ColumnOrder{"in-label", "fec", "table-id", "operation", "out-labels", "next-hop", "device"},
	)
	command.RegisterAddressFields([]string{cmdShowMPLSForwarding}, "fec", "next-hop")
	command.RegisterPipeFilters([]string{cmdShowMPLSForwarding},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Cap the number of MPLS forwarding entries read",
			Argument:    command.ArgCount,
		},
	)
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{
			WireMethod: "ze-mpls:show-forwarding",
			Handler:    handleShowMPLSForwarding,
		},
	)
	if err := mplsfib.RegisterForwardingReader(kernelDataPlane, dumpMPLSRoutes); err != nil {
		panic("BUG: mpls: kernel forwarding reader registration refused: " + err.Error())
	}
}
