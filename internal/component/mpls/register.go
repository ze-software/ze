// Design: docs/architecture/mpls/mpls-kernel.md -- `show mpls forwarding` CLI (AC-7)
// Related: show_forwarding.go -- the handler this registers
// Related: forwarding_linux.go -- the kernel reader this registers

package mpls

import (
	"github.com/ze-software/ze/internal/component/command"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/mplsfib"
)

// kernelDataPlane is the name `interface { backend }` gives the Linux kernel,
// the data plane whose AF_MPLS table this package reads. fib-kernel declares
// the same name as its Registration.DataPlane.
const (
	kernelDataPlane       = "kernel"
	cmdShowMPLSForwarding = "show mpls forwarding"
	pipeOpFirst           = "first"
	pipeOpLimit           = "limit"

	showMPLSForwardingLimitRetiredWhy = "the row cap of show mpls forwarding moved to the first pipe operation"
)

func init() {
	command.RegisterShape([]string{cmdShowMPLSForwarding}, command.ShapeTab)
	command.RegisterColumns([]string{cmdShowMPLSForwarding},
		command.ColumnOrder{"in-label", "fec", "operation", "out-labels", "next-hop", "device"},
	)
	command.RegisterAddressFields([]string{cmdShowMPLSForwarding}, "fec", "next-hop")
	command.RegisterPipeFilters([]string{cmdShowMPLSForwarding},
		command.PipeFilter{
			Name:        pipeOpFirst,
			Description: "Cap the number of MPLS forwarding entries read",
			Argument:    command.ArgCount,
		},
	)
	// The retired positional row cap (`show mpls forwarding limit` and
	// `show mpls forwarding limit 5`), which the handler once refused, is
	// declared so the dispatcher answers it with the pipe that replaced it.
	// The count is never copied into the fix: it binds no `| limit` key, and
	// `| first` judges it.
	command.RegisterRetiredSpellings([]string{cmdShowMPLSForwarding},
		command.RetiredSpelling{Pattern: pipeOpLimit, Why: showMPLSForwardingLimitRetiredWhy, Replacement: fixShowMPLSForwarding},
		command.RetiredSpelling{Pattern: pipeOpLimit + " *", Why: showMPLSForwardingLimitRetiredWhy, Replacement: fixShowMPLSForwarding},
	)
	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{
			WireMethod: "ze-mpls:show-forwarding",
			Handler:    handleShowMPLSForwarding,
		},
	)
	if err := mplsfib.RegisterForwardingReader(kernelDataPlane, dumpMPLSRoutes); err != nil {
		panic("BUG: mpls: kernel forwarding reader registration refused: " + err.Error())
	}
}
