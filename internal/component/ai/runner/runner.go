// Design: docs/architecture/ai-assistant.md -- Fantasy streaming agent runner
// Detail: register.go -- init() registration into internal/component/ai
// Detail: providers.go -- registered Fantasy provider factories
// Detail: tools.go -- compact 7-tool bridge, masking, and UTF-8 output truncation

package runner

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"

	"charm.land/fantasy"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type fantasyRunner struct{}

// Run validates req, dials the laptop relay exclusively via req.DialContext,
// and streams one bounded Fantasy agent turn using the registered provider.
func (*fantasyRunner) Run(ctx context.Context, req ai.Request, emit func(ai.Event)) error {
	if ctx == nil {
		ctx = context.Background()
	}
	spec, limits, err := validateRequest(req)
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

	provider, err := spec.build(spec.baseURL, relayAPIKey, client)
	if err != nil {
		var problem, why textbuf.Buffer
		problem.Str("request ai could not initialize the ").Str(req.Provider).Str(" provider")
		why.Str("building the Fantasy ").Str(req.Provider).Str(" client over the SSH relay failed")
		return opererr.Wrap(
			err,
			problem.String(),
			why.String(),
			"verify the selected profile in ~/.config/ze/ai.conf and reconnect with 'ze cli --remote <host:port>'",
		)
	}

	model, err := provider.LanguageModel(turnCtx, req.Model)
	if err != nil {
		var why textbuf.Buffer
		why.Str("Fantasy rejected the model identifier for the ").Str(req.Provider).Str(" provider")
		return opererr.Wrap(
			err,
			"request ai could not select the requested model",
			why.String(),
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

	historyMsgs := convertHistoryMessages(req.History)
	_, err = agent.Stream(turnCtx, fantasy.AgentStreamCall{
		Prompt:   req.Prompt,
		Messages: historyMsgs,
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
		wrapped := wrapStreamError(turnCtx, req.Provider, err)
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

func validateRequest(req ai.Request) (providerSpec, ai.TurnLimits, error) {
	if req.DialContext == nil {
		return providerSpec{}, ai.TurnLimits{}, ai.InteractiveRequiredError()
	}
	if req.Tools == nil {
		return providerSpec{}, ai.TurnLimits{}, opererr.New(
			"request ai has no tool bridge",
			"the session cannot expose Ze reference, execution, or candidate tools without a ToolBridge",
			"reconnect interactively with 'ze cli --remote <host:port>' and run 'request ai prompt <text>' inside the session",
		)
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return providerSpec{}, ai.TurnLimits{}, opererr.New(
			"request ai prompt is empty",
			"a non-empty prompt is required to start an AI turn",
			"run 'request ai prompt <text>' with a question or configuration request",
		)
	}
	spec, ok := lookupProvider(req.Provider)
	if !ok {
		names := strings.Join(registeredProviderNames(), ", ")
		var problem, why, fix textbuf.Buffer
		problem.Str("request ai provider ").Quoted(req.Provider).Str(" is not supported")
		why.Str("this build supports only these providers over the SSH relay: ").Str(names)
		fix.Str("set 'type <provider>;' (one of: ").Str(names).Str(") in ~/.config/ze/ai.conf and reconnect with 'ze cli --remote <host:port>'")
		return providerSpec{}, ai.TurnLimits{}, opererr.New(problem.String(), why.String(), fix.String())
	}
	if err := validateModel(req.Model); err != nil {
		return providerSpec{}, ai.TurnLimits{}, err
	}
	if err := validateHistory(req.History); err != nil {
		return providerSpec{}, ai.TurnLimits{}, err
	}
	limits := ai.DefaultTurnLimits()
	if req.Limits != nil {
		limits = *req.Limits
	}
	if err := limits.Validate(); err != nil {
		return providerSpec{}, ai.TurnLimits{}, err
	}
	return spec, limits, nil
}

func validateHistory(history []ai.Message) error {
	if len(history) > ai.MaxChatMaxMessages {
		var problem, why, fix textbuf.Buffer
		problem.Str("request ai history exceeds ").Int(ai.MaxChatMaxMessages).Str(" messages")
		why.Str("conversation history contains ").Int(int64(len(history))).Str(" messages, above the maximum of ").Int(ai.MaxChatMaxMessages)
		fix.Str("trim oldest turns so history has at most ").Int(ai.MaxChatMaxMessages).Str(" messages")
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	totalBytes := 0
	for _, msg := range history {
		if len(msg.Content) > ai.MaxChatMaxBytes-totalBytes {
			var problem, why, fix textbuf.Buffer
			problem.Str("request ai history exceeds ").Int(ai.MaxChatMaxBytes).Str(" bytes")
			why.Str("conversation history content exceeds the maximum budget of ").Int(ai.MaxChatMaxBytes).Str(" bytes")
			fix.Str("trim oldest turns so total history content is at most ").Int(ai.MaxChatMaxBytes).Str(" bytes")
			return opererr.New(problem.String(), why.String(), fix.String())
		}
		totalBytes += len(msg.Content)
		switch msg.Role {
		case ai.RoleUser, ai.RoleAssistant:
		default:
			// Role is open from callers outside runner; refuse unknown values.
			var problem textbuf.Buffer
			problem.Str("request ai history role ").Quoted(string(msg.Role)).Str(" is not supported")
			return opererr.New(
				problem.String(),
				"conversation history entries must have role 'user' or 'assistant'",
				"pass only user and assistant turns in Request.History or reset the chat session",
			)
		}
	}
	return nil
}

func convertHistoryMessages(history []ai.Message) []fantasy.Message {
	if len(history) == 0 {
		return nil
	}
	msgs := make([]fantasy.Message, 0, len(history))
	for _, m := range history {
		switch m.Role {
		case ai.RoleUser:
			msgs = append(msgs, fantasy.NewUserMessage(m.Content))
		case ai.RoleAssistant:
			msgs = append(msgs, fantasy.Message{
				Role:    fantasy.MessageRoleAssistant,
				Content: []fantasy.MessagePart{fantasy.TextPart{Text: m.Content}},
			})
		default:
			panic("BUG: ai/runner: unvalidated history role " + string(m.Role))
		}
	}
	return msgs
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

func wrapStreamError(turnCtx context.Context, provider string, err error) error {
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
			"run 'request ai prompt <text>' again when ready",
		)
	}
	var why textbuf.Buffer
	why.Str("the upstream ").Str(provider).Str(" relay returned an error or closed the stream")
	return opererr.Wrap(
		err,
		"request ai stream failed",
		why.String(),
		"verify the active profile in ~/.config/ze/ai.conf and check reachability of the backend from your client host",
	)
}
