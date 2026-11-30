package interoplab

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// slowInfo is the answer the system runner gives for a `docker info` its own
// bound ended: the timeout exit code with context.DeadlineExceeded.
func slowInfo() (ProcessResult, error) {
	return ProcessResult{ExitCode: timeoutExitCode}, context.DeadlineExceeded
}

// requireInfoAttempts fails unless runner ran exactly want `docker info`
// commands, each under the one-attempt bound.
func requireInfoAttempts(t *testing.T, runner *recordingRunner, want int) {
	t.Helper()
	if len(runner.commands) != want {
		t.Fatalf("ran %d commands, want %d: %v", len(runner.commands), want, recordedCommands(runner.commands))
	}
	for _, command := range runner.commands {
		if command.Arguments[0] != DockerExecutable || command.Arguments[1] != "info" {
			t.Fatalf("ran %v, want only docker info", command.Arguments)
		}
		if command.Timeout != dockerInfoTimeout {
			t.Fatalf("an attempt ran under %v, want %v", command.Timeout, dockerInfoTimeout)
		}
	}
}

// VALIDATES: a `docker info` that one load spike made slow is attempted again,
// and the probe passes once the daemon answers.
// PREVENTS: the hour-long `./le feature run feature bgp-protocol` that failed
// at its first suite's setup on one 15 s probe while the daemon answered in
// 0.85 s moments later.
// Method: a recording runner answers the first attempt with the timeout the
// system runner produces and the second with success.
func TestDockerProbeRetriesASlowAnswer(t *testing.T) {
	runner := &recordingRunner{}
	runner.run = func(ProcessCommand) (ProcessResult, error) {
		if len(runner.commands) == 1 {
			return slowInfo()
		}
		return ProcessResult{}, nil
	}
	if err := newDocker(runner).Probe(t.Context()); err != nil {
		t.Fatalf("Probe failed after one slow answer and one fast one: %v", err)
	}
	requireInfoAttempts(t, runner, 2)
}

// VALIDATES: a daemon that never answers fails the probe after the whole wait,
// in attempts of the one-attempt bound, and the error names the attempts, the
// total wait and the command that shows when the daemon answers again.
// PREVENTS: an unbounded retry of a wedged daemon, or a failure that hides how
// long the run waited.
// Method: a recording runner answers every attempt with the bound's timeout.
func TestDockerProbeFailsADaemonThatNeverAnswers(t *testing.T) {
	if dockerInfoAttemptsMax != 8 {
		t.Fatalf("dockerInfoAttemptsMax = %d, want 8 attempts of 15s for the 2m wait", dockerInfoAttemptsMax)
	}
	if time.Duration(dockerInfoAttemptsMax)*dockerInfoTimeout != dockerInfoWaitMax {
		t.Fatalf("%d attempts of %v do not make the %v wait", dockerInfoAttemptsMax, dockerInfoTimeout, dockerInfoWaitMax)
	}
	runner := &recordingRunner{run: func(ProcessCommand) (ProcessResult, error) { return slowInfo() }}
	err := newDocker(runner).Probe(t.Context())
	if err == nil {
		t.Fatal("Probe passed a daemon that answered no attempt")
	}
	requireInfoAttempts(t, runner, dockerInfoAttemptsMax)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error %v does not wrap context.DeadlineExceeded", err)
	}
	text := err.Error()
	for _, want := range []string{"`docker info` got no answer", "8 attempts of 15s each (2m0s in all)"} {
		if !strings.Contains(text, want) {
			t.Errorf("error = %q, want it to name %q", text, want)
		}
	}
	if !strings.HasSuffix(text, "\n  docker info") {
		t.Errorf("error = %q, want the fix command alone on its last line", text)
	}
}

// VALIDATES: an answer that is not a slow one fails the probe on its first
// attempt: a refused socket, a docker error, a cancel, and the caller's own
// deadline cutting the attempt short.
// PREVENTS: a down daemon reported two minutes late, or a Ctrl-C that the
// probe outlives.
// Method: a recording runner gives each answer once, and the test counts the
// attempts and reads the error.
func TestDockerProbeFailsAtOnceOnAnAnswer(t *testing.T) {
	refused := "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"
	for _, testCase := range []struct {
		name   string
		result ProcessResult
		err    error
		want   string
	}{
		{name: "refused socket", result: ProcessResult{ExitCode: 1, Stderr: refused}, want: refused},
		{name: "docker error", result: ProcessResult{ExitCode: 1, Stderr: "permission denied while trying to connect"}, want: "permission denied"},
		{name: "canceled", err: context.Canceled, want: "was canceled before it finished"},
		{name: "caller deadline", result: ProcessResult{ExitCode: timeoutExitCode}, err: &callerDeadlineError{Elapsed: time.Second}, want: "was cut short by its caller's deadline"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runner := &recordingRunner{run: func(ProcessCommand) (ProcessResult, error) {
				return testCase.result, testCase.err
			}}
			err := newDocker(runner).Probe(t.Context())
			if err == nil {
				t.Fatal("Probe passed a failed docker info")
			}
			requireInfoAttempts(t, runner, 1)
			if !strings.Contains(err.Error(), testCase.want) {
				t.Errorf("error = %q, want it to carry %q", err, testCase.want)
			}
			if strings.Contains(err.Error(), "attempts") {
				t.Errorf("error = %q names attempts for a single one", err)
			}
		})
	}
}

// VALIDATES: the kernel check's read of the daemon's security options, which
// decides the probe container's argv, rides out one slow answer and fails a
// daemon that never answers with the attempts named.
// PREVENTS: the same one-slow-answer failure moved from the probe to the next
// `docker info` the run is gated on.
// Method: a recording runner answers as in the probe tests, and the test reads
// what dockerAppArmor answers.
func TestDockerAppArmorRetriesASlowAnswer(t *testing.T) {
	runner := &recordingRunner{}
	runner.run = func(ProcessCommand) (ProcessResult, error) {
		if len(runner.commands) == 1 {
			return slowInfo()
		}
		return ProcessResult{Stdout: `["name=apparmor","name=seccomp,profile=builtin"]`}, nil
	}
	applies, err := dockerAppArmor(t.Context(), newDocker(runner))
	if err != nil {
		t.Fatalf("dockerAppArmor failed after one slow answer and one fast one: %v", err)
	}
	if !applies {
		t.Error("dockerAppArmor missed the daemon's name=apparmor after a retry")
	}
	requireInfoAttempts(t, runner, 2)

	never := &recordingRunner{run: func(ProcessCommand) (ProcessResult, error) { return slowInfo() }}
	_, err = dockerAppArmor(t.Context(), newDocker(never))
	if err == nil {
		t.Fatal("dockerAppArmor answered for a daemon that answered no attempt")
	}
	requireInfoAttempts(t, never, dockerInfoAttemptsMax)
	if !strings.Contains(err.Error(), "8 attempts of 15s each (2m0s in all)") {
		t.Errorf("error = %q, want it to name the attempts and the total wait", err)
	}
}
