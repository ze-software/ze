// Design: docs/architecture/ai-assistant.md -- request ai interactive view registration
// Related: model_ai.go -- streaming aiView and candidate-editor marshaling
// Related: view_registry.go -- client-side live-view registry
// Related: register_view_dashboard.go -- sibling view registration example

package cli

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/core/opererr"
)

// ViewKeyAI is the registry/factory key for the request ai command view.
// Consumers inject an AIFactory under this key via SetViewFactory so this
// package never imports internal/component/ai or charm.land/fantasy.
const ViewKeyAI = "ai"

// commandRequestAI is the command prefix the AI assistant view answers to.
const commandRequestAI = "request ai"

// AIEventKind classifies an event streamed from an injected AIFactory.
// It mirrors internal/component/ai.EventKind without importing that package.
type AIEventKind uint8

const (
	// AIEventUnspecified is the zero value and must not be emitted.
	AIEventUnspecified AIEventKind = iota
	// AIEventTextDelta carries an incremental chunk of assistant text.
	AIEventTextDelta
	// AIEventToolStart signals that the agent began invoking ToolName.
	AIEventToolStart
	// AIEventToolResult carries the capped result or summary for ToolName.
	AIEventToolResult
	// AIEventError reports a non-fatal or turn-ending error in Err.
	AIEventError
	// AIEventDone marks completion of the turn.
	AIEventDone
)

// AIEvent is a single streaming update emitted by an AIFactory.
type AIEvent struct {
	Kind     AIEventKind
	Text     string
	ToolName string
	Err      error
}

// AICandidateOps exposes session candidate-editor staging operations and
// interactive action-command confirmation to an injected AIFactory. Every
// callback marshals onto the Bubble Tea Update loop so the worker goroutine
// never touches Model or Editor directly.
type AICandidateOps struct {
	Set           func(ctx context.Context, stmt string) (string, error)
	Delete        func(ctx context.Context, stmt string) (string, error)
	Diff          func(ctx context.Context) (string, error)
	Validate      func(ctx context.Context) (string, error)
	ConfirmAction func(ctx context.Context, cmdline string) (bool, error)
}

// AIFactory runs one SSH-forwarded AI prompt turn, invoking candidate staging
// operations through candidate and streaming updates through emit.
type AIFactory func(ctx context.Context, prompt string, candidate AICandidateOps, emit func(AIEvent)) error

// aiFactory returns the injected AIFactory or an explicit operator error when
// none is registered or the stored value has the wrong type (fail-closed).
func (m *Model) aiFactory() (AIFactory, error) {
	raw, present := m.ViewFactory(ViewKeyAI)
	if !present {
		return nil, opererr.New(
			"request ai is unavailable in this session",
			"no AI session factory was attached to this CLI model",
			"connect interactively with 'ze cli --remote <host:port>' and an active profile in ~/.config/ze/ai.conf, then run 'request ai <prompt>'",
		)
	}
	f, ok := raw.(AIFactory)
	if !ok {
		return nil, opererr.New(
			"request ai is unavailable in this session",
			"the attached AI session factory has an unexpected type",
			"rebuild ze from a clean checkout and reconnect with 'ze cli --remote <host:port>'",
		)
	}
	return f, nil
}

func init() {
	RegisterView(viewSpec{
		key:     ViewKeyAI,
		prefix:  commandRequestAI,
		browser: func(_ *Model) []browserViewControl { return []browserViewControl{browserViewStopControl()} },
		start: func(m *Model, input string) tea.Cmd {
			return m.startAIView(input)
		},
	})
}
