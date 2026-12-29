// Design: docs/contributing/running-commands.md -- session identity, and what each agent owns
package lepath

import (
	"path/filepath"
	"testing"

	"github.com/ze-software/ze/internal/core/env"
)

// runAs points the ambient harness identity at one session and, when agent is
// not empty, at one of its subagents, the way the pretool hook's prefix does.
func runAs(t *testing.T, session, agent string) {
	t.Helper()
	t.Setenv("CLAUDE_CODE_SESSION_ID", session)
	t.Setenv("ZE_AGENT_ID", agent)
	env.ResetCache()
	t.Cleanup(env.ResetCache)
}

func commitSessionAs(t *testing.T, root, session, agent string) string {
	t.Helper()
	runAs(t, session, agent)
	namespace, err := CommitSession(root, "")
	if err != nil {
		t.Fatalf("CommitSession as %s/%s: %v", session, agent, err)
	}
	return namespace
}

// VALIDATES: two subagents of one parent each get a commit namespace of their
// own, distinct from the parent's and from each other's, and the same agent
// keeps its namespace across calls.
// PREVENTS: siblings sharing one commit namespace and one debt file, which
// let one sibling's commit prune or be refused by another's state
// (plan/journal/concurrent-session-corruption.md, 2026-10-10).
func TestSiblingAgentsGetDistinctCommitSessions(t *testing.T) {
	root := t.TempDir()
	parent := commitSessionAs(t, root, "parent-sid", "")
	first := commitSessionAs(t, root, "parent-sid", "agent-one")
	second := commitSessionAs(t, root, "parent-sid", "agent-two")
	if first == second || first == parent || second == parent {
		t.Fatalf("namespaces parent=%s first=%s second=%s, want three distinct", parent, first, second)
	}
	if again := commitSessionAs(t, root, "parent-sid", "agent-one"); again != first {
		t.Fatalf("agent-one's namespace moved from %s to %s", first, again)
	}
	named, err := CommitSessionFor(root, "parent-sid", "agent-two")
	if err != nil || named != second {
		t.Fatalf("CommitSessionFor(agent-two) = %q, %v; want %s", named, err, second)
	}
}

// VALIDATES: an unsafe agent id and a harness id carrying the agent separator
// are refused rather than mapped to a namespace.
// PREVENTS: "../escape" naming a file outside tmp/, and "parent+x" posing as
// parent's subagent x.
func TestCommitSessionRefusesUnsafeAgentIdentity(t *testing.T) {
	root := t.TempDir()
	runAs(t, "parent-sid", "../escape")
	if _, err := CommitSession(root, ""); err == nil {
		t.Fatal("CommitSession accepted agent id ../escape")
	}
	if _, err := CommitSessionFor(root, "parent+x", ""); err == nil {
		t.Fatal("CommitSessionFor accepted a session id carrying the agent separator")
	}
	if _, err := CommitSessionFor(root, "parent", "x+y"); err == nil {
		t.Fatal("CommitSessionFor accepted an agent id carrying the agent separator")
	}
}

// VALIDATES: the (session, agent) encoding is injective. Session P-agent with
// agent x and session P with agent agent-x get distinct namespaces and distinct
// spec claim markers.
// PREVENTS: the round-1 defect of the "-agent-" separator, where both pairs
// encoded to P-agent-agent-x.
func TestAgentIdentityEncodingIsInjective(t *testing.T) {
	root := t.TempDir()
	lookalike := commitSessionAs(t, root, "P-agent", "x")
	own := commitSessionAs(t, root, "P", "agent-x")
	if lookalike == own {
		t.Fatalf("P-agent/x and P/agent-x share namespace %s", own)
	}
	first, err := SpecClaimMarker(root, "P-agent", "x")
	if err != nil {
		t.Fatal(err)
	}
	second, err := SpecClaimMarker(root, "P", "agent-x")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("P-agent/x and P/agent-x share spec claim marker %s", first)
	}
}

// VALIDATES: a marker name belongs to its session and to that session's
// agents, and to no session whose id merely ends the same way.
// PREVENTS: the reaper leaving a dead session's agent markers behind, or
// removing a live session's.
func TestMarkerOwnedByMatchesSessionAndItsAgentsOnly(t *testing.T) {
	cases := []struct {
		name, session string
		want          bool
	}{
		{".session-dead", "dead", true},
		{".session-dead+agent-one", "dead", true},
		{".lsp-loaded-dead+a1", "dead", true},
		{".session-undead", "dead", false},
		{".session-dead+agent-one", "agent-one", false},
		{".session-P-agent+x", "P", false},
		{".session-dead+../x", "dead", false},
	}
	for _, c := range cases {
		if got := MarkerOwnedBy(c.name, c.session); got != c.want {
			t.Errorf("MarkerOwnedBy(%q, %q) = %v, want %v", c.name, c.session, got, c.want)
		}
	}
}

// VALIDATES: an agent's spec claim marker is its own file beside its parent's.
// PREVENTS: one agent's claim overwriting a sibling's or the parent's.
func TestSpecClaimMarkerIsPerAgent(t *testing.T) {
	root := t.TempDir()
	marker := func(agent string) string {
		t.Helper()
		path, err := SpecClaimMarker(root, "parent-sid", agent)
		if err != nil {
			t.Fatalf("SpecClaimMarker(%q): %v", agent, err)
		}
		return path
	}
	parent := marker("")
	if parent != filepath.Join(root, "tmp", "session", ".session-parent-sid") {
		t.Fatalf("parent marker = %s", parent)
	}
	first := marker("agent-one")
	second := marker("agent-two")
	if _, err := SpecClaimMarker(root, "parent-sid", "../x"); err == nil {
		t.Fatal("SpecClaimMarker accepted agent id ../x")
	}
	if first == parent || first == second {
		t.Fatalf("markers parent=%s first=%s second=%s, want three distinct", parent, first, second)
	}
}

