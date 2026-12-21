// Design: docs/architecture/ai-assistant.md -- Fantasy runner, compact tool bridge, and limits tests

package runner

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"charm.land/fantasy"

	"github.com/ze-software/ze/internal/component/ai"
)

type fakeToolBridge struct {
	mu           sync.Mutex
	refOutput    string
	skillOutput  string
	execOutput   string
	execCommands []string
	setStmts     []string
	delStmts     []string
	diffOutput   string
	validateOut  string
}

func (b *fakeToolBridge) Reference(_ context.Context, _ string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.refOutput, nil
}

func (b *fakeToolBridge) ShowSkill(_ context.Context, _ string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.skillOutput, nil
}

func (b *fakeToolBridge) Execute(_ context.Context, cmdline string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.execCommands = append(b.execCommands, cmdline)
	return b.execOutput, nil
}

func (b *fakeToolBridge) CandidateSet(_ context.Context, stmt string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.setStmts = append(b.setStmts, stmt)
	return "staged: " + stmt, nil
}

func (b *fakeToolBridge) CandidateDelete(_ context.Context, stmt string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.delStmts = append(b.delStmts, stmt)
	return "deleted: " + stmt, nil
}

func (b *fakeToolBridge) CandidateDiff(_ context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.diffOutput, nil
}

func (b *fakeToolBridge) CandidateValidate(_ context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.validateOut, nil
}

// TestCompactToolBridgeOutputCapAndMasking verifies all 7 tool names, reads
// through ze_reference/show_skill/ze_execute, secret redaction, and UTF-8-safe
// truncation within ToolOutputMaxBytes.
//
// VALIDATES: AC-4 -- compact 7-tool bridge contract, masking, and output cap.
// PREVENTS: missing tools, leaked passwords/tokens/MD5 keys, invalid UTF-8
// truncation cuts, or output exceeding ToolOutputMaxBytes.
func TestCompactToolBridgeOutputCapAndMasking(t *testing.T) {
	secretSample := "password super-secret-pw\n" +
		"Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.secret\n" + // secret-scan: allow
		"md5 my-md5-key\n" +
		"auth-key \"my-auth-key\"\n" +
		"api_key=sk-test-12345\n" + // secret-scan: allow
		"token tok-xyz-999\n" + // secret-scan: allow
		"public-key ssh-ed25519\n"
	longUTF8 := strings.Repeat("é", 600) // 1200 bytes of 2-byte UTF-8 runes

	bridge := &fakeToolBridge{
		refOutput:   "reference ok",
		skillOutput: "skill ok",
		execOutput:  secretSample + longUTF8,
	}

	var events []ai.Event
	tools := buildTools(bridge, ai.MinToolOutputMaxBytes, func(ev ai.Event) {
		events = append(events, ev)
	})

	wantNames := []string{
		"ze_reference",
		"show_skill",
		"ze_execute",
		"candidate_set",
		"candidate_delete",
		"candidate_diff",
		"candidate_validate",
	}
	gotNames := make([]string, 0, len(tools))
	byName := make(map[string]fantasy.AgentTool, len(tools))
	for _, tool := range tools {
		name := tool.Info().Name
		gotNames = append(gotNames, name)
		byName[name] = tool
	}
	if !slices.Equal(gotNames, wantNames) {
		t.Fatalf("tool names = %v, want %v", gotNames, wantNames)
	}

	refResp, err := byName["ze_reference"].Run(t.Context(), fantasy.ToolCall{ID: "1", Name: "ze_reference", Input: `{"query":"bgp"}`})
	if err != nil {
		t.Fatalf("ze_reference Run: %v", err)
	}
	if refResp.Content != "reference ok" {
		t.Errorf("ze_reference content = %q, want reference ok", refResp.Content)
	}

	skillResp, err := byName["show_skill"].Run(t.Context(), fantasy.ToolCall{ID: "2", Name: "show_skill", Input: `{"name":"ze"}`})
	if err != nil {
		t.Fatalf("show_skill Run: %v", err)
	}
	if skillResp.Content != "skill ok" {
		t.Errorf("show_skill content = %q, want skill ok", skillResp.Content)
	}

	execResp, err := byName["ze_execute"].Run(t.Context(), fantasy.ToolCall{ID: "3", Name: "ze_execute", Input: `{"command":"show bgp"}`})
	if err != nil {
		t.Fatalf("ze_execute Run: %v", err)
	}
	if len(execResp.Content) > ai.MinToolOutputMaxBytes {
		t.Fatalf("ze_execute len = %d, want <= %d", len(execResp.Content), ai.MinToolOutputMaxBytes)
	}
	if !utf8.ValidString(execResp.Content) {
		t.Fatal("truncated output is not valid UTF-8")
	}
	if !strings.Contains(execResp.Content, "[truncated at 1024 bytes]") {
		t.Errorf("truncated output missing truncation marker: %q", execResp.Content)
	}
	for _, leaked := range []string{"super-secret-pw", "eyJhbGciOiJIUzI1NiJ9.secret", "my-md5-key", "my-auth-key", "sk-test-12345", "tok-xyz-999"} {
		if strings.Contains(execResp.Content, leaked) {
			t.Errorf("secret %q leaked in tool output: %q", leaked, execResp.Content)
		}
	}
	if !strings.Contains(execResp.Content, "public-key ssh-ed25519") {
		t.Errorf("non-secret public-key identifier was unexpectedly redacted: %q", execResp.Content)
	}
	if len(events) != 6 {
		t.Errorf("emitted %d events, want 6 (start+result for 3 tool calls)", len(events))
	}
}

