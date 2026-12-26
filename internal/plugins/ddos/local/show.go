// Design: docs/architecture/ddos/cp-survival-5-detect-0-umbrella.md -- show ddos local surface
//
// The local responder runs in-process (plugins are goroutines), so the show
// handler reads its live mitigation state directly from the process-global
// responder published in register.go. Mirrors the ddos-observe show surface.

package local

import (
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

const cmdShowDdosLocal = "show ddos local"

// Keys of the answer of `show ddos local`.
const (
	fieldActive  = "active"
	fieldEnabled = "enabled"
)

func init() {
	command.RegisterShape([]string{cmdShowDdosLocal}, command.ShapeDoc)
	command.RegisterColumns([]string{cmdShowDdosLocal}, command.ColumnOrder{
		fieldEnabled, fieldActive,
	})
	command.RegisterAddressFields([]string{cmdShowDdosLocal})

	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{
		WireMethod: "ze-ddos:show-local",
		Handler:    handleShowDdosLocal,
	})
}

// handleShowDdosLocal reports whether the kernel confirmed an on-host nftables drop
// and, if so, the target vector (prefix / proto / port) it covers. A change the kernel
// did not confirm is under "waiting" and "waiting-target", and why the last change did
// not reach it is under "error". Each is absent when there is none.
func handleShowDdosLocal(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	r := activeResponder.Load()
	if r == nil {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldEnabled: false, fieldActive: false},
		}, nil
	}
	s := r.snapshot()
	data := plugin.Map{fieldEnabled: true, fieldActive: s.active}
	if s.active {
		data["target"] = s.target
	}
	if s.waiting != waitingNone {
		data["waiting"] = s.waiting.String()
		data["waiting-target"] = s.waitTarget
	}
	if s.failure != nil {
		data["error"] = s.failure.Error()
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: data}, nil
}
