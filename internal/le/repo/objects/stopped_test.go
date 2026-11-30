// Design: docs/contributing/spec-workflow.md -- immutable committed object reads.
// Related: objects.go -- run, ErrStopped and the readers these pin
package objects

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// VALIDATES: a buffered git read its context stopped says it ran out of time,
// how long it ran, that the repository is not damaged and to run again when
// the machine is less loaded, and answers ErrStopped with the context's own
// error; it never advises repairing or restoring the repository.
// PREVENTS: machine load alone, which makes git outlast a bound, reading as a
// damaged repository (the site build stopped twice on 2026-11-30 with "repair
// the repository" over a sound one).
// Method: each reader runs under a context that already ended, both ways a
// context ends.
func TestAStoppedReadSaysItRanOutOfTimeNotRepair(t *testing.T) {
	root := t.TempDir()
	fixtureGit(t, root, "", "init", "-q")
	blob := fixtureGit(t, root, "content\n", "hash-object", "-w", "--stdin")
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, release := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer release()
	for name, ended := range map[string]struct {
		ctx   context.Context
		cause error
	}{"canceled": {canceled, context.Canceled}, "expired": {expired, context.DeadlineExceeded}} {
		readers := map[string]func() error{
			"Read":         func() error { _, err := Read(ended.ctx, root, []string{blob}); return err },
			"ReadPath":     func() error { _, _, err := ReadPath(ended.ctx, root, blob, "a.txt"); return err },
			"List":         func() error { _, err := List(ended.ctx, root, blob); return err },
			"Resolve":      func() error { _, err := Resolve(ended.ctx, root, "HEAD"); return err },
			"ResolveTree":  func() error { _, err := ResolveTree(ended.ctx, root, "HEAD"); return err },
			"FirstParents": func() error { _, err := FirstParents(ended.ctx, root, blob); return err },
			"FirstParentChanges": func() error {
				_, err := FirstParentChanges(ended.ctx, root, blob, blob, "docs/")
				return err
			},
		}
		for reader, read := range readers {
			err := read()
			if err == nil {
				t.Errorf("%s under a context that %s answered no error", reader, name)
				continue
			}
			if !errors.Is(err, ErrStopped) || !errors.Is(err, ended.cause) {
				t.Errorf("%s under a context that %s answered %v, want ErrStopped carrying %v", reader, name, err, ended.cause)
			}
			text := err.Error()
			for _, want := range []string{"its time ran out", "ran for ", "the repository is not damaged",
				"run the command again when the machine is less loaded"} {
				if !strings.Contains(text, want) {
					t.Errorf("%s under a context that %s says %q, which lacks %q", reader, name, text, want)
				}
			}
			for _, blamed := range []string{"repair the repository", "restore", "obtain the", "is unavailable", "cannot be read"} {
				if strings.Contains(text, blamed) {
					t.Errorf("%s under a context that %s says %q: a stopped read blames the repository with %q", reader, name, text, blamed)
				}
			}
		}
	}
	// A read that ran and failed keeps its own explanation.
	missing := strings.Repeat("0", len(blob)-1) + "1"
	_, err := Read(t.Context(), root, []string{missing})
	if err == nil {
		t.Fatal("a missing blob under a live context was read")
	}
	if errors.Is(err, ErrStopped) {
		t.Errorf("a missing blob under a live context answered %v, want its own refusal and not ErrStopped", err)
	}
}
