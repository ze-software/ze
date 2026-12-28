package interoplab

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	lesetup "github.com/ze-software/ze/internal/le/setup"
)

// VALIDATES: AC-11, AC-12: a detached container renders every typed need in
// a fixed order after the owner labels, so the reaper can find it.
// PREVENTS: a deployment or perf container started without the labels that let
// a later run remove it after a SIGKILL.
func TestRunDetachedRendersALabeledContainer(t *testing.T) {
	runner := &recordingRunner{}
	docker := newDocker(runner)
	err := docker.RunDetached(t.Context(), DetachedContainer{
		Name: "ze-vpp-1", Image: "vpp:1", Platform: "linux/amd64",
		Network: "le-perf-1", Address: netip.MustParseAddr("172.31.0.10"),
		Capabilities: []string{"NET_ADMIN"}, Devices: []string{"/dev/net/tun"},
		Mounts:           []Mount{{Source: "/tree", Target: "/src", ReadOnly: true}},
		Environment:      []EnvironmentVariable{{Name: "A", Value: "b"}},
		WorkingDirectory: "/src", Entrypoint: "sleep", Command: []string{"infinity"},
	})
	if err != nil {
		t.Fatalf("RunDetached: %v", err)
	}
	if len(runner.commands) != 2 {
		t.Fatalf("recorded %d commands, want one create and one start", len(runner.commands))
	}
	argv := runner.commands[0].Arguments
	labels := docker.owner.labelArguments(resourceContainer)
	want := []string{DockerExecutable, "create", "--pull=never", "--name", "ze-vpp-1"}
	want = append(want, labels...)
	want = append(want, "--network", "le-perf-1", "--ip", "172.31.0.10", "--platform", "linux/amd64",
		"--cap-add", "NET_ADMIN", "--device", "/dev/net/tun", "-v", "/tree:/src:ro", "-e", "A=b",
		"-w", "/src", "--entrypoint", "sleep", "vpp:1", "infinity")
	if !slices.Equal(argv, want) {
		t.Errorf("argv =\n%v\nwant\n%v", argv, want)
	}
	if start := runner.commands[1].Arguments; !slices.Equal(start, []string{DockerExecutable, "start", "ze-vpp-1"}) {
		t.Errorf("start argv = %v, want docker start ze-vpp-1", start)
	}
	if !slices.Contains(argv, labelRun) && !strings.Contains(strings.Join(argv, " "), labelRun) {
		t.Errorf("argv %v carries no %s label", argv, labelRun)
	}
}

// VALIDATES: a container that states how much memory it locks gets that limit, and no capability.
// PREVENTS: a VPP container that cannot map its AF_PACKET rings under Docker's own limit.
func TestRunDetachedBoundsLockedMemory(t *testing.T) {
	runner := &recordingRunner{}
	err := newDocker(runner).RunDetached(t.Context(), DetachedContainer{
		Name: "ze-vpp-1", Image: "vpp:1", LockedMemoryBytes: 256 << 20,
	})
	if err != nil {
		t.Fatalf("RunDetached: %v", err)
	}
	argv := runner.commands[0].Arguments
	at := slices.Index(argv, "--ulimit")
	if at < 0 || argv[at+1] != "memlock=268435456:268435456" {
		t.Errorf("argv %v does not limit the locked memory to 268435456 bytes", argv)
	}
	if slices.Contains(argv, "--cap-add") {
		t.Errorf("argv %v adds a capability", argv)
	}
}

