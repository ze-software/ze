// Design: docs/architecture/api/ipc_protocol.md -- ze-cli delta session protocol.
// Related: session.go -- transport-agnostic Backend, ServerSession, and ClientSession.
// Related: codec.go, delta.go, stream.go, server.go, client.go

// Package protocol defines the bounded newline-JSON wire messages and
// transport-agnostic session interfaces for the ze-cli SSH subsystem.
package protocol

import "encoding/json"

// Wire protocol constants for the ze-cli SSH subsystem.
const (
	// SubsystemName is the SSH subsystem name requested by local-render CLI clients.
	SubsystemName = "ze-cli"
	// ProtocolVersion is the initial negotiated ze-cli wire protocol version.
	ProtocolVersion = 1
	// MaxControlBytes bounds a single incoming control request line (64 KiB).
	MaxControlBytes = 65536
	// MaxFrameBytes bounds a single response or push frame (4 MiB).
	MaxFrameBytes = 4194304
	// MaxDecompressedBytes bounds the decoded size of a gzip+base64 payload (4 MiB).
	MaxDecompressedBytes = 4194304
	// CompressThreshold is the minimum uncompressed payload size eligible for gzip+base64 wrapping.
	CompressThreshold = 1024
	// MaxActiveStreams bounds the number of concurrent server push streams per session.
	MaxActiveStreams = 8
	// EventStreamRingSize is the bounded per-stream FIFO capacity for event streams.
	EventStreamRingSize = 64
)

// Wire method and push event names.
const (
	MethodHello       = "hello"
	MethodSchemaGet   = "schema.get"
	MethodCmdExec     = "cmd.exec"
	MethodCmdComplete = "cmd.complete"
	MethodCmdHistory  = "cmd.history"
	MethodConfigEnter = "config.enter"
	MethodConfigExec  = "config.exec"
	MethodConfigTree  = "config.tree"
	MethodConfigExit  = "config.exit"
	MethodStreamOpen  = "stream.open"
	MethodStreamClose = "stream.close"
	MethodPing        = "ping"

	PushEventData = "data"
	PushEventEnd  = "end"

	CompressionGzipBase64 = "gzip+base64"
)

// Stream kinds accepted by stream.open.
const (
	StreamKindDashboard  = "dashboard"
	StreamKindPing       = "ping"
	StreamKindTraceroute = "traceroute"
	StreamKindMonitor    = "monitor"
	StreamKindConfirm    = "confirm"
	StreamKindAI         = "ai"
	// StreamKindEditor reports what other sessions did to the configuration
	// this session edits. The daemon looks, so an idle client sends nothing
	// and the SSH idle timeout still ends it.
	StreamKindEditor = "editor"
)

// CompressedEnvelope wraps a bulk JSON payload when gzip compression is negotiated.
type CompressedEnvelope struct {
	Encoding string `json:"encoding"`
	Data     string `json:"data"`
}

// OperErrPayload carries the three-part operator error across the wire.
type OperErrPayload struct {
	Problem string `json:"problem"`
	Why     string `json:"why"`
	Fix     string `json:"fix"`
	// Cause is the text of the error the refusal wraps, such as the line and
	// the key a parser refused. The operator reads it after Why.
	Cause string `json:"cause,omitempty"`
	Code  string `json:"code,omitempty"`
}

// HelloRequest negotiates protocol version, mode, schema cache, and terminal dimensions.
type HelloRequest struct {
	ProtocolVersion int    `json:"protocol-version"`
	ClientVersion   string `json:"client-version,omitempty"`
	Mode            string `json:"mode,omitempty"`
	Config          string `json:"config,omitempty"`
	SchemaHash      string `json:"schema-hash,omitempty"`
	Gzip            bool   `json:"gzip,omitempty"`
	TermCols        int    `json:"term-cols,omitempty"`
	TermRows        int    `json:"term-rows,omitempty"`
	AIEnabled       bool   `json:"ai-enabled,omitempty"`
}

// LoginWarning describes a startup banner warning returned in hello.
type LoginWarning struct {
	Message string `json:"message"`
	Command string `json:"command,omitempty"`
}

// HelloResponse returns negotiated identity, authorization, schema match, and session metadata.
type HelloResponse struct {
	ProtocolVersion     int            `json:"protocol-version"`
	ServerVersion       string         `json:"server-version,omitempty"`
	User                string         `json:"user"`
	Role                string         `json:"role,omitempty"`
	SchemaHash          string         `json:"schema-hash"`
	SchemaMatch         bool           `json:"schema-match"`
	LoginMode           string         `json:"login-mode"`
	LoginWarnings       []LoginWarning `json:"login-warnings,omitempty"`
	CanConfig           bool           `json:"can-config"`
	CanConfigEdit       bool           `json:"can-config-edit"`
	RecoverableSecrets  bool           `json:"recoverable-secrets"`
	ConfirmPending      bool           `json:"confirm-pending"`
	ConfirmRemainingSec int            `json:"confirm-remaining-sec,omitempty"`
	ConfirmMonitored    bool           `json:"confirm-monitored,omitempty"` // the pending window is a monitored commit
	AIAvailable         bool           `json:"ai-available"`
	SessionID           string         `json:"session-id"`
}

