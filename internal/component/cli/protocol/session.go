// Design: docs/architecture/api/ipc_protocol.md -- ze-cli transport-agnostic backend interfaces.
// Related: messages.go -- ze-cli v1 constants and wire message payloads.
// Related: server.go -- ServerSession driving Backend, EditorController, and StreamOpener.
// Related: client.go -- ClientSession speaking ze-cli v1 over an io.ReadWriteCloser.

package protocol

import "context"

// EditorController abstracts daemon-side configuration editor operations for
// transport-agnostic session execution.
type EditorController interface {
	Enter(ctx context.Context, req ConfigEnterRequest) (ConfigEnterResponse, error)
	Exec(ctx context.Context, req ConfigExecRequest) (ConfigExecResponse, error)
	Tree(ctx context.Context, req ConfigTreeRequest) (ConfigTreeResponse, error)
	Exit(ctx context.Context, req ConfigExitRequest) (ConfigExitResponse, error)
}

// StreamHandle represents one active multiplexed push stream opened on a session.
type StreamHandle interface {
	Close() error
}

// StreamOpener admits and starts bounded server push streams without coupling
// protocol logic to a specific transport.
type StreamOpener interface {
	OpenStream(ctx context.Context, sid uint64, req StreamOpenRequest, emit func(PushData), end func(PushEnd)) (StreamHandle, jsonSnapshot, error)
}

type jsonSnapshot = []byte

// Backend serves authoritative CLI, schema, history, editor, and stream
// operations on behalf of a ze-cli ServerSession.
type Backend interface {
	Hello(ctx context.Context, req HelloRequest) (HelloResponse, error)
	SchemaGet(ctx context.Context, req SchemaGetRequest) (SchemaGetResponse, error)
	ExecCommand(ctx context.Context, req CmdExecRequest) (CmdExecResponse, error)
	Complete(ctx context.Context, req CmdCompleteRequest) (CmdCompleteResponse, error)
	History(ctx context.Context, req CmdHistoryRequest) (CmdHistoryResponse, error)
	Editor() EditorController
	Streams() StreamOpener
}