// VALIDATES: WritableNetSysctl emits NetSysctlSecurityArguments into docker
// create before the image and command, confining writes under the AppArmor
// profile when the daemon applies AppArmor and refusing when that profile is
// absent.
// PREVENTS: a detached VPP container starting with read-only /proc/sys/net so
// confirmPair fails writing accept_ra=0, or starting unconfined under AppArmor.
func TestRunDetachedWritableNetSysctlAppliesSecurityArguments(t *testing.T) {
	writable := strings.Join(NetSysctlWriteArguments(), " ")
	for _, tc := range []struct {
		name, options, profiles, wantTail string
		refused                           bool
	}{
		{
			name:     "apparmor, profile loaded",
			options:  withAppArmor,
			profiles: NetSysctlAppArmorProfileName + " (enforce)\n",
			wantTail: writable + " --security-opt apparmor=" + NetSysctlAppArmorProfileName + " vpp:1 infinity",
		},
		{
			name:     "no apparmor",
			options:  `["name=seccomp,profile=builtin"]`,
			profiles: "",
			wantTail: writable + " vpp:1 infinity",
		},
		{
			name:     "apparmor, profile missing",
			options:  withAppArmor,
			profiles: "docker-default (enforce)\n",
			refused:  true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := labDaemon(t, tc.options, tc.profiles)
			err := newDocker(runner).RunDetached(t.Context(), DetachedContainer{
				Name:              "ze-vpp-1",
				Image:             "vpp:1",
				WritableNetSysctl: true,
				Command:           []string{"infinity"},
			})
			if tc.refused {
				if err == nil {
					t.Fatal("RunDetached accepted an unloaded AppArmor profile")
				}
				requireCommandOnItsOwnLine(t, err, AppArmorLoadCommandFor(NetSysctlAppArmorProfileName))
				if runArgv(runner) != nil {
					t.Errorf("docker create ran for a refused profile: %v", runArgv(runner))
				}
				if ContainerMayExist(err) {
					t.Error("ContainerMayExist returned true when refusal happened before docker create")
				}
				return
			}
			if err != nil {
				t.Fatalf("RunDetached: %v", err)
			}
			create := runArgv(runner)
			if create == nil {
				t.Fatal("no docker create recorded")
			}
			joined := strings.Join(create, " ")
			if !strings.HasSuffix(joined, tc.wantTail) {
				t.Errorf("docker create argv = %q, want suffix %q", joined, tc.wantTail)
			}
		})
	}
}

// VALIDATES: a detached spec that cannot be rendered is refused before docker runs.
// PREVENTS: an --ip with no --network reaching the daemon as an opaque failure.
func TestRunDetachedRefusesAnIncompleteSpec(t *testing.T) {
	cases := map[string]DetachedContainer{
		"no name":            {Image: "alpine"},
		"no image":           {Name: "x"},
		"address no network": {Name: "x", Image: "alpine", Address: netip.MustParseAddr("10.0.0.1")},
		"empty mount":        {Name: "x", Image: "alpine", Mounts: []Mount{{Target: "/src"}}},
	}
	for name, spec := range cases {
		t.Run(name, func(t *testing.T) {
			runner := &recordingRunner{}
			if err := newDocker(runner).RunDetached(t.Context(), spec); err == nil {
				t.Fatal("RunDetached accepted the spec")
			}
			if len(runner.commands) != 0 {
				t.Errorf("docker ran %v for a refused spec", runner.commands)
			}
		})
	}
}

