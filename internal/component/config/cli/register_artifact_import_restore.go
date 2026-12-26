// Design: docs/architecture/api/commands.md -- private artifact import and native selected restore.
package cli

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/audit"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-import", Handler: artifactHandler(artifactImport), AuditAction: audit.ActionDataConfigImport},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-restore-config", Handler: artifactResponseHandler(artifactRestoreConfig), AuditAction: audit.ActionDataConfigRestore},
	)
	command.RegisterShape([]string{"request config artifact import", "request config artifact restore config"}, command.ShapeDoc)
}
