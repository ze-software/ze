// Design: docs/architecture/ai-assistant.md -- Fantasy openaicompat streaming agent runner
// Detail: register.go -- init() registration into internal/component/ai
// Detail: tools.go -- compact 7-tool bridge, masking, and UTF-8 output truncation

package runner

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/openaicompat"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type fantasyRunner struct{}

// Run validates req, dials the laptop relay exclusively via req.DialContext,
// and streams one bounded Fantasy openaicompat agent turn.
func (*fantasyRunner) Run(ctx context.Context, req ai.Request, emit func(ai.Event)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	limits, err := validateRequest(req)
	if err != nil {
		return err
	}

	turnCtx, cancel := context.WithTimeout(ctx, limits.TurnDeadline)
	defer cancel()

	// Do not set http.Client.Timeout: streaming SSE responses are bounded by
	// turnCtx so long-lived streams are not truncated prematurely.
	transport := &http.Transport{DialContext: req.DialContext}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}

	provider, err := openaicompat.New(
		openaicompat.WithBaseURL(relayBaseURL),
		openaicompat.WithAPIKey(relayAPIKey),
		openaicompat.WithHTTPClient(client),
	)
	if err != nil {
		return opererr.Wrap(
			err,
			"request ai could not initialize the OpenAI-compatible provider",
			"building the Fantasy openaicompat client over the SSH relay failed",
			"verify the selected profile in ~/.config/ze/ai.conf and reconnect with 'ze cli --remote <host:port>'",
		)
	}

	model, err := provider.LanguageModel(turnCtx, req.Model)
	if err != nil {
		return opererr.Wrap(
			err,
			"request ai could not select the requested model",
			"Fantasy rejected the model identifier for the openaicompat provider",
			"set a valid model in ~/.config/ze/ai.conf or pass --ai-model <model> to 'ze cli'",
		)
	}

	var emitMu sync.Mutex
	var errEmitted bool
	safeEmit := func(ev ai.Event) {
		if emit == nil {
			return
		}
		emitMu.Lock()
		defer emitMu.Unlock()
		if ev.Kind == ai.EventError {
			errEmitted = true
		}
		emit(ev)
	}

	tools := buildTools(req.Tools, limits.ToolOutputMaxBytes, safeEmit)
	agent := fantasy.NewAgent(
		model,
		fantasy.WithSystemPrompt(systemPrompt),
		fantasy.WithTools(tools...),
	)

	_, err = agent.Stream(turnCtx, fantasy.AgentStreamCall{
		Prompt:   req.Prompt,
		StopWhen: []fantasy.StopCondition{fantasy.StepCountIs(limits.MaxSteps)},
		OnTextDelta: func(_, text string) error {
			safeEmit(ai.Event{Kind: ai.EventTextDelta, Text: text})
			return nil
		},
		OnError: func(streamErr error) {
			safeEmit(ai.Event{Kind: ai.EventError, Err: streamErr})
		},
	})
	if err != nil {
		wrapped := wrapStreamError(turnCtx, err)
		emitMu.Lock()
		alreadyEmitted := errEmitted
		emitMu.Unlock()
		if !alreadyEmitted {
			safeEmit(ai.Event{Kind: ai.EventError, Err: wrapped})
		}
		return wrapped
	}

	safeEmit(ai.Event{Kind: ai.EventDone})
	return nil
}

func validateRequest(req ai.Request) (ai.TurnLimits, error) {
	if req.DialContext == nil {
		return ai.TurnLimits{}, ai.InteractiveRequiredError()
	}
	if req.Tools == nil {
		return ai.TurnLimits{}, opererr.New(
			"request ai has no tool bridge",
			"the session cannot expose Ze reference, execution, or candidate tools without a ToolBridge",
			"reconnect interactively with 'ze cli --remote <host:port>' and run 'request ai <prompt>' inside the session",
		)
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return ai.TurnLimits{}, opererr.New(
			"request ai prompt is empty",
			"a non-empty prompt is required to start an AI turn",
			"run 'request ai <prompt>' with a question or configuration request",
		)
	}
	if req.Provider != providerOpenAICompat {
		var problem textbuf.Buffer
		return ai.TurnLimits{}, opererr.New(
			problem.Str("request ai provider ").Quoted(req.Provider).Str(" is not supported").String(),
			"this build supports only the "+providerOpenAICompat+" provider over the SSH relay",
			"set 'type "+providerOpenAICompat+";' in ~/.config/ze/ai.conf and reconnect with 'ze cli --remote <host:port>'",
		)
	}
	if err := validateModel(req.Model); err != nil {
		return ai.TurnLimits{}, err
	}
	limits := ai.DefaultTurnLimits()
	if req.Limits != nil {
		limits = *req.Limits
	}
	if err := limits.Validate(); err != nil {
		return ai.TurnLimits{}, err
	}
	return limits, nil
}

func validateModel(model string) error {
	if model == "" {
		return opererr.New(
			"request ai model is empty",
			"a model identifier between 1 and 128 bytes is required",
			"set 'model \"<model>\";' in ~/.config/ze/ai.conf or pass --ai-model <model> to 'ze cli'",
		)
	}
	if len(model) > ai.MaxModelBytes {
		var problem textbuf.Buffer
		return opererr.New(
			problem.Str("request ai model exceeds ").Int(ai.MaxModelBytes).Str(" bytes").String(),
			"model identifiers longer than 128 bytes are rejected",
			"set a shorter model name in ~/.config/ze/ai.conf or pass --ai-model <model> to 'ze cli'",
		)
	}
	for i := range len(model) {
		b := model[i]
		if b < 0x20 {
			return modelControlCharError()
		}
		if b == 0x7f {
			return modelControlCharError()
		}
	}
	return nil
}

func modelControlCharError() *opererr.Error {
	return opererr.New(
		"request ai model contains a control character",
		"model identifiers must contain only printable characters without ASCII control bytes",
		"fix the model value in ~/.config/ze/ai.conf or pass --ai-model <model> to 'ze cli'",
	)
}

func wrapStreamError(turnCtx context.Context, err error) error {
	ctxErr := turnCtx.Err()
	if errors.Is(ctxErr, context.DeadlineExceeded) {
		return opererr.Wrap(
			ctxErr,
			"request ai turn timed out",
			"the turn reached its deadline before the model finished responding",
			"narrow your prompt or check the upstream LLM relay health on your client host",
		)
	}
	if errors.Is(ctxErr, context.Canceled) {
		return opererr.Wrap(
			ctxErr,
			"request ai turn was canceled",
			"the turn ended because the session or operator canceled the request",
			"run 'request ai <prompt>' again when ready",
		)
	}
	return opererr.Wrap(
		err,
		"request ai stream failed",
		"the upstream OpenAI-compatible relay returned an error or closed the stream",
		"verify the active profile in ~/.config/ze/ai.conf and check reachability of the backend from your client host",
	)
}
