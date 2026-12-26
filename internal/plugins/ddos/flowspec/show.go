// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- show ddos flowspec surface
//
// The flowspec responder runs in-process (plugins are goroutines), so the show
// handler reads its live announcement state directly from the process-global
// responder published in register.go. Mirrors the ddos-observe show surface.

package flowspec

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const (
	cmdShowDdosFlowspec = "show ddos flowspec"

	// Answer keys: whether the responder runs, and whether a FlowSpec rule is announced.
	fieldActive  = "active"
	fieldEnabled = "enabled"
)

func init() {
	command.RegisterShape([]string{cmdShowDdosFlowspec}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowDdosFlowspec}, command.ColumnOrder{
		fieldEnabled, fieldActive,
	})
	command.RegisterAddressFields([]string{cmdShowDdosFlowspec})

	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{
		WireMethod: "ze-ddos:show-flowspec",
		Handler:    handleShowDdosFlowspec,
	})
}

// handleShowDdosFlowspec reports whether an upstream FlowSpec rule is currently
// announced, the target vector it covers, and whether the leak-probe is running.
func handleShowDdosFlowspec(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	r := activeResponder.Load()
	if r == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldEnabled: false, fieldActive: false},
		}, nil
	}
	active, target, probing := r.status()
	data := plugin.Map{fieldEnabled: true, fieldActive: active}
	if active {
		data["target"] = target
		data["probing"] = probing
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: data}, nil
}
