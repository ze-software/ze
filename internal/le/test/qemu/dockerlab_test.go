// Design: docs/architecture/testing/qemu-integration.md -- Docker labs on the docker-host image

package testqemu

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/appliance/dockerhost"
)

// VALIDATES: spec AC-9's boot, TestDockerLabBootsTheDockerHostImage's row:
// QEMU boots the docker-host image (snapshot=on, so the cached file is never
// written), then the cidata volume as the last virtio disk; arm64 names its
// UEFI firmware and amd64 none; both ask for -cpu max; every share is exported at its host path; and
// no Alpine kernel, initramfs or ISO is on the line.
// PREVENTS: a boot that writes the shared image, an arm64 guest with no
// firmware, a share the guest mounts somewhere a bind mount does not look, and
// the Alpine medium creeping back.
func TestDockerLabBootsTheDockerHostImage(t *testing.T) {
	for _, goarch := range []string{ArchARM64, "amd64"} {
		t.Run(goarch, func(t *testing.T) {
			vm := dockerLabVM{
				goarch: goarch, accelerator: "hvf", firmware: "/fw/edk2-aarch64-code.fd",
				image: "/cache/docker-host.img", cidata: "/run/cidata.iso", console: "/run/console.log",
				memory: "4096", cpus: "4", sshPort: 2222,
				shares: []dockerLabShare{{tag: "zelab0", host: "/Users/someone/ze", point: "/Users/someone/ze"}, {tag: "zelab1", host: "/scratch/tmp", point: "/scratch/tmp"}},
			}
			argv := strings.Join(vm.argv(), " ")
			image := strings.Index(argv, "-drive file=/cache/docker-host.img,format=raw,if=virtio,snapshot=on")
			cidata := strings.Index(argv, "-drive file=/run/cidata.iso,format=raw,if=virtio,readonly=on")
			if image < 0 || cidata < image {
				t.Errorf("want the image drive with snapshot=on, then the read-only cidata drive:\n%s", argv)
			}
			if hasFirmware := strings.Contains(argv, "-bios /fw/edk2-aarch64-code.fd"); hasFirmware != (goarch == ArchARM64) {
				t.Errorf("firmware on the line = %v for %s:\n%s", hasFirmware, goarch, argv)
			}
			// -cpu max on both: an amd64 guest left on QEMU's qemu64 baseline
			// advertises no SSE4 or AVX, and VPP's vector intrinsics
			// (u32x4_gather) do not build in it.
			if !strings.Contains(argv, "-cpu max") {
				t.Errorf("%s argv lacks -cpu max:\n%s", goarch, argv)
			}
			for _, want := range []string{
				"-virtfs local,path=/Users/someone/ze,mount_tag=zelab0,",
				"-virtfs local,path=/scratch/tmp,mount_tag=zelab1,",
				"hostfwd=tcp:127.0.0.1:2222-:22",
				"virtconsole,chardev=console0",
			} {
				if !strings.Contains(argv, want) {
					t.Errorf("argv lacks %q:\n%s", want, argv)
				}
			}
			for _, banned := range []string{"-kernel", "-initrd", "-cdrom", "alpine"} {
				if strings.Contains(argv, banned) {
					t.Errorf("argv carries %q:\n%s", banned, argv)
				}
			}
		})
	}
}

