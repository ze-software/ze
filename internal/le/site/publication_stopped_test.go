// Design: docs/contributing/gh-pages.md -- commit identity is raw regular-file content.
// Related: publication_tree.go -- publicationCommittedFiles, the read these pin
// Related: publication.go -- publicationStopped, publicationGitBound
package site

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// VALIDATES: a read of the committed website files that its context stopped
// says it ran out of time, that the artifact repository is not damaged and to
// run again when the machine is less loaded; a read under a live context still
// answers the files.
// PREVENTS: a fixed read budget that machine load alone exceeds reading as a
// failed repository.
func TestAStoppedPublicationReadSaysItRanOutOfTime(t *testing.T) {
	paths, source := publicationFixture(t)
	publicationRecordFixture(t, paths, source)
	roadmapGit(t, paths.Output, "add", "-f", ".")
	roadmapGit(t, paths.Output, "-c", "commit.gpgsign=false", "commit", "-qm", "Artifact fixture")
	revision := roadmapGit(t, paths.Output, "rev-parse", "HEAD")
	files, err := publicationCommittedFiles(t.Context(), paths.Output, revision)
	if err != nil {
		t.Fatalf("the fixture's committed files were not read under a live context: %v", err)
	}
	if len(files) == 0 {
		t.Fatal("the fixture commits no file, so a stopped read would prove nothing")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, release := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer release()
	for name, ended := range map[string]struct {
		ctx   context.Context
		cause error
	}{"canceled": {canceled, context.Canceled}, "expired": {expired, context.DeadlineExceeded}} {
		_, err := publicationCommittedFiles(ended.ctx, paths.Output, revision)
		if err == nil {
			t.Fatalf("a read under a context that %s answered no error", name)
		}
		if !errors.Is(err, ended.cause) {
			t.Errorf("a read under a context that %s answered %v, want an error carrying %v", name, err, ended.cause)
		}
		text := err.Error()
		for _, want := range []string{"could not read the", "its time ran out", "ran for ", "the artifact repository is not damaged",
			"run the command again when the machine is less loaded"} {
			if !strings.Contains(text, want) {
				t.Errorf("a read under a context that %s says %q, which lacks %q", name, text, want)
			}
		}
		for _, blamed := range []string{"repair", "read site Git identity", "read committed blob header", "signal: killed"} {
			if strings.Contains(text, blamed) {
				t.Errorf("a read under a context that %s says %q: a stopped read reports %q", name, text, blamed)
			}
		}
	}
}