// TestCandidateToolsNeverAutoCommit runs a live Fantasy openaicompat agent
// against a fake SSE server issuing candidate_set, candidate_validate, and
// candidate_diff calls, proving changes stay staged and commit is never called.
//
// VALIDATES: AC-5 -- strict staging-only invariant and full event streaming.
// PREVENTS: automatic commit calls or missing EventToolStart/Result/TextDelta/Done.
func TestCandidateToolsNeverAutoCommit(t *testing.T) {
	var turn atomic.Int32
	sseServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // drain request body
		step := turn.Add(1)
		switch step {
		case 1:
			writeSSEToolCall(w, "call_1", "candidate_set", `{"statement":"system host-name edge-01"}`)
		case 2:
			writeSSEToolCall(w, "call_2", "candidate_validate", `{}`)
		case 3:
			writeSSEToolCall(w, "call_3", "candidate_diff", `{}`)
		default:
			writeSSEText(w, "Staged host-name change. Review show config diff and run commit.")
		}
	}))
	t.Cleanup(sseServer.Close)

	bridge := &fakeToolBridge{
		validateOut: "valid",
		diffOutput:  "+ system host-name edge-01;",
	}

	var mu sync.Mutex
	var events []ai.Event
	r := &fantasyRunner{}
	err := r.Run(t.Context(), ai.Request{
		Prompt:      "Set hostname to edge-01",
		Provider:    ai.ProviderOpenAICompat,
		Model:       "qwen2.5:32b",
		DialContext: dialTestServer(sseServer),
		Tools:       bridge,
	}, func(ev ai.Event) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	bridge.mu.Lock()
	execCmds := slices.Clone(bridge.execCommands)
	setStmts := slices.Clone(bridge.setStmts)
	bridge.mu.Unlock()

	for _, cmd := range execCmds {
		if strings.Contains(strings.ToLower(cmd), "commit") {
			t.Fatalf("agent executed commit command: %q", cmd)
		}
	}
	if !slices.Equal(setStmts, []string{"system host-name edge-01"}) {
		t.Fatalf("staged statements = %v, want [system host-name edge-01]", setStmts)
	}

	var sawToolStart, sawToolResult, sawTextDelta, sawDone bool
	var streamedText strings.Builder
	for _, ev := range events {
		switch ev.Kind {
		case ai.EventToolStart:
			sawToolStart = true
		case ai.EventToolResult:
			sawToolResult = true
		case ai.EventTextDelta:
			sawTextDelta = true
			streamedText.WriteString(ev.Text)
		case ai.EventDone:
			sawDone = true
		case ai.EventUnspecified, ai.EventError:
			t.Errorf("unexpected event: %+v", ev)
		}
	}
	if !sawToolStart {
		t.Error("missing EventToolStart")
	}
	if !sawToolResult {
		t.Error("missing EventToolResult")
	}
	if !sawTextDelta {
		t.Error("missing EventTextDelta")
	}
	if !sawDone {
		t.Error("missing EventDone")
	}
	if !strings.Contains(streamedText.String(), "Staged host-name change") {
		t.Errorf("streamed text = %q, want staged guidance", streamedText.String())
	}
}

