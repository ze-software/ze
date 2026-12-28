// Design: docs/architecture/web-interface.md -- role-based access control
// Related: auth.go -- session profiles + request-context plumbing
// Related: editor_mount.go -- the mount whose file a permission names

package web

import (
	"net/http"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// webCommandConfigEdit is the representative command the route gate authorizes
// to decide whether a session may reach configuration-editing pages. Any edit
// (isReadOnly=false) command works: the built-in read-only profile denies the
// whole edit section, so a read-only user is rejected regardless of the exact
// command, while an admin (or an unassigned single-admin deployment) is allowed.
const webCommandConfigEdit = webCommandConfigCommit

// authorizerForRequest returns the session-bound authorizer when authentication
// supplied one. The live authorizer remains the fallback for trusted identities.
func authorizerForRequest(r *http.Request, fallback aaa.Authorizer) aaa.Authorizer {
	if sessionAuthorizer := plugin.CallerAuthorizer(r.Context()); sessionAuthorizer != nil {
		return sessionAuthorizer
	}
	return fallback
}

// CallerFromRequest answers the identity r runs as: its account, the address it
// came from, and the authorizer authorizerForRequest chooses over fallback. The
// account is empty when no authentication wrap handled r, and the caller MUST
// then refuse r where an answer depends on the account.
func CallerFromRequest(r *http.Request, fallback aaa.Authorizer) plugin.CallerIdentity {
	return plugin.CallerIdentity{
		Username:   GetUsernameFromRequest(r),
		RemoteAddr: r.RemoteAddr,
		Authorizer: authorizerForRequest(r, fallback),
	}
}

// authorizeRequest reports whether the request's authenticated user may run
// command, judged in the run section of the user's profile when isReadOnly is
// true and in the edit section otherwise. A nil authorizer is the guard for a
// server with no authorization configured, and in insecure mode, and it allows:
// that is the fail-open semantics every web gate shares (R-1).
func authorizeRequest(r *http.Request, fallback aaa.Authorizer, command string, isReadOnly bool) bool {
	return callerMayRun(CallerFromRequest(r, fallback), mountPermission(r, command), isReadOnly)
}

// callerMayRun is the one rule of authorizeRequest and CallerMayEdit, the
// answer to a nil authorizer included.
func callerMayRun(caller plugin.CallerIdentity, command string, isReadOnly bool) bool {
	if caller.Authorizer == nil {
		return true
	}
	return caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, command, isReadOnly)
}

// CallerMayEdit reports whether caller may run command, one of the
// plugin.ConfigAuth permissions, on the hub's own configuration. It is the
// question the web editor asks before the same change, for a page that changes
// the caller's candidate outside the editor. So a nil authorizer allows here
// too: no authorization is configured, or the server is insecure. The caller
// MUST NOT ask it about an operational command, which the dispatcher judges.
func CallerMayEdit(caller plugin.CallerIdentity, command string) bool {
	return callerMayRun(caller, command, false)
}

// mountPermission answers the permission that running command asks for on the
// editor r reached. The mount of another configuration file adds the file's
// name, as an SSH session on that file does. On the hub's own editor, and on a
// route that is not an editor's, it is command itself.
//
// A profile entry matches the words a permission begins with. So an entry
// "config commit" covers every file, and an entry "config commit other.conf"
// covers that file and not the hub's own configuration.
func mountPermission(r *http.Request, command string) string {
	mount, mounted := editorMountFrom(r.Context())
	if !mounted {
		return command
	}
	return mount.permission(command)
}

// refusedOnFileMount writes the refusal of an account that may not run command,
// and reports true, when r reached the mount of another configuration file. The
// refusal names the missing permission, because the account may well hold the
// one of the hub's own configuration. Everywhere else it writes nothing and
// reports false, and the caller MUST write the refusal.
func refusedOnFileMount(w http.ResponseWriter, r *http.Request, command string) bool {
	permission := mountPermission(r, command)
	if permission == command {
		return false
	}
	http.Error(w, opererr.New(plugin.UnauthorizedMessage+": "+permission,
		"Your authorization profile does not allow this operation on this configuration file. Nothing was changed.",
		"Ask an administrator for a profile whose edit section allows `"+permission+"`").Error(), http.StatusForbidden)
	return true
}

// canEdit reports whether the request's authenticated user may edit config.
func canEdit(r *http.Request, authorizer aaa.Authorizer) bool {
	return authorizeRequest(r, authorizer, webCommandConfigEdit, false)
}

// saveOK builds the out-of-band commit bar one edit answers with. The
// read-only flag comes from canEdit, the gate the page's own commit bar reads.
// One function decides it for every producer, so no call site can forget it.
func saveOK(r *http.Request, authorizer aaa.Authorizer, count int) saveOKData {
	return saveOKData{ChangeCount: count, ReadOnly: !canEdit(r, authorizer)}
}

// RequireEditAuthz wraps next so only users authorized to edit configuration
// reach it. Read-only users receive 403 with a plain message, so edit-only
// pages (config editor, admin console) are hidden from them (AC-1). Fail-open
// semantics (nil authorizer or no assignments) are inherited from CanEdit (R-1).
func RequireEditAuthz(authorizer aaa.Authorizer, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if canEdit(r, authorizer) {
			next.ServeHTTP(w, r)
			return
		}
		if refusedOnFileMount(w, r, webCommandConfigEdit) {
			return
		}
		http.Error(w, "forbidden: this account has read-only access", http.StatusForbidden)
	})
}
