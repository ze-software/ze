// Design: docs/architecture/api/architecture.md -- API engine core
// Design: docs/architecture/api/commands.md -- execute and stream send the line with its pipe chain
// Related: types.go -- shared types used by the engine
// Related: config_session.go -- config session manager for API use

package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Errors returned by the engine.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrNotFound     = errors.New("command not found")
)

// Executor runs a command on behalf of a caller and returns the typed
// response. It is an alias for the unified plugin.CommandDispatcher: the API
// engine is one more consumer of the single command dispatcher every surface
// shares. Returning *plugin.Response (not a flattened string) lets typed Data
// flow to the REST/gRPC edge without an intermediate marshal-to-string then
// unmarshal-to-any round trip.
type Executor = plugin.CommandDispatcher

// CommandSource returns all available commands with metadata, or the error
// that kept the metadata from being built (a YANG schema the loader refused).
// An error is never answered as an empty list.
type CommandSource func() ([]CommandMeta, error)

// AuthChecker checks whether a user is allowed to run a command.
// Returns true if authorized.
type AuthChecker func(username, command string) bool

// StreamSource creates a streaming event channel for a command.
// Returns the event channel, a cancel function, and any error.
// Cancellation MUST join the producer and its cleanup, closing the event
// channel before returning. The caller MUST call cancel before releasing the
// resources its stream borrows, including when transport delivery failed.
type StreamSource func(ctx context.Context, caller CallerIdentity, command string) (<-chan string, func(), error)

// APIEngine is the shared backend for REST and gRPC transports.
// Transports call engine methods only -- never the dispatcher directly.
// MUST call NewAPIEngine to construct.
type APIEngine struct {
	executor        Executor
	commands        CommandSource
	auth            AuthChecker
	stream          StreamSource
	sessionOpener   SessionOpener
	refusalReporter plugin.RefusedLineReporter
}

// SetRefusalReporter installs the observer callback used for command lines
// refused before handing off to the dispatcher, stream, or session opener.
func (e *APIEngine) SetRefusalReporter(fn plugin.RefusedLineReporter) {
	e.refusalReporter = fn
}

func (e *APIEngine) reportRefusal(ctx context.Context, caller CallerIdentity, line string, kind plugin.RefusalKind) {
	if e == nil {
		return
	}
	if e.refusalReporter == nil {
		return
	}
	e.refusalReporter(ctx, caller, line, kind)
}

// NewAPIEngine creates an API engine.
// All dependencies are provided as functions so the engine package has no
// import dependency on the dispatcher, plugin server, or YANG packages.
// stream may be nil if streaming is not supported.
func NewAPIEngine(exec Executor, cmds CommandSource, auth AuthChecker, stream StreamSource) *APIEngine {
	return &APIEngine{
		executor: exec,
		commands: cmds,
		auth:     auth,
		stream:   stream,
	}
}

// ListCommands returns all available commands with metadata.
// If prefix is non-empty, only commands whose name starts with prefix are returned.
// This is a byte-level prefix match, not word-boundary: "peer" matches "peering" too.
// It returns the command source's error when the metadata cannot be built.
func (e *APIEngine) ListCommands(req *ListCommandsRequest) ([]CommandMeta, error) {
	all, err := e.commands()
	if err != nil {
		return nil, err
	}
	if req.Prefix == "" {
		return all, nil
	}
	var filtered []CommandMeta
	for _, cmd := range all {
		if strings.HasPrefix(cmd.Name, req.Prefix) {
			filtered = append(filtered, cmd)
		}
	}
	return filtered, nil
}

// DescribeCommand returns metadata for a single command.
// Returns ErrNotFound if the command does not exist, and the command source's
// error when the metadata cannot be built.
func (e *APIEngine) DescribeCommand(req *DescribeCommandRequest) (CommandMeta, error) {
	all, err := e.commands()
	if err != nil {
		return CommandMeta{}, err
	}
	for _, cmd := range all {
		if cmd.Name == req.Path {
			return cmd, nil
		}
	}
	return CommandMeta{}, ErrNotFound
}

// CommandNotFound is the operator error of a describe call whose path no
// registered command has: the one answer REST and gRPC give, each in its own
// terms. path is the command as asked, its words joined by spaces. why says
// what the transport's describe call does. listAll is the transport's call
// that lists every command, and listByPrefix writes its call that lists the
// commands starting with one word. The fix is listByPrefix of the first word
// asked when a registered command starts with it, and listAll otherwise: when
// path holds no word, when no command starts with it, and when the command
// list cannot be read.
func (e *APIEngine) CommandNotFound(path, why, listAll string, listByPrefix func(word string) string) *opererr.Error {
	var problem textbuf.Buffer
	problem.Str("no command is registered at ").Quoted(path)
	first, _, _ := strings.Cut(strings.TrimSpace(path), " ")
	if first == "" {
		return opererr.New(problem.String(), why, listAll)
	}
	commands, err := e.ListCommands(&ListCommandsRequest{Prefix: first})
	if err != nil {
		// The full list answers the metadata failure itself, so the fix sends
		// the operator there rather than to a filtered list that could not be
		// read.
		return opererr.New(problem.String(), why, listAll)
	}
	var reason textbuf.Buffer
	reason.Str(why)
	if len(commands) == 0 {
		reason.Str(", and no command starts with ").Quoted(first)
		return opererr.New(problem.String(), reason.String(), listAll)
	}
	reason.Str("; the commands that start with ").Quoted(first).Str(" are listed by the fix")
	return opererr.New(problem.String(), reason.String(), listByPrefix(first))
}

