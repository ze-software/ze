// Design: docs/architecture/api/commands.md -- keyed `| limit <key> <value>` pipes on fleet commands
// Related: cmd_history.go -- requireKeyedPipeArg builds its fix from a limitKeySet
// Related: cmd_alarms.go -- show fleet alarm declares its limit keys
// Related: cmd_audit.go -- show fleet audit declares its limit keys

package managed

// limitKey is one declared `| limit` key and the pipe text a refusal's fix
// shows for it, after the command path and its "| ".
type limitKey struct {
	name string
	fix  string
}

// limitKeySet declares the `| limit` keys of one fleet command once: the pipe
// registration reads names, and requireKeyedPipeArg reads the fix of the key
// the operator typed, so a refusal about `| limit hidden` shows a `hidden`
// example rather than another key's. Built at package initialization and only
// read after, so safe for concurrent use.
type limitKeySet struct {
	// fallback is the key whose fix a refusal shows when the word the operator
	// typed is not a declared key, or when no word was typed.
	fallback limitKey
	keys     []limitKey
}

// limitExample declares a key whose fix is `limit <key> <example>`.
func limitExample(name, example string) limitKey {
	return limitKey{name: name, fix: pipeOpLimit + " " + name + " " + example}
}

// newLimitKeySet declares keys in registration order, with fallback naming one
// of them. A fallback that is not declared is a Ze defect, caught at package
// initialization.
func newLimitKeySet(fallback string, keys ...limitKey) limitKeySet {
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
