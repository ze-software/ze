// Design: docs/contributing/running-commands.md -- isolating a mutation job.
package job

import (
	"context"
	"io"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/gaterun"
	"github.com/ze-software/ze/internal/le/heavytool"
)

const gomuPath = "github.com/sivchari/gomu/cmd/gomu"

// The Docker client depends on job through scratch. The mutation area owns
// that client and registers the launch here, as job does with the dispatcher.
var mutationRunner func(context.Context, string, string, []string, io.Writer) int

// RegisterMutationRunner installs the only permitted launch for a mutation run.
func RegisterMutationRunner(run func(context.Context, string, string, []string, io.Writer) int) {
	if mutationRunner != nil || run == nil {
		panic("BUG: job: invalid mutation runner registration")
	}
	mutationRunner = run
}

type mutationRun struct {
	dir  string
	args []string
}

// IsMutationCommand lets the raw job guard apply the same decision to a
// program before it reaches the shell. Unsupported invocations also count.
func IsMutationCommand(program []string) bool {
	if len(program) == 0 {
		return false
	}
	run, err := directMutation(program, "")
	return run != nil || err != nil
}

// mutationCommand recognizes the executable, never the job label. A label
// may describe the package or the author and is not an isolation boundary.
// Only the vendored tool can run in the container.
func mutationCommand(argv []string, dir string) (*mutationRun, error) {
	prefix, program := heavytool.Split(argv)
	if len(prefix) != 0 {
		if IsMutationCommand(program) {
			return nil, opererr.New("Cannot isolate gomu inside a launcher", "Put gomu immediately after the command keyword.", "./le job run label gomu command gomu run --help")
		}
		return nil, nil //nolint:nilnil // An unrelated launcher.
	}
	return directMutation(argv, dir)
}

func directMutation(argv []string, dir string) (*mutationRun, error) {
	args := argv[1:]
	if filepath.Base(argv[0]) != "gomu" {
		goArgs, change := directGoArgs(argv)
		if len(goArgs) < 2 {
			return nil, nil //nolint:nilnil // No program to run.
		}
		if goArgs[0] != goRunCommand {
			return nil, nil //nolint:nilnil // Ordinary job.
		}
		goArgs = goArgs[1:]
		original := len(goArgs)
		for len(goArgs) > 0 && strings.HasPrefix(goArgs[0], "-") {
			name, _, assigned := strings.Cut(strings.TrimLeft(goArgs[0], "-"), "=")
			goArgs = goArgs[1:]
			if !assigned && goTestFlagTakesValue(name) && len(goArgs) > 0 {
				goArgs = goArgs[1:]
			}
		}
		if len(goArgs) == 0 {
			return nil, nil //nolint:nilnil // No program.
		}
		program, _, _ := strings.Cut(goArgs[0], "@")
		if filepath.Base(program) != "gomu" {
			return nil, nil //nolint:nilnil // Another Go program.
		}
		if len(goArgs) != original {
			return nil, opererr.New("Cannot forward go run flags to the gomu container", "Pass gomu options after gomu run.", "./le job run label gomu command gomu run --help")
		}
		if goArgs[0] != gomuPath {
			return nil, opererr.New("Cannot isolate this gomu executable", "Mutation jobs need the vendored version of gomu.", "./le job run label gomu command gomu run --help")
		}
		if change != "" {
			if filepath.IsAbs(change) {
				dir = change
			} else {
				dir = filepath.Join(dir, change)
			}
		}
		args = goArgs[1:]
	}
	if len(args) == 0 {
		return nil, opererr.New("Missing gomu command", "Use gomu run to start a mutation job.", "./le job run label gomu command gomu run --help")
	}
	if args[0] != "run" {
		return nil, opererr.New("Cannot run this gomu command", "The isolated mutation command starts with gomu run.", "./le job run label gomu command gomu run --help")
	}
	return &mutationRun{dir: dir, args: args[1:]}, nil
}

const memoryStopCode = 137

func memoryFailure(program string, cause error) string {
	var text textbuf.Buffer
	return text.Str("error: job memory check failed for ").Str(program).Str(": ").Err(cause).String()
}

// Docker owns the worker processes, so the host watches its reserve while
// the container enforces both the worker and whole-job limits. Always join
// the Docker client's cleanup before releasing the slot.
func (a *Admission) streamMutation(ctx context.Context, run *mutationRun, out io.Writer) int {
	if mutationRunner == nil {
		a.note(errorLine(opererr.New("Cannot start gomu without Docker isolation",
			"The mutation runner is missing from this build of le.", "./le --name session job run label gomu command gomu run --help")))
		return gaterun.CannotStart
	}
	if err := checkHostReserve(); err != nil {
		a.note(memoryFailure("gomu", err))
		return gaterun.CannotStart
	}
	ctx, cancel := mutationContext(ctx)
	defer cancel()
	if ctx.Err() != nil {
		return gaterun.CannotStart
	}
	done := make(chan int, 1)
	go run.waitContainer(ctx, a.Root, out, done)
	ticker := time.NewTicker(MemoryPoll)
	defer ticker.Stop()
	for {
		select {
		case code := <-done:
			return code
		case <-ticker.C:
			if err := checkHostReserve(); err != nil {
				cancel()
				<-done
				a.note(memoryFailure("gomu", err))
				return memoryStopCode
			}
		}
	}
}

// waitContainer bridges the blocking Docker call to the host memory monitor.
// streamMutation cancels the call on a breach and receives its result on every exit.
func (run *mutationRun) waitContainer(ctx context.Context, root string, out io.Writer, done chan<- int) {
	done <- mutationRunner(ctx, root, run.dir, run.args, out)
}

func mutationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	caught := relayedSignals()
	if len(caught) == 0 {
		return context.WithCancel(ctx)
	}
	return signal.NotifyContext(ctx, caught...)
}
