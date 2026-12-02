// Design: docs/architecture/api/architecture.md -- shared configuration write authorization
// Related: types.go -- CallerIdentity and CommandShowConfigRunning
// Related: grpc/server.go -- gRPC config service caller

package api

import "errors"

var (
	// errReadOnlyCaller reports that a read-only caller attempted a config write.
	errReadOnlyCaller = errors.New("read-only API caller cannot modify configuration")

	// errConfigWriteDenied reports that the caller's authorizer denied a config write.
	errConfigWriteDenied = errors.New("API caller is not authorized to modify configuration")
)

// AuthorizeConfigWrite checks whether caller is permitted to execute every
// required configuration mutation command (such as plugin.ConfigAuthEdit,
// plugin.ConfigAuthSet, plugin.ConfigAuthDelete, plugin.ConfigAuthCommit, or
// plugin.ConfigAuthDiscard).
//
// Read-only callers are always refused. An empty command list or empty command
// name fails closed. When caller.Authorizer is nil (no authorization store
// configured, single-admin mode), non-read-only callers are allowed so gRPC
// and gNMI share identical write-authorization semantics.
func AuthorizeConfigWrite(caller CallerIdentity, commands ...string) error {
	if caller.ReadOnly {
		return errReadOnlyCaller
	}
	if len(commands) == 0 {
		return errConfigWriteDenied
	}
	for _, command := range commands {
		if command == "" {
			return errConfigWriteDenied
		}
	}
	// refuse-by-default: guards errReadOnlyCaller -- nil Authorizer means no RBAC store is configured (single-admin mode); ReadOnly was enforced above.
	if caller.Authorizer == nil {
		return nil
	}
	for _, command := range commands {
		if !caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, command, false) {
			return errConfigWriteDenied
		}
	}
	return nil
}