// SchemaGetRequest fetches the compiled command and YANG completion bundle.
type SchemaGetRequest struct {
	Gzip bool `json:"gzip,omitempty"`
}

// CommandDescriptor describes one daemon operational command in the schema bundle.
type CommandDescriptor struct {
	Path        string `json:"path"`
	ShortHelp   string `json:"short-help,omitempty"`
	Description string `json:"description,omitempty"`
	ReadOnly    bool   `json:"read-only,omitempty"`
	Hidden      bool   `json:"hidden,omitempty"`
}

// CompletionItem represents one static or dynamic tab-completion candidate.
type CompletionItem struct {
	Text        string `json:"text"`
	ShortHelp   string `json:"short-help,omitempty"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type,omitempty"`
	Group       string `json:"group,omitempty"`
	Suggested   bool   `json:"suggested,omitempty"`
}

// SchemaGetResponse returns the schema hash, command descriptors, and completion metadata.
type SchemaGetResponse struct {
	SchemaHash        string              `json:"schema-hash"`
	Commands          []CommandDescriptor `json:"commands,omitempty"`
	YANGSchema        json.RawMessage     `json:"yang-schema,omitempty"`
	StaticCompletions []CompletionItem    `json:"static-completions,omitempty"`
}

// CmdExecRequest executes one operational command through the daemon dispatcher.
type CmdExecRequest struct {
	Line     string `json:"line"`
	Format   string `json:"format,omitempty"`
	TermCols int    `json:"term-cols,omitempty"`
	TermRows int    `json:"term-rows,omitempty"`
}

// InteractiveCommandInfo identifies a command that requires an interactive PTY hand-off.
type InteractiveCommandInfo struct {
	CommandLine string `json:"command-line"`
	Cols        int    `json:"cols,omitempty"`
	Rows        int    `json:"rows,omitempty"`
}

// CmdExecResponse returns structured command output, diagnostics, or PTY hand-off info.
type CmdExecResponse struct {
	Status             string                  `json:"status"`
	Data               json.RawMessage         `json:"data,omitempty"`
	Text               string                  `json:"text,omitempty"`
	Warnings           []string                `json:"warnings,omitempty"`
	Error              *OperErrPayload         `json:"error,omitempty"`
	ChangedMode        string                  `json:"changed-mode,omitempty"`
	InteractiveCommand *InteractiveCommandInfo `json:"interactive-command,omitempty"`
}

// CmdCompleteRequest asks the daemon for dynamic runtime completion candidates.
type CmdCompleteRequest struct {
	Line string   `json:"line"`
	Mode string   `json:"mode,omitempty"`
	Path []string `json:"path,omitempty"`
}

// CmdCompleteResponse returns dynamic completion candidates.
type CmdCompleteResponse struct {
	Candidates []CompletionItem `json:"candidates,omitempty"`
}

// CmdHistoryRequest fetches masked persisted command history entries.
type CmdHistoryRequest struct {
	Mode  string `json:"mode,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

// CmdHistoryResponse returns masked command history entries or a storage refusal.
type CmdHistoryResponse struct {
	Entries []string        `json:"entries,omitempty"`
	Error   *OperErrPayload `json:"error,omitempty"`
}

// ConfigEnterRequest enters configuration mode on the daemon editor.
type ConfigEnterRequest struct {
	Config string `json:"config,omitempty"`
}

// ValidationHint attaches a candidate validation diagnostic to a line number.
type ValidationHint struct {
	Line     int    `json:"line"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Why      string `json:"why,omitempty"`
	Fix      string `json:"fix,omitempty"`
}

// DiffGutterSummary summarizes added, modified, and deleted candidate lines.
type DiffGutterSummary struct {
	Added    int `json:"added,omitempty"`
	Modified int `json:"modified,omitempty"`
	Deleted  int `json:"deleted,omitempty"`
}

// AdoptableSession describes a prior pending session owned by the same user.
type AdoptableSession struct {
	SessionID   string `json:"session-id"`
	User        string `json:"user"`
	Origin      string `json:"origin,omitempty"`
	StartTime   string `json:"start-time,omitempty"`
	ChangeCount int    `json:"change-count,omitempty"`
}

// ConfigEnterResponse returns the initial candidate view, hints, and adoption
// state. ExitSafe says that leaving the editor loses nothing, so the client
// asks no question: the session has no change of its own, or the draft holds it.
type ConfigEnterResponse struct {
	SessionID           string             `json:"session-id"`
	Generation          uint64             `json:"generation"`
	BaselineHash        string             `json:"baseline-hash"`
	Lines               []string           `json:"lines,omitempty"`
	RecoverableSecrets  bool               `json:"recoverable-secrets"`
	ValidationHints     []ValidationHint   `json:"validation-hints,omitempty"`
	DiffGutter          DiffGutterSummary  `json:"diff-gutter"`
	AdoptableSessions   []AdoptableSession `json:"adoptable-sessions,omitempty"`
	ConfirmPending      bool               `json:"confirm-pending,omitempty"`
	ConfirmDeadlineUnix int64              `json:"confirm-deadline-unix,omitempty"`
	ExitSafe            bool               `json:"exit-safe,omitempty"`
	Path                []string           `json:"path,omitempty"`
}

