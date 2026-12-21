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

// VALIDATES: ValidateChatHistoryLimits and ChatHistory enforce max message and
// byte bounds, evict oldest user+assistant pairs cleanly, keep Messages()
// copy-safe, and retain a single oversized turn without panicking.
// PREVENTS: unbounded conversation memory growth, broken turn pairs, caller
// mutation of retained history, or panics on oversized single turns.
func TestChatHistoryBoundAndEviction(t *testing.T) {
	t.Run("ValidateChatHistoryLimits boundaries", func(t *testing.T) {
		cases := []struct {
			name        string
			maxMessages int
			maxBytes    int
			wantErr     bool
		}{
			{name: "max messages 1", maxMessages: 1, maxBytes: DefaultChatMaxBytes, wantErr: true},
			{name: "max messages 2", maxMessages: 2, maxBytes: DefaultChatMaxBytes, wantErr: false},
			{name: "max messages 200", maxMessages: 200, maxBytes: DefaultChatMaxBytes, wantErr: false},
			{name: "max messages 201", maxMessages: 201, maxBytes: DefaultChatMaxBytes, wantErr: true},
			{name: "max bytes 4095", maxMessages: DefaultChatMaxMessages, maxBytes: 4095, wantErr: true},
			{name: "max bytes 4096", maxMessages: DefaultChatMaxMessages, maxBytes: 4096, wantErr: false},
			{name: "max bytes 524288", maxMessages: DefaultChatMaxMessages, maxBytes: 524288, wantErr: false},
			{name: "max bytes 524289", maxMessages: DefaultChatMaxMessages, maxBytes: 524289, wantErr: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := ValidateChatHistoryLimits(tc.maxMessages, tc.maxBytes)
				if tc.wantErr && err == nil {
					t.Fatalf("ValidateChatHistoryLimits(%d, %d) = nil, want error", tc.maxMessages, tc.maxBytes)
				}
				if !tc.wantErr && err != nil {
					t.Fatalf("ValidateChatHistoryLimits(%d, %d) unexpected error: %v", tc.maxMessages, tc.maxBytes, err)
				}
			})
		}
	})

	t.Run("NewChatHistory rejects invalid limits", func(t *testing.T) {
		if _, err := NewChatHistory(1, DefaultChatMaxBytes); err == nil {
			t.Fatal("NewChatHistory(1, default) = nil error, want error")
		}
		if _, err := NewChatHistory(DefaultChatMaxMessages, 4095); err == nil {
			t.Fatal("NewChatHistory(default, 4095) = nil error, want error")
		}
	})

	t.Run("oldest pair eviction by message count", func(t *testing.T) {
		h, err := NewChatHistory(4, DefaultChatMaxBytes)
		if err != nil {
			t.Fatalf("NewChatHistory: %v", err)
		}
		if evicted := h.AppendTurn("u1", "a1"); evicted {
			t.Fatal("turn 1 unexpectedly evicted")
		}
		if evicted := h.AppendTurn("u2", "a2"); evicted {
			t.Fatal("turn 2 unexpectedly evicted")
		}
		if evicted := h.AppendTurn("u3", "a3"); !evicted {
			t.Fatal("turn 3 expected eviction")
		}
		if got := h.Len(); got != 4 {
			t.Fatalf("Len() = %d, want 4", got)
		}
		if got := h.Bytes(); got != len("u2a2u3a3") {
			t.Fatalf("Bytes() = %d, want %d", got, len("u2a2u3a3"))
		}
		msgs := h.Messages()
		want := []Message{
			{Role: RoleUser, Content: "u2"},
			{Role: RoleAssistant, Content: "a2"},
			{Role: RoleUser, Content: "u3"},
			{Role: RoleAssistant, Content: "a3"},
		}
		if len(msgs) != len(want) {
			t.Fatalf("Messages() len = %d, want %d", len(msgs), len(want))
		}
		for i := range want {
			if msgs[i] != want[i] {
				t.Fatalf("Messages()[%d] = %+v, want %+v", i, msgs[i], want[i])
			}
		}
	})

	t.Run("oldest pair eviction by bytes and oversized single turn", func(t *testing.T) {
		h, err := NewChatHistory(DefaultChatMaxMessages, MinChatMaxBytes)
		if err != nil {
			t.Fatalf("NewChatHistory: %v", err)
		}
		big := strings.Repeat("x", 2045) // 2047 bytes/turn: 2 turns = 4094 <= 4096, turn 3 adds 4 bytes = 4098 > 4096.
		if evicted := h.AppendTurn(big, "a1"); evicted {
			t.Fatal("turn 1 unexpectedly evicted")
		}
		if evicted := h.AppendTurn(big, "a2"); evicted {
			t.Fatal("turn 2 unexpectedly evicted")
		}
		if evicted := h.AppendTurn("u3", "a3"); !evicted {
			t.Fatal("turn 3 expected byte-cap eviction")
		}
		if h.Bytes() > MinChatMaxBytes {
			t.Fatalf("Bytes() = %d, want <= %d", h.Bytes(), MinChatMaxBytes)
		}
		msgs := h.Messages()
		if len(msgs) != 4 || msgs[0].Content != big || msgs[1].Content != "a2" || msgs[2].Content != "u3" || msgs[3].Content != "a3" {
			t.Fatalf("unexpected retained messages after byte eviction: %+v", msgs)
		}

		oversized := strings.Repeat("z", MinChatMaxBytes+500)
		if evicted := h.AppendTurn(oversized, "ok"); !evicted {
			t.Fatal("oversized turn expected eviction of prior turns")
		}
		if got := h.Len(); got != 2 {
			t.Fatalf("Len() after oversized turn = %d, want 2", got)
		}
		if got := h.Bytes(); got != len(oversized)+len("ok") {
			t.Fatalf("Bytes() after oversized turn = %d, want %d", got, len(oversized)+len("ok"))
		}
		msgs = h.Messages()
		if msgs[0].Role != RoleUser || msgs[0].Content != oversized || msgs[1].Role != RoleAssistant || msgs[1].Content != "ok" {
			t.Fatalf("oversized turn not retained cleanly: %+v", msgs)
		}
	})

	t.Run("Messages returns copy and Reset clears state", func(t *testing.T) {
		h, err := NewChatHistory(4, DefaultChatMaxBytes)
		if err != nil {
			t.Fatalf("NewChatHistory: %v", err)
		}
		h.AppendTurn("hello", "world")

		cp := h.Messages()
		cp[0].Content = "mutated"
		if got := h.Messages()[0].Content; got != "hello" {
			t.Fatalf("Messages() did not return copy: got %q, want %q", got, "hello")
		}

		h.Reset()
		if got := h.Len(); got != 0 {
			t.Fatalf("Len() after Reset = %d, want 0", got)
		}
		if got := h.Bytes(); got != 0 {
			t.Fatalf("Bytes() after Reset = %d, want 0", got)
		}
		if got := h.Messages(); got != nil {
			t.Fatalf("Messages() after Reset = %v, want nil", got)
		}
	})
}