// VALIDATES: an attached exec carries its bound, its streams and --interactive
// only when asked, and a non-zero exit or a canceled client is an error.
// PREVENTS: a daemon exec reading a closed stdin, or a failed install read as done.
func TestExecAttachedCarriesStreamsAndBound(t *testing.T) {
	runner := &recordingRunner{}
	docker := newDocker(runner)
	stdin := strings.NewReader("config")
	var out strings.Builder
	_, err := docker.ExecAttached(t.Context(), ContainerExec{
		Container: "c", Command: []string{"ze", "-"}, Interactive: true, Stdin: stdin,
		Environment: []EnvironmentVariable{{Name: "ZE_LOG", Value: "debug"}},
		Stdout:      &out, Stderr: &out, Timeout: time.Minute,
	})
	if err != nil {
		t.Fatalf("ExecAttached: %v", err)
	}
	command := runner.commands[0]
	want := []string{DockerExecutable, "exec", "--interactive", "-e", "ZE_LOG=debug", "c", "ze", "-"}
	if !slices.Equal(command.Arguments, want) {
		t.Errorf("argv = %v, want %v", command.Arguments, want)
	}
	if command.Timeout != time.Minute || command.Stdin != stdin || command.Stdout != &out {
		t.Errorf("exec lost its bound or streams: %+v", command)
	}

	runner.run = func(ProcessCommand) (ProcessResult, error) { return ProcessResult{ExitCode: 3}, nil }
	if _, err := docker.ExecAttached(t.Context(), ContainerExec{Container: "c", Command: []string{"false"}, Timeout: time.Second}); err == nil {
		t.Error("a non-zero exit returned no error")
	}
	if got := runner.commands[1].Arguments; slices.Contains(got, "--interactive") {
		t.Errorf("a non-interactive exec carried --interactive: %v", got)
	}
	runner.run = func(ProcessCommand) (ProcessResult, error) { return ProcessResult{}, context.Canceled }
	if _, err := docker.ExecAttached(t.Context(), ContainerExec{Container: "c", Command: []string{"sleep"}, Timeout: time.Second}); !errors.Is(err, context.Canceled) {
		t.Errorf("a canceled exec answered %v, want context.Canceled", err)
	}
	if _, err := docker.ExecAttached(t.Context(), ContainerExec{Container: "c", Command: []string{"x"}}); err == nil {
		t.Error("an unbounded exec was accepted")
	}
}

// VALIDATES: ImagePresent tells present, absent and "could not ask" apart.
// PREVENTS: a daemon that does not answer read as a missing image.
func TestImagePresentTellsAbsentFromUnknown(t *testing.T) {
	runner := &recordingRunner{}
	docker := newDocker(runner)
	if present, err := docker.ImagePresent(t.Context(), "alpine:3"); err != nil || !present {
		t.Errorf("present image answered %v, %v", present, err)
	}
	runner.run = func(ProcessCommand) (ProcessResult, error) {
		return ProcessResult{ExitCode: 1, Stderr: "Error response from daemon: No such image: alpine:3"}, nil
	}
	if present, err := docker.ImagePresent(t.Context(), "alpine:3"); err != nil || present {
		t.Errorf("absent image answered %v, %v", present, err)
	}
	runner.run = func(ProcessCommand) (ProcessResult, error) {
		return ProcessResult{ExitCode: 1, Stderr: "Cannot connect to the Docker daemon"}, nil
	}
	if _, err := docker.ImagePresent(t.Context(), "alpine:3"); err == nil {
		t.Error("an unreachable daemon answered absent with no error")
	}
}

// VALIDATES: ContainersFromImage lists every container created from one
// image, exited ones included, and a failed listing is an error.
// PREVENTS: a daemon that did not answer read as "no container survived",
// which would pass the kernel builder's teardown proof vacuously.
func TestContainersFromImageListsByAncestor(t *testing.T) {
	runner := &recordingRunner{}
	docker := newDocker(runner)
	runner.run = func(ProcessCommand) (ProcessResult, error) { return ProcessResult{Stdout: "abc\ndef\n"}, nil }
	ids, err := docker.ContainersFromImage(t.Context(), "ze-kernel-lifetime-x")
	if err != nil || !slices.Equal(ids, []string{"abc", "def"}) {
		t.Errorf("listing answered %v, %v; want [abc def]", ids, err)
	}
	want := []string{DockerExecutable, "ps", "-a", "-q", "--filter", "ancestor=ze-kernel-lifetime-x"}
	if got := runner.commands[0].Arguments; !slices.Equal(got, want) {
		t.Errorf("argv = %v, want %v", got, want)
	}
	runner.run = func(ProcessCommand) (ProcessResult, error) {
		return ProcessResult{ExitCode: 1, Stderr: "Cannot connect to the Docker daemon"}, nil
	}
	if ids, err := docker.ContainersFromImage(t.Context(), "ze-kernel-lifetime-x"); err == nil {
		t.Errorf("an unreachable daemon answered %v with no error", ids)
	}
	if _, err := docker.ContainersFromImage(t.Context(), ""); err == nil {
		t.Error("an empty image was listed")
	}
}

