// Design: docs/contributing/committing.md -- shared-index live-HEAD sync and message integrity
package commit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSharedIndexRepairSyncsAgainstLiveHead proves renderSharedIndexRepair
// converges every touched path in the shared index to live HEAD, even when a
// peer commits between this block's `git update-ref` and the shared-index
// repair.
//
// VALIDATES: (1) if a peer re-creates a path this block removed before the
// repair runs, the repair writes the peer's live HEAD entry instead of
// force-removing it from the shared index; (2) if a peer deletes a path this
// block modified before the repair runs, the repair removes that path from the
// shared index instead of leaving a stale entry staged.
// PREVENTS: silent shared-index reversals under concurrent commits on removed
// or peer-deleted paths.
func TestSharedIndexRepairSyncsAgainstLiveHead(t *testing.T) {
	t.Run("peer recreates removed path before repair", func(t *testing.T) {
		root := newCommitRepository(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "repair-recreate-fixture")
		configureCommitAuthor(t, root)
		commitFixture(t, root, "seed gone.txt", map[string]string{"gone.txt": "original\n"}, nil)
		prepared, err := Create(root, &Options{Subject: "remove gone.txt", Remove: []string{"gone.txt"}})
		if err != nil {
			t.Fatal(err)
		}
		// Immediately after this block's update-ref moves HEAD, a peer lands a
		// commit that re-creates gone.txt using its own private index, leaving
		// the shared index stale so renderSharedIndexRepair must sync it.
		wrapper := `#!/bin/bash
if [ "${1:-}" = update-ref ]; then
  _ze_status=0
  "$ZE_TEST_REAL_GIT" "$@" || _ze_status=$?
  if [ "$_ze_status" -eq 0 ]; then
    ( cd "$ZE_TEST_ROOT" &&
      _pidx="$ZE_TEST_ROOT/.git/peer.index" &&
      rm -f "$_pidx" &&
      GIT_INDEX_FILE="$_pidx" "$ZE_TEST_REAL_GIT" read-tree HEAD &&
      printf 'peer recreated\n' > gone.txt &&
      GIT_INDEX_FILE="$_pidx" "$ZE_TEST_REAL_GIT" add -- gone.txt &&
      _ptree=$(GIT_INDEX_FILE="$_pidx" "$ZE_TEST_REAL_GIT" write-tree) &&
      _pcommit=$(printf 'peer recreates gone.txt\n' | "$ZE_TEST_REAL_GIT" commit-tree -p HEAD "$_ptree") &&
      "$ZE_TEST_REAL_GIT" update-ref HEAD "$_pcommit" &&
      rm -f "$_pidx" ) < /dev/null > /dev/null
  fi
  exit "$_ze_status"
fi
exec "$ZE_TEST_REAL_GIT" "$@"
`
		output, err := runScriptWithGit(t, root, prepared.Script, wrapper)
		if err != nil {
			t.Fatalf("commit script failed: %v\n%s", err, output)
		}
		if subject := strings.TrimSpace(runCommitGitOutput(t, root, "log", "-1", "--format=%s")); subject != "peer recreates gone.txt" {
			t.Fatalf("peer commit did not land before repair; HEAD subject = %q\n%s", subject, output)
		}
		if staged := strings.TrimSpace(runCommitGitOutput(t, root, "diff", "--cached", "--name-only", "HEAD", "--", "gone.txt")); staged != "" {
			t.Fatalf("shared index diverges from live HEAD for peer-recreated gone.txt: %q\n%s", staged, output)
		}
		if content := runCommitGitOutput(t, root, "show", ":gone.txt"); content != "peer recreated\n" {
			t.Fatalf("shared index holds %q for gone.txt, want peer's live HEAD content", content)
		}
	})

	t.Run("peer deletes added path before repair", func(t *testing.T) {
		root := newCommitRepository(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "repair-delete-fixture")
		configureCommitAuthor(t, root)
		commitFixture(t, root, "seed mine.txt", map[string]string{"mine.txt": "v1\n"}, nil)
		writeCommitFixture(t, root, "mine.txt", "v2\n")
		prepared, err := Create(root, &Options{Subject: "update mine.txt", Files: []string{"mine.txt"}})
		if err != nil {
			t.Fatal(err)
		}
		// Immediately after this block's update-ref moves HEAD, a peer deletes
		// mine.txt using its own private index, leaving mine.txt in the shared
		// index so renderSharedIndexRepair must remove it.
		wrapper := `#!/bin/bash
if [ "${1:-}" = update-ref ]; then
  _ze_status=0
  "$ZE_TEST_REAL_GIT" "$@" || _ze_status=$?
  if [ "$_ze_status" -eq 0 ]; then
    ( cd "$ZE_TEST_ROOT" &&
      _pidx="$ZE_TEST_ROOT/.git/peer.index" &&
      rm -f "$_pidx" &&
      GIT_INDEX_FILE="$_pidx" "$ZE_TEST_REAL_GIT" read-tree HEAD &&
      GIT_INDEX_FILE="$_pidx" "$ZE_TEST_REAL_GIT" update-index --force-remove -- mine.txt &&
      _ptree=$(GIT_INDEX_FILE="$_pidx" "$ZE_TEST_REAL_GIT" write-tree) &&
      _pcommit=$(printf 'peer deletes mine.txt\n' | "$ZE_TEST_REAL_GIT" commit-tree -p HEAD "$_ptree") &&
      "$ZE_TEST_REAL_GIT" update-ref HEAD "$_pcommit" &&
      rm -f "$_pidx" ) < /dev/null > /dev/null
  fi
  exit "$_ze_status"
fi
exec "$ZE_TEST_REAL_GIT" "$@"
`
		output, err := runScriptWithGit(t, root, prepared.Script, wrapper)
		if err != nil {
			t.Fatalf("commit script failed: %v\n%s", err, output)
		}
		if subject := strings.TrimSpace(runCommitGitOutput(t, root, "log", "-1", "--format=%s")); subject != "peer deletes mine.txt" {
			t.Fatalf("peer commit did not land before repair; HEAD subject = %q\n%s", subject, output)
		}
		if staged := strings.TrimSpace(runCommitGitOutput(t, root, "diff", "--cached", "--name-only", "HEAD", "--", "mine.txt")); staged != "" {
			t.Fatalf("shared index diverges from live HEAD for peer-deleted mine.txt: %q\n%s", staged, output)
		}
		if indexed := strings.TrimSpace(runCommitGitOutput(t, root, "ls-files", "--", "mine.txt")); indexed != "" {
			t.Fatalf("peer-deleted mine.txt remained in the shared index: %q", indexed)
		}
	})
}

