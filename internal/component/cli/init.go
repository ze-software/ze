// Design: docs/architecture/config/yang-config-design.md — editor mode RPCs

package cli

import (
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-cli:editor-mode-command"},
		plugindispatch.RPCRegistration{WireMethod: "ze-cli:editor-mode-edit"},
	)
}
