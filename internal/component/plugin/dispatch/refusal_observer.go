// Design: docs/architecture/api/commands.md -- the observer a command declares for its refusals
// Related: refusal_reporter.go -- the worker that calls the observers
// Related: command.go -- Dispatch, which reports the line it did not hand on
// Related: interactive.go -- openWithDispatcher, which reports the line that opened no session

package dispatch

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/redact"
)

// RefusalKind says why a command was refused before anything ran it. The set is
// closed.
type RefusalKind uint8

const (
	// RefusalUnspecified is the zero value: the place that reports the refusal
	// stated no kind.
	RefusalUnspecified RefusalKind = iota
	// RefusalAuthorization is a policy, a scope, a bus permission or a surface
	// that serves reads only.
	RefusalAuthorization
	// RefusalLine is a missing, wrong or left-over word, a flag, or a pipe.
	RefusalLine
	// RefusalEndpoint is a place that cannot run this kind of command, such as
	// one that answers once and got a monitor.
	RefusalEndpoint
	// RefusalUnavailable is a line with no fault that Ze cannot run now, such as
	// one whose command has handlers that hang.
	RefusalUnavailable
)

// String answers the kind in the word a record shows.
func (k RefusalKind) String() string {
	switch k {
	case RefusalAuthorization:
		return "authorization"
	case RefusalLine:
		return "line"
	case RefusalEndpoint:
		return "endpoint"
	case RefusalUnavailable:
		return "unavailable"
	case RefusalUnspecified:
		return "unspecified"
	}
	return "unspecified"
}

// RefusedCommand is what an observer gets. It has no field for the typed line or
// for a word of the argument, so neither can reach a record. It belongs to the
// observer, which may keep it.
type RefusedCommand struct {
	// Path is the command as it is registered.
	Path string
	// Values holds the values typed in the path, by the name of their leaf. A
	// value its leaf does not accept is left out. A value that follows a
	// credential word, and one shaped like a password hash or a private key,
	// reads as redact.Placeholder.
	Values map[string]string
	// Username, Surface and RemoteAddr are the caller as its transport
	// authenticated it. Surface is empty for a caller that states none, such as
	// a plugin.
	Username   string
	Surface    string
	RemoteAddr string
	// OpID is the operation identifier of the request, empty when a surface
	// refused the line before the request had one.
	OpID string
	Kind RefusalKind
	// RefusedAt is when Ze refused the line, in UTC. The report can arrive later,
	// so a record takes its time from here.
	RefusedAt time.Time
}

// RefusalObserver is told of each refusal of the command that declares it, once,
// when nothing ran the command: not its handler, its streaming handler, a
// protocol provider or an interactive session. It learns nothing of a command
// that was started, however that ended.
//
// It runs on a goroutine of the dispatcher, after the refusal was decided, so it
// can neither change nor delay the answer. It MUST return at once: one that
// blocks holds back the reports of every other command. Past refusalQueueMax
// waiting reports, or refusalAccountMax of one account, the later ones are lost,
// which the log and an event say. A panic in it loses that one report, and a
// stop of Ze loses those that wait. Calls come one at a time, in the order in
// which the reports were queued.
type RefusalObserver func(RefusedCommand)

// lineHandoff is what the functions that run a line tell the one that reports its
// refusal.
type lineHandoff struct {
	// started is true once the line was handed to what runs its command.
	started bool
	// kind is the kind of the refusal where it is not a fault of the line.
	kind RefusalKind
}

// refusal answers the kind of the refusal that err ended the line with. One that
// states no kind is a fault of the line, so a refusal added later is reported
// with no call of its own.
func (h *lineHandoff) refusal(err error) RefusalKind {
	if errors.Is(err, ErrUnauthorized) {
		return RefusalAuthorization
	}
	if h.kind != RefusalUnspecified {
		return h.kind
	}
	return RefusalLine
}

// lineReading is what a dispatch keeps of its reading for the report of a
// refusal, so that the report names the command the dispatch matched and looks
// nothing up again.
type lineReading struct {
	// peer is the peer the caller gave beside the line. The dispatch writes the
	// one it reads from the line over it.
	peer string
	// done is true once the line was resolved. A line the scanner refused never is.
	done     bool
	match    lineMatch
	resolved command.CommandResolution
}