// VALIDATES: the cidata le writes passes the guest's own parser, and every
// share is a 9p mount at its host path (spec R-7).
// METHOD: write the file set to a directory and run dockerhost.ParseCidata,
// the function the guest runs at boot.
// PREVENTS: a volume the guest refuses at boot, which shows only on the
// guest's console, and a checkout mounted where the host le's paths do not
// resolve.
func TestDockerLabCidataPassesTheGuestParser(t *testing.T) {
	guest := dockerLabGuest{
		instanceID: "docker-lab-42-1761040000", publicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAITest ze-docker-lab",
		shares: []dockerLabShare{{tag: "zelab0", host: "/Users/someone/Code/ze", point: "/Users/someone/Code/ze"}},
	}
	dir := t.TempDir()
	for _, file := range guest.cidataFiles() {
		if err := os.WriteFile(filepath.Join(dir, file.name), file.body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	parsed, err := dockerhost.ParseCidata(dir)
	if err != nil {
		t.Fatalf("the guest refuses le's cidata: %v", err)
	}
	if parsed.User != dockerLabUser || parsed.Home != dockerLabHome || parsed.UID != 1001 {
		t.Errorf("user %q home %q uid %d", parsed.User, parsed.Home, parsed.UID)
	}
	if !slices.Equal(parsed.AuthorizedKeys, []string{guest.publicKey}) {
		t.Errorf("authorized keys %q, want the run's key alone", parsed.AuthorizedKeys)
	}
	want := []dockerhost.Mount{{Tag: "zelab0", Point: "/Users/someone/Code/ze", FSType: "9p", Options: ninePOptions}}
	if !slices.Equal(parsed.Mounts, want) {
		t.Errorf("mounts %+v, want %+v", parsed.Mounts, want)
	}
	var foundBoot bool
	for _, file := range guest.cidataFiles() {
		if file.name == "boot.sh" {
			foundBoot = true
			if !strings.Contains(string(file.body), "[ ! -w /proc/sys/net/core/rmem_max ] || printf '67108864\\n' > /proc/sys/net/core/rmem_max") {
				t.Errorf("boot.sh does not guard and raise init_net rmem_max floor for managed VPP containers:\n%s", file.body)
			}
		}
	}
	if !foundBoot {
		t.Error("cidataFiles did not emit boot.sh")
	}
}

// VALIDATES: the host le runs the kernel check probing with the linux ze,
// then the lab as `le <words>`, under `env` with the lab's assignments only,
// and both reach the guest's daemon through DOCKER_HOST.
// PREVENTS: a lab run against the host's own Docker, and a selector that
// reaches the check rather than the lab.
func TestDockerLabHostLeTargetsTheForwardedSocket(t *testing.T) {
	check := dockerLabCheckArgv("/ze", "/ze/tmp/qemu/linux-arm64/ze")
	if got := strings.Join(check, " "); got != "/ze/le setup docker kernel check ze /ze/tmp/qemu/linux-arm64/ze" {
		t.Errorf("check argv %q", got)
	}
	lab := dockerLabHostArgv("/ze", []string{"test", "integration", "interop-ipsec"}, []string{"IPSEC_INTEROP_SCENARIO=mobike-initiator"})
	if got := strings.Join(lab, " "); got != "env IPSEC_INTEROP_SCENARIO=mobike-initiator /ze/le test integration interop-ipsec" {
		t.Errorf("lab argv %q", got)
	}
	environ := dockerLabEnviron([]string{"HOME=/h", "DOCKER_HOST=unix:///Users/h/.colima/ze/docker.sock"}, "/run/user/1000/zdl-1/docker.sock")
	if !slices.Contains(environ, "DOCKER_HOST=unix:///run/user/1000/zdl-1/docker.sock") || slices.Contains(environ, "DOCKER_HOST=unix:///Users/h/.colima/ze/docker.sock") {
		t.Errorf("environ %q does not name the forwarded socket alone", environ)
	}
	if _, err := dockerLabEnvironment("FOO=bar", false); err == nil {
		t.Error("env without a lab was accepted")
	}
	if _, err := dockerLabEnvironment("lower=bar", true); err == nil {
		t.Error("a lower-case env name was accepted")
	}
}

// VALIDATES: the lab's ssh offers the run's key alone and never stores it in
// the user's ssh-agent, whatever ~/.ssh/config says.
// METHOD: read the options every lab ssh call is built from.
// PREVENTS: "AddKeysToAgent yes" in the user's configuration leaving one key
// per run in the agent, until servers refuse the user's own logins with "too
// many authentication failures".
func TestDockerLabKeyStaysOutOfTheAgent(t *testing.T) {
	argv := strings.Join(dockerLabSession{key: "/run/key", port: 2222}.args(), " ")
	for _, want := range []string{"-i /run/key", "-o IdentitiesOnly=yes", "-o AddKeysToAgent=no"} {
		if !strings.Contains(argv, want) {
			t.Errorf("ssh options lack %q:\n%s", want, argv)
		}
	}
}

// VALIDATES: the action is registered with its keywords, so `./le test qemu`
// lists it and the grammar accepts lab, env, command, kernel and timeout.
func TestDockerLabActionIsRegistered(t *testing.T) {
	for _, action := range Actions().Actions {
		if action.Verb != dockerLabVerb {
			continue
		}
		keywords := map[string]bool{}
		for _, parameter := range action.Parameters {
			keywords[parameter.Keyword] = true
		}
		for _, want := range []string{keywordLab, keywordEnv, keywordCommand, keywordKernel, keywordTimeout} {
			if !keywords[want] {
				t.Errorf("%s does not take %q", dockerLabVerb, want)
			}
		}
		return
	}
	t.Fatalf("no %s action in the test qemu table", dockerLabVerb)
}

// Fakes for TestDockerLabForwardsOneInterruptThenStopsTheVM. Each appends
// what it saw to $LOG, so the test reads the order of events. The ssh fake
// creates the socket file under umask 177, as ssh does under
// StreamLocalBindMask=0177, so the file is 0600 from creation: a create then
// chmod left a window in which forward's poll saw 0644 and failed the run.
const (
	fakeDockerLabQEMU = `#!/bin/sh
trap 'echo "qemu stopped" >> "$LOG"; exit 0' INT TERM
while :; do sleep 0.1; done
`
	fakeDockerLabSSH = `#!/bin/sh
while [ $# -gt 0 ]; do [ "$1" = -L ] && sock="${2%%:*}"; shift; done
(umask 177 && : > "$sock")
trap 'exit 0' TERM
while :; do sleep 0.1; done
`
	fakeDockerLabLe = `#!/bin/sh
echo "le $* DOCKER_HOST=$DOCKER_HOST" >> "$LOG"
[ "$1" = setup ] && exit 0
trap 'echo "le teardown" >> "$LOG"; exit 130' INT
while :; do sleep 0.1; done
`
)

// VALIDATES: spec AC-10's order, over fakes. The host le runs the check, then
// the lab, both with DOCKER_HOST on the forwarded socket; one interrupt of the
// run reaches the lab le once and its own teardown runs; le then lists the
// guest's leftovers, "none", and only after that is the VM stopped; the run
// answers interrupted, exit 1.
// METHOD: dockerLab over a fake QEMU and ssh forward on PATH, a fake le at the
// checkout root, and ops.Run answering ssh-keygen and the guest commands; the
// root context is canceled once the lab le logs its start.
// PREVENTS: a VM stopped under a lab that is still removing its containers,
// a leftover listing that never runs after an interrupt, and an interrupt
// that ends the run with exit 0.
func TestDockerLabForwardsOneInterruptThenStopsTheVM(t *testing.T) {
	run, _, logPath := fakeDockerLabRun(t)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan DockerLabReport, 1)
	go func() {
		report, err := run.dockerLab(ctx, dockerLabRequest{image: "/img", linuxZe: "/ze", lab: []string{"test", "lab"}})
		if err != nil {
			t.Errorf("dockerLab: %v", err)
			appendLog(t, logPath, "le test lab (failed)")
		}
		finished <- report
	}()
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(readLog(t, logPath), "le test lab"); {
		if time.Now().After(deadline) {
			t.Fatalf("the lab le never started; events:\n%s", readLog(t, logPath))
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	report := <-finished

	if !report.Interrupted || dockerLabExitCode(&report, true) != 1 || report.LeftBehind != "none" {
		t.Errorf("report %+v: want interrupted, exit 1, left behind none", report)
	}
	events := strings.Split(strings.TrimSpace(readLog(t, logPath)), "\n")
	if len(events) != 5 {
		t.Fatalf("events %q, want check, lab, teardown, listing, qemu stopped", events)
	}
	socket := "DOCKER_HOST=unix://" + filepath.Join(run.ops.Getenv("XDG_RUNTIME_DIR"), "zdl-")
	for i, want := range []string{"le setup docker kernel check ze /ze " + socket, "le test lab " + socket, "le teardown", "listing", "qemu stopped"} {
		if !strings.HasPrefix(events[i], want) {
			t.Errorf("event %d = %q, want it to start %q", i, events[i], want)
		}
	}
}

// fakeDockerLabRun answers a Run whose QEMU and ssh forward are the fakes on
// PATH and whose checkout root holds the fake le, with ops.Run answering
// ssh-keygen and the guest's leftover listing, and the checkout and the event
// log it writes to.
func fakeDockerLabRun(t *testing.T) (*Run, string, string) {
	t.Helper()
	return fakeDockerLabRunAt(t, "")
}

// fakeDockerLabRunAt is fakeDockerLabRun with the checkout at nested, a
// relative path under the fixture's directory, so a test can make the
// checkout's path as long as it needs. The forwarded socket's base,
// XDG_RUNTIME_DIR in run.ops.Getenv, is a short directory of its own.
func fakeDockerLabRunAt(t *testing.T, nested string) (*Run, string, string) {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "zdl") // under /tmp: the fake guest's share root
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) }) //nolint:errcheck // test cleanup
	tree := filepath.Join(root, nested)
	if err := os.MkdirAll(filepath.Join(tree, "tmp"), 0o700); err != nil {
		t.Fatal(err)
	}
	socketBase, err := os.MkdirTemp("/tmp", "zds") // short: the socket path must fit sun_path
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(socketBase) }) //nolint:errcheck // test cleanup
	bin := t.TempDir()
	for name, body := range map[string]string{runQEMUBinary("amd64"): fakeDockerLabQEMU, sshProgram: fakeDockerLabSSH} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o700); err != nil { //nolint:gosec // an executable test fixture
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(tree, "le"), []byte(fakeDockerLabLe), 0o700); err != nil { //nolint:gosec // an executable test fixture
		t.Fatal(err)
	}
	logPath := filepath.Join(tree, "events.log")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LOG", logPath)

	run := NewRun(tree, RunOptions{Memory: "512", CPUs: "1", Boot: 10 * time.Second, Timeout: time.Minute, SSHPort: 2222, HardwareOnly: true})
	// The fake guest mounts nothing; the tree sits under /tmp, a share root.
	run.shareMountRoots = append(run.shareMountRoots, "/tmp")
	run.ops.GOARCH = "amd64"
	run.ops.Accelerator = func() string { return acceleratorKVM }
	run.ops.Sleep = func(context.Context, time.Duration) error { return nil }
	run.ops.Getenv = func(name string) string {
		if name == "XDG_RUNTIME_DIR" {
			return socketBase
		}
		return os.Getenv(name)
	}
	run.ops.Run = func(_ context.Context, spec commandSpec) (commandResult, error) {
		if spec.Name == "ssh-keygen" {
			key := spec.Args[len(spec.Args)-1]
			if err := os.WriteFile(key+".pub", []byte("ssh-ed25519 AAAAtest ze-docker-lab\n"), 0o600); err != nil {
				return commandResult{}, err
			}
			return commandResult{}, nil
		}
		remote := spec.Args[len(spec.Args)-1]
		if strings.HasPrefix(remote, "left=") {
			appendLog(t, logPath, "listing")
			spec.Stdout.Write([]byte("docker-lab: left behind: none\n")) //nolint:errcheck // a strings.Builder
		}
		return commandResult{}, nil
	}
	return run, tree, logPath
}

