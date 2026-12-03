package spec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/le/le/human/humantest"
)

func TestReviewRoundSixNeedsAProductDefectAndOwnerAuthorization(t *testing.T) {
	humantest.Streams(t, "terminal")
	// VALIDATES: round 6 requires both bounds to be lifted independently.
	// PREVENTS: a session authorizing its own unbounded review loop or using the
	// owner's words without naming what the extra product pass found.
	root := reviewFixture(t)
	base := reviewRecord{Spec: "demo", Verdict: "clean", Rounds: 6, Files: []string{"pkg/a.go"}, Model: "claude-opus-5", SessionID: "session"}
	_, err := recordReview(root, base)
	if err == nil {
		t.Fatal("missing rounds reason was accepted")
	}
	if !strings.Contains(err.Error(), "rounds reason") {
		t.Fatalf("missing reason error = %v", err)
	}
	base.RoundsReason = "round 5 found a guard that fails open"
	_, err = recordReview(root, base)
	if err == nil {
		t.Fatal("missing owner authorization was accepted")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "authorization") {
		t.Fatalf("missing authorization error = %v", err)
	}
	base.OwnerAuthorised = "Thomas asked for one more pass"
	artifact, err := recordReview(root, base)
	if err != nil {
		t.Fatalf("recordReview: %v", err)
	}
	if artifact.Rounds != 6 {
		t.Fatalf("artifact rounds = %d", artifact.Rounds)
	}
	if artifact.OwnerAuthorised == "" {
		t.Fatalf("artifact = %#v", artifact)
	}
}

func TestReviewRoundBoundaryAcceptsFiveAndRejectsZero(t *testing.T) {
	// VALIDATES: five rounds is the last unqualified review count and zero
	// cannot claim that a review ran.
	// PREVENTS: moving either side of the review-round boundary by one.
	root := reviewFixture(t)
	request := reviewRecord{
		Spec: "demo", Verdict: "clean", Files: []string{"pkg/a.go"},
		Model: "claude-opus-5", SessionID: "session",
	}
	if _, err := recordReview(root, request); err == nil {
		t.Fatal("zero review rounds were accepted")
	}
	request.Rounds = 5
	if _, err := recordReview(root, request); err != nil {
		t.Fatalf("five review rounds: %v", err)
	}
}

