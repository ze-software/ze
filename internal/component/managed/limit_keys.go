// Design: docs/architecture/api/commands.md -- keyed `| limit <key> <value>` pipes on fleet commands
// Related: cmd_history.go -- requireKeyedPipeArg builds its fix from a limitKeySet
// Related: cmd_alarms.go -- show fleet alarm declares its limit keys
// Related: cmd_audit.go -- show fleet audit declares its limit keys
// Related: register_value_kinds.go -- the value kinds the keys name

package managed

import (
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// limitKey is one declared `| limit` key, the value kind that judges its value
// before the command runs (command.PipeFilter.KeyKinds), and the pipe text a
// refusal's fix shows for it, after the command path and its "| ".
type limitKey struct {
	name string
	kind string
	fix  string
}

// limitKeySet declares the `| limit` keys of one fleet command once: the pipe
// registration reads names and kinds, and requireKeyedPipeArg reads the fix of
// the key the operator typed, so a refusal about `| limit hidden` shows a
// `hidden` example rather than another key's. Built at package initialization
// and only read after, so safe for concurrent use.
type limitKeySet struct {
	// fallback is the key whose fix a refusal shows when the word the operator
	// typed is not a declared key, or when no word was typed. It is not the
	// command's default selector, which its registration declares.
	fallback limitKey
	keys     []limitKey
}

// limitExample declares a key of kind whose fix is `limit <key> <example>`.
func limitExample(name, kind, example string) limitKey {
	return limitKey{name: name, kind: kind, fix: pipeOpLimit + " " + name + " " + example}
}

// newLimitKeySet declares keys in registration order, with fallback naming one
// of them. A fallback that is not declared, and a key with no kind, are Ze
// defects, caught at package initialization.
func newLimitKeySet(fallback string, keys ...limitKey) limitKeySet {
	for _, key := range keys {
		if key.kind == "" {
			panic("BUG: managed: limit key " + key.name + " declares no value kind")
		}
	}
	for _, key := range keys {
		if key.name == fallback {
			return limitKeySet{fallback: key, keys: keys}
		}
	}
	panic("BUG: managed: limit fallback key " + fallback + " is not among the declared keys")
}

// names returns the declared keys in registration order, for
// command.PipeFilter.Keys.
func (s limitKeySet) names() []string {
	names := make([]string, 0, len(s.keys))
	for _, key := range s.keys {
		names = append(names, key.name)
	}
	return names
}

// kinds returns the value kind of each declared key, for
// command.PipeFilter.KeyKinds.
func (s limitKeySet) kinds() map[string]string {
	kinds := make(map[string]string, len(s.keys))
	for _, key := range s.keys {
		kinds[key.name] = key.kind
	}
	return kinds
}

// fixFor returns the pipe text of the declared key typed, and the fallback's
// when typed is not a declared key: a refusal still owes the operator one
// pasteable example of the pipe.
func (s limitKeySet) fixFor(typed string) string {
	for _, key := range s.keys {
		if key.name == typed {
			return key.fix
		}
	}
	return s.fallback.fix
}

// unjudgedValueError describes a `| limit` value the handler cannot convert,
// although the key's value kind accepted it before the command ran: the kind
// and the conversion disagree, which is a Ze defect, never a value the
// operator typed wrong, so it is not worded as a second refusal of the value.
// Each caller answers it through plugin.OperatorErrorResponse at the branch
// that met the miss, so the refusal is visible where the conversion failed.
func unjudgedValueError(cmdPath, key, value string) *opererr.Error {
	var problem, why textbuf.Buffer
	problem.Str(cmdPath).Str(": the value ").Quoted(value).Str(" of | limit ").Str(key).Str(" could not be read")
	why.Str("the value kind of | limit ").Str(key).Str(" accepted it before the command ran, ").
		Str("so the command and its value kind disagree; this is a defect in this build of Ze")
	return opererr.New(problem.String(), why.String(), "Contact your Ze maintainer for a corrected build.")
}
