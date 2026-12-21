// Design: docs/architecture/ai-assistant.md -- opt-in ze_ai Fantasy runner registration
// Detail: runner.go -- fantasyRunner validation and streaming agent execution
// Detail: tools.go -- compact 7-tool bridge, secret masking, and output cap
// Related: ../seam.go -- Runner interface and RegisterRunner seam
// Related: ../../../../cmd/ze/hub/register_ai.go -- ze_ssh && ze_ai blank import gate

// Package runner registers the opt-in charm.land/fantasy agent runner into
// internal/component/ai. It carries no //go:build tag and declares no YANG
// schema, RPC, plugin, or command registrar; cmd/ze/hub/register_ai.go gates
// whether it links into a ze binary.
package runner

import "github.com/ze-software/ze/internal/component/ai"

const (
	relayBaseURL         = "http://ze-ai-relay.invalid/v1"
	relayAPIKey          = "relay"
	providerOpenAICompat = "openai-compatible"
)

func init() {
	ai.RegisterRunner(&fantasyRunner{})
}
