// Design: docs/architecture/aaa-tacacs.md -- which servers one request may ask
// Related: server_monitor.go -- the up and down state a choice is applied to
// Related: types.go -- ChainAuthenticator, which makes the choice for a login

package aaa

import (
	"errors"
	"slices"
	"time"
)

// ServerChoice names the servers a request may ask while some are marked down.
// The zero value is AnyServer.
//
// A choice of ChainAuthenticator also carries what the two rounds of one login
// share. Such a choice is NOT safe for concurrent use: one login walks it on
// one goroutine.
type ServerChoice struct {
	upOnly bool
	login  *loginServers // nil for a request that is not a round of a login
}

var (
	// AnyServer asks the servers that are up in the configured order, then the
	// ones marked down. It is the zero value, because a request that names no
	// choice must still reach a server when every one of them is down.
	AnyServer = ServerChoice{}
	// UpServers never asks a server that is marked down. A caller that has
	// another way to decide uses it, so its answer costs no wait.
	UpServers = ServerChoice{upOnly: true}
)

// loginServers is what the second round of a login must know about the first
// one, for one backend.
type loginServers struct {
	asked   []string      // servers the second round must not ask
	leftOut bool          // a server was left out because it is down
	spent   time.Duration // time this login already gave the backend
}

// LoginRounds answers the choices of the two rounds of one login at one
// backend. The first asks the servers that are up. The second asks the ones the
// first did not ask, so a login never waits for one server twice.
func LoginRounds() (first, second ServerChoice) {
	login := &loginServers{}
	return ServerChoice{upOnly: true, login: login}, ServerChoice{login: login}
}

// NoteAsked records what the server at address did for one exchange of this
// login: err is nil when it answered. A client calls it after each exchange.
func (c ServerChoice) NoteAsked(address string, err error) {
	if c.login == nil {
		return
	}
	if errors.Is(err, ErrServerDown) {
		c.login.leftOut = true // it went down while the login waited its turn
		return
	}
	if err == nil {
		if !c.upOnly {
			return // the next exchange of the second round goes to this server too
		}
	}
	c.login.asked = append(c.login.asked, address)
}

// NoteSpent records time this login gave the backend.
func (c ServerChoice) NoteSpent(spent time.Duration) {
	if c.login == nil {
		return
	}
	c.login.spent += spent
}

// Remaining answers what earlier rounds of this login left of budget. It is
// zero or less when they used all of it.
func (c ServerChoice) Remaining(budget time.Duration) time.Duration {
	if c.login == nil {
		return budget
	}
	return budget - c.login.spent
}

// excludes reports whether a request must not ask the server at address because
// this login already asked it. A server that is up stays available to the first
// round, whose exchanges all go to the servers that are up.
func (c ServerChoice) excludes(address string, down bool) bool {
	if c.login == nil {
		return false
	}
	if c.upOnly {
		if !down {
			return false
		}
	}
	return slices.Contains(c.login.asked, address)
}

// leftServerOut reports whether the round that ended with err left a server
// out. A backend with several exchanges in one login can end with the error of
// a later one, which does not name the servers the first exchange left out.
func (c ServerChoice) leftServerOut(err error) bool {
	if errors.Is(err, ErrServerDown) {
		return true
	}
	return c.login != nil && c.login.leftOut
}

// ErrServerDown reports that a server was not asked because it is marked down.
// A backend given UpServers wraps it in its error when it left a server out, so
// the caller can tell "nobody answered" from "Ze did not ask everybody".
var ErrServerDown = errors.New("the server is marked down, so Ze did not ask it")

// ServerAuthenticator is an Authenticator whose verdict comes from a server.
// Authenticate means AuthenticateWith and AnyServer.
type ServerAuthenticator interface {
	Authenticator
	// AuthenticateWith asks the servers choice allows. An error that wraps
	// ErrServerDown says a server was left out. An implementation MUST pass
	// choice to OrderServers and call its NoteAsked after each exchange.
	AuthenticateWith(request AuthRequest, choice ServerChoice) (AuthResult, error)
}

// UserListAuthenticator is an Authenticator that judges a login against a list
// of users Ze holds. With no user on the list it refuses every name, and that
// refusal says nothing about the login: it is not another login method.
type UserListAuthenticator interface {
	Authenticator
	// HasUsers reports whether the list can be read and names a user.
	HasUsers() bool
}

// authenticateWith asks backend, passing choice on when it has servers.
func authenticateWith(backend Authenticator, request AuthRequest, choice ServerChoice) (AuthResult, error) {
	if remote, ok := backend.(ServerAuthenticator); ok {
		return remote.AuthenticateWith(request, choice)
	}
	return backend.Authenticate(request)
}

// judgesLogins reports whether a refusal by backend is a verdict on the login.
func judgesLogins(backend Authenticator) bool {
	list, ok := backend.(UserListAuthenticator)
	// refuse-by-default: guards ChainAuthenticator.Authenticate -- true keeps the refusal of a backend that holds no user list, and that refusal ends the login.
	if !ok {
		return true
	}
	return list.HasUsers()
}
