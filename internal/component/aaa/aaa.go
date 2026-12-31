// Design: ai/patterns/registration.md -- AAA registry (VFS-like)
// Detail: types.go -- value types (AuthResult, Bundle, Contribution, ...) and the backend registry

// Package aaa defines the pluggable AAA (Authentication, Authorization,
// Accounting) backend layer. Backends self-register via init() and are
// composed by the hub through Build. The core never imports a specific
// backend by name.
package aaa

import "errors"

// ErrAuthRejected is returned when a backend explicitly rejects credentials.
// Distinct from connection errors: a rejected authentication MUST NOT fall
// through to the next backend in a chain.
var ErrAuthRejected = errors.New("authentication rejected")

// Authenticator verifies a user's credentials against a backend.
//
// Returns (result, nil) on success; (result, ErrAuthRejected) on explicit
// rejection; (zero, other error) on connection/infrastructure failure.
// ChainAuthenticator relies on this distinction to decide fallthrough.
type Authenticator interface {
	Authenticate(request AuthRequest) (AuthResult, error)
}

// Refused reports whether an Authenticator's answer is a judgement that the
// credentials are wrong. It is false for a login that was accepted, and for one
// that no backend could judge: that login is refused too, and it says nothing
// about the client's guess.
//
// A chain answers for all its backends. When a remote server does not answer,
// ChainAuthenticator asks the next backend, and the local user list refuses a
// name or a password it does not hold. That is a judgement, so the login is
// Refused although the remote server was down.
func Refused(result AuthResult, err error) bool {
	if err != nil {
		return errors.Is(err, ErrAuthRejected)
	}
	return !result.Authenticated
}

// Authorizer decides whether a user may run a command. The bool return
// avoids a dependency from this package on authz.Action (authz imports aaa,
// not the other way around).
type Authorizer interface {
	Authorize(username, remoteAddr, command string, isReadOnly bool) (allowed bool)
}

// profileBindingAuthorizer creates an authorization view for one successful
// authentication result. The returned authorizer must not consult mutable
// profile state from another session with the same username.
type profileBindingAuthorizer interface {
	BindProfiles(profiles []string) Authorizer
}

// BindProfiles binds login-resolved profiles to one authenticated session.
// Authorizers without profile-dependent behavior are already session-safe and
// are returned unchanged.
func BindProfiles(authorizer Authorizer, profiles []string) Authorizer {
	if binder, ok := authorizer.(profileBindingAuthorizer); ok {
		return binder.BindProfiles(profiles)
	}
	return authorizer
}

// localFallbackBindingAuthorizer replaces the local policy used by an external
// authorizer when its remote service is unavailable.
type localFallbackBindingAuthorizer interface {
	BindLocalFallback(Authorizer) Authorizer
}

// Accountant records entered commands, including commands denied by policy.
// Implementations MUST NOT deny execution on accounting failure; errors are
// logged locally. A bounded queue may apply backpressure to retain each record.
// The dispatcher reports every command, those of Ze's own plugins included. An
// accountant that sends records to a server MUST skip an IsInternalCaller.
type Accountant interface {
	CommandStart(username, remoteAddr, command string) (taskID string)
	CommandStop(taskID, username, remoteAddr, command string)
}

// CommandArgsAccountant preserves argument boundaries for command accounting.
// Dispatchers prefer it when available, as they do CommandArgsAuthorizer.
type CommandArgsAccountant interface {
	CommandStartArgs(username, remoteAddr string, tokens []string) (taskID string)
	CommandStopArgs(taskID, username, remoteAddr string, tokens []string)
}

// Backend is a factory for AAA capabilities. A backend self-registers via
// Register; the hub calls Build at startup to compose the live Bundle.
type Backend interface {
	Name() string
	Priority() int // lower number comes first in the Authenticator chain
	Build(params BuildParams) (Contribution, error)
}
