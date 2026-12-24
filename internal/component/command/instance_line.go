// Design: docs/architecture/api/commands.md -- the instance form of a command
// Related: dispatch_line.go -- readDispatchLine, the one reader that takes the instance out of a line
// Related: command_scope.go -- the declarations a command makes beside its answer shape
//
// instance_line.go holds the grammar of the instance form, `<verb> network
// instance <name> <rest>`, which asks the command `<verb> <rest>` for the
// answer of one network instance, and the registry of the commands that
// answer in an instance.

package command

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	instanceWordNetwork  = "network"
	instanceWordInstance = "instance"

	// instanceNameAt is the index of the instance name on a line of the
	// instance form: the verb, network, instance, then the name.
	instanceNameAt = 3
	// instanceRestAt is the index of the first word after the name.
	instanceRestAt = instanceNameAt + 1

	// instanceHeadBytes is how much of a line mayNameInstance reads.
	instanceHeadBytes = 64
)

// SplitInstance takes the instance out of the words of a command line. It
// answers the words of the bare command and the instance name, or words
// unchanged and "" for a line that is not in the instance form.
//
// The form needs a word after the name: `show network instance red` is the
// command `show network instance` with one word after it, and stays so.
//
// The bare words are a copy when an instance was taken out.
func SplitInstance(words []string) (bare []string, instance string) {
	if len(words) <= instanceRestAt {
		return words, ""
	}
	if !strings.EqualFold(words[1], instanceWordNetwork) {
		return words, ""
	}
	if !strings.EqualFold(words[2], instanceWordInstance) {
		return words, ""
	}
	// A pipe token of an authorization stream is no word of the command.
	if words[instanceNameAt] == "|" {
		return words, ""
	}
	if words[instanceRestAt] == "|" {
		return words, ""
	}
	if words[instanceNameAt] == "" {
		return words, ""
	}
	return slices.Concat(words[:1], words[instanceRestAt:]), words[instanceNameAt]
}

// WithInstance puts instance back into bare, the words SplitInstance answered.
// It answers bare unchanged when instance is empty.
func WithInstance(bare []string, instance string) []string {
	if instance == "" {
		return bare
	}
	if len(bare) == 0 {
		return bare
	}
	return slices.Concat(bare[:1], []string{instanceWordNetwork, instanceWordInstance, instance}, bare[1:])
}

// BareLine is SplitInstance over a line of text: the line of the bare command
// with the pipe chain as typed, and the instance name. Only the command part,
// before the first unquoted pipe, is read for the instance, so no word of the
// chain is one of the command (`show network instance |limit name red`). A line
// that is not in the instance form is answered unchanged, and so is one whose
// command part the grammar refuses, an unfinished quote included, which the
// route that runs it refuses with the column.
func BareLine(input string) (bare, instance string) {
	if !mayNameInstance(input) {
		return input, ""
	}
	scanned, err := scanInvocation(input, true)
	if err != nil {
		return input, ""
	}
	if scanned.quoteAt >= 0 {
		return input, ""
	}
	bareWords, instance := SplitInstance(scanned.tokens)
	if instance == "" {
		return input, ""
	}
	return lineOfWords(bareWords, input, scanned.pipeAt), instance
}

// InstanceLine puts instance back into bare, the line BareLine answered, and
// keeps its pipe chain. It answers bare unchanged when instance is empty. It is
// for a surface that judges or completes the bare command, then dispatches the
// line the caller typed.
func InstanceLine(bare, instance string) (string, error) {
	if instance == "" {
		return bare, nil
	}
	words, pipeAt, err := ScanExecution(bare)
	if err != nil {
		return "", err
	}
	return lineOfWords(WithInstance(words, instance), bare, pipeAt), nil
}

// mayNameInstance reports whether input can be in the instance form, read from
// the text alone. It keeps every other line, a long route announcement too,
// from a second scan.
func mayNameInstance(input string) bool {
	head := input[:min(len(input), instanceHeadBytes)]
	if strings.ContainsAny(head, "\"'\\") {
		return true
	}
	words := strings.Fields(head)
	if len(words) < 2 {
		return len(head) < len(input)
	}
	if strings.EqualFold(words[1], instanceWordNetwork) {
		return true
	}
	// The second word can be cut at the end of head.
	if len(words) > 2 {
		return false
	}
	return len(head) < len(input)
}

// lineOfWords writes words as a command part and keeps the pipe chain input
// holds from pipeAt, the offset of its first unquoted pipe or -1.
func lineOfWords(words []string, input string, pipeAt int) string {
	var tb textbuf.Buffer
	writeLineWords(&tb, words)
	if pipeAt >= 0 {
		tb.Byte(' ').Str(input[pipeAt:])
	}
	return tb.String()
}

// instanceAnswer is what a command declares about the instance form.
type instanceAnswer uint8