// VALIDATES: SessionCommitSession answers the main thread's namespace from a
// subagent as from the main thread, so an owner's RFC approval recorded by
// either is found by the other.
// PREVENTS: per-agent namespaces hiding an approval from the commit or the
// edit it authorizes.
func TestSessionCommitSessionIsTheMainThreadsFromAnyAgent(t *testing.T) {
	root := t.TempDir()
	parent := commitSessionAs(t, root, "parent-sid", "")
	runAs(t, "parent-sid", "agent-one")
	got, err := SessionCommitSession(root)
	if err != nil || got != parent {
		t.Fatalf("SessionCommitSession under an agent = %q, %v; want %s", got, err, parent)
	}
}

// VALIDATES: Antigravity sibling subagents share their parent's session id and
// SessionCommitSession through ANTIGRAVITY_SOURCE_METADATA.rootConversationId,
// while each subagent resolves its own Agent() id and distinct CommitSession
// and keeps ExplicitAgent() empty.
// PREVENTS: Antigravity subagents colliding on one commit namespace or missing
// their parent's shared session identity and owner approvals.
func TestAntigravitySubagentsShareRootSessionWithDistinctCommitNamespaces(t *testing.T) {
	root := t.TempDir()
	runAgy := func(convID, rootID string) {
		t.Helper()
		t.Setenv("CLAUDE_CODE_SESSION_ID", "")
		t.Setenv("ZE_AGENT_ID", "")
		t.Setenv("ANTIGRAVITY_CONVERSATION_ID", convID)
		t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"conversationId":"`+convID+`","rootConversationId":"`+rootID+`"}`)
		t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", "")
		env.ResetCache()
		t.Cleanup(env.ResetCache)
	}

	runAgy("agy-root", "agy-root")
	parentSession, err := ResolveSessionID(root)
	if err != nil || parentSession != "agy-root" {
		t.Fatalf("parent session = %q, %v; want agy-root", parentSession, err)
	}
	if agent, err := Agent(); err != nil || agent != "" {
		t.Fatalf("parent Agent() = %q, %v; want empty", agent, err)
	}
	parentNS, err := CommitSession(root, "")
	if err != nil {
		t.Fatalf("parent CommitSession: %v", err)
	}

	runAgy("agy-sub-1", "agy-root")
	if sid, err := ResolveSessionID(root); err != nil || sid != "agy-root" {
		t.Fatalf("sub-1 session = %q, %v; want agy-root", sid, err)
	}
	if explicit, err := ExplicitAgent(); err != nil || explicit != "" {
		t.Fatalf("sub-1 ExplicitAgent() = %q, %v; want empty", explicit, err)
	}
	if agent, err := Agent(); err != nil || agent != "agy-sub-1" {
		t.Fatalf("sub-1 Agent() = %q, %v; want agy-sub-1", agent, err)
	}
	sub1NS, err := CommitSession(root, "")
	if err != nil {
		t.Fatalf("sub-1 CommitSession: %v", err)
	}
	if sharedNS, err := SessionCommitSession(root); err != nil || sharedNS != parentNS {
		t.Fatalf("sub-1 SessionCommitSession = %q, %v; want %s", sharedNS, err, parentNS)
	}

	runAgy("agy-sub-2", "agy-root")
	sub2NS, err := CommitSession(root, "")
	if err != nil {
		t.Fatalf("sub-2 CommitSession: %v", err)
	}
	if sub1NS == parentNS || sub2NS == parentNS || sub1NS == sub2NS {
		t.Fatalf("namespaces parent=%s sub1=%s sub2=%s, want three distinct", parentNS, sub1NS, sub2NS)
	}

	// Same shared session when ANTIGRAVITY_SOURCE_METADATA is absent and
	// ANTIGRAVITY_ROOT_CONVERSATION_ID supplies the parent conversation id.
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-sub-env")
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", "")
	t.Setenv("ANTIGRAVITY_ROOT_CONVERSATION_ID", "agy-root")
	env.ResetCache()
	if sid, err := ResolveSessionID(root); err != nil || sid != "agy-root" {
		t.Fatalf("env-fallback session = %q, %v; want agy-root", sid, err)
	}
	if agent, err := Agent(); err != nil || agent != "agy-sub-env" {
		t.Fatalf("env-fallback Agent() = %q, %v; want agy-sub-env", agent, err)
	}
	if sharedNS, err := SessionCommitSession(root); err != nil || sharedNS != parentNS {
		t.Fatalf("env-fallback SessionCommitSession = %q, %v; want %s", sharedNS, err, parentNS)
	}
	subEnvNS, err := CommitSession(root, "")
	if err != nil {
		t.Fatalf("env-fallback CommitSession: %v", err)
	}
	if subEnvNS == parentNS || subEnvNS == sub1NS || subEnvNS == sub2NS {
		t.Fatalf("env-fallback namespace %s collided with %s/%s/%s", subEnvNS, parentNS, sub1NS, sub2NS)
	}
}
