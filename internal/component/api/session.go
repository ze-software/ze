// Design: docs/architecture/api/architecture.md -- interactive session contract for API transports
// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: engine.go -- APIEngine delegates session opening through SessionOpener

package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// ErrSessionsUnsupported is returned when an APIEngine has no SessionOpener configured.
var ErrSessionsUnsupported = errors.New("interactive sessions not supported")

// SessionTerminal describes the terminal requested for an interactive session.
type SessionTerminal struct {
	Term string
	Cols int
	Rows int
}

// SessionOpenRequest carries the command, parameters, and optional terminal for
// opening a live interactive session.
type SessionOpenRequest struct {
	Command  string
	Params   map[string]string
	Terminal *SessionTerminal
}

// SessionLimits carries the active idle and absolute session timeouts.
type SessionLimits struct {
	IdleTimeout     time.Duration
	AbsoluteTimeout time.Duration
}

// SessionExit describes how an interactive session ended.
// ExitStatus carries a process exit status only when HasExitStatus is true.
type SessionExit struct {
	ExitStatus    int
	HasExitStatus bool
	Signal        string
	Reason        string
	Err           error
}

// SessionHandle is the transport-facing handle for one live interactive session.
// Implementations MUST be safe for concurrent use.
type SessionHandle interface {
	ID() string
	Limits() SessionLimits
	WriteInput(data []byte) error
	CloseInput() error
	Resize(cols, rows int) error
	Signal(sig string) error
	Close(reason string) error
	Wait() SessionExit
}

// SessionOutputFunc receives ordered output chunks for one session stream.
type SessionOutputFunc func(stream string, data []byte) error

// SessionOpener opens a live interactive session on behalf of caller.
type SessionOpener func(
	ctx context.Context,
	caller CallerIdentity,
	commandLine string,
	term *SessionTerminal,
	output SessionOutputFunc,
) (SessionHandle, error)

// SetSessionOpener installs the opener used by OpenSession.
// MUST be called before serving requests.
func (e *APIEngine) SetSessionOpener(opener SessionOpener) {
	e.sessionOpener = opener
}

// OpenSession validates and authorizes req and delegates opening the live
// session to the configured SessionOpener. Returns ErrSessionsUnsupported when
// no opener is configured, and ErrUnauthorized when the surface that admitted
// the caller serves reads only (CallerIdentity.ReadOnly) or when the engine auth
// checker denies it.
func (e *APIEngine) OpenSession(
	ctx context.Context,
	caller CallerIdentity,
	req SessionOpenRequest,
	outputFn SessionOutputFunc,
) (SessionHandle, error) {
	if e.sessionOpener == nil {
		e.reportRefusal(ctx, caller, req.Command, plugin.RefusalKindUnavailable)
		return nil, ErrSessionsUnsupported
	}
	if strings.TrimSpace(req.Command) == "" {
		return nil, opererr.New(
			"command is required",
			"an interactive session must name a command to run",
			"send a SessionOpenRequest with command set",
		)
	}
	input, _, refusalKind, err := e.prepareCommandKind(req.Command, req.Params, nil)
	if err != nil {
		e.reportRefusal(ctx, caller, req.Command, refusalKind)
		return nil, err
	}
	if caller.ReadOnly {
		e.reportRefusal(ctx, caller, input, plugin.RefusalKindAuthorization)
		return nil, ErrUnauthorized
	}
	if e.auth != nil {
		if !e.auth(caller.Username, input) {
			e.reportRefusal(ctx, caller, input, plugin.RefusalKindAuthorization)
			return nil, ErrUnauthorized
		}
	}
	return e.sessionOpener(ctx, caller, input, req.Terminal, outputFn)
}
