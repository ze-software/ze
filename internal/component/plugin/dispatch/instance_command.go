// Design: docs/architecture/api/commands.md -- the instance form of a command
// Related: command.go -- the dispatcher, which reads the instance off the line once
// Related: dispatch.go -- the typed route of a plugin's command, which hands a command name and its words
//
// instance_command.go holds what the routes of this server share about a
// command typed for one network instance: the name a typed route hands over,
// the second look an authorizer takes, and the refusals. No route here names a
// command or the plugin that owns it.

package dispatch

import (
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// instanceNamesListed bounds the instance names a refusal lists.
const instanceNamesListed = 16

// ShowInstancesFix is the command that lists the network instances.
const ShowInstancesFix = "show network instance"

// errInstanceNeedsContext refuses a line of the instance form dispatched with
// no context, which carries the instance to every handler.
var errInstanceNeedsContext = errors.New("a command for one network instance needs a command context to carry it")

// splitInstanceName is command.SplitInstance over a command name.
func SplitInstanceName(name string) (bare, instance string) {
	words, instance := command.SplitInstance(strings.Fields(name))
	if instance == "" {
		return name, ""
	}
	return textbuf.Join(words, " "), instance
}

// splitInstanceLine is command.BareLine, for a caller whose own variable hides
// the package name.
func SplitInstanceLine(line string) (bare, instance string) {
	return command.BareLine(line)
}

// instanceCommandName is the command name bare in the instance form, and bare
// itself for no instance.
func InstanceCommandName(bare, instance string) string {
	if instance == "" {
		return bare
	}
	return textbuf.Join(command.WithInstance(strings.Fields(bare), instance), " ")
}

// deniesInstance is the second look at a line whose bare command authorizer
// allowed: tokens are the typed tokens of the full line. A line that names no
// instance has had its only look. The words of the form are judged as Ze spells
// them, so one regex entry covers whatever letters were typed.
func deniesInstance(authorizer plugin.Authorizer, username string, tokens []string, readOnly bool) bool {
	bare, instance := command.SplitInstance(tokens)
	if instance == "" {
		return false
	}
	return aaa.DeniesFullLine(authorizer, username, bare, command.WithInstance(bare, instance), readOnly)
}

// mayListInstances reports whether the caller of ctx can run the command that
// lists the network instances. The names can be those of customers, so it
// answers false whenever no authorizer can say yes for that caller.
func (d *Dispatcher) mayListInstances(ctx *CommandContext) bool {
	if d == nil {
		return false
	}
	if ctx == nil {
		return false
	}
	if d.authorizer == nil && ctx.Authorizer == nil {
		return false
	}
	return d.isAuthorized(ctx, ShowInstancesFix, strings.Fields(ShowInstancesFix), true)
}

// instanceRefusal refuses a command typed for a network instance when the
// command at path does not declare that it answers in one, and when no instance
// has that name. bareLine is the line without the instance. It answers nil for a
// bare command. The caller MUST ask after authorization, so a refused operator
// learns nothing here. d and ctx say who asks (instanceTableOf).
func (d *Dispatcher) InstanceRefusal(ctx *CommandContext, instance, path, bareLine string) *opererr.Error {
	if instance == "" {
		return nil
	}
	if !command.AnswersInInstance(path) {
		return instanceUnsupported(instance, path, bareLine)
	}
	_, refusal := d.InstanceTableOf(ctx, instance, bareLine)
	return refusal
}

// instanceTableOf answers the route table of the instance named instance, and
// 0 for a bare command. It refuses a name no instance of the running
// configuration has. The refusal lists the names only to a caller that can list
// them (mayListInstances), and tells any other caller nothing but that the name
// is unknown, with bareLine as the fix. A nil d or ctx is a caller nobody can
// judge.
func (d *Dispatcher) InstanceTableOf(ctx *CommandContext, instance, bareLine string) (uint32, *opererr.Error) {
	if instance == "" {
		return 0, nil
	}
	known := command.NetworkInstances()
	names := make([]string, 0, len(known))
	for i := range known {
		if known[i].Name == instance {
			return known[i].TableID, nil
		}
		names = append(names, known[i].Name)
	}
	var problem, why textbuf.Buffer
	problem.Str("no network instance is named ").Quoted(instance)
	if len(names) == 0 {
		return 0, opererr.New(problem.String(), "this build of Ze has no network instances", redact.Command(bareLine))
	}
	if !d.mayListInstances(ctx) {
		return 0, opererr.New(problem.String(), "the running configuration has no instance of that name", redact.Command(bareLine))
	}
	listed := names[:min(len(names), instanceNamesListed)]
	why.Str("the network instances of the running configuration are ").Str(textbuf.Join(listed, ", "))
	if len(names) > len(listed) {
		why.Str(" and ").Int(int64(len(names) - len(listed))).Str(" more")
	}
	return 0, opererr.New(problem.String(), why.String(), ShowInstancesFix)
}

// instanceUnsupported is the refusal of a command that does not answer in a
// network instance.
func instanceUnsupported(instance, path, bareLine string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Quoted(path).Str(" does not answer in network instance ").Quoted(instance)
	return opererr.New(problem.String(),
		"the command does not tell one network instance from another, so its answer would not be the one you asked for",
		redact.Command(bareLine))
}
