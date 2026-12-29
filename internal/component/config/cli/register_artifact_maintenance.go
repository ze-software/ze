// Design: docs/architecture/web-interface.md -- registered native artifact maintenance.
package cli

import (
	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

func init() {
	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-bytes-begin", Handler: artifactHandler(artifactBytesBegin)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-key-list", Handler: artifactHandler(artifactKeyList), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-key-read", Handler: artifactHandler(artifactKeyRead)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-key-write", Handler: artifactHandler(artifactKeyWrite)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-key-delete", Handler: artifactHandler(artifactKeyDelete)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-check", Handler: artifactResponseHandler(artifactCheck), NotReadOnly: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-repair", Handler: artifactResponseHandler(artifactRepair)},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-resume", Handler: artifactHandler(artifactSessionOperation("resume"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-diff", Handler: artifactHandler(artifactSessionOperation("diff"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-changes", Handler: artifactHandler(artifactSessionOperation("changes"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-history", Handler: artifactHandler(artifactSessionOperation("history"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-set", Handler: artifactHandler(artifactSessionOperation("set"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-activate", Handler: artifactHandler(artifactSessionOperation("activate"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-deactivate", Handler: artifactHandler(artifactSessionOperation("deactivate"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-delete", Handler: artifactHandler(artifactSessionOperation("delete"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-replace", Handler: artifactHandler(artifactSessionOperation("replace"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-merge", Handler: artifactHandler(artifactSessionOperation("merge"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-save", Handler: artifactHandler(artifactSessionOperation("save"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-discard", Handler: artifactHandler(artifactSessionOperation("discard"))},
		plugindispatch.RPCRegistration{WireMethod: "ze-config:artifact-session-commit", Handler: artifactHandler(artifactSessionOperation("commit"))},
	)
	command.RegisterShape([]string{"show config artifact key list"}, command.ShapeTab)
	command.RegisterColumns([]string{"show config artifact key list"}, command.ColumnOrder{artifactFieldKey})
	command.RegisterShape([]string{"request config artifact bytes begin", "request config artifact key read",
		"request config artifact key write", "request config artifact key delete", "show config artifact check", "request config artifact repair"}, command.ShapeDoc)
	command.RegisterShape([]string{"request config artifact session resume", "request config artifact session diff",
		"request config artifact session changes", "request config artifact session history", "request config artifact session set",
		"request config artifact session activate", "request config artifact session deactivate", "request config artifact session delete",
		"request config artifact session replace", "request config artifact session merge", "request config artifact session save",
		"request config artifact session discard", "request config artifact session commit"}, command.ShapeDoc)
	const (
		discardTakes = "discarding all your changes takes away the entry <entry>, in which <user> changed settings, so nothing was discarded"
		discardAgain = "This command cannot ask you. The refusal lists the changes that would be lost, and one command for each file " +
			"that holds them. Run its commands in their order, and then the same discard again. Nobody is told what they remove."
	)
	command.RegisterFailures([]string{"request config artifact session discard"},
		command.CommandFailure{
			Message: discardTakes,
			Why:     "The change is not saved, or the change file of that user cannot be read. " + discardAgain,
			Fix:     "ze request config artifact key delete artifact <artifact> key file/active/<name>.change.<user>",
		},
		command.CommandFailure{
			Message: discardTakes,
			Why:     "The change is in the saved draft, which holds the saved settings of every user. " + discardAgain,
			Fix:     "ze request config artifact key delete artifact <artifact> key file/active/<name>.draft",
		})
}
