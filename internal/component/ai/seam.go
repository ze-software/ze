// Design: docs/architecture/ai-assistant.md -- always-on zero-Fantasy AI runner seam
// Related: register.go -- always-on ze-ai:request RPC stub
// Related: runner/register.go -- opt-in ze_ai Fantasy runner registration

// Package ai defines the always-on, zero-Fantasy seam between Ze's command
// dispatcher and the opt-in ze_ai agent runner in internal/component/ai/runner.
package ai

import (
	"context"
	"net"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
)

// EventKind classifies an event emitted by a Runner during one AI turn.
type EventKind uint8

const (
	// EventUnspecified is the zero value and must not be emitted.
	EventUnspecified EventKind = iota
	// EventTextDelta carries an incremental chunk of assistant text.
	EventTextDelta
	// EventToolStart signals that the agent began invoking ToolName.
	EventToolStart
	// EventToolResult carries the capped result or summary for ToolName.
	EventToolResult
	// EventError reports a non-fatal or turn-ending error in Err.
	EventError
	// EventDone marks completion of the turn.
	EventDone
)

// Event is a single streaming update emitted by Runner.Run.
type Event struct {
	Kind     EventKind
	Text     string
	ToolName string
	Err      error
}

// ToolBridge exposes the compact fixed tool set to a Runner without coupling
// the runner to CLI, command, or skill package internals.
type ToolBridge interface {
	Reference(ctx context.Context, query string) (string, error)
	ShowSkill(ctx context.Context, name string) (string, error)
	Execute(ctx context.Context, cmdline string) (string, error)
	CandidateSet(ctx context.Context, stmt string) (string, error)
	CandidateDelete(ctx context.Context, stmt string) (string, error)
	CandidateDiff(ctx context.Context) (string, error)
	CandidateValidate(ctx context.Context) (string, error)
}

// Request describes one SSH-forwarded AI prompt turn. DialContext opens a
// reverse SSH channel to the engineer's laptop relay; credentials and base URLs
// never cross into this struct.
type Request struct {
	Prompt      string
	Provider    string
	Model       string
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
	Tools       ToolBridge
}

// Runner executes one SSH-forwarded AI prompt turn and emits streaming events.
type Runner interface {
	Run(ctx context.Context, req Request, emit func(Event)) error
}

var (
	runnerMu         sync.RWMutex
	registeredRunner Runner
)

// RegisterRunner installs the process-wide AI runner from init(). Calling it
// with nil or registering twice is a Ze defect and panics.
// Safe for concurrent use.
func RegisterRunner(r Runner) {
	if r == nil {
		panic("BUG: ai: nil runner")
	}
	runnerMu.Lock()
	defer runnerMu.Unlock()
	if registeredRunner != nil {
		panic("BUG: ai: runner already registered")
	}
	registeredRunner = r
}

// RegisteredRunner returns the installed AI runner, or nil when this binary
// was built without the ze_ai tag.
// Safe for concurrent use.
func RegisteredRunner() Runner {
	runnerMu.RLock()
	defer runnerMu.RUnlock()
	return registeredRunner
}

// ResetRunnerForTest clears the registered AI runner for test cleanup.
// Tests MUST restore or clear global state via t.Cleanup(ai.ResetRunnerForTest).
func ResetRunnerForTest() {
	runnerMu.Lock()
	defer runnerMu.Unlock()
	registeredRunner = nil
}

// AbsentFeatureError returns the operator-facing refusal used when a build
// omits the opt-in ze_ai runner.
func AbsentFeatureError() *opererr.Error {
	return opererr.New(
		"request ai is unavailable in this build of ze",
		"the opt-in ze_ai agent runner is not compiled into this binary",
		`rebuild ze with ze_ai added to -tags (for example: go build -tags "... ze_ai" ./cmd/ze)`,
	)
}

// InteractiveRequiredError returns the operator-facing refusal used when
// request ai is invoked outside an interactive ze cli SSH session with AI
// forwarding enabled.
func InteractiveRequiredError() *opererr.Error {
	return opererr.New(
		"request ai requires an interactive ze cli SSH session with AI forwarding",
		"the router holds no LLM credentials or outbound connection; prompts run only over a client-forwarded ze-ai-forward@ze-software.com SSH channel",
		"connect interactively with 'ze cli --remote <host:port>' and an active profile in ~/.config/ze/ai.conf, then run 'request ai <prompt>' inside that session",
	)
}
