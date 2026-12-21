// Design: docs/architecture/ai-assistant.md -- opt-in ze_ai Fantasy runner
// Related: ../seam.go -- Runner interface and RegisterRunner seam
// Related: ../../../../cmd/ze/hub/register_ai.go -- ze_ssh && ze_ai blank import gate

// Package runner registers the opt-in charm.land/fantasy agent runner into
// internal/component/ai. It carries no //go:build tag and declares no YANG
// schema, RPC, plugin, or command registrar; cmd/ze/hub/register_ai.go gates
// whether it links into a ze binary.
package runner

import (
	"context"
	"net/http"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/openaicompat"

	"github.com/ze-software/ze/internal/component/ai"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	relayBaseURL = "http://ze-ai-relay.invalid/v1"
	relayAPIKey  = "relay"
)

func init() {
	ai.RegisterRunner(&stubRunner{})
}

type stubRunner struct{}

// Run validates the reverse-channel dialer and constructs the Fantasy
// openaicompat agent against it. The full tool loop lands in Phase 3.
func (*stubRunner) Run(ctx context.Context, req ai.Request, _ func(ai.Event)) error {
	if req.DialContext == nil {
		return ai.InteractiveRequiredError()
	}

	client := &http.Client{
		Transport: &http.Transport{
			DialContext: req.DialContext,
		},
	}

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

	model, err := provider.LanguageModel(ctx, req.Model)
	if err != nil {
		return opererr.Wrap(
			err,
			"request ai could not select the requested model",
			"Fantasy rejected the model identifier for the openaicompat provider",
			"set a valid model in ~/.config/ze/ai.conf or pass --ai-model <model> to 'ze cli'",
		)
	}

	_ = fantasy.NewAgent(model)

	return opererr.New(
		"request ai agent loop is not yet implemented",
		"Phase 1 wires the opt-in ze_ai seam and Fantasy openaicompat constructor; the tool loop lands in Phase 3",
		"wait for the Phase 3 implementation before running live prompts",
	)
}
