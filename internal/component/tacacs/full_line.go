// Design: docs/architecture/aaa-tacacs.md -- the second look at the instance form of a command
// Related: authorizer.go -- tacacsAuthorizer, whose server judges the bare command

package tacacs

import "github.com/ze-software/ze/internal/component/aaa"

// DeniesFullLine implements aaa.FullLineDenier. It reads the local profiles
// alone: the server judged the bare command and is asked once for each command.
// A session that no local profile was mapped to has no entry to read.
func (a *tacacsAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	if a == nil {
		return true
	}
	if a.profilesBound {
		if !a.hasProfiles {
			return false
		}
	}
	if a.local == nil {
		return false
	}
	return aaa.DeniesFullLine(a.local, username, bare, full, isReadOnly)
}