// TestAgentStepAndDeadlineCaps covers TurnLimits and model boundary validation,
// MaxSteps termination against an endless tool-call SSE server, and clean abort
// on short context deadline against a stalled SSE server.
//
// VALIDATES: AC-6 -- bounded agent steps, byte caps, model validation, and deadline cancel.
// PREVENTS: runaway tool loops, unbounded turns, or hung goroutines on stalled relays.
func TestAgentStepAndDeadlineCaps(t *testing.T) {
	t.Run("TurnLimits Validate boundaries", func(t *testing.T) {
		valid := ai.DefaultTurnLimits()
		cases := []struct {
			name    string
			limits  ai.TurnLimits
			wantErr bool
		}{
			{name: "max steps 0", limits: ai.TurnLimits{MaxSteps: 0, ToolOutputMaxBytes: valid.ToolOutputMaxBytes, TurnDeadline: valid.TurnDeadline}, wantErr: true},
			{name: "max steps 1", limits: ai.TurnLimits{MaxSteps: 1, ToolOutputMaxBytes: valid.ToolOutputMaxBytes, TurnDeadline: valid.TurnDeadline}, wantErr: false},
			{name: "max steps 50", limits: ai.TurnLimits{MaxSteps: 50, ToolOutputMaxBytes: valid.ToolOutputMaxBytes, TurnDeadline: valid.TurnDeadline}, wantErr: false},
			{name: "max steps 51", limits: ai.TurnLimits{MaxSteps: 51, ToolOutputMaxBytes: valid.ToolOutputMaxBytes, TurnDeadline: valid.TurnDeadline}, wantErr: true},
			{name: "output bytes 1023", limits: ai.TurnLimits{MaxSteps: valid.MaxSteps, ToolOutputMaxBytes: 1023, TurnDeadline: valid.TurnDeadline}, wantErr: true},
			{name: "output bytes 1024", limits: ai.TurnLimits{MaxSteps: valid.MaxSteps, ToolOutputMaxBytes: 1024, TurnDeadline: valid.TurnDeadline}, wantErr: false},
			{name: "output bytes 262144", limits: ai.TurnLimits{MaxSteps: valid.MaxSteps, ToolOutputMaxBytes: 262144, TurnDeadline: valid.TurnDeadline}, wantErr: false},
			{name: "output bytes 262145", limits: ai.TurnLimits{MaxSteps: valid.MaxSteps, ToolOutputMaxBytes: 262145, TurnDeadline: valid.TurnDeadline}, wantErr: true},
			{name: "deadline 4s", limits: ai.TurnLimits{MaxSteps: valid.MaxSteps, ToolOutputMaxBytes: valid.ToolOutputMaxBytes, TurnDeadline: 4 * time.Second}, wantErr: true},
			{name: "deadline 5s", limits: ai.TurnLimits{MaxSteps: valid.MaxSteps, ToolOutputMaxBytes: valid.ToolOutputMaxBytes, TurnDeadline: 5 * time.Second}, wantErr: false},
			{name: "deadline 600s", limits: ai.TurnLimits{MaxSteps: valid.MaxSteps, ToolOutputMaxBytes: valid.ToolOutputMaxBytes, TurnDeadline: 600 * time.Second}, wantErr: false},
			{name: "deadline 601s", limits: ai.TurnLimits{MaxSteps: valid.MaxSteps, ToolOutputMaxBytes: valid.ToolOutputMaxBytes, TurnDeadline: 601 * time.Second}, wantErr: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.limits.Validate()
				if tc.wantErr && err == nil {
					t.Fatalf("Validate(%+v) = nil, want error", tc.limits)
				}
				if !tc.wantErr && err != nil {
					t.Fatalf("Validate(%+v) unexpected error: %v", tc.limits, err)
				}
			})
		}
	})

	t.Run("validateModel boundaries", func(t *testing.T) {
		cases := []struct {
			name    string
			model   string
			wantErr bool
		}{
			{name: "empty", model: "", wantErr: true},
			{name: "len 1", model: "q", wantErr: false},
			{name: "len 128", model: strings.Repeat("m", 128), wantErr: false},
			{name: "len 129", model: strings.Repeat("m", 129), wantErr: true},
			{name: "newline", model: "bad\nmodel", wantErr: true},
			{name: "nul", model: "bad\x00model", wantErr: true},
			{name: "del", model: "bad\x7fmodel", wantErr: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				err := validateModel(tc.model)
				if tc.wantErr && err == nil {
					t.Fatalf("validateModel(%q) = nil, want error", tc.model)
				}
				if !tc.wantErr && err != nil {
					t.Fatalf("validateModel(%q) unexpected error: %v", tc.model, err)
				}
			})
		}
	})

	t.Run("stops at MaxSteps=2", func(t *testing.T) {
		var calls atomic.Int32
		loopServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // drain request body
			n := calls.Add(1)
			id := "loop_call_" + string('0'+n)
			writeSSEToolCall(w, id, "candidate_diff", `{}`)
		}))
		t.Cleanup(loopServer.Close)

		limits := ai.TurnLimits{
			MaxSteps:           2,
			ToolOutputMaxBytes: 1024,
			TurnDeadline:       10 * time.Second,
		}
		r := &fantasyRunner{}
		err := r.Run(t.Context(), ai.Request{
			Prompt:      "Keep checking diff",
			Provider:    ai.ProviderOpenAICompat,
			Model:       "qwen2.5:32b",
			DialContext: dialTestServer(loopServer),
			Tools:       &fakeToolBridge{diffOutput: "no diff"},
			Limits:      &limits,
		}, nil)
		if err != nil {
			t.Fatalf("Run with MaxSteps=2: %v", err)
		}
		if got := calls.Load(); got != 2 {
			t.Fatalf("LLM call count = %d, want 2", got)
		}
	})

	t.Run("aborts cleanly on short deadline", func(t *testing.T) {
		handlerDone := make(chan struct{})
		stallServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(handlerDone)
			_, _ = io.Copy(io.Discard, r.Body) //nolint:errcheck // drain request body
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
		}))
		t.Cleanup(stallServer.Close)

		turnCtx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
		defer cancel()

		limits := ai.TurnLimits{
			MaxSteps:           2,
			ToolOutputMaxBytes: 1024,
			TurnDeadline:       ai.MinTurnDeadline,
		}
		var sawError atomic.Bool
		r := &fantasyRunner{}
		err := r.Run(turnCtx, ai.Request{
			Prompt:      "Wait forever",
			Provider:    ai.ProviderOpenAICompat,
			Model:       "qwen2.5:32b",
			DialContext: dialTestServer(stallServer),
			Tools:       &fakeToolBridge{},
			Limits:      &limits,
		}, func(ev ai.Event) {
			if ev.Kind == ai.EventError {
				sawError.Store(true)
			}
		})
		if err == nil {
			t.Fatal("Run returned nil on canceled/timed-out request, want error")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("error = %v, want context.DeadlineExceeded in chain", err)
		}
		if !sawError.Load() {
			t.Error("expected EventError to be emitted on deadline")
		}
		select {
		case <-handlerDone:
		case <-time.After(5 * time.Second):
			t.Fatal("server handler did not unblock after deadline cancellation")
		}
	})
}

