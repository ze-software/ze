// Design: docs/architecture/aaa-tacacs.md -- the second look at the instance form of a command
// Related: authz.go -- Store.authorizeDetail, the first look, which judges the bare command
// Related: register.go -- the authorizers that hand the second look to a store

package authz

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
)

// DeniesFullLine reports whether an entry of the profiles assigned to username
// denies full, the line of a command typed for one network instance, and not
// bare, the command without the instance (aaa.FullLineDenier).
func (s *Store) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	return s.deniesFullLine(username, nil, false, bare, full, isReadOnly)
}

// DeniesFullLineWithProfiles is DeniesFullLine over the profile names one login
// resolved. It does not read the assignments of the store.
func (s *Store) DeniesFullLineWithProfiles(username string, profiles []string, bare, full []string, isReadOnly bool) bool {
	return s.deniesFullLine(username, profiles, true, bare, full, isReadOnly)
}

func (s *Store) deniesFullLine(username string, loginNames []string, hasLoginNames bool, bare, full []string, isReadOnly bool) bool {
	// The identities the first look answers without a profile have no entry to
	// read: a plugin is judged by its bus profile, which only allows.
	if username == aaa.ReservedInternalRPCIdentity {
		return false
	}
	if strings.HasPrefix(username, aaa.ReservedInternalPluginPrefix) {
		return false
	}
	if username == aaa.ReservedSharedAPIUsername {
		return false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	profileNames := s.assignments[username]
	if hasLoginNames {
		if slices.Contains(loginNames, aaa.ReservedRecoveryProfile) {
			return false
		}
		profileNames = s.loginProfilesHeld(username, loginNames)
	}
	bareLine := aaa.CanonicalCommand("", bare, "")
	fullLine := aaa.CanonicalCommand("", full, "")
	for _, name := range profileNames {
		profile := s.profiles[name]
		if profile == nil {
			continue
		}
		section := &profile.Edit
		if isReadOnly {
			section = &profile.Run
		}
		action, decided := section.judgeFullLine(bareLine, fullLine)
		if !decided {
			continue
		}
		if action == Deny {
			authzLogger.Info("denied: a profile entry denies the command in this network instance",
				"username", username, "profile", name)
			return true
		}
		return false
	}
	return false
}

// judgeFullLine answers the action of the first entry of the section that
// decides the full line, and false when none does. A deny entry that matches
// the bare command too decides nothing here.
func (s *Section) judgeFullLine(bareLine, fullLine string) (action Action, decided bool) {
	for i := range s.Entries {
		entry := &s.Entries[i]
		if !entry.matches(fullLine) {
			continue
		}
		if entry.Action == Deny {
			if entry.matches(bareLine) {
				continue
			}
		}
		return entry.Action, true
	}
	return Deny, false
}

// DeniesFullLine implements aaa.FullLineDenier. With no store there is no local
// profile to read.
func (a StoreAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	if a.Store == nil {
		return false
	}
	return a.Store.DeniesFullLine(username, bare, full, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier over the profiles the login
// resolved.
func (a boundStoreAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	if a.store == nil {
		return false
	}
	return a.store.DeniesFullLineWithProfiles(username, a.profiles, bare, full, isReadOnly)
}