// VALIDATES: with no lab the run ends at the host le's kernel check: no lab
// le starts, the VM stops, and the run answers the check's exit, 0.
// METHOD: dockerLab over the fakes of TestDockerLabForwardsOneInterruptThenStopsTheVM
// with an empty lab, reading the event log.
// PREVENTS: an empty lab running `le` bare, which lists actions and exits 0,
// read as a passing lab.
func TestDockerLabWithoutALabEndsAtTheCheck(t *testing.T) {
	run, _, logPath := fakeDockerLabRun(t)
	report, err := run.dockerLab(t.Context(), dockerLabRequest{image: "/img", linuxZe: "/ze"})
	if err != nil {
		t.Fatalf("dockerLab: %v", err)
	}
	if report.Interrupted || report.CheckExit != 0 || dockerLabExitCode(&report, false) != 0 {
		t.Errorf("report %+v: want the check's exit 0, not interrupted", report)
	}
	events := strings.Split(strings.TrimSpace(readLog(t, logPath)), "\n")
	socket := "DOCKER_HOST=unix://" + filepath.Join(run.ops.Getenv("XDG_RUNTIME_DIR"), "zdl-")
	if len(events) == 0 || !strings.HasPrefix(events[0], "le setup docker kernel check ze /ze "+socket) {
		t.Fatalf("events %q, want the kernel check first", events)
	}
	for _, event := range events[1:] {
		if strings.HasPrefix(event, "le ") {
			t.Errorf("a host le ran after the check with no lab: %q", event)
		}
	}
	if events[len(events)-1] != "qemu stopped" {
		t.Errorf("events %q, want the VM stopped last", events)
	}
}