// unauthorizedError builds the operator-facing text for a command this engine
// refused. It quotes the command because REST/gRPC callers send arbitrary
// strings, and an unquoted empty or whitespace command reads as a truncated
// message.
func unauthorizedError(command string) string {
	var tb textbuf.Buffer
	return tb.Str(plugin.UnauthorizedMessage).Str(": ").Quoted(command).String()
}

// Execute runs a command and returns the result.
// Returns ErrUnauthorized if the auth checker denies the request, or if the
// command writes and the surface that admitted the caller serves reads only
// (CallerIdentity.ReadOnly).
// A command that fails keeps in its result the data and the warnings it gave
// beside the error, and the action owed after delivery. A refused caller gets
// the refusal alone.
func (e *APIEngine) Execute(ctx context.Context, req *ExecuteRequest) (*ExecResult, error) {
	input, readOnly, refusalKind, err := e.prepareCommandKind(req.Command, req.Params, req.Pipe)
	if err != nil {
		e.reportRefusal(ctx, req.Caller, req.Command, refusalKind)
		return &ExecResult{
			Status: StatusError,
			Error:  err.Error(),
		}, err
	}
	if req.Caller.ReadOnly && !readOnly {
		e.reportRefusal(ctx, req.Caller, input, plugin.RefusalKindAuthorization)
		return &ExecResult{
			Status: StatusError,
			Error:  unauthorizedError(input),
		}, ErrUnauthorized
	}
	if e.auth != nil && !e.auth(req.Caller.Username, input) {
		e.reportRefusal(ctx, req.Caller, input, plugin.RefusalKindAuthorization)
		return &ExecResult{
			Status: StatusError,
			Error:  unauthorizedError(input),
		}, ErrUnauthorized
	}
	if e.executor == nil {
		e.reportRefusal(ctx, req.Caller, input, plugin.RefusalKindUnavailable)
		return &ExecResult{
			Status: StatusError,
			Error:  "command executor not configured",
		}, errors.New("command executor not configured")
	}

	account := req.Caller.Username
	if aaa.IsReservedName(account) {
		account = ""
	}
	execCtx := sourceaccess.WithCommitOrigin(
		ctx,
		sourceaccess.RemoteCommitOrigin(
			sourceaccess.SurfaceFromAudit(req.Caller.Surface),
			account,
			req.Caller.RemoteAddr,
			false,
			false,
		).WithLocalAddr(req.Caller.LocalAddr).
			WithNetworkInstance(req.Caller.NetworkInstance),
	)
	resp, failure := e.executor(execCtx, req.Caller, input)
	if resp == nil {
		if failure != nil {
			return &ExecResult{Status: StatusError, Error: failure.Error()}, failure
		}
		return &ExecResult{Status: StatusDone}, nil
	}
	if errors.Is(failure, ErrUnauthorized) {
		// A warning or a detail can describe what this caller may not read.
		return &ExecResult{Status: StatusError, Error: failure.Error()}, failure
	}
	if failure != nil {
		resp.Status = StatusError
		resp.Error = failure.Error()
		// A failed command wrote no rows, so its generator is not walked.
		if _, generated := plugin.RecordRows(resp); generated {
			resp.Data = nil
		}
		return resp, failure
	}
	// Both transports buffer their result. Finish a record walk before either
	// snapshots Status/Error/Warnings: the final row can publish its outcome.
	// Keep the original envelope and completion owner. Built payloads still
	// travel unchanged, and no JSON value is decoded into an intermediate map.
	if records, generated := plugin.RecordRows(resp); generated {
		data, encodeErr := json.Marshal(records)
		if encodeErr != nil {
			unencodable := opererr.Wrap(encodeErr, "Cannot return the result of "+input,
				"The command produced a record answer that cannot be encoded", "ze show errors")
			refused := plugin.OperatorErrorResponse(unencodable)
			refused.OnTransportComplete(resp.TakeTransportComplete())
			return refused, unencodable
		}
		resp.Data = plugin.RawJSON(data)
	}
	return resp, nil
}

// Stream starts a streaming command and returns a channel that delivers events.
// The caller MUST call the returned cancel function when done.
// Returns ErrUnauthorized in the cases Execute does.
// Returns an error if streaming is not configured.
func (e *APIEngine) Stream(ctx context.Context, req *StreamRequest) (<-chan string, func(), error) {
	if e.stream == nil {
		e.reportRefusal(ctx, req.Caller, req.Command, plugin.RefusalKindUnavailable)
		return nil, nil, errors.New("streaming not supported")
	}
	input, readOnly, refusalKind, err := e.prepareCommandKind(req.Command, req.Params, req.Pipe)
	if err != nil {
		e.reportRefusal(ctx, req.Caller, req.Command, refusalKind)
		return nil, nil, err
	}
	if req.Caller.ReadOnly && !readOnly {
		e.reportRefusal(ctx, req.Caller, input, plugin.RefusalKindAuthorization)
		return nil, nil, ErrUnauthorized
	}
	if e.auth != nil && !e.auth(req.Caller.Username, input) {
		e.reportRefusal(ctx, req.Caller, input, plugin.RefusalKindAuthorization)
		return nil, nil, ErrUnauthorized
	}
	return e.stream(ctx, req.Caller, input)
}
