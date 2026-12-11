// Design: docs/architecture/api/commands.md -- structured booleans preserve flag presence.
package command

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// FlagShaped reports whether a token is a flag rather than a value.
//
// It is the one definition of a flag's shape: the predicate
// (*Dispatcher).Dispatch refuses a daemon command by
// (internal/component/plugin/server/command.go), the shape the flag-register
// gate hunts (internal/component/command/grammar), and the words the tail
// judgment leaves out of a command's grammar (tailArguments). A gate that
// judged flag shape differently from the daemon would pass a command the
// daemon rejects.
//
// Deliberately NOT flag-shaped: "-" alone, a conventional stdin token; "--",
// the end-of-options marker; and "-5" and friends, so a value that merely looks
// negative is a value.
func FlagShaped(token string) bool {
	rest, dashed := strings.CutPrefix(token, "-")
	if !dashed {
		return false
	}
	if after, dashdash := strings.CutPrefix(rest, "-"); dashdash {
		rest = after
	}
	if rest == "" {
		return false
	}
	letter := rest[0]
	if letter >= 'a' && letter <= 'z' {
		return true
	}
	return letter >= 'A' && letter <= 'Z'
}

// declaredFlag answers the flag path declares under the name word carries
// (the part before `=` of `--name=value`), and false when path declares none
// by that name. The declaration is the one registry.RegisterCommandFlags
// holds, by exact path: a flag a client invocation reads from the words
// typed after a command (`show data cat --path <store> <key>`) is declared
// there beside the command's offline flags, and FlagSpec.TakesValue says
// whether it takes the word after it. A flag never reaches the daemon, which
// refuses every flag (flagRefusal, internal/component/plugin/server).
func declaredFlag(path, word string) (registry.FlagSpec, bool) {
	name, _, _ := strings.Cut(word, "=")
	return registry.CommandFlag(path, name)
}

// RefuseUndeclaredFlags refuses, by name, the first flag-shaped word of args
// that path does not declare (registry.RegisterCommandFlags), with the problem, why
// and fix every refusal carries; nil when every flag is declared. Asked before
// a local handler runs, it names a flag no handler would read rather than let
// the handler drop it in silence, so it may be asked only on a path whose
// handlers declare every flag they read. The daemon never needs it: it refuses
// every flag itself (flagRefusal).
func RefuseUndeclaredFlags(path string, args []string) *opererr.Error {
	word, found := firstUndeclaredFlag(path, args)
	if found {
		return undeclaredFlagRefusal(path, word)
	}
	return nil
}

// renderingFlagFormats maps each retired rendering flag to the pipe operation
// that renders the answer in its format. A rendering flag MUST NOT exist on
// any command (ai/rules/cli.md): rendering is the pipe layer's job, so the
// refusal of one names the pipe form.
var renderingFlagFormats = map[string]string{
	"--json":  pipeNameJSON,
	"--yaml":  pipeNameYAML,
	"--text":  pipeNameText,
	"--table": pipeNameTable,
}

// undeclaredFlagRefusal is the refusal of word, a flag path does not declare,
// named without the value written after `=`. A rendering flag is fixed with
// the pipe operation that renders its format (`show interface | json`); any
// other with the path's help.
func undeclaredFlagRefusal(path, word string) *opererr.Error {
	name, _, _ := strings.Cut(word, "=")
	var problem, why, fix textbuf.Buffer
	problem.Str("unexpected flag ").Quoted(name)
	if format, rendering := renderingFlagFormats[name]; rendering {
		why.Str(path).Str(" takes no rendering flag: the pipe renders every answer")
		fix.Str(path).Str(" | ").Str(format)
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	why.Str(path).Str(" declares no flag ").Str(name).Str(", so no handler would read it")
	fix.Str(`show command help "`).Str(path).Byte('"')
	return opererr.New(problem.String(), why.String(), fix.String())
}

// holdsUndeclaredFlag reports whether words holds a flag-shaped word path
// does not declare (firstUndeclaredFlag).
func holdsUndeclaredFlag(path string, words []string) bool {
	_, found := firstUndeclaredFlag(path, words)
	return found
}

// firstUndeclaredFlag answers the first flag-shaped word of words that path
// does not declare, as typed (`--name=value` included), and false when every
// flag of words is declared or words holds none.
func firstUndeclaredFlag(path string, words []string) (string, bool) {
	for _, word := range words {
		if !FlagShaped(word) {
			continue
		}
		if _, declared := declaredFlag(path, word); declared {
			continue
		}
		return word, true
	}
	return "", false
}

// NormalizeInvocationFlags translates structured boolean flag values into
// WriteInvocation's presence convention. It never changes nonflag data and
// never mutates the caller's map. HTML controls already carry presence and do
// not need this adapter. An invalid boolean is refused rather than enabled.
func NormalizeInvocationFlags(defs []InvocationArg, values map[string]string) (map[string]string, error) {
	result := values
	copied := false
	for _, def := range defs {
		value, present := values[def.Name]
		if !def.Flag || !present {
			continue
		}
		enabled := false
		if value != "" {
			var err error
			enabled, err = strconv.ParseBool(value)
			if err != nil {
				return nil, fmt.Errorf("parameter %q must be a boolean: %w", def.Name, err)
			}
		}
		if !copied {
			result = maps.Clone(values)
			copied = true
		}
		if enabled {
			result[def.Name] = booleanTrue
		} else {
			delete(result, def.Name)
		}
	}
	return result, nil
}

// InvocationFlagError gives a structured-parameter refusal its registered
// command context. The caller MUST refuse before dispatch when normalization
// fails; this helper never retries or changes the supplied flag.
func InvocationFlagError(path string, cause error) *opererr.Error {
	var fix textbuf.Buffer
	fix.Str("ze help command ")
	WriteInvocationValue(&fix, path)
	return opererr.Wrap(cause, "Cannot run "+path,
		"No command ran. Supply structured flags as true or false and use the command's declared arguments.", fix.String())
}