// VALIDATES: a checkout whose path leaves the old in-checkout socket,
// tmp/qemu/docker-lab-<n>/docker.sock, above unixSocketPathMax no longer
// refuses: the run reaches the host le's check with DOCKER_HOST on a socket
// in a private directory under XDG_RUNTIME_DIR, and removes that directory
// and the checkout's run directory when it returns.
// METHOD: dockerLab over the fakes of TestDockerLabForwardsOneInterruptThenStopsTheVM
// with the checkout nested deep enough that the old socket path is too long,
// reading the event log and both directories afterwards.
// PREVENTS: docker-lab refusing to start from a .claude/worktrees/ checkout,
// where ai/owner/machines.md requires cross-machine work to run.
func TestDockerLabRunsFromALongCheckoutPath(t *testing.T) {
	run, tree, logPath := fakeDockerLabRunAt(t, strings.Repeat("a-long-checkout-directory/", 5))
	if old := filepath.Join(tree, "tmp", "qemu", "docker-lab-4294967295", "docker.sock"); len(old) <= unixSocketPathMax {
		t.Fatalf("the fixture checkout %s is too short to prove anything: the old socket %s is %d bytes", tree, old, len(old))
	}
	report, err := run.dockerLab(t.Context(), dockerLabRequest{image: "/img", linuxZe: "/ze"})
	if err != nil {
		t.Fatalf("dockerLab from a %d-byte checkout: %v", len(tree), err)
	}
	if report.CheckExit != 0 {
		t.Errorf("report %+v: want the check's exit 0", report)
	}
	socketBase := run.ops.Getenv("XDG_RUNTIME_DIR")
	events := strings.Split(strings.TrimSpace(readLog(t, logPath)), "\n")
	socket := "DOCKER_HOST=unix://" + filepath.Join(socketBase, "zdl-")
	if !strings.HasPrefix(events[0], "le setup docker kernel check ze /ze "+socket) || !strings.HasSuffix(events[0], "/docker.sock") {
		t.Fatalf("events %q, want the kernel check first, on a socket under %s", events, socketBase)
	}
	if entries, err := os.ReadDir(socketBase); err != nil || len(entries) != 0 {
		t.Errorf("socket base %s holds %v (err %v) after the run, want the run's socket directory removed", socketBase, entries, err)
	}
	entries, err := os.ReadDir(run.vmRecordDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "docker-lab-") && entry.IsDir() {
			t.Errorf("run directory %s left behind", entry.Name())
		}
	}
}

