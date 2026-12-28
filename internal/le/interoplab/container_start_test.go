package interoplab

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
)

// VALIDATES: a detached container starts as `docker create --pull=never`
// under dockerCreateTimeout, then `docker start <name>` under
// dockerStartTimeout, for a lab peer and for RunDetached alike.
// PREVENTS: one bound covering a create, a start and a silent image pull, so
// a deadline cannot say which step the daemon did not finish.
func TestDetachedStartCreatesThenStartsUnderTheirOwnBounds(t *testing.T) {
	starts := map[string]func(*Docker) error{
		"lab peer": func(d *Docker) error {
			_, err := d.runContainer(t.Context(), labNetwork(), &PeerConfig{Name: "frr", Container: "lab-frr", Image: "frr:test", Host: 2})
			return err
		},
		"detached": func(d *Docker) error {
			return d.RunDetached(t.Context(), DetachedContainer{Name: "lab-frr", Image: "frr:test"})
		},
	}
	for name, start := range starts {
		t.Run(name, func(t *testing.T) {
			runner := &recordingRunner{}
			if err := start(newDocker(runner)); err != nil {
				t.Fatalf("start: %v", err)
			}
			if len(runner.commands) != 2 {
				t.Fatalf("recorded %d commands, want one create and one start: %v", len(runner.commands), runner.commands)
			}
			create, run := runner.commands[0], runner.commands[1]
			if !slices.Equal(create.Arguments[:3], []string{DockerExecutable, "create", "--pull=never"}) {
				t.Errorf("create argv = %v, want it to open with docker create --pull=never", create.Arguments)
			}
			if create.Arguments[len(create.Arguments)-1] != "frr:test" {
				t.Errorf("create argv = %v, want the image last", create.Arguments)
			}
			if slices.Contains(create.Arguments, "run") || slices.Contains(create.Arguments, "-d") {
				t.Errorf("create argv %v carries a run-only word", create.Arguments)
			}
			if create.Timeout != dockerCreateTimeout {
				t.Errorf("create bound = %v, want %v", create.Timeout, dockerCreateTimeout)
			}
			if !slices.Equal(run.Arguments, []string{DockerExecutable, "start", "lab-frr"}) {
				t.Errorf("start argv = %v, want docker start lab-frr", run.Arguments)
			}
			if run.Timeout != dockerStartTimeout {
				t.Errorf("start bound = %v, want %v", run.Timeout, dockerStartTimeout)
			}
		})
	}
}

// VALIDATES: a create that hit its bound names the step, the time it ran, the
// container, the image and the commands that inspect it, and no start runs.
// PREVENTS: a wedged create reported as "docker run did not finish within
// 1m0s", with nothing saying whether the create or the start hung.
func TestCreateDeadlineNamesTheStepAndHowToInspectIt(t *testing.T) {
	runner := &recordingRunner{run: func(command ProcessCommand) (ProcessResult, error) {
		if command.Arguments[1] == dockerCreateVerb {
			return ProcessResult{ExitCode: timeoutExitCode}, context.DeadlineExceeded
		}
		return ProcessResult{}, nil
	}}
	docker := newDocker(runner)
	_, err := docker.runContainer(t.Context(), labNetwork(), &PeerConfig{Name: "frr", Container: "lab-frr", Image: "frr:test", Host: 2})
	if err == nil {
		t.Fatal("a create that hit its bound was reported started")
	}
	for _, want := range []string{
		"container lab-frr (image frr:test)", "docker create lab-frr did not finish within 2m0s",
		"the create ran ", "wedged Docker daemon", "`docker container inspect lab-frr`",
		"`docker events --since 15m --filter container=lab-frr`", cleanupCommand,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("the error does not wrap the deadline: %v", err)
	}
	if !ContainerMayExist(err) {
		t.Error("a create the client gave up on may have made the container, so its removal is owed")
	}
	for _, command := range runner.commands {
		if command.Arguments[1] == dockerStartVerb {
			t.Errorf("a start ran after the create failed: %v", command.Arguments)
		}
	}
}