// TestProviderRegistryDispatch verifies all registered providers dispatch
// through providerRegistry to the expected relay URL paths, forward multi-turn
// Request.History messages, and refuse unknown providers and history roles.
//
// VALIDATES: Spec 2 Phase 1 -- provider registry dispatch and multi-turn history forwarding.
// PREVENTS: broken provider registration, wrong SDK base-URL paths, dropped
// conversation history on follow-up turns, or accepted unknown providers/roles.
func TestProviderRegistryDispatch(t *testing.T) {
	wantProviders := []string{
		ai.ProviderAnthropic,
		ai.ProviderOpenAI,
		ai.ProviderOpenAICompat,
	}
	if got := registeredProviderNames(); !slices.Equal(got, wantProviders) {
		t.Fatalf("registeredProviderNames() = %v, want %v", got, wantProviders)
	}

	cases := []struct {
		name     string
		provider string
		model    string
		wantPath string
		wantText string
		respond  func(w http.ResponseWriter, text string)
	}{
		{
			name:     "openai-compatible",
			provider: ai.ProviderOpenAICompat,
			model:    "qwen2.5:32b",
			wantPath: "/v1/chat/completions",
			wantText: "ok from openaicompat",
			respond:  writeSSEText,
		},
		{
			name:     "openai",
			provider: ai.ProviderOpenAI,
			model:    "gpt-4o-mini",
			wantPath: "/v1/chat/completions",
			wantText: "ok from openai",
			respond:  writeSSEText,
		},
		{
			name:     "anthropic",
			provider: ai.ProviderAnthropic,
			model:    "claude-sonnet-4-6",
			wantPath: "/v1/messages",
			wantText: "ok from anthropic",
			respond:  writeAnthropicSSEText,
		},
	}

	history := []ai.Message{
		{Role: ai.RoleUser, Content: "prior question"},
		{Role: ai.RoleAssistant, Content: "prior answer"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath string
			var gotBody string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.Path
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
				gotBody = string(raw)
				tc.respond(w, tc.wantText)
			}))
			t.Cleanup(srv.Close)

			var streamed strings.Builder
			var sawDone bool
			r := &fantasyRunner{}
			err := r.Run(t.Context(), ai.Request{
				Prompt:      "follow-up question",
				Provider:    tc.provider,
				Model:       tc.model,
				History:     history,
				DialContext: dialTestServer(srv),
				Tools:       &fakeToolBridge{},
			}, func(ev ai.Event) {
				if ev.Kind == ai.EventTextDelta {
					streamed.WriteString(ev.Text)
				}
				if ev.Kind == ai.EventDone {
					sawDone = true
				}
			})
			if err != nil {
				t.Fatalf("Run(%s): %v", tc.provider, err)
			}
			if gotPath != tc.wantPath {
				t.Fatalf("request path = %q, want %q", gotPath, tc.wantPath)
			}
			for _, want := range []string{"prior question", "prior answer", "follow-up question"} {
				if !strings.Contains(gotBody, want) {
					t.Errorf("request body missing %q: %s", want, gotBody)
				}
			}
			if !strings.Contains(streamed.String(), tc.wantText) {
				t.Errorf("streamed text = %q, want %q", streamed.String(), tc.wantText)
			}
			if !sawDone {
				t.Error("missing EventDone")
			}
		})
	}

	t.Run("refuses unknown provider", func(t *testing.T) {
		var dialed atomic.Bool
		r := &fantasyRunner{}
		err := r.Run(t.Context(), ai.Request{
			Prompt:   "hello",
			Provider: "unsupported-llm",
			Model:    "test-model",
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				dialed.Store(true)
				return nil, errors.New("should not dial")
			},
			Tools: &fakeToolBridge{},
		}, nil)
		if err == nil {
			t.Fatal("Run with unknown provider = nil, want error")
		}
		if dialed.Load() {
			t.Fatal("unexpected dial attempt for unknown provider")
		}
		for _, name := range wantProviders {
			if !strings.Contains(err.Error(), name) {
				t.Errorf("unknown provider error %q does not list registered provider %q", err.Error(), name)
			}
		}
	})

	t.Run("refuses unknown history role", func(t *testing.T) {
		var dialed atomic.Bool
		r := &fantasyRunner{}
		err := r.Run(t.Context(), ai.Request{
			Prompt:   "hello",
			Provider: ai.ProviderOpenAICompat,
			Model:    "qwen2.5:32b",
			History:  []ai.Message{{Role: ai.Role("system"), Content: "inject"}},
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				dialed.Store(true)
				return nil, errors.New("should not dial")
			},
			Tools: &fakeToolBridge{},
		}, nil)
		if err == nil {
			t.Fatal("Run with unknown history role = nil, want error")
		}
		if dialed.Load() {
			t.Fatal("unexpected dial attempt for unknown history role")
		}
		if !strings.Contains(err.Error(), "system") {
			t.Errorf("unknown role error = %q, want mention of 'system'", err.Error())
		}
	})

	t.Run("refuses history exceeding message count bound", func(t *testing.T) {
		var dialed atomic.Bool
		tooMany := make([]ai.Message, ai.MaxChatMaxMessages+1)
		for i := range tooMany {
			role := ai.RoleUser
			if i%2 == 1 {
				role = ai.RoleAssistant
			}
			tooMany[i] = ai.Message{Role: role, Content: "x"}
		}
		r := &fantasyRunner{}
		err := r.Run(t.Context(), ai.Request{
			Prompt:   "hello",
			Provider: ai.ProviderOpenAICompat,
			Model:    "qwen2.5:32b",
			History:  tooMany,
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				dialed.Store(true)
				return nil, errors.New("should not dial")
			},
			Tools: &fakeToolBridge{},
		}, nil)
		if err == nil {
			t.Fatal("Run with oversized history count = nil, want error")
		}
		if dialed.Load() {
			t.Fatal("unexpected dial attempt for oversized history count")
		}
		if !strings.Contains(err.Error(), "200") {
			t.Errorf("oversized history count error = %q, want mention of max 200", err.Error())
		}
	})

	t.Run("refuses history exceeding byte bound", func(t *testing.T) {
		var dialed atomic.Bool
		oversized := []ai.Message{
			{Role: ai.RoleUser, Content: strings.Repeat("a", ai.MaxChatMaxBytes)},
			{Role: ai.RoleAssistant, Content: "b"},
		}
		r := &fantasyRunner{}
		err := r.Run(t.Context(), ai.Request{
			Prompt:   "hello",
			Provider: ai.ProviderOpenAICompat,
			Model:    "qwen2.5:32b",
			History:  oversized,
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				dialed.Store(true)
				return nil, errors.New("should not dial")
			},
			Tools: &fakeToolBridge{},
		}, nil)
		if err == nil {
			t.Fatal("Run with oversized history bytes = nil, want error")
		}
		if dialed.Load() {
			t.Fatal("unexpected dial attempt for oversized history bytes")
		}
		if !strings.Contains(err.Error(), "524288") {
			t.Errorf("oversized history bytes error = %q, want mention of max 524288", err.Error())
		}
	})
}