// VALIDATES: the socket's directory is made private (0700) under
// XDG_RUNTIME_DIR, else TMPDIR, else /tmp; and a base so long the socket
// path cannot fit refuses, naming the variable and the command that fixes it
// on the last line, and hands back the directory it made for removal.
// METHOD: dockerLabSocketBase over fake environments, then dockerLabSocket
// under a short base and under a base nested past unixSocketPathMax.
// PREVENTS: a socket path ssh cannot bind reached only after the VM boots,
// and a refusal that names no fix.
func TestDockerLabSocketDirectory(t *testing.T) {
	for _, env := range []struct{ xdg, tmp, variable, base string }{
		{"/run/user/1000", "/var/tmp", "XDG_RUNTIME_DIR", "/run/user/1000"},
		{"", "/var/tmp", "TMPDIR", "/var/tmp"},
		{"", "", "TMPDIR", "/tmp"},
	} {
		variable, base := dockerLabSocketBase(func(name string) string {
			switch name {
			case "XDG_RUNTIME_DIR":
				return env.xdg
			case "TMPDIR":
				return env.tmp
			}
			return ""
		})
		if variable != env.variable || base != env.base {
			t.Errorf("XDG_RUNTIME_DIR=%q TMPDIR=%q: base %s from %s, want %s from %s", env.xdg, env.tmp, base, variable, env.base, env.variable)
		}
	}

	run, _, _ := fakeDockerLabRun(t)
	socket, dir, err := run.dockerLabSocket()
	if err != nil {
		t.Fatalf("dockerLabSocket under a short base: %v", err)
	}
	if filepath.Dir(socket) != dir || filepath.Dir(dir) != run.ops.Getenv("XDG_RUNTIME_DIR") {
		t.Errorf("socket %s in %s, want docker.sock in a directory under %s", socket, dir, run.ops.Getenv("XDG_RUNTIME_DIR"))
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("socket directory %s: %v, err %v; want mode 0700", dir, info, err)
	}

	long := filepath.Join(run.ops.Getenv("XDG_RUNTIME_DIR"), strings.Repeat("a-long-runtime-directory/", 5))
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	run.ops.Getenv = func(name string) string {
		if name == "XDG_RUNTIME_DIR" {
			return long
		}
		return ""
	}
	_, dir, err = run.dockerLabSocket()
	if err == nil {
		t.Fatal("a socket path above unixSocketPathMax was accepted")
	}
	if dir == "" || filepath.Dir(dir) != long {
		t.Errorf("refusal handed back directory %q, want the one it made under %s for the caller to remove", dir, long)
	}
	lines := strings.Split(err.Error(), "\n")
	if !strings.Contains(lines[0], "XDG_RUNTIME_DIR="+long) || lines[len(lines)-1] != "  XDG_RUNTIME_DIR=/tmp ./le test qemu docker-lab <same arguments>" {
		t.Errorf("refusal %q: want the variable on the first line and the fix command alone on the last", err)
	}
}

