// Design: docs/contributing/testing.md -- isolate mutation tests and their descendants.
package testmutation

import (
	"context"
	"fmt"
	"go/version"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	"github.com/ze-software/ze/internal/le/go/stdpatch/gen"
	goversionpin "github.com/ze-software/ze/internal/le/go/versionpin"
	"github.com/ze-software/ze/internal/le/interoplab"
	"github.com/ze-software/ze/internal/le/job"
)

// runMutation runs the vendored tool in the caller's Docker context. This
// container builds a report, like other build tools that use the local daemon.
// The job owns cancellation. RunOneShot also removes a container whose client
// was interrupted, before the job gives up its slot.
func runMutation(ctx context.Context, root, dir string, args []string, out io.Writer) int {
	spec, err := newMutationContainer(root, dir, args)
	if err != nil {
		fmt.Fprintln(out, "cannot isolate gomu:", err) //nolint:errcheck // best effort after a launch refusal
		return gaterun.CannotStart
	}
	return runContainer(ctx, interoplab.NewBuildToolDocker(), spec, out)
}

func runContainer(ctx context.Context, docker *interoplab.Docker, spec interoplab.OneShotContainer, out io.Writer) int {
	spec.Stdout, spec.Stderr = out, out
	result, err := docker.RunOneShot(ctx, spec)
	if err == nil {
		return 0
	}
	if interoplab.OneShotDidNotExit(err) {
		fmt.Fprintln(out, "gomu container failed:", err, "\nCheck the Docker daemon with docker info") //nolint:errcheck // best effort after a run failure
	}
	if result.ExitCode == 0 {
		return gaterun.CannotStart
	}
	return result.ExitCode
}

func newMutationContainer(root, dir string, args []string) (interoplab.OneShotContainer, error) {
	var spec interoplab.OneShotContainer
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return spec, err
	}
	if !filepath.IsLocal(rel) {
		return spec, fmt.Errorf("gomu directory %q is outside %q, run the command from the checkout", dir, root)
	}
	pin, err := gen.Pin(root)
	if err != nil {
		return spec, fmt.Errorf("cannot select the gomu image, check go.mod: %w", err)
	}
	if !version.IsValid(pin) {
		return spec, fmt.Errorf("the gomu image needs a Go release, check the toolchain pin in go.mod")
	}
	limit := textbuf.StringUint(job.MutationBytes)
	spec = interoplab.OneShotContainer{
		Image:   goversionpin.ImagePrefix + strings.TrimPrefix(pin, "go"),
		Network: "none",
		// Keep absolute producer and report paths valid across the mount.
		Mounts: []interoplab.Mount{{Source: root, Target: root}},
		Arguments: []string{
			"--memory=" + limit, "--memory-swap=" + limit, "--cgroupns=private",
			"--init", "--cap-drop=ALL", "--security-opt=no-new-privileges",
			"--user=" + strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()),
			"--workdir=" + root, "--env=HOME=/tmp", "--env=GOCACHE=/tmp/go-cache",
			"--env=CGO_ENABLED=0", "--env=GOTOOLCHAIN=local",
		},
		Command: append([]string{
			"bash", "-euc", mutationChecks + mutationCommand, "gomu", limit,
			textbuf.StringUint(job.MutationTestBytes / 1024),
			strconv.FormatFloat(job.MemoryPoll.Seconds(), 'f', -1, 64), dir,
		}, args...),
		Timeout: 24 * time.Hour,
	}
	return spec, nil
}

// A killed test can look like a successful discrimination to gomu. The
// supervisor exits the entire container on either a kernel OOM or a runaway
// test. It scans the PID namespace because a timeout can orphan a test, and
// reads argv[0] because Linux truncates long process names in /proc/PID/comm.
const mutationChecks = `
stop_run() {
    echo "gomu stopped. $*. Reduce the test scope before retrying." >&2
    exit 137
}
check_limits() {
    local limit swap
    read -r limit < "$1/memory.max" && [[ "$limit" =~ ^[0-9]+$ ]] && (( limit > 0 && limit <= $2 )) ||
        stop_run "Docker did not enforce memory.max at or below $2 bytes. Check docker info for cgroup v2"
    read -r swap < "$1/memory.swap.max" && [[ "$swap" == 0 ]] ||
        stop_run "Docker did not enforce memory.swap.max of zero. Check docker info for swap limits"
}
sample() {
    local key value unit path program kills=
    while read -r key value; do
        if [[ "$key" == oom_kill ]]; then kills=$value; fi
    done < "$1/memory.events" || stop_run "Cannot read cgroup memory.events. Check docker info"
    [[ -n "$kills" ]] || stop_run "Cannot read the OOM count. Check docker info"
    [[ "$kills" == 0 ]] || stop_run "The kernel reported $kills OOM kills in the gomu container"
    for path in "$2"/[0-9]*; do
        # A process may exit between listing and opening either file.
        IFS= read -r -d '' program 2>/dev/null < "$path/cmdline" || continue
        [[ "$program" == *.test ]] || continue
        { exec 3< "$path/status"; } 2>/dev/null || continue
        while read -r key value unit; do
            if [[ "$key" == VmRSS: ]]; then
                if (( value > $3 )); then
                    stop_run "$program ($path) used $value KiB, above the $3 KiB test limit"
                fi
                break
            fi
        done <&3
        exec 3<&-
    done
}
`

// Keep the container's patched Go tree in private storage. Its links point
// into the image and would leave an unusable toolchain in the host cache.
// Only the bootstrap tool reads the two links. All tests use the real checkout.
const mutationCommand = `
cgroup=/sys/fs/cgroup
check_limits "$cgroup" "$1"
worker_limit=$2
interval=$3
workdir=$4
shift 4
bootstrap=$(mktemp -d)
ln -s "$PWD/go.mod" "$PWD/internal" "$bootstrap/"
go build -o "$bootstrap/goroot" ./internal/le/go/stdpatch/goroot
tree=$(cd "$bootstrap" && ./goroot)
export GOROOT="$tree" PATH="$tree/bin:$PATH"
cd "$workdir"
go run github.com/sivchari/gomu/cmd/gomu run "$@" &
task=$!
while kill -0 "$task" 2>/dev/null; do
    sample "$cgroup" /proc "$worker_limit"
    sleep "$interval"
done
status=0
wait "$task" || status=$?
sample "$cgroup" /proc "$worker_limit"
exit "$status"
`
