// Design: (none -- new TACACS+ component)
// Overview: client.go -- TACACS+ TCP client
// Related: accounting.go -- accounting bridge (sibling wrapper around client)
// Related: authorizer.go -- authorization bridge (sibling wrapper around client)

// tacacsAuthenticator bridges the TACACS+ client to aaa.Authenticator.
package tacacs

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// tacacsAuthenticator implements aaa.Authenticator using a TACACS+ client.
type tacacsAuthenticator struct {
	client          *TacacsClient
	privLvlMap      map[int][]string // priv-lvl -> ze profile names
	privLvlLoginSet map[int]string   // priv-lvl -> login-service set name
	logger          *slog.Logger
}

// newTacacsAuthenticator creates a tacacsAuthenticator.
// privLvlMap maps TACACS+ privilege levels (0-15) to ze authz profile names.
// privLvlLoginSet optionally maps privilege levels to login-service set names.
func newTacacsAuthenticator(
	client *TacacsClient,
	privLvlMap map[int][]string,
	privLvlLoginSet map[int]string,
	logger *slog.Logger,
) *tacacsAuthenticator {
	if logger == nil {
		logger = slog.Default()
	}
	return &tacacsAuthenticator{
		client:          client,
		privLvlMap:      privLvlMap,
		privLvlLoginSet: privLvlLoginSet,
		logger:          logger,
	}
}

// Authenticate performs PAP authentication against the TACACS+ server(s).
//
// Returns:
//   - (success result, nil) after PASS and session authorization with mapped priv-lvl
//   - (rejected result, ErrAuthRejected) on either exchange's explicit rejection
//   - (rejected result, ErrAuthRejected) on unsupported mandatory session policy
//     or a privilege level that resolves to no profiles
//   - (zero, error) on ERROR status or connection failure (chain tries next backend)
//
// It may ask every server, one that is marked down included.
func (a *tacacsAuthenticator) Authenticate(request aaa.AuthRequest) (aaa.AuthResult, error) {
	return a.AuthenticateWith(request, aaa.AnyServer)
}

// AuthenticateWith implements aaa.ServerAuthenticator: it is Authenticate for
// the servers choice allows. The choice covers both exchanges of the login. An
// error that wraps aaa.ErrServerDown says a server was left out.
func (a *tacacsAuthenticator) AuthenticateWith(request aaa.AuthRequest, choice aaa.ServerChoice) (aaa.AuthResult, error) {
	username, err := prepareUsername(request.Username)
	if err != nil {
		return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
	}
	if aaa.IsReservedName(username) {
		return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
	}
	request.Username = username
	// RFC 8907 Section 5.1: "The client documentation SHOULD define the values
	// and their meanings for this field." docs/guide/tacacs.md defines the
	// registered login-service values ("ssh", "web"); a caller that names none
	// is reported as ssh.
	port := request.Service
	if port == "" {
		port = defaultService
	}

	reply, err := a.client.authenticateWith(request.Username, request.Password, port, request.RemoteAddr, choice)
	if err != nil {
		if errors.Is(err, errRequestInvalid) {
			return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
		}
		// Connection failure: let chain try next backend.
		return aaa.AuthResult{}, fmt.Errorf("tacacs: %w", err)
	}

	// Handle each status explicitly. RFC 8907 Section 5.2.
	if reply.Status == AuthenStatusPass {
		return a.handlePass(request, port, choice)
	}
	if reply.Status == AuthenStatusFail {
		// Explicit rejection: chain must NOT try next backend.
		return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
	}
	// RFC 8907 Section 5.4.3: "If a client does not implement the
	// TAC_PLUS_AUTHEN_STATUS_RESTART option, then it MUST process the
	// response as if the status was TAC_PLUS_AUTHEN_STATUS_FAIL." Ze runs a
	// single PAP exchange and never restarts with another authen_type, so a
	// RESTART is a rejection, not an infrastructure failure: the chain stops
	// here exactly as it does on FAIL.
	if reply.Status == AuthenStatusRestart {
		return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
	}
	// RFC 8907 Section 10.5.5: "TACACS+ clients SHOULD deprecate this
	// feature by treating TAC_PLUS_AUTHEN_STATUS_FOLLOW as
	// TAC_PLUS_AUTHEN_STATUS_FAIL."
	if reply.Status == AuthenStatusFollow {
		return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
	}

	// Unknown status: treat as infrastructure failure.
	return aaa.AuthResult{}, fmt.Errorf("tacacs: unexpected authen status 0x%02x", reply.Status)
}

// sessionGrantOutcome names the result of evaluating a session authorization
// reply against Ze's privilege-level and login-service rules.
type sessionGrantOutcome uint8

const (
	sessionGrantUnspecified sessionGrantOutcome = iota
	sessionGrantAllowed
	sessionGrantArgsRejected
	sessionGrantUnmappedPrivLvl
	sessionGrantReservedLoginSet
)