// VALIDATES: a start that fails after its create names the start step and the
// image, and the created container stays the caller's to remove.
// PREVENTS: a refused start read as a create failure, or its container left
// behind because nothing recorded that the create had made it.
func TestStartFailureNamesTheStartAndOwesTheRemoval(t *testing.T) {
	runner := &recordingRunner{run: func(command ProcessCommand) (ProcessResult, error) {
		if command.Arguments[1] == dockerStartVerb {
			return ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: failed to set up container networking"}, nil
		}
		return ProcessResult{}, nil
	}}
	err := newDocker(runner).RunDetached(t.Context(), DetachedContainer{Name: "ze-vpp-1", Image: "vpp:1"})
	if err == nil {
		t.Fatal("a refused start was reported started")
	}
	for _, want := range []string{"container ze-vpp-1 (image vpp:1)", "docker start ze-vpp-1 failed (exit 1)", "failed to set up container networking", "the start ran "} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
	if !ContainerMayExist(err) {
		t.Error("the create made the container, so its removal is owed")
	}
}

// VALIDATES: a create naming an image the daemon lacks fails at once, with
// the fix: the create never pulls, so the image step failed or the image was
// removed, and `docker image inspect` shows which.
// PREVENTS: a silent pull under the create bound, and a bare "No such image"
// that does not say the lab never pulls there.
func TestCreateOfAnAbsentImageSaysItNeverPulls(t *testing.T) {
	runner := &recordingRunner{run: func(command ProcessCommand) (ProcessResult, error) {
		if command.Arguments[1] == dockerCreateVerb {
			return ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: No such image: frr:test"}, nil
		}
		return ProcessResult{}, nil
	}}
	_, err := newDocker(runner).runContainer(t.Context(), labNetwork(), &PeerConfig{Name: "frr", Container: "lab-frr", Image: "frr:test", Host: 2})
	if err == nil {
		t.Fatal("a create of an absent image was reported started")
	}
	for _, want := range []string{"No such image: frr:test", "a create never pulls one (--pull=never)", "`docker image inspect frr:test`"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error lacks %q: %v", want, err)
		}
	}
	if len(runner.commands) != 1 {
		t.Errorf("recorded %v, want the create alone", runner.commands)
	}
}

// VALIDATES: every lab peer start logs how long its create and its start took,
// on the suite's progress sink, in the lab's `interop: <scenario>: ...` form.
// PREVENTS: a bound sized by guess, when the full suite run could measure it.
func TestSuiteLogsEachPeerStepTime(t *testing.T) {
	runner := &recordingRunner{}
	runner.run = kernelAnswering(func(ProcessCommand) (ProcessResult, error) {
		return ProcessResult{}, nil
	})
	var progress bytes.Buffer
	suite := Suite{
		Docker:   newDocker(runner),
		StagedZe: kernelCheckZe,
		NoBuild:  true,
		Progress: &progress,
		Scenarios: []ScenarioPlan{{
			Source:  ScenarioSource{Name: "timed", Directory: "/scenarios/timed", Checker: func(context.Context, *CheckContext) error { return nil }},
			Network: NetworkSpec{Name: "lab-net", Candidates: []Subnet{{IPv4: netip.MustParsePrefix("172.29.0.0/24")}}},
			Peers:   []PeerConfig{{Name: "ze", Container: "lab-ze", Image: "ze-image", Host: 2}},
		}},
	}
	if report := suite.Run(t.Context()); report.Passed != 1 {
		t.Fatalf("report = %#v, want one pass:\n%s", report, progress.String())
	}
	output := progress.String()
	at := strings.Index(output, "interop: timed: peer ze started: docker create ")
	if at < 0 {
		t.Fatalf("progress names no create time for peer ze:\n%s", output)
	}
	line, _, _ := strings.Cut(output[at:], "\n")
	if !strings.Contains(line, ", docker start ") {
		t.Errorf("the step line %q names no start time", line)
	}
}