func writeAnthropicSSEText(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)

	writeEvent := func(event string, payload any) {
		raw, _ := json.Marshal(payload)                      //nolint:errcheck // static map payload in test fixture
		_, _ = io.WriteString(w, "event: "+event+"\ndata: ") //nolint:errcheck // test SSE fixture
		_, _ = w.Write(raw)                                  //nolint:errcheck // test SSE fixture
		_, _ = io.WriteString(w, "\n\n")                     //nolint:errcheck // test SSE fixture
	}

	writeEvent("message_start", map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"id":            "msg_test",
			"type":          "message",
			"role":          "assistant",
			"content":       []any{},
			"model":         "claude-sonnet-4-6",
			"stop_reason":   nil,
			"stop_sequence": nil,
			"usage": map[string]any{
				"input_tokens":  10,
				"output_tokens": 1,
			},
		},
	})
	writeEvent("content_block_start", map[string]any{
		"type":          "content_block_start",
		"index":         0,
		"content_block": map[string]any{"type": "text", "text": ""},
	})
	writeEvent("content_block_delta", map[string]any{
		"type":  "content_block_delta",
		"index": 0,
		"delta": map[string]any{"type": "text_delta", "text": text},
	})
	writeEvent("content_block_stop", map[string]any{
		"type":  "content_block_stop",
		"index": 0,
	})
	writeEvent("message_delta", map[string]any{
		"type":  "message_delta",
		"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": 4},
	})
	writeEvent("message_stop", map[string]any{
		"type": "message_stop",
	})
	if flusher != nil {
		flusher.Flush()
	}
}

