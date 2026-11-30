// Design: docs/architecture/testing/interop.md -- The Docker probe
// Related: docker.go -- the Docker client and its command bounds.
// Related: kernelcheck.go -- the kernel check's security-options read.
package interoplab

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// dockerInfoWaitMax bounds how long a run waits, over all its attempts, for a
// `docker info` that gates it, and dockerInfoAttemptsMax is that wait counted
// in attempts of dockerInfoTimeout each. Several sessions share one daemon,
// and a load spike made one 15 s probe fail an hour-long run three times by
// 2026-11-30, while the same daemon answered in 0.85 s moments later. A wait
// in line with dockerCreateTimeout and dockerStartTimeout rides out such a
// spike and still reports a wedged daemon within two minutes.
const (
	dockerInfoWaitMax     = 2 * time.Minute
	dockerInfoAttemptsMax = int(dockerInfoWaitMax / dockerInfoTimeout)
)

// Probe fails when Docker is absent, unresponsive, or refuses the current
// context. A daemon that answers no attempt within its bound fails it with
// *dockerInfoUnanswered; every other failure is the command's own error.
func (d *Docker) Probe(ctx context.Context) error {
	argv := []string{DockerExecutable, dockerInfoVerb}
	result, err := d.dockerInfo(ctx, argv)
	if _, unanswered := errors.AsType[*dockerInfoUnanswered](err); unanswered {
		return err
	}
	_, err = commandOutcome(result, err, dockerInfoTimeout, commandOperation(argv), argv)
	return err
}

// dockerInfo runs argv, a `docker info` a run is gated on, and runs it again
// only when its own dockerInfoTimeout bound ended it: the daemon is alive and
// slow. A refused socket or a docker error exits at once with a code and is
// answered as it is, and so is a cancel or the caller's own deadline, because
// a second attempt would answer the same. After dockerInfoAttemptsMax slow
// attempts in a row it answers *dockerInfoUnanswered.
func (d *Docker) dockerInfo(ctx context.Context, argv []string) (ProcessResult, error) {
	for attempt := 1; ; attempt++ {
		result, err := d.run(ctx, ProcessCommand{Arguments: slices.Clone(argv), Timeout: dockerInfoTimeout})
		if !boundEndedCommand(err) {
			return result, err
		}
		if attempt == dockerInfoAttemptsMax {
			return result, &dockerInfoUnanswered{Command: argv, Attempts: attempt, Bound: dockerInfoTimeout}
		}
	}
}

// boundEndedCommand reports whether err is the one a command's own bound
// produced (context.DeadlineExceeded, exit 124), not the caller's deadline
// cutting it short (*callerDeadlineError, which wraps the same sentinel).
func boundEndedCommand(err error) bool {
	if !errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	_, callerCut := errors.AsType[*callerDeadlineError](err)
	return !callerCut
}

// dockerInfoUnanswered is the failure of a `docker info` whose every attempt
// ran out its own bound. It wraps context.DeadlineExceeded, so a caller that
// branches on a deadline takes the branch it took for one slow attempt.
type dockerInfoUnanswered struct {
	Command  []string
	Attempts int
	// Bound is the bound of each attempt; each one ran it out, so Attempts
	// times Bound is the time the run waited.
	Bound time.Duration
}

func (e *dockerInfoUnanswered) Error() string {
	var tb textbuf.Buffer
	return tb.Byte('`').Str(strings.Join(e.Command, " ")).Str("` got no answer from the Docker daemon in ").
		Int(int64(e.Attempts)).Str(" attempts of ").Str(e.Bound.String()).Str(" each (").
		Str((time.Duration(e.Attempts) * e.Bound).String()).
		Str(" in all), so no lab can start: the daemon is too loaded or stuck to answer.").
		Str("\nFix: wait until this command answers within a few seconds, then run the same command again:\n  ").
		Str(DockerExecutable).Str(" info").String()
}

func (e *dockerInfoUnanswered) Unwrap() error { return context.DeadlineExceeded }
