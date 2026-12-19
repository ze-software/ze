// Design: docs/architecture/api/commands.md -- a registered plugin command that gets no answer
// Related: bridge.go -- DirectBridge.ExecuteCommand, which carries a handler's error as a Go value
// Related: message.go -- CodedError and RPCCallError, which carry CodeNoHandler

package rpc

// CodeNoHandler is the code of the error a plugin's SDK answers for a callback
// the plugin set no handler for. It tells the engine that the plugin's own
// code never ran, so the text beside it is the SDK's and not a refusal the
// plugin wrote.
const CodeNoHandler = "no-handler"

// CommandHandlerError marks an error as the plugin's own on the direct bridge:
// what its command handler returned, or the failure of the value or walk it
// answered with. A plugin on a connection needs no such mark:
// its handler's error arrives as an error line (RPCCallError). On the bridge
// the handler's error and the bridge's own failures are both Go errors, and a
// handler whose own call into ze failed returns an error that wraps the same
// ErrBridgeClosed or ErrBridgeFailed the bridge answers for itself.
//
// Its text is that error's, unchanged, and errors.Is and errors.As see
// through it. Immutable, and safe for concurrent use.
type CommandHandlerError struct {
	cause error
}

// NewCommandHandlerError marks cause, which MUST NOT be nil, as the plugin's
// own: what its command handler returned, or the failure of the value or walk
// it answered with.
func NewCommandHandlerError(cause error) *CommandHandlerError {
	if cause == nil {
		panic("BUG: rpc.NewCommandHandlerError: nil cause")
	}
	return &CommandHandlerError{cause: cause}
}

func (e *CommandHandlerError) Error() string { return e.cause.Error() }

// Unwrap answers the marked error.
func (e *CommandHandlerError) Unwrap() error { return e.cause }
