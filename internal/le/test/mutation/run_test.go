package testmutation

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

// VALIDATES: the Docker wrapper receives the checkout and exact gomu arguments
// under a hard limit, even when the arguments resemble Docker or shell syntax.
func TestMutationContainer(t *testing.T) {
	root := t.TempDir()
	mustWriteMutationFile(t, filepath.Join(root, "go.mod"), []byte("module example.org/fixture\n\ngo 1.27.4\n"))
	args := []string{"--output", "json", "./pkg", "--", "-run", "^TestA|TestB$", "--privileged"}
	spec, err := newMutationContainer(root, root, args)
	if err != nil {
		t.Fatal(err)
	}
	probe := &mutationProbe{}
	var output bytes.Buffer
	code := runContainer(t.Context(), interoplab.NewFixtureDocker(probe), spec, &output)
	if code != 137 || !strings.Contains(output.String(), "test went over budget") {
		t.Fatalf("lost memory stop: exit %d, %s", code, output.String())
	}
	argv := probe.argv
	image := slices.Index(argv, "golang:1.27.4")
	if image < 0 {
		t.Fatalf("the checkout's toolchain is missing from %q", argv)
	}
	for _, want := range []string{"--rm", "--name", "--memory=8589934592", "--memory-swap=8589934592", "--cgroupns=private", "none", root + ":" + root} {
		if !slices.Contains(argv[:image], want) {
			t.Errorf("missing Docker argument %q in %q", want, argv[:image])
		}
	}
	if slices.Contains(argv[:image], "--privileged") {
		t.Fatal("gomu arguments reached Docker options")
	}
	if !slices.Equal(argv[len(argv)-len(args):], args) {
		t.Fatalf("changed gomu arguments in %q", argv)
	}
}

type mutationProbe struct {
	argv []string
}

func (p *mutationProbe) Run(_ context.Context, command interoplab.ProcessCommand) (interoplab.ProcessResult, error) {
	p.argv = command.Arguments
	_, err := command.Stderr.Write([]byte("test went over budget\n"))
	return interoplab.ProcessResult{ExitCode: 137}, err
}

// PREVENTS: silently selecting a floating Go image for a checkout without a pin.
func TestMutationContainerNeedsPin(t *testing.T) {
	root := t.TempDir()
	mustWriteMutationFile(t, filepath.Join(root, "go.mod"), []byte("go 1.27\n"))
	if _, err := newMutationContainer(root, root, nil); err == nil {
		t.Fatal("unversioned toolchain accepted")
	}
}

// VALIDATES: exercise the same checks as the container against small synthetic
// cgroup and proc files. An orphan still counts and a cgroup OOM invalidates
// the whole run even if gomu would count the killed test as a success.
func TestMutationMemoryChecks(t *testing.T) {
	for _, tc := range []struct {
		name, limit, swap, kills, rss, want string
	}{
		{"exact boundary", "8589934592", "0", "0", "2097152", ""},
		{"smaller VM", "2147483648", "0", "0", "123", ""},
		{"worker exceeded", "8589934592", "0", "0", "2097153", "2097153 KiB"},
		{"kernel killed worker", "8589934592", "0", "1", "1", "OOM"},
		{"limit absent", "max", "0", "0", "1", "memory.max"},
		{"limit too high", "17179869184", "0", "0", "1", "memory.max"},
		{"swap available", "8589934592", "1", "0", "1", "memory.swap.max"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range map[string]string{
				"memory.max":      tc.limit + "\n",
				"memory.swap.max": tc.swap + "\n",
				"memory.events":   "low 0\noom_kill " + tc.kills + "\n",
				"77/cmdline":      "/work/a-very-long-package-name.test\x00-test.v\x00",
				"77/status":       "PPid:\t1\nVmRSS:\t" + tc.rss + " kB\n",
			} {
				mustWriteMutationFile(t, filepath.Join(dir, name), []byte(body))
			}
			const script = mutationChecks + "\ncheck_limits \"$1\" 8589934592\nsample \"$1\" \"$1\" 2097152\n"
			out, err := exec.CommandContext(t.Context(), "bash", "-ec", script, "mutation", dir).CombinedOutput()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("within budget: %v, %s", err, out)
				}
				return
			}
			exit, ok := errors.AsType[*exec.ExitError](err)
			if !ok || exit.ExitCode() != 137 || !strings.Contains(string(out), tc.want) {
				t.Fatalf("want refusal with %q, got %v, %s", tc.want, err, out)
			}
		})
	}
}
