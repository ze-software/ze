package lepath

import (
	"strconv"
	"strings"
	"testing"
)

// TestSessionIDLengthIsBounded pins the one length bound every consumer of a
// session or agent id shares: the Bash hook's identity check, the claim
// markers, the commit namespace and the subagent start text all ask
// safeSessionID, so an id one of them accepts is an id all of them can carry
// whole.
// VALIDATES: an id of sessionIDLengthMax bytes is accepted by safeSessionID,
// ValidSessionID and ValidAgentID, and one byte more is refused by all three.
// PREVENTS: an id the start text would cut being printed as an identity line
// the Bash hook refuses.
func TestSessionIDLengthIsBounded(t *testing.T) {
	longest := strings.Repeat("a", sessionIDLengthMax)
	over := longest + "a"
	for _, check := range []struct {
		name  string
		valid func(string) bool
	}{
		{"safeSessionID", safeSessionID},
		{"ValidSessionID", ValidSessionID},
		{"ValidAgentID", ValidAgentID},
	} {
		if !check.valid(longest) {
			t.Errorf("%s refused an id of %d bytes, the bound", check.name, len(longest))
		}
		if check.valid(over) {
			t.Errorf("%s accepted an id of %d bytes, past the bound", check.name, len(over))
		}
	}
	if _, err := AgentFingerprint(longest, over); err == nil {
		t.Error("AgentFingerprint accepted an over-long agent id")
	}
	if _, err := AgentFingerprint(over, longest); err == nil {
		t.Error("AgentFingerprint accepted an over-long session id")
	}
	// The two ids at the bound, joined into the longest name this package
	// composes from them, still fit one file name.
	fingerprint, err := AgentFingerprint(longest, longest)
	if err != nil {
		t.Fatal(err)
	}
	if name := commitSessionPrefix + fingerprint; len(name) > 255 {
		t.Errorf("commit namespace file name is %d bytes, past a file name's 255", len(name))
	}
}

// TestIDRuleStatesTheBound pins the sentence every refusal of an id quotes.
// VALIDATES: IDRule names the characters safeSessionID accepts and states its
// length bound with the number sessionIDLengthMax holds.
// PREVENTS: a refusal of an over-long id that states only the character set,
// a rule the refused id satisfies.
func TestIDRuleStatesTheBound(t *testing.T) {
	rule := IDRule()
	for _, want := range []string{"letters, digits, '.', '_' and '-'", "at most " + strconv.Itoa(sessionIDLengthMax) + " bytes"} {
		if !strings.Contains(rule, want) {
			t.Errorf("IDRule() = %q, missing %q", rule, want)
		}
	}
}

// VALIDATES: sessionIDFromContext recognizes ANTIGRAVITY_CONVERSATION_ID and
// CODEX_THREAD_ID behind CLAUDE_CODE_SESSION_ID, and refuses unsafe values.
// PREVENTS: Antigravity or Codex sessions falling back to unpinned or collided
// session identities when their harness exports a conversation or thread ID.
func TestSessionIDFromContextReadsAntigravityAndCodex(t *testing.T) {
	process := fixtureSessionProcess{pid: 30, parents: map[int]int{30: 1}}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "")
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", "")
	t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", "")
	t.Setenv("CODEX_THREAD_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ACCESS_TOKEN", "")

	t.Setenv("CODEX_THREAD_ID", "codex-thread-1")
	id, err := sessionIDFromContext(process)
	if err != nil || id != "codex-thread-1" {
		t.Fatalf("codex thread = %q, %v; want codex-thread-1", id, err)
	}

	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-conv-1")
	id, err = sessionIDFromContext(process)
	if err != nil || id != "agy-conv-1" {
		t.Fatalf("antigravity conversation = %q, %v; want agy-conv-1", id, err)
	}

	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "../escape")
	if _, err := sessionIDFromContext(process); err == nil {
		t.Fatal("unsafe ANTIGRAVITY_CONVERSATION_ID was accepted")
	}
}

