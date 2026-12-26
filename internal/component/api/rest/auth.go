// Design: docs/architecture/api/architecture.md -- REST transport authentication
// Related: server.go -- RESTServer owns the stable accepted-state provider
//
// Request authentication for the REST transport. Each request obtains one
// immutable accepted generation and carries its authorizer through every
// dispatcher and configuration-session authorization decision.

package rest

import (
	"context"
	"net/http"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

const (
	// RFC 7235 Section 2.2: "For historical reasons, a sender MUST only generate the quoted-string syntax."
	restBearerChallenge = `Bearer realm="ze api"` //nolint:gosec // G101: an RFC 7235 challenge naming the realm, no credential
)

type callerKeyType struct{}

var callerKey = callerKeyType{}

// Authenticated reports that every request is gated. No generation admits a
// caller who did not log in: one with no authenticator refuses every request.
func (s *RESTServer) Authenticated() bool {
	return s.authentication != nil
}

// withAuth obtains one immutable generation for the whole request. Successful
// authentication stores the generation-carried authorizer with the caller, so
// later publication cannot change the policy used by this request.
func (s *RESTServer) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.corsOrigin != "" {
			w.Header().Set("Access-Control-Allow-Origin", s.corsOrigin)
		}

		authentication := s.authentication()
		auth := r.Header.Get("Authorization")
		if authentication.Authenticate == nil {
			s.recordAuthFailure(r, attemptedBearerUser(auth))
			// RFC 7235 Section 3.1: "The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource."
			w.Header().Set("WWW-Authenticate", restBearerChallenge)
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		caller, ok := authentication.Authenticate(auth, loginServiceREST)
		if !ok {
			s.recordAuthFailure(r, attemptedBearerUser(auth))
			// RFC 7235 Section 3.1: "The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource."
			w.Header().Set("WWW-Authenticate", restBearerChallenge)
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		caller.RemoteAddr = r.RemoteAddr
		caller.LocalAddr = sourceaccess.HTTPLocalAddr(r.Context())
		caller.NetworkInstance = sourceaccess.HTTPNetworkInstance(r.Context())
		caller.Surface = audit.REST

		ctx := context.WithValue(r.Context(), callerKey, caller)
		next(w, r.WithContext(ctx))
	}
}

// callerIdentity extracts trusted caller metadata from the request.
func (s *RESTServer) callerIdentity(r *http.Request) api.CallerIdentity {
	if caller, ok := r.Context().Value(callerKey).(api.CallerIdentity); ok {
		return caller
	}
	return api.UnauthenticatedCaller(r.RemoteAddr, audit.REST)
}

func (s *RESTServer) requireWriteAccess(w http.ResponseWriter, caller api.CallerIdentity, command string) bool {
	if caller.ReadOnly {
		writeError(w, http.StatusForbidden, "read-only API caller cannot modify configuration")
		return false
	}
	if caller.Authorizer == nil || caller.Authorizer.Authorize(caller.Username, caller.RemoteAddr, command, false) {
		return true
	}
	writeError(w, http.StatusForbidden, "API caller is not authorized to modify configuration")
	return false
}
