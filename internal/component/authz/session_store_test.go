// Design: docs/architecture/core-design.md -- authorization component
// Related: login_profiles.go -- SessionStore, builtinStore and reportUnknownProfile under test
// Related: register.go -- StoreAuthorizer.BindProfiles, the session binding under test

package authz

import (
	"testing"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/core/report"
)

// unknownProfileEvents answers the error events raised under the unknown
// profile code for profile.
func unknownProfileEvents(profile string) []report.Issue {
	var events []report.Issue
	retained := report.Errors(0)
	for i := range retained {
		if retained[i].Code != codeDoctorAuthzProfileUnknown {
			continue
		}
		if retained[i].Subject != profile {
			continue
		}
		events = append(events, retained[i])
	}
	return events
}

// VALIDATES: a session bound to login profiles on a box with no authorization
// configured (nil Store) is judged by the built-in profiles: read-only allows a
// show and refuses `clear` and every edit, admin allows `clear`.
// PREVENTS: the RADIUS Filter-Id fail-open, where a nil Store answered every
// bound session with the nil-Store allow-all, so `Filter-Id = read-only` ran
// `clear interface counters all` and any configuration change.
func TestNilStoreBoundProfilesUseBuiltins(t *testing.T) {
	readOnly := (StoreAuthorizer{Store: nil}).BindProfiles([]string{"read-only"})
	if !readOnly.Authorize("radius-user", "", "show version", true) {
		t.Fatal("read-only on a policy-free box must allow show version")
	}
	if readOnly.Authorize("radius-user", "", "clear interface counters all", true) {
		t.Fatal("read-only on a policy-free box must refuse clear interface counters all")
	}
	if readOnly.Authorize("radius-user", "", "set system host-name edge", false) {
		t.Fatal("read-only on a policy-free box must refuse an edit")
	}
	typed, ok := readOnly.(aaa.CommandArgsAuthorizer)
	if !ok {
		t.Fatal("a bound StoreAuthorizer must implement aaa.CommandArgsAuthorizer")
	}
	if typed.AuthorizeCommandArgs("radius-user", "", "clear", []string{"interface", "counters", "all"}, "", true) {
		t.Fatal("read-only on a policy-free box must refuse clear by its arguments too")
	}

	admin := (StoreAuthorizer{Store: nil}).BindProfiles([]string{"admin"})
	if !admin.Authorize("radius-user", "", "clear interface counters all", true) {
		t.Fatal("admin on a policy-free box must allow clear interface counters all")
	}
	if !admin.Authorize("radius-user", "", "set system host-name edge", false) {
		t.Fatal("admin on a policy-free box must allow an edit")
	}
}

// VALIDATES: an unknown login profile on a policy-free box grants nothing, is
// raised once under doctor-authz-profile-unknown naming the profile, and a
// session that named no profile keeps the nil-Store allow-all.
// PREVENTS: an unknown Filter-Id allowed everything, or refused with no cause
// the operator can see.
func TestNilStoreUnknownProfileDeniedAndReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	unknown := (StoreAuthorizer{Store: nil}).BindProfiles([]string{"nonsense"})
	if unknown.Authorize("radius-user", "", "show version", true) {
		t.Fatal("an unknown login profile on a policy-free box must grant nothing")
	}
	if unknown.Authorize("radius-user", "", "show version", true) {
		t.Fatal("an unknown login profile must stay refused on the next command")
	}
	events := unknownProfileEvents("nonsense")
	if len(events) != 1 {
		t.Fatalf("want one %s event for profile nonsense within the window, got %d", codeDoctorAuthzProfileUnknown, len(events))
	}
	if events[0].Fix != "set system authorization profile nonsense run default-action allow" {
		t.Fatalf("event fix %q does not name the command that defines the profile", events[0].Fix)
	}

	unbound := (StoreAuthorizer{Store: nil}).BindProfiles(nil)
	if !unbound.Authorize("local-user", "", "clear interface counters all", true) {
		t.Fatal("a session that named no profile on a policy-free box keeps the allow-all")
	}
}

// VALIDATES: on a configured store, a known login profile still decides while
// an unknown one beside it is dropped and reported.
// PREVENTS: an unknown name silently dropped from a session's profiles.
func TestConfiguredStoreUnknownLoginProfileReported(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	store := NewStore()
	store.InstallBuiltinProfiles()
	bound := (StoreAuthorizer{Store: store}).BindProfiles([]string{"missing-ops", "read-only"})
	if !bound.Authorize("radius-user", "", "show version", true) {
		t.Fatal("the known read-only profile must still allow show version")
	}
	if bound.Authorize("radius-user", "", "clear interface counters all", true) {
		t.Fatal("the known read-only profile must still refuse clear")
	}
	if len(unknownProfileEvents("missing-ops")) != 1 {
		t.Fatalf("want one %s event for profile missing-ops", codeDoctorAuthzProfileUnknown)
	}
	if len(unknownProfileEvents("read-only")) != 0 {
		t.Fatal("a profile the store holds must not be reported")
	}
}

// VALIDATES: SessionStore keeps a configured store, answers nil only for a nil
// store with no profile, and the built-in store otherwise.
// PREVENTS: the nil answer, which callers read as allow-all, reaching a session
// that named a profile.
func TestSessionStore(t *testing.T) {
	store := NewStore()
	if SessionStore(store, []string{"read-only"}) != store {
		t.Fatal("a configured store must judge its sessions")
	}
	if SessionStore(nil, nil) != nil {
		t.Fatal("a nil store with no profile must stay nil (allow-all)")
	}
	if SessionStore(nil, []string{"read-only"}) != builtinStore {
		t.Fatal("a nil store with named profiles must answer the built-in store")
	}
	if builtinStore.profiles["admin"] == nil {
		t.Fatal("the built-in store must hold admin")
	}
	if builtinStore.profiles["read-only"] == nil {
		t.Fatal("the built-in store must hold read-only")
	}
}
