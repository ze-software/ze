// Design: docs/architecture/api/commands.md -- structured booleans preserve flag presence.
package command

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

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