// VALIDATES: ContainerRunning reads the inspect state and tells a stopped
// container from one the daemon could not answer for.
// PREVENTS: a failed inspect read as "not running yet", which a wait loop
// would poll until its deadline and then blame the container.
func TestContainerRunningTellsStoppedFromUnknown(t *testing.T) {
	runner := &recordingRunner{}
	docker := newDocker(runner)
	runner.run = func(ProcessCommand) (ProcessResult, error) { return ProcessResult{Stdout: "true\n"}, nil }
	if running, err := docker.ContainerRunning(t.Context(), "dut"); err != nil || !running {
		t.Errorf("running container answered %v, %v", running, err)
	}
	want := []string{DockerExecutable, "container", "inspect", "--format", "{{.State.Running}}", "dut"}
	if got := runner.commands[0].Arguments; !slices.Equal(got, want) {
		t.Errorf("argv = %v, want %v", got, want)
	}
	runner.run = func(ProcessCommand) (ProcessResult, error) { return ProcessResult{Stdout: "false\n"}, nil }
	if running, err := docker.ContainerRunning(t.Context(), "dut"); err != nil || running {
		t.Errorf("exited container answered %v, %v", running, err)
	}
	runner.run = func(ProcessCommand) (ProcessResult, error) {
		return ProcessResult{ExitCode: 1, Stderr: "Error: No such object: dut"}, nil
	}
	if _, err := docker.ContainerRunning(t.Context(), "dut"); err == nil {
		t.Error("a failed inspect answered not running with no error")
	}
	runner.run = func(ProcessCommand) (ProcessResult, error) { return ProcessResult{Stdout: "\n"}, nil }
	if _, err := docker.ContainerRunning(t.Context(), "dut"); err == nil {
		t.Error("an empty inspect answer was read as a state")
	}
}

// VALIDATES: a named build context renders as one --build-context before the
// main context, and an incomplete one is refused before docker runs.
// PREVENTS: a raw argv escape for the freertr build, or a context path lost.
func TestBuildRendersNamedContexts(t *testing.T) {
	runner := &recordingRunner{}
	runner.run = func(ProcessCommand) (ProcessResult, error) { return ProcessResult{Stdout: "sha256:abc\n"}, nil }
	docker := newDocker(runner)
	build := ImageBuild{Name: "freertr", Tag: "freertr-interop", Context: t.TempDir(),
		NamedContexts: []NamedBuildContext{{Name: "freertr", Path: "/src/rtr"}}}
	if _, err := docker.Build(t.Context(), build); err != nil {
		t.Fatalf("Build: %v", err)
	}
	argv := runner.commands[len(runner.commands)-1].Arguments
	at := slices.Index(argv, "--build-context")
	// The main context arrives on stdin, so `-` stands where its path stood.
	if at < 0 || argv[at+1] != "freertr=/src/rtr" || at > slices.Index(argv, "-") {
		t.Errorf("argv %v lacks --build-context freertr=/src/rtr before the main context", argv)
	}
	ran := len(runner.commands)
	for _, named := range []NamedBuildContext{{Path: "/src"}, {Name: "x"}} {
		build.NamedContexts = []NamedBuildContext{named}
		if _, err := docker.Build(t.Context(), build); err == nil {
			t.Errorf("Build accepted the incomplete context %+v", named)
		}
	}
	if len(runner.commands) != ran {
		t.Errorf("an incomplete context still ran docker: %d commands", len(runner.commands)-ran)
	}
}

