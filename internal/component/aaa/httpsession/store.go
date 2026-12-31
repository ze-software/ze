// Design: docs/architecture/web-interface.md -- shared HTTP session store and Basic Auth parsing
// Related: ../login_profiles.go -- CheckLoginSet re-evaluated per request on cookie sessions

// Package httpsession provides cookie-backed HTTP session storage and HTTP
// Basic Auth parsing shared across Ze's HTTP operator surfaces (web UI and
// looking glass).
package httpsession

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// DefaultTTL is the maximum lifetime of an HTTP session before it must be
// re-authenticated. Expired sessions are invalidated on next validation.
const DefaultTTL = 24 * time.Hour

const (
	// tokenByteLen is the raw entropy size (256 bits) of a session cookie token,
	// hex-encoded to 64 lowercase characters.
	tokenByteLen = 32
	basicPrefix  = "basic "
)

var (
	sessionLog = slogutil.LoggerWithDesc("aaa.httpsession", "AAA HTTP session cookie store")

	// errNoLocalUserSource reports that the store was built with no live view of
	// the local user list, so it cannot say whether a user is still declared.
	errNoLocalUserSource = errors.New("no live local user source")
)

// Session represents an authenticated HTTP user session.
type Session struct {
	Username  string
	Token     string
	CreatedAt time.Time
	// Profiles are the authz profile names the authenticator returned for this
	// user (AuthResult.Profiles). Carried so route gates and nav rendering can
	// reason about the session's authorization without re-querying.
	Profiles []string
	// Authorizer is bound to the profiles resolved for this login.
	Authorizer aaa.Authorizer
	// LocalAnchored reports that the LOCAL backend granted this session, and
	// therefore that removing the user from the local list MUST end it.
	// It is the authenticator's own answer, carried on AuthResult.Source and
	// recorded verbatim at Create.
	//
	// It is false for a user a remote backend authenticated (RADIUS, TACACS+).
	// The local list cannot revoke a session it never granted, and re-checking
	// one against it would log out every remote-backend operator on the next
	// request.
	LocalAnchored bool
	// UserGeneration records the accepted generation of this session's own
	// user record that granted it (AuthResult.UserGeneration). Validate checks
	// that the live entry of that user still carries it, so a change to the
	// user's own password, profiles, login set, or SSH keys immediately
	// invalidates the open browser cookie while a reload touching only other
	// users leaves the session intact.
	UserGeneration uint64
	// LoginSet records the system/authorization/login-service entry name carried
	// on AuthResult.LoginSet at login. Validate re-checks it against the
	// accepted login-service sets on every request so editing a set definition
	// revokes both local and remote sessions immediately without consulting the
	// local user list for remote sessions.
	LoginSet string
	// IsRecovery reports that the LOCAL backend granted this session with the
	// reserved recovery profile (SourceLocal + ReservedRecoveryProfile). Only
	// local recovery sessions bypass the login-service check.
	IsRecovery bool
}

// LoginFacts holds the identity attributes by which an authenticated login
// (session cookie or Basic Auth) is re-verified against live local users and
// accepted login-service sets.
type LoginFacts struct {
	Username       string
	LocalAnchored  bool
	UserGeneration uint64
	LoginSet       string
	IsRecovery     bool
}

// LoginFactsFromResult builds LoginFacts from a successful authentication result.
func LoginFactsFromResult(username string, result aaa.AuthResult) LoginFacts {
	isRecovery := false
	if result.Source == aaa.SourceLocal {
		isRecovery = slices.Contains(result.Profiles, aaa.ReservedRecoveryProfile)
	}
	return LoginFacts{
		Username:       username,
		LocalAnchored:  result.GrantedByLocalBackend(),
		UserGeneration: result.UserGeneration,
		LoginSet:       result.LoginSet,
		IsRecovery:     isRecovery,
	}
}

// Checkable reports whether a login with these facts can be re-verified after
// authentication (locally anchored or governed by a login-service set).
func (f LoginFacts) Checkable() bool {
	return f.LocalAnchored || f.LoginSet != ""
}

// facts returns the LoginFacts captured by this session.
func (s *Session) facts() LoginFacts {
	return LoginFacts{
		Username:       s.Username,
		LocalAnchored:  s.LocalAnchored,
		UserGeneration: s.UserGeneration,
		LoginSet:       s.LoginSet,
		IsRecovery:     s.IsRecovery,
	}
}

// localSessionStatus classifies the live-user check for a locally anchored
// session. Zero is Unspecified so a missed branch cannot read as valid.
type localSessionStatus uint8

