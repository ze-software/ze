// Design: docs/architecture/ai-assistant.md -- ze_ai present build validation
//
//go:build ze_ssh && ze_ai

package hub

// VALIDATES: with both ze_ssh and ze_ai set, cmd/ze/hub/register_ai.go links
// internal/component/ai/runner and populates ai.RegisteredRunner().
// PREVENTS: a regression where ze_ai is set but the runner blank import is dropped.

import (
	"testing"

	"github.com/ze-software/ze/internal/component/ai"
)

func TestBuildTag_AI_PresentLinksAgent(t *testing.T) {
	if ai.RegisteredRunner() == nil {
		t.Fatal("ze_ssh && ze_ai build: ai.RegisteredRunner() is nil")
	}
}
