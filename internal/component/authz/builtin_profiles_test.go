// Design: docs/architecture/core-design.md -- authorization component
// Related: authz.go -- builtinProfiles and Store.InstallBuiltinProfiles under test
// Related: profile_reference.go -- profileReference under test

package authz

import (
	"slices"
	"testing"
)

// shippedProfile answers the profile a store the configuration builds holds
// under name when the operator defines none: the one Store.InstallBuiltinProfiles
// installs, which is the path every configured store takes.
func shippedProfile(t *testing.T, name string) *Profile {
	t.Helper()
	s := NewStore()
	s.InstallBuiltinProfiles()
	p := s.profiles[name]
	if p == nil {
		t.Fatalf("a store holding the built-in profiles has no %q profile", name)
	}
	return p
}

// VALIDATES: a store holding only the built-in profiles resolves both names for
// a login-resolved session: read-only allows a show and refuses a mutating
// command, admin allows both.
// PREVENTS: a user, TACACS+ level or RADIUS default naming a built-in profile
// that the store never holds, which denies every command it promises.
func TestInstallBuiltinProfilesResolvesBothNames(t *testing.T) {
	s := NewStore()
	s.InstallBuiltinProfiles()
	tests := []struct {
		name     string
		profile  string
		command  string
		readOnly bool
		want     Action
	}{
		{"read-only show", "read-only", "show version", true, Allow},
		{"read-only mutation", "read-only", "clear interface counters all", false, Deny},
		{"read-only config change", "read-only", "config set", false, Deny},
		{"admin show", "admin", "show version", true, Allow},
		{"admin mutation", "admin", "clear interface counters all", false, Allow},
		{"admin config change", "admin", "config set", false, Allow},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := s.AuthorizeWithProfiles("operator", []string{tt.profile}, tt.command, tt.readOnly)
			if got != tt.want {
				t.Errorf("AuthorizeWithProfiles(%q, %q, readOnly=%v) = %v, want %v",
					tt.profile, tt.command, tt.readOnly, got, tt.want)
			}
		})
	}
}

// VALIDATES: an operator profile named like a built-in replaces it, whichever
// of AddProfile and InstallBuiltinProfiles runs first.
// PREVENTS: the built-in read-only profile overriding an operator's own
// definition of read-only, which would refuse what the operator allowed.
func TestOperatorProfileReplacesBuiltin(t *testing.T) {
	operator := Profile{
		Name: "read-only",
		Run:  Section{Default: Deny, Entries: []Entry{{Number: 10, Action: Allow, Match: "show bgp"}}},
		Edit: Section{Default: Allow},
	}
	for _, order := range []string{"operator first", "built-ins first"} {
		t.Run(order, func(t *testing.T) {
			s := NewStore()
			if order == "operator first" {
				s.AddProfile(operator)
				s.InstallBuiltinProfiles()
			} else {
				s.InstallBuiltinProfiles()
				s.AddProfile(operator)
			}
			s.AssignProfiles("noc", []string{"read-only"})
			if got := s.Authorize("noc", "clear interface counters all", false); got != Allow {
				t.Errorf("operator read-only edit default allow: got %v, want Allow", got)
			}
			if got := s.Authorize("noc", "show version", true); got != Deny {
				t.Errorf("operator read-only run default deny: got %v, want Deny", got)
			}
			if !s.hasProfile("admin") {
				t.Error("the built-in admin profile must stay beside an operator read-only")
			}
		})
	}
}

// VALIDATES: the authz-profile reference source offers the built-in names and
// every configured profile, each once.
// PREVENTS: commit refusing a reference to a built-in profile the configuration
// does not define, or offering a name twice when the operator redefines one.
func TestProfileReferenceOffersBuiltinAndConfiguredNames(t *testing.T) {
	tests := []struct {
		name string
		root map[string]any
		want []string
	}{
		{"no system section", map[string]any{}, []string{"admin", "read-only"}},
		{"no profile list", map[string]any{"system": map[string]any{"authorization": map[string]any{}}},
			[]string{"admin", "read-only"}},
		{"configured noc and read-only", map[string]any{"system": map[string]any{"authorization": map[string]any{
			"profile": map[string]any{"noc": map[string]any{}, "read-only": map[string]any{}},
		}}}, []string{"admin", "noc", "read-only"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := profileReference(tt.root, nil).Names
			if !slices.Equal(got, tt.want) {
				t.Errorf("profileReference names = %v, want %v", got, tt.want)
			}
		})
	}
}