const (
	localSessionUnspecified localSessionStatus = iota
	localSessionValid
	localSessionUserRemoved
	localSessionGenerationChanged
)

// Store manages active HTTP user sessions for one named login service (such as
// "web" or "looking-glass"). It maps session tokens to Session objects and
// enforces one session per user by tracking the current token for each
// username.
//
// Safe for concurrent use. Callers MUST NOT mutate returned Session fields.
type Store struct {
	mu          sync.RWMutex
	sessions    map[string]*Session // token -> session
	users       map[string]string   // username -> token
	cookieName  string
	serviceName string
	ttl         time.Duration
	now         func() time.Time

	// localUsers returns the local credentials that are valid RIGHT NOW. The
	// store never holds a user list of its own: a session outlives the request
	// that created it, so any list copied here would answer for the config the
	// daemon booted with rather than the one it runs.
	localUsers func() ([]aaa.UserCredential, error)
}

// NewStore returns an initialized Store parameterized by its HTTP cookie name
// (for example "ze-session" or "ze-lg-session") and registered login-service
// name (for example "web" or "looking-glass").
//
// localUsers returns the credentials the running configuration declares right
// now, read per call (the hub passes liveAcceptedLocalUsers). Sessions granted
// by the local backend are re-checked against it on every request, so a removed
// or rotated user loses open browser tabs immediately rather than keeping
// access for the rest of the 24h TTL.
//
// A nil localUsers leaves the store unable to answer whether a local user is
// still declared, so Validate refuses every locally anchored session rather
// than serving one it cannot verify.
func NewStore(cookieName, serviceName string, localUsers func() ([]aaa.UserCredential, error)) *Store {
	return &Store{
		sessions:    make(map[string]*Session),
		users:       make(map[string]string),
		cookieName:  cookieName,
		serviceName: serviceName,
		ttl:         DefaultTTL,
		now:         time.Now,
		localUsers:  localUsers,
	}
}

// CookieName returns the HTTP cookie name managed by this store.
func (s *Store) CookieName() string {
	return s.cookieName
}

