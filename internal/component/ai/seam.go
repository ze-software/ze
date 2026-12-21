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
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// Turn limit and model bounds enforced by Request validation and AI runners.
const (
	MinMaxSteps               = 1
	DefaultMaxSteps           = 12
	MaxMaxSteps               = 50
	MinToolOutputMaxBytes     = 1024
	DefaultToolOutputMaxBytes = 32768
	MaxToolOutputMaxBytes     = 262144
	MinTurnDeadline           = 5 * time.Second
	DefaultTurnDeadline       = 120 * time.Second
	MaxTurnDeadline           = 600 * time.Second
	MaxModelBytes             = 128
)

// TurnLimits bounds one AI prompt turn: LLM steps, tool output bytes, and
// wall-clock deadline.
type TurnLimits struct {
	MaxSteps           int
	ToolOutputMaxBytes int
	TurnDeadline       time.Duration
}

// DefaultTurnLimits returns the default bounds applied when Request.Limits is nil.
func DefaultTurnLimits() TurnLimits {
	return TurnLimits{
		MaxSteps:           DefaultMaxSteps,
		ToolOutputMaxBytes: DefaultToolOutputMaxBytes,
		TurnDeadline:       DefaultTurnDeadline,
	}
}

// Validate checks that every limit falls within its declared minimum and maximum.
func (l TurnLimits) Validate() error {
	if l.MaxSteps < MinMaxSteps {
		return rangeError("max steps", int64(l.MaxSteps), MinMaxSteps, MaxMaxSteps, "steps")
	}
	if l.MaxSteps > MaxMaxSteps {
		return rangeError("max steps", int64(l.MaxSteps), MinMaxSteps, MaxMaxSteps, "steps")
	}
	if l.ToolOutputMaxBytes < MinToolOutputMaxBytes {
		return rangeError("tool output max bytes", int64(l.ToolOutputMaxBytes), MinToolOutputMaxBytes, MaxToolOutputMaxBytes, "bytes")
	}
	if l.ToolOutputMaxBytes > MaxToolOutputMaxBytes {
		return rangeError("tool output max bytes", int64(l.ToolOutputMaxBytes), MinToolOutputMaxBytes, MaxToolOutputMaxBytes, "bytes")
	}
	if l.TurnDeadline < MinTurnDeadline {
		return durationRangeError(l.TurnDeadline)
	}
	if l.TurnDeadline > MaxTurnDeadline {
		return durationRangeError(l.TurnDeadline)
	}
	return nil
}

func rangeError(name string, got, minVal, maxVal int64, unit string) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str("request ai ").Str(name).Byte(' ').Int(got).Str(" is out of range")
	why.Str(name).Str(" must be between ").Int(minVal).Str(" and ").Int(maxVal).Byte(' ').Str(unit)
	fix.Str("set ").Str(name).Str(" to a value from ").Int(minVal).Str(" to ").Int(maxVal)
	return opererr.New(problem.String(), why.String(), fix.String())
}

func durationRangeError(got time.Duration) *opererr.Error {
	var problem, why, fix textbuf.Buffer
	problem.Str("request ai turn deadline ").Str(got.String()).Str(" is out of range")
	why.Str("turn deadline must be between ").Str(MinTurnDeadline.String()).Str(" and ").Str(MaxTurnDeadline.String())
	fix.Str("set turn deadline between ").Str(MinTurnDeadline.String()).Str(" and ").Str(MaxTurnDeadline.String())
	return opererr.New(problem.String(), why.String(), fix.String())
}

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
// never cross into this struct. When Limits is nil, runners apply
// DefaultTurnLimits().
type Request struct {
	Prompt      string
	Provider    string
	Model       string
	DialContext func(ctx context.Context, network, addr string) (net.Conn, error)
	Tools       ToolBridge
	Limits      *TurnLimits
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