func appendLog(t *testing.T, path, line string) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own file
	if err != nil {
		t.Error(err)
		return
	}
	defer file.Close()            //nolint:errcheck // test fixture
	file.WriteString(line + "\n") //nolint:errcheck // test fixture
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // the test's own file
	if err != nil {
		return ""
	}
	return string(data)
}

// TestDockerLabRefusesAShareTheGuestCannotMount checks share points under
// each writable guest root, on a root itself and outside every root.
//
// VALIDATES: review R1-4: a share outside /Users, /home and /mnt is refused
// before the VM boots, naming the share, why, and the fix.
// PREVENTS: a checkout under /opt or /private/tmp failing to mount inside
// the guest, reported only on the guest's console.
func TestDockerLabRefusesAShareTheGuestCannotMount(t *testing.T) {
	for _, point := range []string{"/Users/someone/Code/ze", "/home/runner/work/ze", "/mnt/cache"} {
		if err := refuseUnmountableShare(point, dockerhost.ShareMountRoots()); err != nil {
			t.Errorf("refused %s: %v", point, err)
		}
	}
	for _, point := range []string{"/opt/ze", "/private/tmp/ze", "/Users", "/homework/ze"} {
		err := refuseUnmountableShare(point, dockerhost.ShareMountRoots())
		if err == nil {
			t.Errorf("accepted %s, which the guest cannot mount", point)
			continue
		}
		for _, want := range []string{point, "read-only root", "/Users, /home", "Fix:"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal of %s lacks %q: %v", point, want, err)
			}
		}
	}
}

