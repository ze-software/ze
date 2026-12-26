// Design: docs/contributing/gh-pages.md -- the looking glass replay: checkout provenance
// Related: recording.go -- Provenance, the fields filled from Checkout

package sitelgreplay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/le/gitenv"
)

// gitWait bounds one git query.
const gitWait = 30 * time.Second

// checkout is what git knows about the checkout a recording is made from.
type checkout struct {
	provenance Provenance
	// uncommitted holds one `git status --porcelain` line for each path that
	// differs from the commit. It is empty exactly when provenance.TreeDirty
	// is false.
	uncommitted []string
}

// readCheckout answers what git knows about the checkout at root. The
// recording file is this action's own product, not code that answered: a file
// left by an earlier run does not make the tree uncommitted.
func readCheckout(ctx context.Context, root string) (checkout, error) {
	head, err := ReadCheckout(ctx, root, File)
	if err != nil {
		return checkout{}, err
	}
	return checkout{
		provenance:  Provenance{Recorder: RecorderCommand, Commit: head.Commit, CommitDate: head.CommitDate, TreeDirty: len(head.Uncommitted) > 0},
		uncommitted: head.Uncommitted,
	}, nil
}

// Checkout is what git knows about the checkout a recording of the site is
// made from: its last commit, that commit's date, and what differs from it.
type Checkout struct {
	// Commit is the full hash of the checkout's last commit, and CommitDate
	// its committer date in strict ISO 8601: the commit's, never the run's,
	// so two runs on one commit state the same.
	Commit     string
	CommitDate string
	// Uncommitted holds one `git status --porcelain` line for each path that
	// differs from the commit, the excluded ones left out.
	Uncommitted []string
}

// ReadCheckout answers what git knows about the checkout at root, leaving out
// of Uncommitted every path of excluded: the recorder's own products, which
// are not code that answered. Every recorder of the site reads its provenance
// here (site lg-replay, site fleet-demo), so they name a commit the same way.
func ReadCheckout(ctx context.Context, root string, excluded ...string) (Checkout, error) {
	commit, err := gitAnswer(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return Checkout{}, gitFailure(err, root)
	}
	date, err := gitAnswer(ctx, root, "show", "--no-patch", "--format=%cI", "HEAD")
	if err != nil {
		return Checkout{}, gitFailure(err, root)
	}
	query := []string{"status", "--porcelain", "--", "."}
	for _, path := range excluded {
		query = append(query, ":(exclude)"+path)
	}
	status, err := gitAnswer(ctx, root, query...)
	if err != nil {
		return Checkout{}, gitFailure(err, root)
	}
	if commit == "" {
		return Checkout{}, opererr.New("The checkout at "+root+" holds no commit",
			"A recording names the commit as the code that answered, and there is none to name. Commit the tree, then record",
			"git -C "+root+" log -1")
	}
	var uncommitted []string
	if status != "" {
		uncommitted = strings.Split(status, "\n")
	}
	return Checkout{Commit: commit, CommitDate: date, Uncommitted: uncommitted}, nil
}

// gitFailure answers the operator error of a git query that failed in root.
// The fix is the query a reader runs to see what git says about the checkout.
func gitFailure(cause error, root string) *opererr.Error {
	return opererr.Wrap(cause, "git could not describe the checkout at "+root,
		"A recording names the checkout's commit and refuses uncommitted changes, and both are read from git. Nothing was started",
		"git -C "+root+" status")
}

// gitAnswer runs one read-only git query in root and answers its output
// without the surrounding space. The query is bounded by gitWait.
func gitAnswer(ctx context.Context, root string, args ...string) (string, error) {
	queryCtx, cancel := context.WithTimeout(ctx, gitWait)
	defer cancel()
	query := exec.CommandContext(queryCtx, "git", args...) //nolint:gosec // literals and paths of the site recorders, as arguments with no shell; root is the checkout lepath.Root found
	query.Dir = root
	// A git status killed at its deadline while it refreshes the index leaves a
	// lock that blocks every session, so the query takes no optional lock.
	query.Env = gitenv.ReadOnly(os.Environ())
	var stderr bytes.Buffer
	query.Stderr = &stderr
	answer, err := query.Output()
	if err != nil {
		return "", fmt.Errorf("git %s in %s: %w: %s", strings.Join(args, " "), root, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(answer)), nil
}

// writeFailure answers the operator error of a recording that could not be
// written to path. The run itself succeeded, so the fix names another file.
func writeFailure(cause error, path string) *opererr.Error {
	return opererr.Wrap(cause, "The recording could not be written to "+path,
		"The run finished and its answers exist only in memory, so they are lost and the file is unchanged",
		RecorderCommand+" output <writable-json-file>")
}

// WriteRecording writes the recording to path and answers whether the file
// already held the same bytes.
func WriteRecording(path string, recording Recording) (bool, *opererr.Error) {
	return writeRecording(path, recording)
}

func writeRecording(path string, recording Recording) (bool, *opererr.Error) {
	content, err := recording.Encode()
	if err != nil {
		return false, writeFailure(err, path)
	}
	existing, err := os.ReadFile(path) //nolint:gosec // the recording file the caller named
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return false, writeFailure(err, path)
		}
	}
	if err == nil {
		if bytes.Equal(existing, content) {
			return true, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // a website source directory of the checkout
		return false, writeFailure(err, path)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil { //nolint:gosec // a committed website source file
		return false, writeFailure(err, path)
	}
	return false, nil
}