// VALIDATES: AC-7: a build that carries a named context refuses before
// `docker build` runs when the docker CLI has no buildx plugin, and names
// BuildKit, buildx, the setup command that installs it, and the install by
// hand for macOS and Linux. A build with no named
// context never probes, so its argv and command count stay as they were.
// PREVENTS: the legacy builder's usage text `unknown flag: --build-context`
// as the whole answer, or the named context dropped to make the build run.
func TestBuildRefusesNamedContextsWithoutBuildKit(t *testing.T) {
	runner := &recordingRunner{}
	runner.run = func(command ProcessCommand) (ProcessResult, error) {
		if command.Arguments[1] == "buildx" {
			return ProcessResult{ExitCode: 1, Stderr: "docker: unknown command: docker buildx\n"}, nil
		}
		return ProcessResult{Stdout: "sha256:abc\n"}, nil
	}
	docker := newDocker(runner)
	build := ImageBuild{Name: "freertr", Tag: "freertr-interop", Context: t.TempDir(),
		NamedContexts: []NamedBuildContext{{Name: "freertr", Path: "/src/rtr"}}}
	_, err := docker.Build(t.Context(), build)
	if err == nil {
		t.Fatal("Build with a named context ran without BuildKit")
	}
	for _, want := range []string{lesetup.BuildKitSetupCommand, "BuildKit", "buildx", "legacy builder", "freertr", "brew install docker-buildx", "cliPluginsExtraDirs", "docker-buildx-plugin", "unknown command"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal lacks %q:\n%v", want, err)
		}
	}
	for _, command := range runner.commands {
		if command.Arguments[1] == "build" {
			t.Errorf("docker build ran after the BuildKit probe failed: %v", command.Arguments)
		}
	}

	legacy := &recordingRunner{run: func(ProcessCommand) (ProcessResult, error) { return ProcessResult{Stdout: "sha256:abc\n"}, nil }}
	forced := newDocker(legacy)
	forced.environ = []string{"DOCKER_BUILDKIT=0"}
	_, err = forced.Build(t.Context(), build)
	if err == nil {
		t.Fatal("Build with a named context ran with DOCKER_BUILDKIT=0")
	}
	for _, want := range []string{"DOCKER_BUILDKIT=0", "unset DOCKER_BUILDKIT", "legacy builder"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("DOCKER_BUILDKIT refusal lacks %q:\n%v", want, err)
		}
	}
	for _, command := range legacy.commands {
		if command.Arguments[1] == "build" {
			t.Errorf("docker build ran under DOCKER_BUILDKIT=0: %v", command.Arguments)
		}
	}
	for _, want := range []string{"/opt/homebrew/lib/docker/cli-plugins", "/usr/local/lib/docker/cli-plugins"} {
		if probeErr := mustBuildKitRefusal(t, runner); !strings.Contains(probeErr, want) {
			t.Errorf("buildx refusal lacks the Homebrew plugin directory %q", want)
		}
	}

	plain := &recordingRunner{run: runner.run}
	build.NamedContexts = nil
	if _, err := newDocker(plain).Build(t.Context(), build); err != nil {
		t.Fatalf("Build with no named context: %v", err)
	}
	if len(plain.commands) != 1 || plain.commands[0].Arguments[1] != "build" {
		t.Errorf("a build with no named context ran %d commands, want only docker build", len(plain.commands))
	}
}

// VALIDATES: AC-18: a published port is bound on the host loopback at a port
// the daemon picks, after the network flags, with its transport named, and
// port 0 or a port with no transport is refused.
// PREVENTS: a test server published on every host interface, a UDP server
// published as TCP, or `-p` with no container port reaching the daemon as an
// opaque failure.
func TestRunDetachedPublishesOnLoopback(t *testing.T) {
	runner := &recordingRunner{}
	docker := newDocker(runner)
	err := docker.RunDetached(t.Context(), DetachedContainer{
		Name: "ze-labtest-1", Image: "stayrtr:1", PublishedPorts: []ContainerPort{TCPPort(3323), UDPPort(123)},
		Command: []string{"-bind", ":3323"},
	})
	if err != nil {
		t.Fatalf("RunDetached: %v", err)
	}
	want := []string{DockerExecutable, "create", "--pull=never", "--name", "ze-labtest-1"}
	want = append(want, docker.owner.labelArguments(resourceContainer)...)
	want = append(want, "-p", "127.0.0.1::3323/tcp", "-p", "127.0.0.1::123/udp", "stayrtr:1", "-bind", ":3323")
	if argv := runner.commands[0].Arguments; !slices.Equal(argv, want) {
		t.Errorf("argv =\n%v\nwant\n%v", argv, want)
	}

	for _, port := range []ContainerPort{TCPPort(0), {Number: 8080}} {
		refused := &recordingRunner{}
		if err := newDocker(refused).RunDetached(t.Context(), DetachedContainer{
			Name: "x", Image: "alpine", PublishedPorts: []ContainerPort{port},
		}); err == nil {
			t.Fatalf("RunDetached accepted container port %+v", port)
		}
		if len(refused.commands) != 0 {
			t.Errorf("docker ran %v for a refused spec", refused.commands)
		}
	}
}

