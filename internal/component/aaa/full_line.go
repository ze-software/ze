// Design: docs/architecture/aaa-tacacs.md -- the second look at the instance form of a command
// Related: command_args.go -- the first look, which judges the bare command
// Related: login_profiles.go -- acceptedGenerationAuthorizer, the recovery grant that hands the look on

package aaa

// FullLineDenier is the second look at a command typed for one network
// instance. The bare command decides the right first, through Authorizer,
// CommandArgsAuthorizer or ExplicitAuthorizer. An authorizer that allowed it is
// then asked whether a local profile of the user denies the full line.
//
// bare and full are the typed tokens of the two lines, the pipe chain included.
// Implementations read the user's local profiles in order:
//
//   - a deny entry that matches bare too is skipped, because the first look
//     already judged it
//   - a deny entry that matches full alone answers true
//   - an allow entry that matches full ends the look and answers false
//   - a profile default is not read
//
// A user with no local profile has nothing to read, so the answer is false. The
// answer never grants a command. Implementations MUST NOT ask a remote server:
// it judged the bare command and is asked once for each command.
type FullLineDenier interface {
	DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool
}

// DeniesFullLine asks authorizer for the second look. An authorizer that cannot
// answer denies: it could hold an entry against the instance and no caller
// would know. A wrapper that holds no policy MUST answer for itself rather
// than hand a nil authorizer here.
func DeniesFullLine(authorizer Authorizer, username string, bare, full []string, isReadOnly bool) bool {
	denier, ok := authorizer.(FullLineDenier)
	// refuse-by-default: guards acceptedGenerationAuthorizer.DeniesFullLine -- an authorizer that cannot answer the second look denies the instance form.
	if !ok {
		return true
	}
	return denier.DeniesFullLine(username, bare, full, isReadOnly)
}

// DeniesFullLine implements FullLineDenier. A grant whose accepted generation
// no longer holds denies, as it does on the first look. A grant with no policy
// behind it has no entry to read.
func (a acceptedGenerationAuthorizer) DeniesFullLine(username string, bare, full []string, isReadOnly bool) bool {
	if !acceptedLocalUserHolds(username, a.generation) {
		return true
	}
	if a.next == nil {
		return false
	}
	return DeniesFullLine(a.next, username, bare, full, isReadOnly)
}