// TestDockerLabRunRefusesAShareBeforeQEMUStarts proves the share refusal is
// reached through the run's entry point, not only through the helper.
//
// VALIDATES: review R2-3: dockerLab over a checkout outside every writable
// guest root (the fake run's tree under /tmp, with the production roots)
// answers the share refusal, and neither ssh-keygen nor QEMU ever runs.
// METHOD: the fakes of TestDockerLabForwardsOneInterruptThenStopsTheVM with
// shareMountRoots reset to dockerhost.ShareMountRoots(), ops.Run and
// ops.Start recording every call.
// PREVENTS: a refactor of dockerLabPrepare that drops the dockerLabShares
// call or moves it after the boot, which the helper's own test cannot see.
func TestDockerLabRunRefusesAShareBeforeQEMUStarts(t *testing.T) {
	run, tree, logPath := fakeDockerLabRun(t)
	run.shareMountRoots = dockerhost.ShareMountRoots()
	var started []string
	run.ops.Run = func(_ context.Context, spec commandSpec) (commandResult, error) {
		started = append(started, spec.Name)
		return commandResult{}, nil
	}
	run.ops.Start = func(command *exec.Cmd) error {
		started = append(started, command.Path)
		return errors.New("QEMU started after the share refusal should have stopped the run")
	}

	_, err := run.dockerLab(t.Context(), dockerLabRequest{image: "/img", linuxZe: "/ze"})
	if err == nil {
		t.Fatalf("dockerLab over %s outside every guest root succeeded, want the share refusal", tree)
	}
	for _, want := range []string{"docker-lab cannot share " + tree, "read-only root", "Fix:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("dockerLab error lacks %q: %v", want, err)
		}
	}
	if len(started) != 0 {
		t.Errorf("commands ran before the share refusal: %q", started)
	}
	if events := readLog(t, logPath); events != "" {
		t.Errorf("the run reached the guest: events %q", events)
	}
}

// fakeDockerLabQEMUForwardFails is a QEMU that reports a forwarding rule it
// could not set up, then runs until it is stopped.
const fakeDockerLabQEMUForwardFails = `#!/bin/sh
echo "qemu-system-x86_64: Could not set up host forwarding rule 'tcp:127.0.0.1:2222-:22'" >&2
trap 'exit 0' INT TERM
while :; do sleep 0.1; done
`

