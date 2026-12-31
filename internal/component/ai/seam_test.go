// Design: docs/architecture/ai-assistant.md -- seam and non-interactive refusal tests

package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
)

type stubTestRunner struct{}

func (stubTestRunner) Run(_ context.Context, _ Request, _ func(Event)) error {
	return nil
}

// VALIDATES: RegisterRunner, RegisteredRunner, and ResetRunnerForTest manage
// the global runner seam safely and refuse nil or duplicate registrations.
// PREVENTS: silent runner overwrite, nil registration, or leaked global test state.
func TestRunnerRegistry(t *testing.T) {
	t.Cleanup(ResetRunnerForTest)
	ResetRunnerForTest()

	if got := RegisteredRunner(); got != nil {
		t.Fatalf("RegisteredRunner() = %v, want nil after reset", got)
	}

	assertPanicsWith := func(name, wantSubstr string, fn func()) {
		t.Helper()
		defer func() {
			r := recover()
			if r == nil {
				t.Fatalf("%s: expected panic containing %q, got none", name, wantSubstr)
			}
			msg, ok := r.(string)
			if !ok {
				t.Fatalf("%s: panic value = %#v, want string containing %q", name, r, wantSubstr)
			}
			if !strings.Contains(msg, wantSubstr) {
				t.Fatalf("%s: panic = %q, want substring %q", name, msg, wantSubstr)
			}
		}()
		fn()
	}

	assertPanicsWith("nil runner", "BUG: ai: nil runner", func() {
		RegisterRunner(nil)
	})

	runner := stubTestRunner{}
	RegisterRunner(runner)
	if got := RegisteredRunner(); got == nil {
		t.Fatal("RegisteredRunner() = nil after RegisterRunner")
	}

	assertPanicsWith("duplicate runner", "BUG: ai: runner already registered", func() {
		RegisterRunner(stubTestRunner{})
	})

	ResetRunnerForTest()
	if got := RegisteredRunner(); got != nil {
		t.Fatalf("RegisteredRunner() = %v, want nil after final reset", got)
	}
}

// VALIDATES: handleAIRequest returns AbsentFeatureError when no runner is
// registered and InteractiveRequiredError when a runner is registered.
// PREVENTS: silent success or unactionable error on non-interactive or !ze_ai surfaces.
func TestRequestAINonInteractiveSurfaceRefusal(t *testing.T) {
	t.Cleanup(ResetRunnerForTest)
	ResetRunnerForTest()

	resp, err := handleAIRequest(nil, command.ValidatedArgs{})
	if err != nil {
		t.Fatalf("handleAIRequest (absent) unexpected Go error: %v", err)
	}
	if resp == nil || resp.Status != plugin.StatusError {
		t.Fatalf("handleAIRequest (absent) = %#v, want StatusError response", resp)
	}
	if want := AbsentFeatureError().Error(); resp.Error != want {
		t.Fatalf("handleAIRequest (absent) error = %q, want %q", resp.Error, want)
	}

	RegisterRunner(stubTestRunner{})

	resp, err = handleAIRequest(nil, command.ValidatedArgs{})
	if err != nil {
		t.Fatalf("handleAIRequest (present) unexpected Go error: %v", err)
	}
	if resp == nil || resp.Status != plugin.StatusError {
		t.Fatalf("handleAIRequest (present) = %#v, want StatusError response", resp)
	}
	if want := InteractiveRequiredError().Error(); resp.Error != want {
		t.Fatalf("handleAIRequest (present) error = %q, want %q", resp.Error, want)
	}
}

// VALIDATES: handleAIRequest refuses request ai chat with AbsentFeatureError
// when no runner is registered and InteractiveRequiredError when a runner is
// registered.
// PREVENTS: silent success or unactionable error on non-interactive or !ze_ai
// invocations of ze-ai:chat.
func TestRequestAIChatNonInteractiveSurfaceRefusal(t *testing.T) {
	t.Cleanup(ResetRunnerForTest)
	ResetRunnerForTest()

	resp, err := handleAIRequest(nil, command.ValidatedArgs{})
	if err != nil {
		t.Fatalf("handleAIRequest chat (absent) unexpected Go error: %v", err)
	}
	if resp == nil || resp.Status != plugin.StatusError {
		t.Fatalf("handleAIRequest chat (absent) = %#v, want StatusError response", resp)
	}
	if want := AbsentFeatureError().Error(); resp.Error != want {
		t.Fatalf("handleAIRequest chat (absent) error = %q, want %q", resp.Error, want)
	}

	RegisterRunner(stubTestRunner{})

	resp, err = handleAIRequest(nil, command.ValidatedArgs{})
	if err != nil {
		t.Fatalf("handleAIRequest chat (present) unexpected Go error: %v", err)
	}
	if resp == nil || resp.Status != plugin.StatusError {
		t.Fatalf("handleAIRequest chat (present) = %#v, want StatusError response", resp)
	}
	if want := InteractiveRequiredError().Error(); resp.Error != want {
		t.Fatalf("handleAIRequest chat (present) error = %q, want %q", resp.Error, want)
	}
}