// ReportRefusedLine tells the command that line names that it was refused before
// anything ran it. Every place outside the dispatcher that refuses a line MUST
// call it, once, and only for a line it handed to nobody: Dispatch and the
// session manager report what they refuse themselves.
//
// line is the line as typed, or the words of the command where the caller could
// make no line. ctx is the caller that the transport authenticated. A line that
// names no command, a plugin's command, and a command that declares no observer
// are reported to nobody. A nil d reports nothing. Safe for concurrent use.
func (d *Dispatcher) ReportRefusedLine(ctx *CommandContext, line string, kind RefusalKind) {
	if d == nil {
		return
	}
	var read lineReading
	if ctx != nil {
		read.peer = ctx.Peer
	}
	d.reportRefusal(ctx, line, kind, &read)
}

// WaitRefusals waits until every queued refusal observer report has finished
// running, or until ctx is canceled. A nil d returns nil immediately.
func (d *Dispatcher) WaitRefusals(ctx context.Context) error {
	if d == nil {
		return nil
	}
	return d.refusals.wait(ctx)
}

// reportRefusal hands the refusal of input to the observer of the command it
// names. It reads the command part alone: a fault of the pipe chain does not hide
// which command was refused. A command part the scanner refuses, such as one with
// an open quote, names no command.
//
// read holds the match of the dispatch that refused the line. One that matched no
// builtin is reported to nobody: an unmatched line is not looked up a second
// time (unmatchedLineRefusal).
func (d *Dispatcher) reportRefusal(ctx *CommandContext, input string, kind RefusalKind, read *lineReading) {
	if read.done && !read.match.observesRefusals() {
		return
	}
	commandPart := input
	if _, pipeAt, _, scanErr := command.ScanInvocation(input); pipeAt != noPipe {
		commandPart = input[:pipeAt]
	} else if scanErr != nil {
		return
	}

	caller := &CommandContext{Peer: read.peer}
	var match lineMatch
	line, err := command.ReadDispatchLineWith(commandPart, func(words []string) (command.CommandResolution, error) {
		if read.done {
			match = read.match
			return read.resolved, nil
		}
		resolved, resolveErr := d.resolveLine(words, &match)
		if resolveErr != nil {
			return resolved, resolveErr
		}
		guardAwaitedSelector(caller, &resolved, &match)
		return resolved, nil
	})
	if !match.observesRefusals() {
		return
	}
	if err == nil {
		//nolint:errcheck // the line is refused already, and a value with no place is left out of the report
		_ = placeValues(caller, &line, &match)
	}

	refused := RefusedCommand{Path: match.cmd.Name, Values: refusedPathValues(&match), Kind: kind, RefusedAt: time.Now().UTC()}
	if ctx != nil {
		refused.Username = ctx.Username
		refused.Surface = ctx.Surface
		refused.RemoteAddr = ctx.RemoteAddr
		refused.OpID = ctx.OpID()
	}
	d.refusals.add(refusalReport{observe: match.cmd.ObserveRefusal, refused: refused})
}

// observesRefusals reports whether m is a builtin that declares an observer. A
// plugin's command and a subsystem's declare none.
func (m *lineMatch) observesRefusals() bool {
	return m.builtin && m.cmd.ObserveRefusal != nil
}

// refusedPathValues answers the values match holds from the words that name its
// command, fit for a record (RefusedCommand.Values).
func refusedPathValues(match *lineMatch) map[string]string {
	values := make(map[string]string, len(match.selectors))
	keyTokens := strings.Fields(match.cmd.Name)
	for i := range match.cmd.ArgDefs {
		leaf := &match.cmd.ArgDefs[i]
		value, bound := match.selectors[leaf.Name()]
		if !bound {
			continue
		}
		if command.ValidateArgString(value, leaf) != nil {
			continue
		}
		values[leaf.Name()] = recordedPathValue(match.cmd, keyTokens, leaf, value)
	}
	return values
}

// recordedPathValue answers value, typed for leaf in the path of cmd, with a
// secret masked as the recorded command line masks it (redact.Command).
// keyTokens is the words of the path.
func recordedPathValue(cmd *Command, keyTokens []string, leaf *command.ArgDef, value string) string {
	if redact.IsCredentialKeyword(leaf.Name()) {
		return redact.Placeholder
	}
	if key := pathValueKey(keyTokens, cmd.ArgDefs, leaf); key >= 0 {
		if redact.IsCredentialKeyword(keyTokens[key]) {
			return redact.Placeholder
		}
	}
	return redact.Command(value)
}
