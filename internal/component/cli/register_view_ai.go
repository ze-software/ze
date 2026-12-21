// Design: docs/architecture/ai-assistant.md -- request ai interactive view registration
// Related: view_registry.go -- client-side live-view registry
// Related: register_view_dashboard.go -- sibling view registration example

package cli

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ze-software/ze/internal/core/opererr"
)

// ViewKeyAI is the registry/factory key for the request ai command view.
// Consumers inject an AIFactory under this key via SetViewFactory so this
// package never imports internal/component/ai or charm.land/fantasy.
const ViewKeyAI = "ai"

// commandRequestAI is the command prefix the AI assistant view answers to.
const commandRequestAI = "request ai"

// AIFactory runs one SSH-forwarded AI prompt turn and returns its rendered
// result or an operator error.
type AIFactory func(ctx context.Context, prompt string) (string, error)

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
			factory, err := m.aiFactory()
			// refuse-by-default: guards openTypedView -- the refusal is shown by setError; a nil tea.Cmd asks Bubble Tea for no follow-up, it is not an answer.
			if err != nil {
				m.setError(err)
				return nil
			}
			prompt := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(input), commandRequestAI))
			_, err = factory(m.dispatch.ctx, prompt)
			// refuse-by-default: guards openTypedView -- the refusal is shown by setError; a nil tea.Cmd asks Bubble Tea for no follow-up, it is not an answer.
			if err != nil {
				m.setError(err)
				return nil
			}
			return nil
		},
	})
}