// Create generates a new session for username from the result the authenticator
// returned. If username already has an active session, the previous session is
// invalidated first. The session token is 32 bytes from crypto/rand,
// hex-encoded to 64 lowercase characters.
func (s *Store) Create(username string, result aaa.AuthResult) (*Session, error) {
	token, err := generateToken()
	if err != nil {
		return nil, fmt.Errorf("generating session token: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Invalidate previous session for this user (one session per user).
	if oldToken, exists := s.users[username]; exists {
		delete(s.sessions, oldToken)
		sessionLog.Debug("invalidated previous session", "username", username, "service", s.serviceName)
	}

	isRecovery := false
	if result.Source == aaa.SourceLocal {
		isRecovery = slices.Contains(result.Profiles, aaa.ReservedRecoveryProfile)
	}
	session := &Session{
		Username:       username,
		Token:          token,
		CreatedAt:      s.now(),
		Profiles:       result.Profiles,
		Authorizer:     result.Authorizer,
		LocalAnchored:  result.GrantedByLocalBackend(),
		UserGeneration: result.UserGeneration,
		LoginSet:       result.LoginSet,
		IsRecovery:     isRecovery,
	}
	s.sessions[token] = session
	s.users[username] = token

	sessionLog.Info("session created", "username", username, "service", s.serviceName)

	return session, nil
}

// Validate returns the session associated with token, or nil if the token is
// unknown, has expired (age >= 24h), belongs to a removed or rotated local
// user, or is excluded by its login-service set for this store's serviceName.
// A session that fails any check is invalidated automatically.
func (s *Store) Validate(token string) *Session {
	s.mu.RLock()
	session := s.sessions[token]
	s.mu.RUnlock()

	// refuse-by-default: guards Session -- nil result signals an unknown cookie token so callers refuse the request.
	if session == nil {
		return nil
	}

	if s.now().Sub(session.CreatedAt) >= s.ttl {
		s.Invalidate(session)
		return nil
	}

	if !s.sessionAllowed(session) {
		s.Invalidate(session)
		return nil
	}

	return session
}

// sessionAllowed re-verifies a non-expired session against live local user
// generation state (for locally anchored sessions) and against
// aaa.CheckLoginSet for this store's serviceName.
func (s *Store) sessionAllowed(session *Session) bool {
	if session == nil {
		return false
	}
	return s.LoginAllowed(session.facts())
}

// LoginAllowed re-verifies login facts (from a cookie session or Basic Auth)
// against live local user generation state and aaa.CheckLoginSet for this
// store's serviceName.
func (s *Store) LoginAllowed(facts LoginFacts) bool {
	if !facts.LocalAnchored {
		if facts.LoginSet == "" {
			return true
		}
		// refuse-by-default: guards Store.Validate -- false refuses the login when login-service excludes this service.
		if err := aaa.CheckLoginSet(facts.Username, facts.LoginSet, s.serviceName); err != nil {
			sessionLog.Info("session refused: login service no longer permits access",
				"username", facts.Username, "login_set", facts.LoginSet, "service", s.serviceName)
			return false
		}
		return true
	}

	status, liveLoginSet, err := s.localUserSessionStatus(facts.Username, facts.UserGeneration)
	// refuse-by-default: guards Store.Validate -- false refuses a local login when the live local user list cannot be read.
	if err != nil {
		// Deny rather than serve: a session granted by the local user list
		// cannot be renewed against a list that cannot be read.
		sessionLog.Warn("session refused: cannot read the live local user list",
			"code", diagnostic.CodeDoctorInternalDefect,
			"username", facts.Username, "service", s.serviceName, "error", err,
			"fix", "ze show doctor")
		return false
	}

	switch status {
	case localSessionValid:
		if facts.IsRecovery {
			return true
		}
		if liveLoginSet == "" {
			return true
		}
		// refuse-by-default: guards Store.Validate -- false refuses the login when login-service excludes this service.
		if checkErr := aaa.CheckLoginSet(facts.Username, liveLoginSet, s.serviceName); checkErr != nil {
			sessionLog.Info("session refused: login service no longer permits access",
				"username", facts.Username, "login_set", liveLoginSet, "service", s.serviceName)
			return false
		}
		return true
	case localSessionUserRemoved:
		sessionLog.Info("session refused: the running configuration no longer declares this user",
			"username", facts.Username, "service", s.serviceName)
		return false
	case localSessionGenerationChanged:
		sessionLog.Info("session refused: this user's credentials or profiles changed since login",
			"username", facts.Username, "service", s.serviceName)
		return false
	case localSessionUnspecified:
		panic("BUG: localUserSessionStatus returned unspecified without error")
	default:
		panic("BUG: unknown localSessionStatus")
	}
}

// localUserSessionStatus reports whether the live local user list still
// declares username at the per-user generation that granted the session, and
// returns the live user's current LoginSet name when valid.
func (s *Store) localUserSessionStatus(username string, generation uint64) (localSessionStatus, string, error) {
	if s.localUsers == nil {
		return localSessionUnspecified, "", errNoLocalUserSource
	}
	users, err := s.localUsers()
	if err != nil {
		return localSessionUnspecified, "", fmt.Errorf("reading the live local user list: %w", err)
	}
	foundUser := false
	for _, u := range users {
		if u.Name != username {
			continue
		}
		foundUser = true
		if u.UserGeneration == generation {
			return localSessionValid, u.LoginSet, nil
		}
	}
	if foundUser {
		return localSessionGenerationChanged, "", nil
	}
	return localSessionUserRemoved, "", nil
}

// Invalidate removes exactly session, and only while session is still its
// user's current session. Passing nil or a superseded session is a no-op so a
// stale request can never destroy a newer session for the same username.
func (s *Store) Invalidate(session *Session) {
	if session == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.users[session.Username] != session.Token {
		return
	}

	delete(s.sessions, session.Token)
	delete(s.users, session.Username)

	sessionLog.Info("session invalidated", "username", session.Username, "service", s.serviceName)
}

// generateToken creates a cryptographically random 32-byte token, hex-encoded
// to 64 lowercase characters. Returns an error if crypto/rand fails.
func generateToken() (string, error) {
	b := make([]byte, tokenByteLen)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("reading crypto/rand: %w", err)
	}

	return hex.EncodeToString(b), nil
}

// ParseBasicAuth extracts username and password from an HTTP request's
// Authorization: Basic header. Returns empty strings and false if the request
// is nil or the header is missing, uses another scheme, or is malformed.
func ParseBasicAuth(r *http.Request) (string, string, bool) {
	if r == nil {
		return "", "", false
	}
	auth := r.Header.Get("Authorization")
	if auth == "" {
		return "", "", false
	}

	if len(auth) < len(basicPrefix) {
		return "", "", false
	}
	if !strings.EqualFold(auth[:len(basicPrefix)], basicPrefix) {
		return "", "", false
	}

	decoded, err := base64.StdEncoding.DecodeString(auth[len(basicPrefix):])
	if err != nil {
		return "", "", false
	}

	username, password, ok := strings.Cut(string(decoded), ":")
	if !ok {
		return "", "", false
	}

	return username, password, true
}