// TestDockerLabBootFailureCarriesQEMUErrors proves a guest that never answers
// is reported with what QEMU wrote, although the run directory holding
// qemu-errors.log is removed when the run returns.
//
// VALIDATES: the 2026-10-11 row of
// plan/journal/parallel-copies-collide-on-a-deterministic-port.md: a QEMU
// that cannot bind its forwarded port no longer reads only as "sshd did not
// answer"; its own error text reaches the operator.
// METHOD: the fakes of TestDockerLabForwardsOneInterruptThenStopsTheVM, with a
// QEMU that writes a forwarding error to stderr and a guest ssh that never
// answers; the first ssh probe waits, bounded, until the error is in the log.
// PREVENTS: the cause deleted with the run directory.
func TestDockerLabBootFailureCarriesQEMUErrors(t *testing.T) {
	run, tree, _ := fakeDockerLabRun(t)
	qemu, err := exec.LookPath(runQEMUBinary("amd64"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(qemu, []byte(fakeDockerLabQEMUForwardFails), 0o700); err != nil { //nolint:gosec // an executable test fixture
		t.Fatal(err)
	}
	run.Options.Boot = time.Millisecond
	keygen := run.ops.Run
	run.ops.Run = func(ctx context.Context, spec commandSpec) (commandResult, error) {
		if spec.Name == "ssh-keygen" {
			return keygen(ctx, spec)
		}
		pattern := filepath.Join(tree, "tmp", "qemu", "docker-lab-*", "qemu-errors.log")
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && !qemuLogWritten(pattern); {
			time.Sleep(20 * time.Millisecond)
		}
		return commandResult{Code: 255}, nil
	}

	_, err = run.dockerLab(t.Context(), dockerLabRequest{image: "/img", linuxZe: "/ze"})
	if err == nil {
		t.Fatal("dockerLab with a guest that never answers succeeded")
	}
	for _, want := range []string{"sshd did not answer", "Could not set up host forwarding rule", "guest console", "Fix:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("boot failure lacks %q: %v", want, err)
		}
	}
}

// qemuLogWritten reports whether the one file pattern matches holds text.
func qemuLogWritten(pattern string) bool {
	logs, err := filepath.Glob(pattern)
	if err != nil || len(logs) != 1 {
		return false
	}
	data, err := os.ReadFile(logs[0]) //nolint:gosec // the run's own file
	return err == nil && len(data) > 0
}

// TestDockerLabPrepareOwnsItsConsole proves two preparations using the same
// reserved SSH port own different console files, without starting a VM.
// METHOD: call the actual constructor over osRunFS twice, write distinct
// console bytes through each returned path, and compare filesystem identities.
// PREVENTS: a later run reusing, replacing or truncating an earlier console.
func TestDockerLabPrepareOwnsItsConsole(t *testing.T) {
	run, _, _ := fakeDockerLabRun(t)
	port, held := reservedReleasedLoopbackPort(t)
	t.Cleanup(held.Release)
	run.Options.SSHPort = port
	run.ops.FS = osRunFS{}

	// Only prerequisite lookup and key generation are stubbed. Console names
	// and every filesystem operation still come from the actual constructor.
	run.ops.Look = func(name string) (string, error) {
		if name == runQEMUBinary("amd64") {
			return name, nil
		}
		if name == "ssh-keygen" {
			return name, nil
		}
		return "", errors.New("unexpected constructor prerequisite: " + name)
	}
	keygen := run.ops.Run
	run.ops.Run = func(ctx context.Context, spec commandSpec) (commandResult, error) {
		if spec.Name != "ssh-keygen" {
			t.Errorf("constructor attempted unexpected command %q", spec.Name)
			return commandResult{}, errors.New("only fixture ssh-keygen is permitted")
		}
		return keygen(ctx, spec)
	}
	run.ops.Start = func(command *exec.Cmd) error {
		t.Errorf("constructor attempted to start a child: %s", command.Path)
		return errors.New("console ownership test must not start a child")
	}

	first, _, err := run.dockerLabPrepare(t.Context(), "/img", "")
	if err != nil {
		t.Fatalf("first dockerLabPrepare: %v", err)
	}
	if _, err := os.Stat(first.console); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stat first console reservation: %v", err)
		}
		t.Errorf("first constructor did not reserve an actual console file: %v", err)
	}

	// The old constructor only chooses a path. This is a realistic writer,
	// not a mocked reservation: create the old path or open the fixed
	// constructor's existing reservation before requesting another console.
	const sentinel = "first guest console: preserve these diagnostic bytes\n"
	if err := os.WriteFile(first.console, []byte(sentinel), 0o600); err != nil {
		t.Fatalf("write the first console: %v", err)
	}
	firstInfo, err := os.Stat(first.console)
	if err != nil {
		t.Fatalf("capture the first console identity: %v", err)
	}
	if mode := firstInfo.Mode().Perm(); mode != 0o600 {
		t.Errorf("first console permissions = %04o, want 0600", mode)
	}

	second, _, err := run.dockerLabPrepare(t.Context(), "/img", "")
	if err != nil {
		t.Fatalf("second dockerLabPrepare: %v", err)
	}
	secondInfo, err := os.Stat(second.console)
	if err != nil {
		t.Fatalf("second constructor did not reserve an actual console file: %v", err)
	}

	// Exercise the second real consumer even when the returned paths alias.
	// On the old constructor this truncates the first run's sentinel.
	const secondSentinel = "second guest console: distinct diagnostic bytes\n"
	if err := os.WriteFile(second.console, []byte(secondSentinel), 0o600); err != nil {
		t.Fatalf("write the second console: %v", err)
	}
	firstAfter, err := os.Stat(first.console)
	if err != nil {
		t.Fatalf("first console no longer exists after the second constructor: %v", err)
	}
	if first.console == second.console {
		t.Errorf("both preparations returned the same console path: %s", first.console)
	}
	if os.SameFile(firstInfo, secondInfo) {
		t.Error("both preparations reserved the same console inode")
	}
	if !os.SameFile(firstInfo, firstAfter) {
		t.Error("the second preparation replaced the first console inode")
	}
	if firstAfter.Mode() != firstInfo.Mode() {
		t.Errorf("first console mode changed from %v to %v", firstInfo.Mode(), firstAfter.Mode())
	}
	if mode := secondInfo.Mode().Perm(); mode != 0o600 {
		t.Errorf("second console permissions = %04o, want 0600", mode)
	}
	data, err := os.ReadFile(first.console)
	if err != nil {
		t.Fatalf("read the first console after the second constructor: %v", err)
	}
	if string(data) != sentinel {
		t.Errorf("second console writer changed the first console bytes: got %q, want %q", data, sentinel)
	}
}