func TestReviewArtifactIsSessionScopedAndDetectsAStaleFile(t *testing.T) {
	// VALIDATES: recording pins the exact file bytes under one session ID and a
	// later edit blocks that session's check.
	// PREVENTS: same-spec sessions sharing evidence or post-review edits riding a
	// clean verdict.
	root := reviewFixture(t)
	request := reviewRecord{
		Spec: "plan/post-release/engineering/spec-demo.md", Verdict: "clean", Rounds: 1,
		Files: []string{"pkg/a.go"}, Model: "claude-opus-5", SessionID: "session-a",
		Now: time.Date(2026, 8, 27, 12, 0, 0, 0, time.UTC),
	}
	artifact, err := recordReview(root, request)
	if err != nil {
		t.Fatalf("recordReview: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(artifact.Path), "tmp/review/demo-session-a.md") {
		t.Fatalf("artifact path = %s", artifact.Path)
	}
	other, err := CheckReview(root, "demo", "session-b", []string{"pkg/a.go"})
	if err != nil {
		t.Fatalf("other-session check: %v", err)
	}
	if !other.Blocked {
		t.Fatalf("other-session check = %#v, want blocked", other)
	}
	if other.Reason != "missing" {
		t.Fatalf("other-session check = %#v, want missing", other)
	}
	if err := os.WriteFile(filepath.Join(root, "pkg", "a.go"), []byte("package a\nfunc B() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale, err := CheckReview(root, "demo", "session-a", []string{"pkg/a.go"})
	if err != nil {
		t.Fatalf("stale check: %v", err)
	}
	if !stale.Blocked {
		t.Fatalf("stale check = %#v, want blocked", stale)
	}
	if stale.Reason != "stale" {
		t.Fatalf("stale check = %#v, want stale", stale)
	}
}

func TestRunningModelSkipsSidechainMessages(t *testing.T) {
	// VALIDATES: the last main-thread model wins even when a later subagent line
	// names a different model.
	// PREVENTS: a helper model answering for the session that spawned it.
	path := filepath.Join(t.TempDir(), "session.jsonl")
	body := "{\"message\":{\"model\":\"claude-opus-5\"}}\n" +
		"{\"isSidechain\":true,\"message\":{\"model\":\"claude-sonnet-4\"}}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := RunningModel(path); got != "claude-opus-5" {
		t.Fatalf("RunningModel = %q", got)
	}
}

func TestRunningModelSkipsSyntheticMessages(t *testing.T) {
	// VALIDATES: a later main-thread message Claude Code wrote itself, whose
	// model is "<synthetic>", does not answer for the session; the last model
	// that wrote a message does.
	// PREVENTS: `./le spec review record` writing model=<synthetic> into the
	// artifact header, whose ">" ends the comment early, so `./le commit create`
	// refuses the closure with "review artifact has no valid ze-review header".
	path := filepath.Join(t.TempDir(), "session.jsonl")
	body := "{\"message\":{\"model\":\"claude-opus-5\"}}\n" +
		"{\"message\":{\"model\":\"<synthetic>\"}}\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := RunningModel(path); got != "claude-opus-5" {
		t.Fatalf("RunningModel = %q, want claude-opus-5", got)
	}
}

func TestModelCommandUsesPayloadTranscriptInsteadOfANewerNeighbor(t *testing.T) {
	// VALIDATES: a hook payload's explicit transcript is the exact session read,
	// even when ambient discovery would select a newer neighboring session.
	// PREVENTS: dropping transcript_path and attributing another session's model
	// to the hook invocation.
	root := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_PROJECT_DIR", root)
	unsetDirectSessionID(t)

	dir := transcriptDir(root)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	same := filepath.Join(dir, "same.jsonl")
	neighbor := filepath.Join(dir, "neighbor.jsonl")
	if err := os.WriteFile(same, []byte("{\"message\":{\"model\":\"claude-opus-5-same\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(neighbor, []byte("{\"message\":{\"model\":\"claude-sonnet-newer\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := os.Chtimes(same, now.Add(-time.Minute), now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(neighbor, now, now); err != nil {
		t.Fatal(err)
	}

	payload, code := answerModelLine(t, root, []string{"current", "transcript", same})
	if code != 0 {
		t.Fatalf("explicit transcript = (%#v, %d)", payload, code)
	}
	report, ok := payload.(modelReport)
	if !ok {
		t.Fatalf("explicit transcript payload = %T", payload)
	}
	if report.Transcript != same {
		t.Fatalf("transcript = %q, want exact %q", report.Transcript, same)
	}
	if report.Model != "claude-opus-5-same" {
		t.Fatalf("model = %q, want same-session model", report.Model)
	}

	unknown := filepath.Join(dir, "unknown.jsonl")
	if err := os.WriteFile(unknown, []byte("{\"message\":{}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	payload, code = answerModelLine(t, root, []string{"current", "transcript", unknown})
	if code != 1 {
		t.Fatalf("unknown explicit transcript = (%#v, %d)", payload, code)
	}

	for _, args := range [][]string{
		{"current", "transcript"},
		{"current", "transcript", "relative.jsonl"},
		{"current", "transcript", filepath.Join(root, "absent.jsonl")},
		{"current", "transcript", root},
	} {
		if _, code := answerModelLine(t, root, args); code != 2 {
			t.Errorf("unsafe transcript args %#v answered %d, want 2", args, code)
		}
	}
}

func unsetDirectSessionID(t *testing.T) {
	t.Helper()
	old, present := os.LookupEnv("CLAUDE_CODE_SESSION_ID")
	if err := os.Unsetenv("CLAUDE_CODE_SESSION_ID"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		var err error
		if present {
			err = os.Setenv("CLAUDE_CODE_SESSION_ID", old)
		} else {
			err = os.Unsetenv("CLAUDE_CODE_SESSION_ID")
		}
		if err != nil {
			t.Errorf("restore CLAUDE_CODE_SESSION_ID: %v", err)
		}
	})
}

func TestReviewCommandUsesTheOwnerAuthorisedKeyword(t *testing.T) {
	// VALIDATES: the grouped command maps the keyword in its historical British
	// spelling and rejects the drifted American one.
	// PREVENTS: round-six closure callers losing the owner refusal at cutover.
	args := []string{
		"spec", "demo", "verdict", "clean", "rounds", "6",
		"file", "pkg/a.go", "rounds-reason", "product defect",
		"owner-authorised", "Thomas approved one more pass", //nolint:misspell // owner-authorised is the keyword under test, not prose; see the note on the case clause in actions.go
	}
	record, err := parseReviewRecordLine(args)
	if err != nil {
		t.Fatalf("parse review record: %v", err)
	}
	if record.OwnerAuthorised == "" {
		t.Fatal("owner-authorised value was not mapped") //nolint:misspell // owner-authorised is the keyword under test, not prose; see the note on the case clause in actions.go
	}
	args[len(args)-2] = "owner-authorized"
	if _, err := parseReviewRecordLine(args); err == nil {
		t.Fatal("American-spelled owner keyword was accepted")
	}
	check, err := ReviewArea().Parse(verbCheck, []string{"spec", "demo", "file", "pkg/a.go"})
	if err != nil {
		t.Fatalf("parse review check: %v", err)
	}
	spec, files := check.One(keywordSpec), check.Values(keywordFile)
	if spec != "demo" {
		t.Fatalf("review check spec = %q", spec)
	}
	if len(files) != 1 {
		t.Fatalf("review check files = %#v", files)
	}
	if files[0] != "pkg/a.go" {
		t.Fatalf("review check files = %#v", files)
	}
}

func TestReviewCommandMapsRecordAndCheck(t *testing.T) {
	// VALIDATES: the grouped native command maps review_gate.py record and check
	// to the same session-scoped artifact.
	// PREVENTS: final integration exposing hashing while closure cannot record
	// or consume the resulting review.
	root := reviewFixture(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "../unreadable")
	payload, code := answerReviewLine(t, root, []string{
		"record", "spec", "demo", "verdict", "clean", "rounds", "1",
		"file", "pkg/a.go",
	})
	if code != 0 {
		t.Fatalf("review record = (%#v, %d)", payload, code)
	}
	payload, code = answerReviewLine(t, root, []string{
		"check", "spec", "demo", "file", "pkg/a.go",
	})
	check, ok := payload.(ReviewCheck)
	if code != 0 {
		t.Fatalf("review check = (%#v, %d)", payload, code)
	}
	if !ok {
		t.Fatalf("review check payload = %T", payload)
	}
	if check.Blocked {
		t.Fatalf("review check = %#v, want clean", check)
	}
}

func TestReviewRejectsAnUnsafeSessionID(t *testing.T) {
	// VALIDATES: public artifact APIs reject a session component that escapes
	// tmp/review.
	// PREVENTS: a caller-controlled session ID overwriting an unrelated file.
	root := reviewFixture(t)
	request := reviewRecord{
		Spec: "demo", Verdict: "clean", Rounds: 1,
		Files: []string{"pkg/a.go"}, Model: "claude-opus-5", SessionID: "../other",
	}
	if _, err := recordReview(root, request); err == nil {
		t.Fatal("recordReview accepted an unsafe session ID")
	}
	if _, err := CheckReview(root, "demo", "../other", nil); err == nil {
		t.Fatal("CheckReview accepted an unsafe session ID")
	}
}

func TestReviewRecordedByAntigravitySubagentVerifiesInParent(t *testing.T) {
	// VALIDATES: an independent review recorded inside an Antigravity subagent
	// resolves its parent's rootConversationId so the parent session's check
	// and closure commit find and verify that exact artifact.
	// PREVENTS: Antigravity closures failing with "no independent-review
	// artifact" when the closing subagent has a distinct ANTIGRAVITY_CONVERSATION_ID.
	root := reviewFixture(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("CODEX_THREAD_ID", "")
	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-reviewer-subagent")
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"conversationId":"agy-reviewer-subagent","rootConversationId":"agy-parent-session"}`)

	artifact, err := recordReview(root, reviewRecord{
		Spec: "demo", Verdict: "clean", Rounds: 1,
		Files: []string{"pkg/a.go"}, Model: "antigravity-test",
		Now: time.Date(2026, 12, 3, 19, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("subagent recordReview: %v", err)
	}
	if !strings.HasSuffix(filepath.ToSlash(artifact.Path), "tmp/review/demo-agy-parent-session.md") {
		t.Fatalf("subagent artifact path = %s, want demo-agy-parent-session.md", artifact.Path)
	}

	t.Setenv("ANTIGRAVITY_CONVERSATION_ID", "agy-parent-session")
	t.Setenv("ANTIGRAVITY_SOURCE_METADATA", `{"conversationId":"agy-parent-session","rootConversationId":"agy-parent-session"}`)

	check, err := CheckReview(root, "demo", "", []string{"pkg/a.go"})
	if err != nil {
		t.Fatalf("parent CheckReview: %v", err)
	}
	if check.Blocked || check.Verdict != "clean" {
		t.Fatalf("parent CheckReview = %#v, want clean and unblocked", check)
	}
}

func reviewFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, "pkg", "a.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package a\nfunc A() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}