// VALIDATES: AC-18: PublishedPort asks `docker port` for the port under its
// own transport and answers the first bound address; an answer that is no address is an error
// naming what the daemon printed.
// PREVENTS: a dual-stack answer read as one garbled address, or a parse
// failure turned into port 0.
func TestPublishedPortReadsTheFirstBinding(t *testing.T) {
	runner := &recordingRunner{run: func(ProcessCommand) (ProcessResult, error) {
		return ProcessResult{Stdout: "127.0.0.1:49153\n[::1]:49153\n"}, nil
	}}
	address, err := newDocker(runner).PublishedPort(t.Context(), "ze-labtest-1", TCPPort(3323))
	if err != nil {
		t.Fatalf("PublishedPort: %v", err)
	}
	if want := netip.MustParseAddrPort("127.0.0.1:49153"); address != want {
		t.Errorf("address = %v, want %v", address, want)
	}
	want := []string{DockerExecutable, "port", "ze-labtest-1", "3323/tcp"}
	if argv := runner.commands[0].Arguments; !slices.Equal(argv, want) {
		t.Errorf("argv = %v, want %v", argv, want)
	}

	garbled := &recordingRunner{run: func(ProcessCommand) (ProcessResult, error) {
		return ProcessResult{Stdout: "no binding\n"}, nil
	}}
	_, err = newDocker(garbled).PublishedPort(t.Context(), "ze-labtest-1", TCPPort(3323))
	if err == nil {
		t.Fatal("PublishedPort accepted an answer that is no address")
	}
	if !strings.Contains(err.Error(), "no binding") {
		t.Errorf("error %q does not name what docker printed", err)
	}

	udp := &recordingRunner{run: func(ProcessCommand) (ProcessResult, error) {
		return ProcessResult{Stdout: "127.0.0.1:49154\n"}, nil
	}}
	if _, err := newDocker(udp).PublishedPort(t.Context(), "ze-labtest-1", UDPPort(123)); err != nil {
		t.Fatalf("PublishedPort UDP: %v", err)
	}
	want = []string{DockerExecutable, "port", "ze-labtest-1", "123/udp"}
	if argv := udp.commands[0].Arguments; !slices.Equal(argv, want) {
		t.Errorf("argv = %v, want %v", argv, want)
	}

	unchosen := &recordingRunner{}
	if _, err := newDocker(unchosen).PublishedPort(t.Context(), "ze-labtest-1", ContainerPort{Number: 123}); err == nil {
		t.Fatal("PublishedPort accepted a port with no transport")
	}
	if len(unchosen.commands) != 0 {
		t.Errorf("docker ran %v for a port with no transport", unchosen.commands)
	}
}

// mustBuildKitRefusal answers the refusal text of a named-context build over
// runner, whose buildx probe fails.
func mustBuildKitRefusal(t *testing.T, runner *recordingRunner) string {
	t.Helper()
	build := ImageBuild{Name: "freertr", Tag: "freertr-interop", Dockerfile: "Dockerfile.freertr", Context: "/repo",
		NamedContexts: []NamedBuildContext{{Name: "freertr", Path: "/src/rtr"}}}
	_, err := newDocker(runner).Build(t.Context(), build)
	if err == nil {
		t.Fatal("Build with a named context ran without buildx")
	}
	return err.Error()
}