// TestTamperedMessageFileIsRefused proves the prepared script checks the
// message file's Git blob hash before `git commit-tree`.
//
// VALIDATES: modifying the message file after `./le commit create` (for
// example, injecting an unvalidated trailer or changing the subject) is
// refused before HEAD moves, keeping the message file on disk and naming the
// hash mismatch.
// PREVENTS: a post-preparation edit smuggling unchecked trailers or messages
// past `./le commit create`'s gates.
func TestTamperedMessageFileIsRefused(t *testing.T) {
	root := newCommitRepository(t)
	t.Setenv("CLAUDE_CODE_SESSION_ID", "tampered-message-fixture")
	configureCommitAuthor(t, root)
	writeCommitFixture(t, root, "mine.txt", "mine\n")
	prepared, err := Create(root, &Options{Subject: "original validated subject", Files: []string{"mine.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(prepared.Message)))
	if err != nil {
		t.Fatal(err)
	}
	writeCommitFixture(t, root, prepared.Message, string(original)+"\nRFC-approved: pkg.Fake: smuggled\n")
	head := headOf(t, root)

	output, err := runScript(t, root, prepared.Script)

	assertRefusedInPlace(t, root, head, prepared.Message, output, err)
	if !strings.Contains(output, "changed on disk after this commit was prepared") {
		t.Fatalf("refusal does not explain the message hash mismatch:\n%s", output)
	}
}