// VALIDATES: Antigravity subagents resolve rootConversationId from
// ANTIGRAVITY_SOURCE_METADATA as their shared harness session id, while a main
// thread (rootConversationId equal to ANTIGRAVITY_CONVERSATION_ID or absent)
// keeps its own conversation id, and malformed or unsafe metadata is refused.
// PREVENTS: Antigravity subagents writing review artifacts or session state
// under a separate session id that their parent session cannot read.
func TestAntigravitySourceMetadataResolvesRootSessionAndRefusesBadValues(t *testing.T) {
	process := fixtureSessionProcess{pid: 30, parents: map[int]int{30: 1}}
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", "")
	t.Setenv("CODEX_THREAD_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ACCESS_TOKEN", "")

	t.Run("main thread keeps conversation id", func(t *testing.T) {
		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-root-1")
		t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"conversationId":"agy-root-1","rootConversationId":"agy-root-1"}`)
		id, err := sessionIDFromContext(process)
		if err != nil || id != "agy-root-1" {
			t.Fatalf("main thread session = %q, %v; want agy-root-1", id, err)
		}
	})

	t.Run("subagent shares rootConversationId", func(t *testing.T) {
		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-sub-1")
		t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"conversationId":"agy-sub-1","rootConversationId":"agy-root-1"}`)
		id, err := sessionIDFromContext(process)
		if err != nil || id != "agy-root-1" {
			t.Fatalf("subagent session = %q, %v; want agy-root-1", id, err)
		}
	})

	t.Run("missing rootConversationId falls back to conversation id", func(t *testing.T) {
		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-only-1")
		t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"conversationId":"agy-only-1"}`)
		id, err := sessionIDFromContext(process)
		if err != nil || id != "agy-only-1" {
			t.Fatalf("fallback session = %q, %v; want agy-only-1", id, err)
		}
	})

	t.Run("malformed metadata is refused", func(t *testing.T) {
		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-sub-1")
		t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{not-json`)
		if _, err := sessionIDFromContext(process); err == nil {
			t.Fatal("malformed ANTIGRAVITY_SOURCE_METADATA was accepted")
		}
	})

	t.Run("unsafe rootConversationId is refused", func(t *testing.T) {
		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-sub-1")
		t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"rootConversationId":"../escape"}`)
		if _, err := sessionIDFromContext(process); err == nil {
			t.Fatal("unsafe rootConversationId was accepted")
		}
	})

	t.Run("ANTIGRAVITY_ROOT_CONVERSATION_ID fallback", func(t *testing.T) {
		t.Setenv("ANTIGRAVITY_SOURCE_METADATA", "")

		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-root-env")
		t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", "agy-root-env")
		id, err := sessionIDFromContext(process)
		if err != nil || id != "agy-root-env" {
			t.Fatalf("main thread via root env = %q, %v; want agy-root-env", id, err)
		}

		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-sub-env")
		t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", "agy-root-env")
		id, err = sessionIDFromContext(process)
		if err != nil || id != "agy-root-env" {
			t.Fatalf("subagent via root env = %q, %v; want agy-root-env", id, err)
		}

		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-sub-env")
		t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", "../escape")
		if _, err := sessionIDFromContext(process); err == nil {
			t.Fatal("unsafe ANTIGRAVITY_ROOT_CONVERSATION_ID was accepted")
		}
	})
}

// VALIDATES: sessionCLIAncestor finds Claude, Codex, and Antigravity
// (antigravity/agy) ancestor processes when pinning minted session IDs.
// PREVENTS: Codex and Antigravity sessions pinning to the wrong ancestor PID
// and losing PID-pin liveness protection.
func TestSessionCLIAncestorRecognizesClaudeCodexAndAntigravity(t *testing.T) {
	for _, row := range []struct {
		name string
		comm string
		argv []string
	}{
		{"claude", "claude", []string{"/usr/bin/claude"}},
		{"codex", "codex", []string{"/opt/homebrew/bin/codex", "agents"}},
		{"antigravity", "antigravity", []string{"/opt/homebrew/Caskroom/antigravity-cli/1.5.18/antigravity"}},
		{"agy", "agy", []string{"/opt/homebrew/bin/agy"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			process := fixtureSessionProcess{
				pid:       30,
				parents:   map[int]int{30: 20, 20: 10, 10: 1},
				commByPID: map[int]string{30: "le", 20: row.comm, 10: "zsh"},
				argv:      map[int][]string{30: {"le"}, 20: row.argv, 10: {"zsh"}},
			}
			if got := sessionCLIAncestor(process); got != 20 {
				t.Errorf("sessionCLIAncestor(%s) = %d, want 20", row.name, got)
			}
		})
	}
}
