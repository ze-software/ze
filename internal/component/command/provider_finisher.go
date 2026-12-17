// Design: docs/architecture/api/commands.md -- per-command declarations: the finisher a command's owner registers for its providers' answers
// Related: protocol_provider.go -- RegisterProviderCommand, which opens the command whose answers a finisher completes

package command

import (
	"encoding/json"
	"sync"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ProviderAnswerFinisher completes the answer a protocol provider gave to a
// line of one command, before any caller, pipe operation or renderer reads it.
// The command's owner registers it, because the owner declares the envelope
// every provider answers in: a provider hands over its rows, and what the
// envelope derives from them is written once, by the owner.
//
// It MUST leave alone an answer that is not the command's envelope (a view
// that replaces the answer), and MUST keep every key a provider wrote. It is
// shared by every line of the command, so it MUST be safe for concurrent use.
type ProviderAnswerFinisher interface {
	// FinishDocument completes an answer the provider built whole. It answers
	// false when it leaves document as it came.
	FinishDocument(document json.RawMessage) (finished json.RawMessage, changed bool)
	// FinishRows opens the completion of one streamed answer, whose rows go
	// under key and are positional when fields names their columns. It answers
	// false when it leaves the answer as it came.
	FinishRows(key string, fields []string) (rows ProviderRowsFinisher, finishes bool)
}

// ProviderRowsFinisher completes one streamed answer. It reads each row as it
// passes and MUST NOT hold the rows. One walk owns it; NOT safe for concurrent
// use.
type ProviderRowsFinisher interface {
	// Row reads one row the provider produced, as its JSON. The bytes are the
	// walk's and are rewritten for the next row.
	Row(row []byte)
	// Scalars answers the envelope scalars of the answer once its last row has
	// passed. stated is what the provider stated itself, which it keeps.
	Scalars(stated []rpc.EnvelopeScalar) []rpc.EnvelopeScalar
}

// providerFinishers holds the finisher of each command whose owner registered
// one, by command path.
//
// Safe for concurrent use.
var providerFinishers = struct {
	mu        sync.RWMutex
	byCommand map[string]ProviderAnswerFinisher
}{byCommand: make(map[string]ProviderAnswerFinisher)}

// RegisterProviderAnswerFinisher registers, from init(), the finisher of
// command, whose owner MUST have opened it to providers first
// (RegisterProviderCommand). An empty path, a nil finisher, a command not open
// to providers and a second finisher of one command are Ze defects and panic
// with BUG.
func RegisterProviderAnswerFinisher(command string, finisher ProviderAnswerFinisher) {
	path := normalizeCommand(command)
	if path == "" {
		panic("BUG: command.RegisterProviderAnswerFinisher: no command path")
	}
	if finisher == nil {
		panic("BUG: command.RegisterProviderAnswerFinisher: " + path + " registers no finisher")
	}
	if !isProviderPath(path) {
		panic("BUG: command.RegisterProviderAnswerFinisher: " + path + " is not open to protocol providers")
	}
	providerFinishers.mu.Lock()
	defer providerFinishers.mu.Unlock()
	if _, held := providerFinishers.byCommand[path]; held {
		panic("BUG: command.RegisterProviderAnswerFinisher: " + path + " registers a second finisher")
	}
	providerFinishers.byCommand[path] = finisher
}

// ProviderAnswerFinisherFor answers the finisher command's owner registered,
// and false when it registered none.
//
// Safe for concurrent use.
func ProviderAnswerFinisherFor(command string) (ProviderAnswerFinisher, bool) {
	path := normalizeCommand(command)
	providerFinishers.mu.RLock()
	defer providerFinishers.mu.RUnlock()
	finisher, held := providerFinishers.byCommand[path]
	return finisher, held
}

// EmptyProviderAnswerFinishersForTest empties the finisher registry for one
// test and answers the function that restores what it held, which the test MUST
// call when it ends, typically through t.Cleanup. Not safe for concurrent use
// with another test that empties the registry.
func EmptyProviderAnswerFinishersForTest() (restore func()) {
	providerFinishers.mu.Lock()
	defer providerFinishers.mu.Unlock()
	held := providerFinishers.byCommand
	providerFinishers.byCommand = make(map[string]ProviderAnswerFinisher)
	return func() {
		providerFinishers.mu.Lock()
		defer providerFinishers.mu.Unlock()
		providerFinishers.byCommand = held
	}
}
