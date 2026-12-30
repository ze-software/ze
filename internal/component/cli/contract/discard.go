// Design: docs/guide/config-editor.md -- the forms of discard, and the force that confirms one
// Related: commit.go -- the commit grammar, declared once in the same way
// Related: contract.go -- Editor.DiscardPending, which takes a DiscardRequest

package contract

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The keywords after `discard`. No root node of the configuration has one of
// these names, so none of them hides a path that is typed at the root. Below it,
// a node with one of these names is discarded by its path from the root.
const (
	discardAll     = "all"
	discardSession = "session"

	// DiscardForce stands before the words of the discard that it confirms.
	DiscardForce = "force"
	// DiscardSaved stands before discardAll, its only word.
	DiscardSaved = "saved"
)

// ErrNothingDiscarded says that a discard by path found no change of the session
// at or under the path. Editor.DiscardPending answers it, and a caller that shows
// it MUST name the path and the command that lists the changes.
var ErrNothingDiscarded = errors.New("no pending change at the path, so nothing was discarded")

// DiscardKeyword is one keyword after `discard`, with its help.
type DiscardKeyword struct {
	Word, Help string
}

// DiscardKeywords answers every keyword that can be the first word after
// `discard`, or after `discard force` with forced set.
func DiscardKeywords(forced bool) []DiscardKeyword {
	keywords := []DiscardKeyword{
		{discardAll, "Discard all pending changes"},
		{discardSession, "Discard another session's pending changes"},
		{DiscardSaved, "Remove a saved draft that cannot be read"},
		{DiscardForce, "Confirm a discard that Ze stopped"},
	}
	if forced {
		return keywords[:len(keywords)-1] // Force is typed once.
	}
	return keywords
}

// DiscardRequest is one parsed discard command. The zero value drops everything
// that the session has pending. At most one of Path, Session and Saved is set.
type DiscardRequest struct {
	Path    []string // What lies at or under it. Empty: everything of the session.
	Session string   // The id of another session, whose changes go.
	Saved   bool     // The whole saved draft of every user, when nobody can read it.
	Force   bool     // Confirms a discard that Ze stopped with a DiscardQuestion.
}

// discardKeywords parses the words after each keyword. A word that is not here
// starts a path.
var discardKeywords = map[string]func(request DiscardRequest, rest []string) (DiscardRequest, error){
	discardAll:     parseDiscardAll,
	DiscardSaved:   parseDiscardSaved,
	discardSession: parseDiscardSession,
}

// ParseDiscard parses the words after the `discard` verb. A caller that takes a
// bare `discard` for everything MUST answer it before it calls this, because it
// is refused here. Every refusal says what to type.
func ParseDiscard(args []string) (DiscardRequest, error) {
	if len(args) == 0 {
		return DiscardRequest{}, opererr.New("discard needs a target in an editing session",
			"discard all drops every pending change of this session, discard <path> drops the changes at or under one path, "+
				"and discard session <session-id> drops those of another session. "+
				"discard saved all is only for a saved draft that cannot be read. "+
				"The word force right after discard confirms a discard that Ze stopped",
			"discard all")
	}
	var request DiscardRequest
	if args[0] == DiscardForce {
		request.Force = true
		args = args[1:]
		if len(args) == 0 {
			return DiscardRequest{}, opererr.New("discard force needs what to discard",
				"force confirms a discard that Ze stopped, so it stands before the same words: discard force <path>, "+
					"discard force all, discard force session <session-id> or discard force saved all",
				"discard force all")
		}
	}
	if parse, known := discardKeywords[args[0]]; known {
		return parse(request, args[1:])
	}
	request.Path = slices.Clone(args)
	return request, nil
}

func parseDiscardAll(request DiscardRequest, rest []string) (DiscardRequest, error) {
	if len(rest) == 0 {
		return request, nil
	}
	var problem, fix textbuf.Buffer
	command := fix.Str("discard ").Join(request.Words(), " ").String()
	return DiscardRequest{}, opererr.New(problem.Str(command).Str(" takes no further word").String(),
		"it drops everything that your session has pending. To drop the changes at one path, type discard <path>",
		command)
}

func parseDiscardSaved(request DiscardRequest, rest []string) (DiscardRequest, error) {
	if !slices.Equal(rest, []string{discardAll}) {
		return DiscardRequest{}, opererr.New("discard saved takes only the word all",
			"it removes the whole saved draft of every user, when that draft cannot be read. "+
				"To drop your own changes, type discard all",
			"discard saved all")
	}
	request.Saved = true
	return request, nil
}

func parseDiscardSession(request DiscardRequest, rest []string) (DiscardRequest, error) {
	if len(rest) != 1 {
		return DiscardRequest{}, errDiscardSessionUsage
	}
	// An empty id would read as a discard of everything of this session.
	if rest[0] == "" {
		return DiscardRequest{}, errDiscardSessionUsage
	}
	request.Session = rest[0]
	return request, nil
}

// errDiscardSessionUsage refuses `discard session` without exactly one id, and
// names the command that lists the ids.
var errDiscardSessionUsage = opererr.New("usage: discard session <session-id>",
	"discard session drops the pending changes of one other editing session, named by its id exactly as show sessions lists it",
	"show sessions")

// Forced answers the request that confirms r.
func (r DiscardRequest) Forced() DiscardRequest {
	r.Force = true
	return r
}

// Words answers the words of r after `discard`, each unquoted.
func (r DiscardRequest) Words() []string {
	var words []string
	if r.Force {
		words = append(words, DiscardForce)
	}
	if r.Saved {
		return append(words, DiscardSaved, discardAll)
	}
	if r.Session != "" {
		return append(words, discardSession, r.Session)
	}
	if len(r.Path) == 0 {
		return append(words, discardAll)
	}
	return append(words, r.Path...)
}

// DiscardQuestion refuses a discard that would take pending changes from
// somebody else, until the operator confirms it with the forced request. Nothing
// was discarded. It is an error, so no caller can overlook it: find it with
// errors.AsType. The editor builds it, and MUST set every field but
// Cause. A question about the saved draft has no Entries either.
type DiscardQuestion struct {
	Request DiscardRequest
	// Problem and Why are the text of the refusal. They are masked.
	Problem, Why string
	// Entries names the entries that would go, with somebody's change in them.
	Entries []string
	Lost    []DiscardLoss
	// Command confirms the discard, as typed at the root of the editor. A surface
	// that needs another form passes its own to Refusal.
	Command string
	// Cause is why a change file could not be read, or nil.
	Cause error
}

// DiscardLoss is what one account would lose, or could.
type DiscardLoss struct {
	User string
	// Changes lists the changes in the lines of the review. They are already
	// masked, and the editor MUST NOT store a raw secret here.
	Changes string
	// InChangeFile and InDraft say where the changes are stored. Both can be set.
	InChangeFile, InDraft bool
	// Unreadable says that nobody can tell what is in the change file of User.
	Unreadable bool
}

// Refusal answers the question as an operator error that names command. An empty
// command stands for Command.
func (q *DiscardQuestion) Refusal(command string) *opererr.Error {
	if command == "" {
		command = q.Command
	}
	return opererr.New(q.Problem, q.Why, command)
}

func (q *DiscardQuestion) Error() string { return q.Refusal("").Error() }

// Unwrap answers the refusal, for a caller that shows its three parts, and the
// cause.
func (q *DiscardQuestion) Unwrap() []error {
	chain := []error{q.Refusal("")}
	if q.Cause != nil {
		chain = append(chain, q.Cause)
	}
	return chain
}
