// Design: docs/architecture/api/commands.md -- daemon-owned private artifact commands.
// Related: artifact_rpc.go -- authenticated adapters over the sole artifact owner.
package cli

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-system-snapshot", Handler: artifactHandler(artifactSystemSnapshot)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-upload-begin", Handler: artifactHandler(artifactUploadBegin)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-text-begin", Handler: artifactHandler(artifactTextBegin)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-upload-append", Handler: artifactHandler(artifactUploadAppend)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-upload-finish", Handler: artifactHandler(artifactUploadFinish)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-upload-abort", Handler: artifactHandler(artifactTransferAbort)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-download-begin", Handler: artifactHandler(artifactDownloadBegin)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-source-begin", Handler: artifactHandler(artifactSourceBegin)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-transfer-read", Handler: artifactHandler(artifactTransferRead), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-list", Handler: artifactHandler(artifactList), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-info", Handler: artifactHandler(artifactInfo), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-source", Handler: artifactHandler(artifactSource), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-delete", Handler: artifactHandler(artifactDelete)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-validate", Handler: artifactHandler(artifactValidate)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-review", Handler: artifactHandler(artifactReview)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-save", Handler: artifactHandler(artifactSave)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-configs", Handler: artifactHandler(artifactConfigs), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-history", Handler: artifactHandler(artifactHistory), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-diff", Handler: artifactHandler(artifactDiff), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-set", Handler: artifactHandler(artifactSet)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-activate", Handler: artifactHandler(artifactActivate)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-deactivate", Handler: artifactHandler(artifactDeactivate)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-replace", Handler: artifactHandler(artifactReplace)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-rollback", Handler: artifactHandler(artifactRollback)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-restore-full", Handler: artifactRestoreFull},
	)
	command.RegisterShape([]string{"show config artifact list"}, command.ShapeTab)
	command.RegisterColumns([]string{"show config artifact list"}, command.ColumnOrder{
		artifactFieldID, artifactFieldLabel, artifactFieldBytes, artifactFieldNames, artifactFieldDigest,
	})
	command.RegisterShape([]string{"show config artifact source"}, command.ShapeBlob)
	command.RegisterShape([]string{"show config artifact info", "show config artifact transfer read",
		"request config artifact system snapshot",
		"request config artifact upload begin", "request config artifact text begin", "request config artifact upload append",
		"request config artifact upload finish", "request config artifact upload abort", "request config artifact download begin",
		"request config artifact source begin", "request config artifact validate", "request config artifact review",
		"request config artifact save", "delete config artifact"}, command.ShapeDoc)
	command.RegisterShape([]string{"show config artifact config list", "show config artifact history"}, command.ShapeTab)
	command.RegisterColumns([]string{"show config artifact config list"}, command.ColumnOrder{keySource, keyPath})
	command.RegisterColumns([]string{"show config artifact history"}, command.ColumnOrder{keyRevision, "timestamp", keyPath, "state"})
	command.RegisterShape([]string{"show config artifact diff", "request config artifact set", "request config artifact activate",
		"request config artifact deactivate", "request config artifact replace", "request config artifact rollback",
		"request config artifact restore full"}, command.ShapeDoc)
}
