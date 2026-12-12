// Design: docs/architecture/api/commands.md -- structured booleans preserve flag presence.
package command

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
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
// and fix every refusal carries; nil when every flag is declared. Every local
// route asks it of the words typed after the command before it judges them or
// runs a handler (judgeLocalArgs for the `ze <verb>` routes,
// ServeLocalWithOptions, ServeOfflineDataWithOptions), so a flag no handler
// reads is named rather than dropped in silence, and no handler refuses one
// itself. The daemon never needs it: it refuses every flag itself
// (flagRefusal). A help request and the words of a rest-of-line leaf are not
// judged (firstUndeclaredFlag).
func RefuseUndeclaredFlags(path string, args []string) *opererr.Error {
	word, found := firstUndeclaredFlag(path, args)
	if found {
		return undeclaredFlagRefusal(path, word)
	}
	return nil
}

// helpFlags are the help spellings every command answers (ai/rules/cli.md),
// the help half of the universal flags the grammar gate exempts by name
// (universalFlags, internal/component/command/grammar/flags.go). A route
// hands them to the handler, whose help page answers them, so they are never
// refused as undeclared.
var helpFlags = map[string]bool{
	"--help": true,
	"-h":     true,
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
// named without the value written after `=`. A flag path declares as a
// retired spelling of one word (`show version --extended`) is fixed with that
// spelling's replacement and why; a rendering flag with the pipe operation
// that renders its format (`show interface | json`); any other with the
// path's help.
func undeclaredFlagRefusal(path, word string) *opererr.Error {
	name, _, _ := strings.Cut(word, "=")
	var problem, why, fix textbuf.Buffer
	problem.Str("unexpected flag ").Quoted(name)
	if retired, declared := retiredFlag(path, name); declared {
		return opererr.New(problem.String(), retired.Why, redact.Command(retired.Fix))
	}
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

// retiredFlag answers the retired spelling path declares
// (RegisterRetiredSpellings) whose whole pattern is name, one literal word,
// and false when it declares none. The retired spelling registry is the one
// place a command states what replaced a spelling it no longer accepts, so a
// flag that a view replaced is declared there beside the word spellings, and
// its refusal names the replacement rather than the path's help. Only a
// literal pattern is read: a placeholder or any-word pattern of one word
// stands for a value, never for a flag.
func retiredFlag(path, name string) (RetiredOutcome, bool) {
	set, found := retiredSpellingRegistry.get(path)
	// refuse-by-default: guards undeclaredFlagRefusal -- a path that declares no retired spelling retires no flag, so the flag is refused with the generic fix.
	if !found {
		return RetiredOutcome{}, false
	}
	literal := strings.ToLower(name)
	for i := range set.entries {
		words := set.entries[i].form.Words
		if len(words) != 1 {
			continue
		}
		if words[0].Kind != rpc.PatternWordLiteral {
			continue
		}
		if words[0].Text != literal {
			continue
		}
		outcome := MatchRetiredSpelling(path, []string{name})
		return outcome, outcome.Matched
	}
	return RetiredOutcome{}, false
}

// firstUndeclaredFlag answers the first flag-shaped word of words that path
// does not declare, as typed (`--name=value` included), and false when every
// flag of words is declared or words holds none. A help flag (helpFlags) is
// never undeclared, and neither is a word a rest-of-line leaf of path takes
// (restOfLineAt): that word is the leaf's text, which `show command help
// path --x` hands the handler as typed.
func firstUndeclaredFlag(path string, words []string) (string, bool) {
	for _, word := range words[:restOfLineAt(path, words)] {
		if !FlagShaped(word) {
			continue
		}
		if helpFlags[word] {
			continue
		}
		if _, declared := declaredFlag(path, word); declared {
			continue
		}
		return word, true
	}
	return "", false
}

// restOfLineAt answers the index of the first word of words that the
// rest-of-line leaf (ze:rest-of-line) of path takes, its keyword or its first
// word, placed exactly as the binder places it (restStart), and len(words)
// when path declares no such leaf or words reach none.
//
// On a path that declares flags (registry.RegisterCommandFlags) the leaf is
// placed among the words that are no flag (tailArguments), because its handler
// reads its flags ahead of its text: `show bgp decode --json <hex>` places the
// message leaf at the hex, so the `--json` before it is judged and refused by
// name rather than read as the first word of the message. A path that
// declares no flag reads none, so every word from the leaf's first one on is
// its text, flag-shaped or not (`show command help path --x`).
//
// A path whose definitions cannot be read has no leaf to place, so every word
// is judged: the route's argument judgment refuses that model on its own
// (validateModelArgsAs), and judging a word too many only names a flag.
func restOfLineAt(path string, words []string) int {
	// refuse-by-default: guards firstUndeclaredFlag -- with no definition source no rest-of-line leaf can be placed, so every word is judged as a possible flag.
	if argDefSource == nil {
		return len(words)
	}
	defs, err := argDefSource(modelPath(path))
	// refuse-by-default: guards firstUndeclaredFlag -- an unreadable model places no rest-of-line leaf, so every word is judged; validateModelArgsAs refuses the model itself.
	if err != nil {
		return len(words)
	}
	defByName := make(map[string]*ArgDef, len(defs))
	var rest *ArgDef
	for i := range defs {
		defByName[defs[i].name] = &defs[i]
		if defs[i].rest {
			rest = &defs[i]
		}
	}
	if rest == nil {
		return len(words)
	}
	placed, flag := words, []bool(nil)
	if len(registry.CommandFlags(path)) > 0 {
		placed, flag = tailArguments(path, words)
	}
	start, _ := restStart(placed, defs, defByName, nil, rest)
	if start < 0 {
		return len(words)
	}
	return indexAsTyped(flag, start)
}

// indexAsTyped answers the index, in the words as typed, of the word at index at
// of the words tailArguments kept, flag being its mask of the words it left
// out (nil when it left none out, so at is already that index). An at past
// the kept words answers len(flag), the end of the line, so every word is
// judged.
func indexAsTyped(flag []bool, at int) int {
	if flag == nil {
		return at
	}
	kept := 0
	for i, isFlag := range flag {
		if isFlag {
			continue
		}
		if kept == at {
			return i
		}
		kept++
	}
	return len(flag)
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
