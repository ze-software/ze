// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by internal/component/authz.
// Related: login_profiles.go -- reportUnknownProfile, the only emitter of this code

package authz

import "github.com/ze-software/ze/internal/core/diagnostic"

// codeDoctorAuthzProfileUnknown names the event raised when a login names an
// authorization profile that no store holds. This package is its only
// emitter, so the code and its explanation are declared here and registered
// from init(), never in the core's built-in table.
const codeDoctorAuthzProfileUnknown = "doctor-authz-profile-unknown"

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:  codeDoctorAuthzProfileUnknown,
		Title: "Login named an authorization profile that is not configured",
		Description: "An authentication server named, at login, an authorization profile that is neither " +
			"defined under system authorization nor built in (admin, read-only). A RADIUS server names " +
			"profiles in its Access-Accept (Filter-Id), after commit, so nothing validates the name. " +
			"The name grants nothing: the user is refused every command that no other of their profiles " +
			"allows, and a user with no known profile is refused every command. The event names the profile " +
			"and the user. Define the profile with `set system authorization profile <name> run default-action allow` " +
			"(and its edit section if the user may change configuration), or configure the server to send " +
			"a profile name Ze holds.",
		Examples: []string{"ze show errors", "ze show diagnostic doctor-authz-profile-unknown"},
	}); err != nil {
		panic("BUG: authz: doctor code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorAuthzProfileUnknown}); err != nil {
		panic("BUG: authz: unknown profile event code registration refused: " + err.Error())
	}
}
