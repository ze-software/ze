// Design: docs/architecture/ai-assistant.md -- Fantasy provider registry for SSH relay
// Detail: register.go -- calls registerDefaultProviders during init()
// Detail: runner.go -- dispatches provider construction via lookupProvider

package runner

import (
	"maps"
	"net/http"
	"slices"

	"charm.land/fantasy"
	"charm.land/fantasy/providers/anthropic"
	"charm.land/fantasy/providers/openai"
	"charm.land/fantasy/providers/openaicompat"

	"github.com/ze-software/ze/internal/component/ai"
)

const (
	relayOpenAIBaseURL    = "http://ze-ai-relay.invalid/v1"
	relayAnthropicBaseURL = "http://ze-ai-relay.invalid"
	relayAPIKey           = "relay"
)

type providerSpec struct {
	baseURL string
	build   func(baseURL, apiKey string, client *http.Client) (fantasy.Provider, error)
}

// providerRegistry maps ZE_AI_PROVIDER / ai.Provider* identifiers to Fantasy
// provider constructors. Populated only from register.go init(); read-only thereafter.
var providerRegistry = map[string]providerSpec{}

func registerDefaultProviders() {
	registerProvider(ai.ProviderOpenAICompat, providerSpec{
		baseURL: relayOpenAIBaseURL,
		build: func(baseURL, apiKey string, client *http.Client) (fantasy.Provider, error) {
			return openaicompat.New(
				openaicompat.WithBaseURL(baseURL),
				openaicompat.WithAPIKey(apiKey),
				openaicompat.WithHTTPClient(client),
			)
		},
	})
	registerProvider(ai.ProviderOpenAI, providerSpec{
		baseURL: relayOpenAIBaseURL,
		build: func(baseURL, apiKey string, client *http.Client) (fantasy.Provider, error) {
			return openai.New(
				openai.WithBaseURL(baseURL),
				openai.WithAPIKey(apiKey),
				openai.WithHTTPClient(client),
			)
		},
	})
	registerProvider(ai.ProviderAnthropic, providerSpec{
		baseURL: relayAnthropicBaseURL,
		build: func(baseURL, apiKey string, client *http.Client) (fantasy.Provider, error) {
			return anthropic.New(
				anthropic.WithBaseURL(baseURL),
				anthropic.WithAPIKey(apiKey),
				anthropic.WithHTTPClient(client),
			)
		},
	})
}

func registerProvider(name string, spec providerSpec) {
	if name == "" {
		panic("BUG: ai/runner: empty provider name")
	}
	if spec.baseURL == "" {
		panic("BUG: ai/runner: empty base URL for provider " + name)
	}
	if spec.build == nil {
		panic("BUG: ai/runner: nil builder for provider " + name)
	}
	if _, exists := providerRegistry[name]; exists {
		panic("BUG: ai/runner: provider already registered: " + name)
	}
	providerRegistry[name] = spec
}

func lookupProvider(name string) (providerSpec, bool) {
	spec, ok := providerRegistry[name]
	return spec, ok
}

func registeredProviderNames() []string {
	return slices.Sorted(maps.Keys(providerRegistry))
}
