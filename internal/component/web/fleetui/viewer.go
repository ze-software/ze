// Design: docs/architecture/fleet-interface.md -- the viewer of a request
// Related: register.go -- the two mounts, each of which wraps every route in withViewer
// Related: source.go -- the parts, which read the viewer from their context
//
// A part is registered once and answers every account, so it holds no account
// and no dispatcher. It reads both from the viewer in the context it is asked
// with. withViewer is the only code that puts one there, for each request.

package fleetui

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/web"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/opererr"
)

// Viewer is who asks one request, and what a part may use on their behalf.
// Only a fleet route makes one, never without an account, and ViewerOf answers
// it. A nil or zero Viewer is never valid. It does not change once made, so it
// is safe for concurrent use.
//
// The event stream keeps the viewer of the request that opened it for as long
// as it stays open.
type Viewer struct {
	identity plugin.CallerIdentity
	dispatch web.CommandDispatcher
	editors  *web.EditorManager
	recorder audit.Recorder
	// accepted reads the running configuration. The viewer holds the reader and
	// not its answer, because the event stream outlives a commit.
	accepted func() *config.Tree
}

// viewerKey is the context key of the viewer.
type viewerKey struct{}

// newViewer answers the viewer of r, or an operator error wrapping
// ErrUnauthorized when r carries no account.
func newViewer(deps *web.RouteDeps, r *http.Request) (*Viewer, error) {
	identity := web.CallerFromRequest(r, deps.Authorizer)
	if identity.Username == "" {
		return nil, viewerAbsent()
	}

	return &Viewer{
		identity: identity, dispatch: deps.Dispatch, editors: deps.EditorManager,
		recorder: deps.Recorder, accepted: deps.AcceptedConfig,
	}, nil
}

// ViewerOf answers the viewer of the request ctx belongs to. With none it
// answers an operator error wrapping ErrUnauthorized, which a part MUST return
// in place of an answer: an answer for no account could show anybody's devices.
func ViewerOf(ctx context.Context) (*Viewer, error) {
	viewer, held := ctx.Value(viewerKey{}).(*Viewer)
	if !held {
		return nil, viewerAbsent()
	}

	return viewer, nil
}

// Identity answers the account the request runs as, the address it came from,
// and the authorizer that judges it. The authorizer is nil when no
// authorization is configured, and under --insecure-web, where the dispatcher
// still judges each command by its own. So a nil authorizer MUST NOT be read as
// leave to answer: Dispatch is what asks the policy in force about a command,
// and MayEdit about a change of the configuration.
func (viewer *Viewer) Identity() plugin.CallerIdentity {
	return viewer.identity
}

// MayEdit reports whether the viewer may run command, one of the
// plugin.ConfigAuth permissions, on the hub's configuration. It is the web
// editor's own rule (web.CallerMayEdit), which allows everybody when no
// authorization is configured. The dispatcher never sees such a change, so a
// part MUST ask here before it uses Editors.
func (viewer *Viewer) MayEdit(command string) bool {
	return web.CallerMayEdit(viewer.identity, command)
}

// MayRunMutating reports whether the viewer may run a mutating operational
// command, evaluated against the profile with isReadOnly=false. A nil viewer or
// nil authorizer allows, matching deployments with no authorization configured.
func (viewer *Viewer) MayRunMutating(command string) bool {
	if viewer == nil {
		return true
	}
	if viewer.identity.Authorizer == nil {
		return true
	}

	return viewer.identity.Authorizer.Authorize(viewer.identity.Username, viewer.identity.RemoteAddr, command, false)
}

// MayRunReadOnly reports whether the viewer may run a read-only operational
// command, evaluated against the profile with isReadOnly=true. A nil viewer or
// nil authorizer allows, matching deployments with no authorization configured.
func (viewer *Viewer) MayRunReadOnly(command string) bool {
	if viewer == nil {
		return true
	}
	if viewer.identity.Authorizer == nil {
		return true
	}

	return viewer.identity.Authorizer.Authorize(viewer.identity.Username, viewer.identity.RemoteAddr, command, true)
}

// Dispatch runs one command line as the viewer, whose identity no caller can
// replace. It answers an operator error when the routes were given no
// dispatcher, as those of NewRoutes are, and one wrapping ErrUnauthorized when
// the hub denies the command to the viewer.
//
// A command can also fail with a nil error: its response then has the status
// plugin.StatusError, and the reason in its Error. The caller MUST check the
// status before it reads the data.
func (viewer *Viewer) Dispatch(ctx context.Context, line string) (*plugin.Response, error) {
	if viewer.dispatch == nil {
		return nil, opererr.New("The fleet interface cannot run a command here.",
			"These pages are served without the hub's command dispatcher, so the hub was not asked and nothing ran.",
			"open /fleet/ on a running hub")
	}

	response, err := viewer.dispatch(ctx, viewer.identity, line)

	var denial interface{ PermissionDenied() bool }
	if errors.As(err, &denial) {
		if denial.PermissionDenied() {
			return nil, commandDenied(line, err)
		}
	}

	return response, err
}

// commandDenied is the refusal of a command the hub denied to the viewer. It
// wraps ErrUnauthorized, which the pages read, and the hub's own error.
func commandDenied(line string, err error) error {
	command := config.DisplayCommand(line)

	return opererr.Wrap(fmt.Errorf("%w: %w", ErrUnauthorized, err),
		"Your authorization profile does not allow the command "+command+".",
		"The fleet interface runs this command as your account, so it cannot answer without it",
		"ask an administrator for a profile that allows "+command)
}

// Editors answers the owner of every account's configuration candidate, or nil
// when the routes were given none. A caller MUST ask it for the candidate of
// Identity's account and no other, and MUST ask MayEdit first.
func (viewer *Viewer) Editors() *web.EditorManager {
	return viewer.editors
}

// Recorder answers the server's audit recorder, or nil when the routes were
// given none.
func (viewer *Viewer) Recorder() audit.Recorder {
	if viewer == nil {
		return nil
	}

	return viewer.recorder
}

// AcceptedConfig answers the configuration Ze runs at this moment, or nil when
// it runs none. It is whole, secrets included, and the viewer's profile does not
// narrow it, so a part MUST answer only the settings it is for. A caller MUST
// NOT change it.
func (viewer *Viewer) AcceptedConfig() *config.Tree {
	// refuse-by-default: guards AcceptedConfig -- nil means that Ze runs no configuration, and each part refuses on it
	if viewer.accepted == nil {
		return nil
	}

	return viewer.accepted()
}

// viewerAbsent is the refusal of a request that names no account.
func viewerAbsent() error {
	return opererr.Wrap(ErrUnauthorized, "This fleet request carries no account.",
		"What the fleet interface shows depends on the account that asks, so it answers nothing without one.",
		"sign in at /login, then open /fleet/")
}

// withViewer puts the viewer of each request in its context, then hands the
// request to next. A request with no account is refused with 403 and never
// reaches next.
//
// It hides an io.Closer of next from the web server (web.WebServer.OwnHandler).
// No fleet handler owns a resource to close.
func withViewer(deps web.RouteDeps, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		viewer, err := newViewer(&deps, r)
		if err != nil {
			answerRefusal(w, err, http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), viewerKey{}, viewer)))
	})
}