// ConfigExecRequest executes one configuration editor verb on the daemon.
type ConfigExecRequest struct {
	Line       string   `json:"line"`
	Path       []string `json:"path,omitempty"`
	Generation uint64   `json:"generation"`
	Content    *string  `json:"content,omitempty"`
	ShowHints  bool     `json:"show-hints,omitempty"`
}

// TreePatchOp describes one contiguous line-range replacement in the candidate tree.
type TreePatchOp struct {
	Op          string   `json:"op"`
	Start       int      `json:"start"`
	DeleteCount int      `json:"delete-count,omitempty"`
	Lines       []string `json:"lines,omitempty"`
}

// TreeDelta carries incremental candidate patches or signals a full-resync.
type TreeDelta struct {
	FromGeneration uint64        `json:"from-generation"`
	ToGeneration   uint64        `json:"to-generation"`
	FullResync     bool          `json:"full-resync,omitempty"`
	Patches        []TreePatchOp `json:"patches,omitempty"`
}

// ConfigExecResponse returns the updated editor view, output, confirm prompt, and delta.
type ConfigExecResponse struct {
	Generation      uint64            `json:"generation"`
	Path            []string          `json:"path,omitempty"`
	Navigated       bool              `json:"navigated,omitempty"`
	Output          string            `json:"output,omitempty"`
	Feedback        string            `json:"feedback,omitempty"`
	Input           string            `json:"input,omitempty"`
	ShowHints       bool              `json:"show-hints,omitempty"`
	Exited          bool              `json:"exited,omitempty"`
	ConfirmPrompt   string            `json:"confirm-prompt,omitempty"`
	Error           *OperErrPayload   `json:"error,omitempty"`
	ValidationHints []ValidationHint  `json:"validation-hints,omitempty"`
	DiffGutter      DiffGutterSummary `json:"diff-gutter"`
	ExitSafe        bool              `json:"exit-safe,omitempty"`
	TreeDelta       *TreeDelta        `json:"tree-delta,omitempty"`
}

// ConfigTreeRequest requests a full candidate configuration snapshot resync.
type ConfigTreeRequest struct {
	Gzip bool `json:"gzip,omitempty"`
}

// ConfigTreeResponse returns the full candidate lines, hints, and generation.
type ConfigTreeResponse struct {
	Generation      uint64            `json:"generation"`
	BaselineHash    string            `json:"baseline-hash"`
	Lines           []string          `json:"lines,omitempty"`
	ValidationHints []ValidationHint  `json:"validation-hints,omitempty"`
	DiffGutter      DiffGutterSummary `json:"diff-gutter"`
	ExitSafe        bool              `json:"exit-safe,omitempty"`
	Path            []string          `json:"path,omitempty"`
}

// ConfigExitRequest leaves configuration mode cleanly on the daemon session.
type ConfigExitRequest struct {
	SessionID string `json:"session-id,omitempty"`
}

// ConfigExitResponse confirms configuration mode exit.
type ConfigExitResponse struct {
	Exited bool `json:"exited"`
}

// StreamOpenRequest opens a multiplexed server push stream.
type StreamOpenRequest struct {
	Kind    string `json:"kind"`
	Command string `json:"command,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
}

// StreamOpenResponse confirms stream admission and returns any initial snapshot.
type StreamOpenResponse struct {
	StreamID uint64          `json:"sid"`
	Kind     string          `json:"kind"`
	Snapshot json.RawMessage `json:"snapshot,omitempty"`
}

// StreamCloseRequest closes an active server push stream.
type StreamCloseRequest struct {
	StreamID uint64 `json:"sid"`
}

// StreamCloseResponse confirms stream closure.
type StreamCloseResponse struct {
	StreamID uint64 `json:"sid"`
	Closed   bool   `json:"closed"`
}

// PingRequest measures round-trip keepalive liveness.
type PingRequest struct {
	TimestampMs int64 `json:"timestamp-ms,omitempty"`
}

// PingResponse returns the echoed client timestamp and server Unix millisecond clock.
type PingResponse struct {
	TimestampMs  int64 `json:"timestamp-ms"`
	ServerTimeMs int64 `json:"server-time-ms"`
}

// PushData is the payload of a !<sid> data server push frame.
type PushData struct {
	StreamID uint64          `json:"sid"`
	Sequence uint64          `json:"seq"`
	Dropped  uint64          `json:"dropped,omitempty"`
	Payload  json.RawMessage `json:"payload"`
}

// PushEnd is the payload of a !<sid> end server push frame.
type PushEnd struct {
	StreamID uint64          `json:"sid"`
	Reason   string          `json:"reason"`
	Error    *OperErrPayload `json:"error,omitempty"`
}