func dialTestServer(srv *httptest.Server) func(context.Context, string, string) (net.Conn, error) {
	addr := srv.Listener.Addr().String()
	var d net.Dialer
	return func(ctx context.Context, network, _ string) (net.Conn, error) {
		return d.DialContext(ctx, network, addr)
	}
}

func writeSSEToolCall(w http.ResponseWriter, callID, name, argsJSON string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)

	chunk := map[string]any{
		"id":      "chatcmpl-" + callID,
		"object":  "chat.completion.chunk",
		"created": 1700000000,
		"model":   "qwen2.5:32b",
		"choices": []map[string]any{
			{
				"index": 0,
				"delta": map[string]any{
					"role": "assistant",
					"tool_calls": []map[string]any{
						{
							"index": 0,
							"id":    callID,
							"type":  "function",
							"function": map[string]any{
								"name":      name,
								"arguments": argsJSON,
							},
						},
					},
				},
				"finish_reason": nil,
			},
		},
	}
	finish := map[string]any{
		"id":      "chatcmpl-" + callID,
		"object":  "chat.completion.chunk",
		"created": 1700000000,
		"model":   "qwen2.5:32b",
		"choices": []map[string]any{
			{
				"index":         0,
				"delta":         map[string]any{},
				"finish_reason": "tool_calls",
			},
		},
	}
	writeSSEJSON(w, chunk)
	writeSSEJSON(w, finish)
	_, _ = io.WriteString(w, "data: [DONE]\n\n") //nolint:errcheck // test SSE fixture
	if flusher != nil {
		flusher.Flush()
	}
}

