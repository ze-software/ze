// Design: docs/architecture/fleet-config.md -- what a device lets its hub run
// Design: docs/architecture/aaa-tacacs.md -- the authorizer interfaces a command is asked through
// Related: relay_command.go -- AdmitRelayCommand, which builds one relayAuthorizer for each command

package managed

import (
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	managedhub "github.com/ze-software/ze/internal/component/managed/hub"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// relayIdentity is the name every command of the hub runs under on this device.
// It is in the reserved namespace, so no login can hold it, and no policy grants
// it anything by name: only the granted profile, bound beside it, decides.
const relayIdentity = aaa.ReservedInternalPrefix + managedhub.RelaySurface

// RelayClass is the limit the hub states for one command, from the word its
// operator typed. The zero value is no class, and nothing runs under it.
type RelayClass uint8

const (
	RelayClassUnspecified RelayClass = iota
	// RelayClassRead admits commands that only read (`run` on the hub).
	RelayClassRead
	// RelayClassOperate admits every command the granted profile allows
	// (`operate` on the hub).
	RelayClassOperate
)

// relayPolicy is every question a command can be asked through. A local
// authorizer bound to a profile answers them all, and one that does not is never
// used for a command of the hub (bindRelayProfile).
type relayPolicy interface {
	aaa.Authorizer
	aaa.CommandArgsAuthorizer
	aaa.ExplicitAuthorizer
	aaa.FullLineDenier
	aaa.LocalScopeAuthorizer
	aaa.DetailAuthorizer
}

// The class limit answers the same questions. It has no BindProfiles and no
// BindLocalFallback on purpose: either would answer an authorizer without the
// limit. aaa.BindProfiles therefore returns the limit itself.
var _ relayPolicy = (*relayAuthorizer)(nil)

// bindRelayProfile binds profile on the device's local authorizer. It answers
// false when local cannot bind a profile, or when what it binds cannot answer
// every question of relayPolicy.
func bindRelayProfile(local aaa.Authorizer, profile string) (policy relayPolicy, bound bool) {
	binder, binds := local.(interface {
		BindProfiles(profiles []string) aaa.Authorizer
	})
	if !binds {
		return nil, false
	}
	policy, bound = binder.BindProfiles([]string{profile}).(relayPolicy)
	return policy, bound
}

// relayJudgment is what the class limit says of one command.
type relayJudgment uint32

const (
	relayJudgmentNone       relayJudgment = iota // nothing was judged yet
	relayJudgmentProfile                         // the limit lets the command through, so the profile decides
	relayJudgmentClass                           // the command can change the device and the class is not operate
	relayJudgmentSession                         // the command holds a session with its caller
	relayJudgmentWorkspace                       // the command works in the private workspace of one user
	relayJudgmentRelay                           // the command would send a command to another device
	relayJudgmentUnreadable                      // the words of the command cannot be read
)

// relayAuthorizer is the class limit over the granted profile, for one command
// of the hub. Each question passes the limit first and the profile second, so it
// can only take away from what the profile allows. The dispatcher asks it for
// the command of the line, and again for each command a handler dispatches with
// the same caller, so a command inside another is limited too.
//
// The profile is always asked under relayIdentity. The username a caller of
// these methods gives is not used, so no name can gain a right here.
//
// Safe for concurrent use.
type relayAuthorizer struct {
	profile relayPolicy
	class   RelayClass
	// kindOf answers relayJudgmentProfile for a command a hub may send at all,
	// and the judgment that refuses it for any other (relayCommandKind).
	kindOf func(words []string) relayJudgment
	// last is the relayJudgment of the latest question. It only picks the text
	// of a refusal (RelayCommand.Refusal) and never decides one.
	last atomic.Uint32
	// named is the registered name of the first builtin a question resolved to, or
	// nil before that. It names the command in a report and decides nothing.
	named atomic.Pointer[string]
}

// noteName keeps the first name it is given.
func (a *relayAuthorizer) noteName(name string) {
	a.named.CompareAndSwap(nil, &name)
}

// judge says whether the limit lets the command of words through. words are the
// command's words, then its pipe chain. isReadOnly is the dispatcher's own
// answer for the command it resolved, never something the hub says.
func (a *relayAuthorizer) judge(words []string, isReadOnly bool) relayJudgment {
	words, _ = command.SplitInstance(words)
	if len(words) == 0 {
		return relayJudgmentUnreadable
	}
	if kind := a.kindOf(words); kind != relayJudgmentProfile {
		return kind
	}
	switch a.class {
	case RelayClassOperate:
		return relayJudgmentProfile
	case RelayClassRead:
		if isReadOnly {
			return relayJudgmentProfile
		}
		return relayJudgmentClass
	case RelayClassUnspecified:
		return relayJudgmentClass
	}
	return relayJudgmentClass
}

// admits judges a command and keeps the judgment for the text of a refusal.
func (a *relayAuthorizer) admits(words []string, isReadOnly bool) bool {
	judged := a.judge(words, isReadOnly)
	a.last.Store(uint32(judged))
	return judged == relayJudgmentProfile
}

// admitsLine is admits for a command given as one string.
func (a *relayAuthorizer) admitsLine(line string, isReadOnly bool) bool {
	words, err := command.TypedLineTokens(line)
	// refuse-by-default: guards relayAuthorizer.Authorize -- a line that cannot be read cannot be judged, so it is refused
	if err != nil {
		a.last.Store(uint32(relayJudgmentUnreadable))
		return false
	}
	return a.admits(words, isReadOnly)
}

// Authorize implements aaa.Authorizer.
func (a *relayAuthorizer) Authorize(_, remoteAddr, line string, isReadOnly bool) bool {
	if !a.admitsLine(line, isReadOnly) {
		return false
	}
	return a.profile.Authorize(relayIdentity, remoteAddr, line, isReadOnly)
}

// AuthorizeDetail implements aaa.DetailAuthorizer. It names no profile for a
// command the limit refuses, because no profile refused it.
func (a *relayAuthorizer) AuthorizeDetail(_, remoteAddr, line string, isReadOnly bool) (allowed bool, denyingProfile string) {
	if !a.admitsLine(line, isReadOnly) {
		return false, ""
	}
	return a.profile.AuthorizeDetail(relayIdentity, remoteAddr, line, isReadOnly)
}

// AuthorizeCommandArgs implements aaa.CommandArgsAuthorizer.
func (a *relayAuthorizer) AuthorizeCommandArgs(_, remoteAddr, name string, args []string, peer string, isReadOnly bool) bool {
	if !a.admits(aaa.CanonicalCommandTokens(name, args, ""), isReadOnly) {
		return false
	}
	return a.profile.AuthorizeCommandArgs(relayIdentity, remoteAddr, name, args, peer, isReadOnly)
}

// AuthorizeExplicit implements aaa.ExplicitAuthorizer.
func (a *relayAuthorizer) AuthorizeExplicit(_, remoteAddr, canonicalPath string, tokens []string, isReadOnly bool) bool {
	if !a.admits(tokens, isReadOnly) {
		return false
	}
	return a.profile.AuthorizeExplicit(relayIdentity, remoteAddr, canonicalPath, tokens, isReadOnly)
}

// AuthorizeLocalScope implements aaa.LocalScopeAuthorizer.
func (a *relayAuthorizer) AuthorizeLocalScope(_, name string, args []string, isReadOnly bool) bool {
	if !a.admits(aaa.CanonicalCommandTokens(name, args, ""), isReadOnly) {
		return false
	}
	return a.profile.AuthorizeLocalScope(relayIdentity, name, args, isReadOnly)
}

// DeniesFullLine implements aaa.FullLineDenier. This second look can only
// refuse, and the limit judged the bare command at the first one.
func (a *relayAuthorizer) DeniesFullLine(_ string, bare, full []string, isReadOnly bool) bool {
	return a.profile.DeniesFullLine(relayIdentity, bare, full, isReadOnly)
}

// relayCommandPaths are the words each command starts with that sends a command
// from a hub to its devices. A device that is itself a hub has them too.
var relayCommandPaths = [][]string{
	{"request", "fleet", "command"},
	{"monitor", "fleet", "command"},
}

// workspaceNoun and workspaceObject are the words that name a private
// configuration workspace.
const (
	workspaceNoun   = "config"
	workspaceObject = "artifact"
)

// workspacePaths are the words each command starts with that works in the private
// configuration workspace of one user: its files, its keys and its editing
// sessions. Every command of a hub has the same name here, so all operators of
// the hub would share one workspace.
var workspacePaths = [][]string{
	{"request", workspaceNoun, workspaceObject},
	{"show", workspaceNoun, workspaceObject},
	{"delete", workspaceNoun, workspaceObject},
}

// relayCommandKind answers what kind of command words name on d (see
// relayAuthorizer.kindOf). It judges the words as typed, and then the name of the
// builtin they resolve to, because a value typed inside a command hides its name:
// `request fleet <device> command run` sends a command to a device too. note is
// told the name of each builtin the words resolve to.
func relayCommandKind(d *plugindispatch.Dispatcher, note func(name string)) func(words []string) relayJudgment {
	return func(words []string) relayJudgment {
		sessions := d.Sessions()
		if typed := relayKindOfName(sessions, words); typed != relayJudgmentProfile {
			return typed
		}
		resolved, _, _, found := d.MatchBuiltinTokens(words)
		if !found {
			return relayJudgmentProfile
		}
		note(resolved.Name)
		return relayKindOfName(sessions, strings.Fields(resolved.Name))
	}
}

// relayKindOfName judges the first words of a command. Letter case does not
// matter, as for the dispatcher.
func relayKindOfName(sessions *plugindispatch.SessionManager, words []string) relayJudgment {
	for _, path := range relayCommandPaths {
		if startsWithWords(words, path) {
			return relayJudgmentRelay
		}
	}
	for _, path := range workspacePaths {
		if startsWithWords(words, path) {
			return relayJudgmentWorkspace
		}
	}
	if sessions.IsInteractiveCommand(textbuf.Join(words, " ")) {
		return relayJudgmentSession
	}
	return relayJudgmentProfile
}

func startsWithWords(words, path []string) bool {
	if len(words) < len(path) {
		return false
	}
	for i, word := range path {
		if !strings.EqualFold(words[i], word) {
			return false
		}
	}
	return true
}