// VALIDATES: the BuildKit refusal names the docker config file the CLI in hand
// reads: $DOCKER_CONFIG/config.json when the docker environment sets it, the
// same path the setup step edits (lesetup.DockerConfigPath).
// PREVENTS: an instruction to edit ~/.docker/config.json on a host whose docker
// never opens that file.
func TestBuildKitRefusalNamesTheDockerConfigInUse(t *testing.T) {
	runner := &recordingRunner{}
	runner.run = func(command ProcessCommand) (ProcessResult, error) {
		if command.Arguments[1] == "buildx" {
			return ProcessResult{ExitCode: 1, Stderr: "docker: unknown command: docker buildx\n"}, nil
		}
		return ProcessResult{Stdout: "sha256:abc\n"}, nil
	}
	docker := newDocker(runner)
	docker.environ = append(slices.Clone(docker.environ), "DOCKER_CONFIG=/test/docker-config")
	build := ImageBuild{Name: "freertr", Tag: "freertr-interop", Dockerfile: "Dockerfile.freertr", Context: "/repo",
		NamedContexts: []NamedBuildContext{{Name: "freertr", Path: "/src/rtr"}}}
	_, err := docker.Build(t.Context(), build)
	if err == nil {
		t.Fatal("Build with a named context ran without BuildKit")
	}
	if !strings.Contains(err.Error(), "to /test/docker-config/config.json") {
		t.Errorf("the refusal does not name the config DOCKER_CONFIG selects:\n%v", err)
	}
	if strings.Contains(err.Error(), "~/.docker/config.json") {
		t.Errorf("the refusal names ~/.docker/config.json although DOCKER_CONFIG moves it:\n%v", err)
	}
}

// VALIDATES: PeerConfig.Devices and PeerConfig.WritableNetSysctl emit --device
// and NetSysctlSecurityArguments into docker create. Empty device paths fail
// before docker runs.
// PREVENTS: VPP or FRR lab peers silently missing /dev/net/tun, /dev/vhost-net,
// or writable /proc/sys/net under Docker.
func TestRunPeerContainerDevicesAndWritableNetSysctl(t *testing.T) {
	network := Network{Name: "ze-net", IPv4: netip.MustParsePrefix("172.30.0.0/24")}

	runner := labDaemon(t, withAppArmor, NetSysctlAppArmorProfileName+" (enforce)\n")
	if _, err := newDocker(runner).runContainer(t.Context(), network, &PeerConfig{
		Name:              "ze",
		Container:         "ze-vpp-pe",
		Image:             "ze-vpp-deployment",
		Host:              2,
		Capabilities:      []string{"NET_ADMIN"},
		Devices:           []string{"/dev/net/tun", "/dev/vhost-net"},
		WritableNetSysctl: true,
		Command:           []string{"start"},
	}); err != nil {
		t.Fatalf("runContainer: %v", err)
	}
	create := runArgv(runner)
	if create == nil {
		t.Fatal("no docker create recorded")
	}
	joined := strings.Join(create, " ")
	for _, want := range []string{
		"--device /dev/net/tun --device /dev/vhost-net",
		strings.Join(NetSysctlWriteArguments(), " "),
		"--security-opt apparmor=" + NetSysctlAppArmorProfileName,
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("docker create argv = %q, missing %q", joined, want)
		}
	}

	emptyRunner := &recordingRunner{}
	if _, err := newDocker(emptyRunner).runContainer(t.Context(), network, &PeerConfig{
		Name:      "ze",
		Container: "ze-vpp-pe",
		Image:     "ze-vpp-deployment",
		Host:      2,
		Devices:   []string{" "},
	}); err == nil {
		t.Fatal("runContainer accepted an empty device path")
	} else if len(emptyRunner.commands) != 0 {
		t.Errorf("docker ran %v for an empty device path", emptyRunner.commands)
	}
}