func writeSSEText(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)

	chunk := map[string]any{
		"id":      "chatcmpl-text",
		"object":  "chat.completion.chunk",
		"created": 1700000000,
		"model":   "qwen2.5:32b",
		"choices": []map[string]any{
			{
				"index": 0,
				"delta": map[string]any{
					"role":    "assistant",
					"content": text,
				},
				"finish_reason": nil,
			},
		},
	}
	finish := map[string]any{
		"id":      "chatcmpl-text",
		"object":  "chat.completion.chunk",
		"created": 1700000000,
		"model":   "qwen2.5:32b",
		"choices": []map[string]any{
			{
				"index":         0,
				"delta":         map[string]any{},
				"finish_reason": "stop",
			},
		},
	}
	writeSSEJSON(w, chunk)
	writeSSEJSON(w, finish)
	_, _ = io.WriteString(w, "data: [DONE]\n\n") //nolint:errcheck // test SSE fixture
	if flusher != nil {
		flusher.Flush()
	}
}

func writeSSEJSON(w http.ResponseWriter, payload any) {
	raw, _ := json.Marshal(payload)    //nolint:errcheck // static map payload in test fixture
	_, _ = io.WriteString(w, "data: ") //nolint:errcheck // test SSE fixture
	_, _ = w.Write(raw)                //nolint:errcheck // test SSE fixture
	_, _ = io.WriteString(w, "\n\n")   //nolint:errcheck // test SSE fixture
}