// evaluateSessionGrant applies Ze's session authorization policy to reply for
// the given request args. It is pure and logs nothing so both handlePass (on a
// clean grant) and sendAuthorizationWith's invalid-text grant check enforce
// the exact same rules.
func (a *tacacsAuthenticator) evaluateSessionGrant(args []string, reply *AuthorResponse) (privLvl int, profiles []string, loginSet string, outcome sessionGrantOutcome) {
	privLvl, allowed := applyAuthorizationArgs(args, reply, true)
	if !allowed {
		return 0, nil, "", sessionGrantArgsRejected
	}

	// A level that resolves to no profile names is treated as unmapped, not as a
	// successful login with nothing attached. Presence in the map is not the
	// question: what matters is whether the mapping names a profile.
	//
	// An empty entry is reachable from config. ExtractConfig assigns
	// GetSlice("profile") unconditionally (config.go:103), and Tree.GetSlice
	// returns nil both when the leaf-list is absent (`tacacs-profile { level 15; }`)
	// and when every member is deactivated -- so the key is present with an empty
	// value and a plain `, ok :=` lookup reports it as mapped.
	//
	// Returning success with an empty set would escalate rather than restrict.
	// The result-scoped authorizer fails closed when no profile resolves. This
	// primary guard rejects the login before authorization runs. Historically,
	// this branch fell through to the built-in admin profile and handed the level
	// admin.
	profiles, ok := a.privLvlMap[privLvl]
	// Defense in depth: ValidateAuthzConfig already rejects a reserved-name
	// reference in a tacacs-profile mapping, but strip any that reach here so a
	// priv-level can never resolve to a reserved identity (the break-glass recovery
	// profile or the trusted internal identity) even if the map were built without
	// validation. Only the code-controlled local backend may deliver a reserved
	// profile. This also returns a fresh slice, never aliasing the config map.
	profiles = aaa.FilterReservedNames(profiles)
	if !ok {
		return privLvl, nil, "", sessionGrantUnmappedPrivLvl
	}
	if len(profiles) == 0 {
		return privLvl, nil, "", sessionGrantUnmappedPrivLvl
	}

	loginSet = a.privLvlLoginSet[privLvl]
	if aaa.IsReservedName(loginSet) {
		return privLvl, nil, "", sessionGrantReservedLoginSet
	}

	return privLvl, profiles, loginSet, sessionGrantAllowed
}

// handlePass obtains the session policy before granting profiles, naming the
// same port the authentication START named and asking the servers choice allows.
// PAP reply
// data is not a privilege assignment: RFC 8907 Section 9 states, "This privilege
// level is returned by the server in a session-based shell authorization (when
// \"service\" equals \"shell\" and \"cmd\" is empty).".
func (a *tacacsAuthenticator) handlePass(request aaa.AuthRequest, port string, choice aaa.ServerChoice) (aaa.AuthResult, error) {
	args := []string{"service=shell", "cmd="}
	grantAllows := func(status uint8, respArgs []string) bool {
		_, _, _, outcome := a.evaluateSessionGrant(args, &AuthorResponse{Status: status, Args: respArgs})
		return outcome == sessionGrantAllowed
	}
	reply, err := a.client.sendAuthorizationWith(&AuthorRequest{
		AuthenMethod:  AuthenMethodTACACS,
		PrivLvl:       1,
		AuthenType:    authenTypePAP,
		AuthenService: authenServiceLogin,
		User:          request.Username,
		Port:          port,
		RemAddr:       request.RemoteAddr,
		Args:          args,
	}, choice, grantAllows)
	if err != nil {
		if errors.Is(err, errRequestInvalid) {
			return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
		}
		return aaa.AuthResult{}, fmt.Errorf("tacacs session authorization: %w", err)
	}
	privLvl, profiles, loginSet, outcome := a.evaluateSessionGrant(args, reply)
	switch outcome {
	case sessionGrantAllowed:
		a.logger.Info("TACACS+ auth success",
			"username", request.Username, "priv-lvl", privLvl, "profiles", profiles)
		return aaa.AuthResult{
			Authenticated: true,
			Profiles:      profiles,
			LoginSet:      loginSet,
			Source:        backendName,
		}, nil
	case sessionGrantUnmappedPrivLvl:
		// AC-18: an unmapped, empty, or all-reserved priv-lvl denies access.
		a.logger.Warn("TACACS+ unmapped privilege level",
			"username", slogutil.BoundText(request.Username), "priv-lvl", privLvl)
		return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
	case sessionGrantArgsRejected, sessionGrantReservedLoginSet:
		return aaa.AuthResult{Source: backendName}, aaa.ErrAuthRejected
	case sessionGrantUnspecified:
		panic("BUG: tacacs: evaluateSessionGrant returned unspecified outcome")
	default:
		panic("BUG: tacacs: evaluateSessionGrant returned unknown outcome")
	}
}

// parsePrivLvl accepts only the decimal privilege range defined in RFC 8907
// Section 9. Leading zeroes fit only within the two-digit representation.
func parsePrivLvl(value string) (int, bool) {
	// RFC 8907 Section 8.1: "All arguments include a length field, and
	// TACACS+ implementations MUST verify that they can accommodate the
	// lengths of numeric arguments before attempting to process them."
	if value == "" || len(value) > 2 {
		return 0, false
	}
	level := 0
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return 0, false
		}
		level = level*10 + int(value[i]-'0')
	}
	return level, level <= 15
}