const (
	instanceAnswerUnspecified instanceAnswer = iota
	// instanceAnswerOne: the command answers for the one instance it is asked for.
	instanceAnswerOne
)

// instanceCommandRegistry holds, by exact command path, the commands that
// answer in an instance. A command below one that does is not one itself.
var instanceCommandRegistry = newDeclarationRegistry("instance answer",
	func(answer instanceAnswer) bool { return answer == instanceAnswerUnspecified })

// RegisterInstanceCommand declares, from init(), that each command path answers
// in a network instance: its handler reads the instance it is handed and
// answers for that one alone. The handler MUST NOT answer an instance form with
// what the bare command answers.
//
// It is the declaration of a builtin, a stream, an interactive command or a
// live view. A plugin says the same with rpc.CommandDecl.Instance.
func RegisterInstanceCommand(commands ...string) {
	instanceCommandRegistry.declare(commands, instanceAnswerOne)
}

// AnswersInInstance reports whether the command at exactly path declared that
// it answers in a network instance.
//
// Safe for concurrent use.
func AnswersInInstance(path string) bool {
	answer, found := instanceCommandRegistry.get(path)
	if !found {
		return false
	}
	return answer == instanceAnswerOne
}

// EmptyInstanceCommandsForTest empties the registry of instance commands for
// one test and answers the function that restores what it held, which the test
// MUST call when it ends, typically through t.Cleanup. Not safe for concurrent
// use with another test that empties the registry.
func EmptyInstanceCommandsForTest() (restore func()) {
	return instanceCommandRegistry.emptyForTest()
}

// answersInInstanceUnder reports whether root holds the command at path, or one
// below it, that answers in a network instance. The completer offers a word that
// leads to one. A build can declare commands that the tree of a session lacks.
func answersInInstanceUnder(root *Node, path string) bool {
	path = normalizeCommand(path)
	instanceCommandRegistry.mu.RLock()
	defer instanceCommandRegistry.mu.RUnlock()
	for held, entry := range instanceCommandRegistry.byCommand {
		if entry.value != instanceAnswerOne {
			continue
		}
		if held != path && !strings.HasPrefix(held, path+" ") {
			continue
		}
		if FindNode(root, strings.Fields(held)) != nil {
			return true
		}
	}
	return false
}

// NetworkInstance is one network instance of the running configuration: the
// name an operator types and the number of its route table.
type NetworkInstance struct {
	Name    string
	TableID uint32
}

// networkInstances answers the network instances of the running configuration,
// or nil while no owner registered a source.
var networkInstances atomic.Pointer[func() []NetworkInstance]

// RegisterNetworkInstances declares, from init(), what answers the network
// instances of the running configuration, the default one included. The
// component that owns the instances calls it once. source MUST be safe for
// concurrent use, and its caller owns the slice it answers.
func RegisterNetworkInstances(source func() []NetworkInstance) {
	if source == nil {
		panic("BUG: command.RegisterNetworkInstances: no source")
	}
	if !networkInstances.CompareAndSwap(nil, &source) {
		panic("BUG: command.RegisterNetworkInstances: two sources")
	}
}

// ReplaceNetworkInstancesForTest puts source in place of the registered one for
// one test, nil for none, and answers the function that restores it, which the
// test MUST call when it ends, typically through t.Cleanup.
func ReplaceNetworkInstancesForTest(source func() []NetworkInstance) (restore func()) {
	saved := networkInstances.Load()
	if source == nil {
		networkInstances.Store(nil)
	} else {
		networkInstances.Store(&source)
	}
	return func() { networkInstances.Store(saved) }
}

// NetworkInstances answers the network instances this process knows. It is
// empty in a build with no owner of the instances, so every instance is then
// unknown.
//
// Safe for concurrent use.
func NetworkInstances() []NetworkInstance {
	source := networkInstances.Load()
	if source == nil {
		return []NetworkInstance{}
	}
	return (*source)()
}

// commandInInstanceOf puts the instance input names back into bare, the bare
// command a reader took out of input, for a caller that dispatches it.
func commandInInstanceOf(input, bare string) string {
	_, instance := BareLine(input)
	if instance == "" {
		return bare
	}
	words, _, _, err := ScanInvocation(bare)
	if err != nil {
		return input
	}
	return lineOfWords(WithInstance(words, instance), bare, -1)
}

// instanceKey is the context key ContextWithInstance sets.
type instanceKey struct{}

// ContextWithInstance answers ctx carrying the network instance a line names,
// for a handler started with a context rather than a ValidatedArgs.
func ContextWithInstance(ctx context.Context, instance string) context.Context {
	return context.WithValue(ctx, instanceKey{}, instance)
}

// InstanceFromContext answers the instance ContextWithInstance attached, and ""
// when none was, which is a bare command.
func InstanceFromContext(ctx context.Context) string {
	instance, _ := ctx.Value(instanceKey{}).(string)
	return instance
}
