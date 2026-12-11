// Design: docs/architecture/core-design.md -- authorization component
// Overview: authz.go -- Store.authorize and Store.authorizeExplicit, which read login profiles through here
// Related: register.go -- StoreAuthorizer.BindProfiles, which answers a bound session from builtinStore
// Related: register_doctor_codes.go -- the doctor code an unknown login profile is reported under

package authz

import (
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// builtinStore answers a session whose login named profiles while no
// authorization is configured (a nil operator Store). It holds the built-in
// profiles and nothing else, so `admin` and `read-only` mean what they mean on
// a box that configures authorization, and any other name grants nothing.
// Allow-all stays the answer only for a session that named no profile.
//
// It is built once and nothing adds to it afterwards: package code never calls
// AddProfile, AssignProfiles or InstallBuiltinProfiles on it, so every reader
// sees the same profiles. Safe for concurrent use.
var builtinStore = newBuiltinStore()

func newBuiltinStore() *Store {
	store := NewStore()
	store.InstallBuiltinProfiles()
	return store
}

// SessionStore answers the store that judges a session whose login resolved
// profiles: store itself when authorization is configured, builtinStore when
// store is nil and the login named a profile.
//
// It answers nil only for a nil store and no profile: a box with no
// authorization configured, and a session that named nothing, which keeps the
// nil-store allow-all of StoreAuthorizer. A login that named profiles (a
// RADIUS Filter-Id, a TACACS+ mapping) asked for those profiles, so
// `read-only` stays read-only and an unknown name grants nothing whether or
// not the operator configured authorization.
func SessionStore(store *Store, profiles []string) *Store {
	if store != nil {
		return store
	}
	if len(profiles) == 0 {
		// refuse-by-default: guards boundStoreAuthorizer -- nil keeps the allow-all of a box with no authorization for a session that named no profile
		return nil
	}
	return builtinStore
}

// unknownProfileWindow bounds how often one unknown profile name is logged and
// raised. A session that names it is judged on every command it runs, so an
// unbounded report would repeat the same line for each one.
const unknownProfileWindow = time.Minute

// authzEventSource is the report-bus source of the events this package raises.
const authzEventSource = "authz"

// loginProfilesHeld answers the login-resolved names this store holds, in the
// order the login gave them. ReservedRecoveryProfile is left out: each caller
// judges it before, or refuses it for explicit grants.
//
// A commit refuses a configured reference to a name no store holds (the
// authz-profile reference source), but a RADIUS server names profiles at
// login, so its reply can name one that nothing defines. Such a name grants
// nothing, and it is reported, because otherwise the operator sees only a
// denial with no cause.
//
// The caller MUST hold s.mu for reading.
func (s *Store) loginProfilesHeld(username string, loginNames []string) []string {
	held := make([]string, 0, len(loginNames))
	for _, name := range loginNames {
		if name == aaa.ReservedRecoveryProfile {
			continue
		}
		if s.profiles[name] != nil {
			held = append(held, name)
			continue
		}
		reportUnknownProfile(username, name)
	}
	return held
}

// reportUnknownProfile raises the unknown profile on the report bus and logs
// it, at most once per name per unknownProfileWindow. The raise is the ledger
// of that bound, so the log line follows only a raise that happened.
func reportUnknownProfile(username, profile string) {
	var message textbuf.Buffer
	message.Str("login of user ").Str(username).Str(" named authorization profile ").Str(profile).
		Str(", which is not configured, so it grants nothing: the user is refused every command no other profile allows")
	var fix textbuf.Buffer
	fix.Str("set system authorization profile ").Str(profile).Str(" run default-action allow")
	raised := report.RaiseErrorFixOnce(authzEventSource, codeDoctorAuthzProfileUnknown, profile,
		report.FitMessage(message.String()), fix.String(), unknownProfileWindow)
	if !raised {
		return
	}
	authzLogger.Warn("login named an authorization profile that is not configured, so it grants nothing. "+
		"Define the profile, or have the authentication server send a configured profile name (admin and read-only are built in)",
		"code", codeDoctorAuthzProfileUnknown,
		"username", username,
		"profile", profile,
		"fix", fix.String())
}
