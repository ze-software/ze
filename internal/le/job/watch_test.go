// Design: docs/contributing/running-commands.md -- keep a runaway job inside its own group.
package job

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A one-byte budget trips on a sleeping shell. Never put the host under
// memory pressure to prove that the real admission path stops a process.
func TestJobMemoryStopsOnlyItsGroup(t *testing.T) {
	detach(t)
	root := fixtureRepo(t)
	other := sleeper(t)
	child := filepath.Join(root, "tmp", "pid")
	var diagnostic bytes.Buffer
	a := admission(t, root)
	a.watch.limit = 1
	a.Err = &diagnostic
	ctx, cancel := context.WithTimeout(t.Context(), runContextBound)
	defer cancel()
	argv := []string{"sh", "-c", `sleep 30 & echo "$!" > "$1"; wait`, "probe", child}
	report, code := a.RunContext(ctx, "small-limit", argv, root, nil)
	if code != 137 || report.Code != code || ctx.Err() != nil {
		t.Fatalf("watchdog returned %+v, ctx=%v, diagnostic=%s", report, ctx.Err(), &diagnostic)
	}
	if got := diagnostic.String(); !strings.Contains(got, "sh") || !strings.Contains(got, "memory") {
		t.Fatalf("missing program or cause in %q", got)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(read(t, child)))
	if err != nil {
		t.Fatal(err)
	}
	for {
		running, err := alive(ctx, pid)
		if err != nil {
			t.Fatal(err)
		}
		if !running {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("job left child %d running", pid)
		case <-time.After(helperPoll):
		}
	}
	if ok, err := alive(ctx, other.Process.Pid); err != nil || !ok {
		t.Fatalf("unrelated process running=%v err=%v", ok, err)
	}
	a.watch = memoryWatch{}
	if _, code := a.Run("next", []string{"true"}, root, nil); code != 0 {
		t.Fatalf("next job could not take the slot: %s", &diagnostic)
	}
}

func TestJobRunsGomuOnlyThroughContainer(t *testing.T) {
	detach(t)
	root := fixtureRepo(t)
	a := admission(t, root)
	previous := mutationRunner
	t.Cleanup(func() { mutationRunner = previous })
	expected := []string{"--workers", "2", "./internal/component/bgp/message", "--", "-run", "^TestApplyAttrDiscard"}
	for _, prefix := range [][]string{
		{"go", "run", "github.com/sivchari/gomu/cmd/gomu", "run"},
		{"gomu", "run"},
	} {
		argv := append(slices.Clone(prefix), expected...)
		var calls int
		mutationRunner = func(_ context.Context, checkout, dir string, args []string, _ io.Writer) int {
			calls++
			if checkout != root || dir != root || !slices.Equal(args, expected) {
				t.Errorf("container got %q, %q, %q", checkout, dir, args)
			}
			return 137
		}
		report, code := a.Run("arbitrary-label", argv, root, nil)
		if calls != 1 || code != 137 || !slices.Equal(report.Command, argv) {
			t.Fatalf("container called %d times for %q, report=%+v", calls, argv, report)
		}
	}
}

func TestJobNeverFallsBackToNativeGomu(t *testing.T) {
	root := t.TempDir()
	a := admission(t, root)
	previous := mutationRunner
	mutationRunner = nil
	t.Cleanup(func() { mutationRunner = previous })
	program := filepath.Join(root, "gomu")
	if err := os.Symlink("/bin/echo", program); err != nil {
		t.Fatal(err)
	}
	var diagnostic bytes.Buffer
	a.Err = &diagnostic
	if code := a.stream(t.Context(), []string{program, "run"}, root, nil, nil); code == 0 || !strings.Contains(diagnostic.String(), "Docker") {
		t.Fatalf("unsafe launch returned %d: %s", code, &diagnostic)
	}
}

func TestMutationLaunchBoundary(t *testing.T) {
	for _, words := range [][]string{
		{"echo", "gomu", "run"},
		{"go", "run", "./other", "gomu", "run"},
		{"go", "test", "./gomu"},
	} {
		if run, err := mutationCommand(words, "/project"); err != nil || run != nil {
			t.Fatalf("misclassified %q: %+v %v", words, run, err)
		}
	}
	for _, words := range [][]string{
		{"go", "run", gomuPath + "@latest", "run"},
		{"env", "GOMAXPROCS=4", "gomu", "run"},
		{"go", "run", "-tags", "foo", gomuPath, "run"},
	} {
		if _, err := mutationCommand(words, "/project"); err == nil {
			t.Fatalf("unsafe invocation %q permitted", words)
		}
	}
	chdirArgs := []string{"go", "-C", "sub", "run", gomuPath, "run", "./pkg"}
	run, err := mutationCommand(chdirArgs, "/project")
	if err != nil || run == nil || run.dir != "/project/sub" || !slices.Equal(run.args, []string{"./pkg"}) {
		t.Fatalf("changed directory or package: %+v %v", run, err)
	}
}
