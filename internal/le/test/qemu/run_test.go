package testqemu

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	leaction "github.com/ze-software/ze/internal/le/le/action"
)

// TestVPNKernelActionRefusesGuestOverrides sends image-selection overrides
// through the command entry point and requires a keyword-specific refusal.
// A missing action cannot satisfy the diagnostic, and no guest can start.
func TestVPNKernelActionRefusesGuestOverrides(t *testing.T) {
	for _, keyword := range []string{"kernel", "image", "arch"} {
		t.Run(keyword, func(t *testing.T) {
			stderr, err := os.CreateTemp(t.TempDir(), "refusal-")
			if err != nil {
				t.Fatal(err)
			}
			saved := os.Stderr
			os.Stderr = stderr
			t.Cleanup(func() {
				os.Stderr = saved
				if err := stderr.Close(); err != nil {
					t.Error(err)
				}
			})
			answer, code := Answer([]string{"vpn-kernel", keyword, "foreign-guest"})
			if code != 2 {
				t.Fatalf("guest override answered %d with %v, want usage refusal", code, answer)
			}
			output, err := os.ReadFile(stderr.Name())
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"vpn-kernel", "takes no argument keyword \"" + keyword + "\"", "timeout"} {
				if !strings.Contains(string(output), want) {
					t.Errorf("refusal %q does not explain %q", output, want)
				}
			}
		})
	}
}

// VALIDATES: qemu run uses closed keywords, requires a command or keep-alive,
// and parses package and duration values at their boundaries.
// PREVENTS: flag syntax or a zero timeout entering the Go command.
func TestParseRunArgumentsAndBoundaries(t *testing.T) {
	env.ResetCache()
	t.Cleanup(env.ResetCache)
	t.Setenv("ZE_QEMU_BOOT_TIMEOUT", "300")
	t.Setenv("ZE_QEMU_SSH_PORT", "65535")
	env.ResetCache()

	got, err := parseRunArguments(leaction.Arguments{
		"command": {"go test ./..."}, "packages": {"git  curl"}, "timeout": {"45s"},
	})
	if err != nil {
		t.Fatalf("parseRunArguments: %v", err)
	}
	if got.Command != "go test ./..." || got.Timeout != 45*time.Second {
		t.Fatalf("parsed options = %#v", got)
	}
	if !reflect.DeepEqual(got.Packages, []string{"git", "curl"}) {
		t.Fatalf("packages = %v", got.Packages)
	}
	if got.SSHPort != 65535 || got.Boot != 300*time.Second {
		t.Fatalf("environment boundaries = port %d, boot %s", got.SSHPort, got.Boot)
	}

	for _, one := range []struct {
		name string
		args leaction.Arguments
	}{
		{"missing command", leaction.Arguments{}},
		{"zero timeout", leaction.Arguments{"command": {"true"}, "timeout": {"0s"}}},
		{"negative timeout", leaction.Arguments{"command": {"true"}, "timeout": {"-1s"}}},
		{"fractional timeout", leaction.Arguments{"command": {"true"}, "timeout": {"1500ms"}}},
	} {
		t.Run(one.name, func(t *testing.T) {
			if _, parseErr := parseRunArguments(one.args); parseErr == nil {
				t.Fatal("invalid arguments were accepted")
			}
		})
	}

	keep, err := parseRunArguments(leaction.Arguments{"keep-alive": {""}})
	if err != nil || !keep.KeepAlive {
		t.Fatalf("keep-alive alone = %#v, %v", keep, err)
	}
}

// VALIDATES: every port boundary is explicit.
// PREVENTS: an invalid forwarded port reaching QEMU as a plausible string.
func TestRunSSHPortBoundaries(t *testing.T) {
	for _, value := range []string{"1", "65535"} {
		if _, err := parsePort(value); err != nil {
			t.Errorf("valid port %s: %v", value, err)
		}
	}
	for _, value := range []string{"0", "65536", "not-a-port"} {
		if _, err := parsePort(value); err == nil {
			t.Errorf("invalid port %s was accepted", value)
		}
	}
}

// fixtureGoRelease is the Go release the fixture checkout declares. It is not a
// release this repository ever builds with, so a plan that answers it can only
// have read the fixture's go.mod.
const fixtureGoRelease = "1.99.7"

func fixtureRun(t *testing.T, arch string) *Run {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tmp"), 0o750); err != nil {
		t.Fatal(err)
	}
	// The Go release the guest installs is DERIVED from the checkout's go
	// directive, so a fixture tree is a checkout only once it carries one. The
	// version is deliberately not this repository's: a test that names 1.27.0
	// would still pass against a constant that happened to say 1.27.0.
	goMod := "module fixture\n\ngo " + fixtureGoRelease + "\n"
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(root, "cache")
	isoDir := filepath.Join(cache, "ze", "alpine-iso")
	if err := os.MkdirAll(isoDir, 0o750); err != nil {
		t.Fatal(err)
	}
	name := alpineISOName(runAlpineArch(arch))
	iso := filepath.Join(isoDir, name)
	payload := []byte("fixture alpine iso")
	if err := os.WriteFile(iso, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(payload)
	if err := os.WriteFile(iso+".sha256", []byte(hex.EncodeToString(digest[:])+"  "+name+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	run := NewRun(root, RunOptions{
		Command: "true", Timeout: 30 * time.Second, Boot: 10 * time.Second,
		Memory: DefaultRunMemory, CPUs: DefaultRunCPUs, SSHPort: 2222,
	})
	run.ops.GOARCH = arch
	run.ops.GOOS = "linux"
	run.ops.Getenv = func(name string) string {
		if name == "XDG_CACHE_HOME" {
			return cache
		}
		return ""
	}
	run.ops.Look = func(name string) (string, error) { return name, nil }
	run.ops.Run = func(context.Context, commandSpec) (commandResult, error) {
		t.Fatalf("cache-hit plan unexpectedly ran a host command")
		return commandResult{}, nil
	}
	return run
}

// VALIDATES: a missing host command is an operating error before any VM starts.
// PREVENTS: a missing QEMU binary surfacing as a serial timeout.
func TestRunPlanRefusesAMissingCommand(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	run.ops.Look = func(name string) (string, error) {
		if name == "qemu-system-x86_64" {
			return "", os.ErrNotExist
		}
		return name, nil
	}
	if _, err := run.Plan(context.Background()); err == nil {
		t.Fatal("missing QEMU command was accepted")
	}
}

// VALIDATES: the x86 QEMU argv matches the script in full, including the BIOS
// choice, SSH forward, 9p share, memory, and processor count.
// PREVENTS: a changed QEMU spelling hidden by a partial contains assertion.
func TestRunPlanBuildsTheCompleteX86QEMUArgv(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	plan, err := run.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"qemu-system-x86_64", "-machine", "accel=hvf:kvm:tcg", "-cpu", "max",
		"-smp", "8", "-m", "16384", "-cdrom", plan.ISO, "-boot", "d",
		"-nographic", "-serial", "mon:stdio", "-netdev",
		"user,id=net0,hostfwd=tcp:127.0.0.1:2222-:22", "-device", "virtio-net-pci,netdev=net0",
		"-virtfs", "local,path=" + run.Tree + ",mount_tag=workspace,security_model=none,id=ws0,readonly=off",
	}
	if !reflect.DeepEqual(plan.QEMUArgv, want) {
		t.Fatalf("QEMU argv:\n got %#v\nwant %#v", plan.QEMUArgv, want)
	}
}

// VALIDATES: a relative kernel resolves from the checkout and adds the ISO-keyed
// initramfs plus the complete kernel command line.
// PREVENTS: a working-directory-dependent kernel or a stock-kernel fallback.
func TestRunPlanAddsTheCustomKernelAndCachedInitramfs(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	kernel := filepath.Join(run.Tree, "tmp", "kernel", "vmlinuz")
	if err := os.MkdirAll(filepath.Dir(kernel), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kernel, []byte("kernel"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache, err := run.durableCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	iso := filepath.Join(cache, "alpine-iso", alpineISOName("x86_64"))
	initrd := filepath.Join(alpineExtractDir(iso), "boot", "initramfs-virt")
	if err := os.MkdirAll(filepath.Dir(initrd), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(initrd, []byte("initrd"), 0o600); err != nil {
		t.Fatal(err)
	}
	run.Options.Kernel = filepath.Join("tmp", "kernel", "vmlinuz")
	plan, err := run.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"-kernel": kernel, "-initrd": initrd,
		"-append": "console=ttyS0 alpine_dev=cdrom modules=loop,squashfs quiet",
	} {
		if !containsPair(plan.QEMUArgv, key, value) {
			t.Errorf("QEMU argv misses %s %q: %#v", key, value, plan.QEMUArgv)
		}
	}
}

// VALIDATES: arm64 uses Homebrew firmware first, the documented Linux path
// second, and does not pass BIOS when a custom kernel is used.
// PREVENTS: an Apple Silicon-only literal or a BIOS argument beside -kernel.
func TestRunPlanSelectsTheArm64BIOS(t *testing.T) {
	run := fixtureRun(t, ArchARM64)
	prefix := filepath.Join(run.Tree, "brew")
	bios := filepath.Join(prefix, "share", "qemu", "edk2-aarch64-code.fd")
	if err := os.MkdirAll(filepath.Dir(bios), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bios, []byte("firmware"), 0o600); err != nil {
		t.Fatal(err)
	}
	priorGetenv := run.ops.Getenv
	run.ops.Getenv = func(name string) string {
		if name == "HOMEBREW_PREFIX" {
			return prefix
		}
		return priorGetenv(name)
	}
	plan, err := run.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !containsPair(plan.QEMUArgv, "-bios", bios) {
		t.Fatalf("arm64 argv does not use Homebrew BIOS: %#v", plan.QEMUArgv)
	}
	kernel := filepath.Join(run.Tree, "vmlinuz")
	if err := os.WriteFile(kernel, []byte("kernel"), 0o600); err != nil {
		t.Fatal(err)
	}
	cache, err := run.durableCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	iso := filepath.Join(cache, "alpine-iso", alpineISOName("aarch64"))
	initrd := filepath.Join(alpineExtractDir(iso), "boot", "initramfs-virt")
	if err := os.MkdirAll(filepath.Dir(initrd), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(initrd, []byte("initrd"), 0o600); err != nil {
		t.Fatal(err)
	}
	run.Options.Kernel = kernel
	kernelPlan, err := run.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if containsToken(kernelPlan.QEMUArgv, "-bios") {
		t.Fatalf("custom-kernel arm64 argv includes BIOS: %#v", kernelPlan.QEMUArgv)
	}
}

func containsPair(argv []string, key, value string) bool {
	for index := 0; index+1 < len(argv); index++ {
		if argv[index] == key && argv[index+1] == value {
			return true
		}
	}
	return false
}

func containsToken(argv []string, want string) bool {
	return slices.Contains(argv, want)
}

// VALIDATES: the initramfs extract cache is keyed by the complete ISO name.
// PREVENTS: an Alpine version bump reusing an earlier ISO's initramfs.
func TestInitramfsCacheIsKeyedByISO(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	dir := t.TempDir()
	first := filepath.Join(dir, "alpine-virt-3.21.3-x86_64.iso")
	second := filepath.Join(dir, "alpine-virt-3.22.0-x86_64.iso")
	initrd := filepath.Join(alpineExtractDir(first), "boot", "initramfs-virt")
	if err := os.MkdirAll(filepath.Dir(initrd), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(initrd, []byte("first"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := run.extractAlpineInitramfs(context.Background(), first)
	if err != nil || got != initrd {
		t.Fatalf("cache hit = %q, %v", got, err)
	}
	if alpineExtractDir(first) == alpineExtractDir(second) {
		t.Fatal("two ISO names share an extract directory")
	}
}

// VALIDATES: a symlinked checkout tmp gets a second share mounted at the link's
// own guest path, including relative-link resolution.
// PREVENTS: /workspace/tmp dangling behind the checkout 9p mount.
func TestScratchSymlinkResolvesHostAndGuestPaths(t *testing.T) {
	root := t.TempDir()
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(root, "tmp")); err != nil {
		t.Fatal(err)
	}
	run := NewRun(root, RunOptions{})
	shares, err := run.scratchShares(GuestWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	// The share resolves the host path (it becomes QEMU's virtfs path=, a
	// real host directory) but keeps the guest path as the symlink's literal
	// target text (it becomes a fresh mount point inside the guest VM, no
	// host filesystem lookup involved). On macOS target's own /var/folders/...
	// form is itself a symlink to /private/var/folders/..., so host and the
	// raw target diverge even though both name the same directory.
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	if len(shares) != 1 || shares[0].Host != resolvedTarget || shares[0].Guest != target {
		t.Fatalf("scratch shares = %+v", shares)
	}
	virtfs, err := run.virtfsArgs()
	if err != nil {
		t.Fatal(err)
	}
	if count := strings.Count(strings.Join(virtfs, "\n"), "mount_tag="); count != 2 {
		t.Fatalf("virtfs exports = %d, want 2", count)
	}
}

// VALIDATES: a real checkout tmp whose qemu child is a symlink out of the tree
// gets that child's target exported and mounted at its own absolute path,
// before the guest creates /workspace/tmp/qemu/go-dl through the link.
// PREVENTS: the way every `./le test qemu run` failed on 2026-09-15. `le scratch
// migrate` had relocated tmp/qemu and left tmp itself real, the launcher
// exported nothing, and the guest's mkdir followed a dangling symlink.
func TestARealTmpWithASymlinkedQemuChildIsShared(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(run.Tree, "tmp", "qemu")); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := run.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	export := "local,path=" + resolved + ",mount_tag=zescratch-qemu,security_model=none,id=zescratch-qemu,readonly=off"
	if !slices.Contains(plan.QEMUArgv, export) {
		t.Errorf("QEMU argv misses %q:\n%s", export, strings.Join(plan.QEMUArgv, "\n"))
	}
	mount := "mkdir -p " + shellQuote(target) +
		" && mount -t 9p -o trans=virtio,version=9p2000.L,msize=1048576 zescratch-qemu " + shellQuote(target)
	at := strings.Index(plan.SetupCommand, mount)
	if at < 0 {
		t.Fatalf("setup command misses %q:\n%s", mount, plan.SetupCommand)
	}
	if strings.Index(plan.SetupCommand, "mkdir -p /workspace/tmp/qemu/go-dl") < at {
		t.Errorf("the guest reaches /workspace/tmp/qemu before the share is mounted:\n%s", plan.SetupCommand)
	}
}

// VALIDATES: bootstrap, package installation, Go setup, and SSH options retain
// the script's complete payloads, and the Go release the guest unpacks is the
// one the checkout's go directive declares.
// PREVENTS: a missing bootstrap command, package, cache export, or SSH option.
// PREVENTS: the way this ran nothing. A hand-maintained Go version went a minor
// behind go.mod, so the guest unpacked one toolchain and every `go` command
// downloaded another, until the run died on the SSH deadline
// (plan/journal/gate-excludes-part-of-its-population.md, 2026-09-05).
func TestRunBuildsBootstrapSetupAndSSHCommands(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	run.Options.Packages = []string{"xl2tpd", "ppp"}
	plan, err := run.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if plan.BootstrapCommand != runBootstrapCommand {
		t.Fatalf("bootstrap command changed:\n%s", plan.BootstrapCommand)
	}
	if plan.GoVersion != fixtureGoRelease {
		t.Errorf("the plan installs Go %q, want the %q its go.mod declares", plan.GoVersion, fixtureGoRelease)
	}
	for _, needle := range []string{
		"apk add --no-cache xl2tpd ppp", "go" + fixtureGoRelease + ".linux-amd64.tar.gz",
		"export GOCACHE=\"/workspace/cache/go-cache\"",
		"mount -t tmpfs tmpfs /workspace/tmp/evidence",
		// The guest mounts cgroup2 as Ze's system does, so IPsec's default
		// application-override deny can attach its guard.
		"mount -t cgroup2 none /sys/fs/cgroup",
	} {
		if !strings.Contains(plan.SetupCommand, needle) {
			t.Errorf("setup command misses %q", needle)
		}
	}
	// The patched tree is selected after the real GOROOT and git's
	// safe.directory, so the generator runs under the guest's own go.
	realRoot := strings.Index(plan.SetupCommand, "export GOROOT=\"/usr/local/go\"")
	safeDir := strings.Index(plan.SetupCommand, "safe.directory")
	tree := strings.Index(plan.SetupCommand, guestPatchedTree)
	if realRoot < 0 || safeDir < 0 || tree < realRoot || tree < safeDir {
		t.Errorf("setup command selects the patched tree at %d, want after the real GOROOT (%d) and safe.directory (%d)",
			tree, realRoot, safeDir)
	}
	// The generator writes its tree into a guest-only tmpfs mounted over
	// cache/stdpatch first, so no tree linked into the guest's /usr/local/go
	// reaches the host through the 9p share
	// (plan/journal/gate-verdict-depends-on-the-machine.md, 2026-10-15).
	guestCache := strings.Index(guestPatchedTree, "mount -t tmpfs tmpfs "+guestStdpatchCache)
	generator := strings.Index(guestPatchedTree, "./internal/le/go/stdpatch/goroot")
	if guestCache < 0 || generator < guestCache {
		t.Errorf("the patched tree line mounts the guest cache at %d, want before the generator (%d): %s",
			guestCache, generator, guestPatchedTree)
	}
	if guestStdpatchCache != "/workspace/cache/stdpatch" {
		t.Errorf("the guest-only cache covers %s, want /workspace/cache/stdpatch, where the generator writes", guestStdpatchCache)
	}
	if n := len(keepAliveProfile); n == 0 || keepAliveProfile[n-1] != guestPatchedTree ||
		!slices.Contains(keepAliveProfile, "export GOROOT=/usr/local/go") {
		t.Errorf("keep-alive profile %q does not end by selecting the patched tree over /usr/local/go", keepAliveProfile)
	}
	wantSSH := []string{
		"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null",
		"-o", "PreferredAuthentications=none", "-o", "LogLevel=ERROR", "-p", "2222",
	}
	if !reflect.DeepEqual(run.sshOptions(2222), wantSSH) {
		t.Fatalf("SSH options = %#v", run.sshOptions(2222))
	}
}

// VALIDATES: without-go leaves every Go step out of the guest's setup (the
// release, its environment, the patched tree and the compiled YANG) and keeps
// the rest: the packages, the checkout mount and the host slot.
// PREVENTS: a command that only runs a binary built on the host spending its
// timeout on a Go toolchain it never calls, which stopped the nightly's LDP lab
// at 2m30s before its test answered (2026-12-21).
func TestRunWithoutGoInstallsNoGoInTheGuest(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	run.Options.Packages = []string{"frr"}
	run.Options.WithoutGo = true
	plan, err := run.Plan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if plan.GoVersion != "" {
		t.Errorf("the plan installs Go %q, want none", plan.GoVersion)
	}
	if !plan.WithoutGo {
		t.Error("the plan does not say the guest has no Go")
	}
	for _, step := range []string{"go-dl", "/usr/local/go", "GOROOT", "GOCACHE", "stdpatch", "yang/glue"} {
		if strings.Contains(plan.SetupCommand, step) {
			t.Errorf("setup command still holds the Go step %q:\n%s", step, plan.SetupCommand)
		}
	}
	for _, step := range []string{
		"apk add --no-cache frr", "workspace /workspace && ", "cd /workspace",
		"export HOME=\"/root\"", guestRunParentSetup(guestRunJobParent),
	} {
		if !strings.Contains(plan.SetupCommand, step) {
			t.Errorf("setup command misses %q:\n%s", step, plan.SetupCommand)
		}
	}
}

// VALIDATES: without-go is read from the line, reaches the options, is spelled
// back for the child a claimed slot re-executes, and is refused beside
// keep-alive, whose login profile selects a Go toolchain.
// PREVENTS: the claimed child installing Go because its line lost the switch.
func TestRunWithoutGoKeyword(t *testing.T) {
	args := leaction.Arguments{keywordCommand: {"true"}, keywordWithoutGo: {}}
	options, err := parseRunArguments(args)
	if err != nil {
		t.Fatal(err)
	}
	if !options.WithoutGo {
		t.Error("without-go did not reach the run options")
	}
	want := []string{"le", "test", "qemu", "run", keywordCommand, "true", keywordWithoutGo}
	if got := runArgv(args); !slices.Equal(got, want) {
		t.Errorf("runArgv answered %q, want %q", got, want)
	}
	if _, err := parseRunArguments(leaction.Arguments{"keep-alive": {}, keywordWithoutGo: {}}); err == nil {
		t.Error("without-go was accepted beside keep-alive")
	}
}

// VALIDATES: the guest kernel assertion is an explicit proof failure and uses
// one SSH command carrying the expected version.
// PREVENTS: a stock Alpine kernel producing a successful or operating verdict.
func TestRuntimeKernelAssertionIsReportData(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	versionDir := filepath.Join(run.Tree, "internal", "appliance")
	if err := os.MkdirAll(versionDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "kernel.version"), []byte("7.2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	run.ops.Environ = func() []string {
		return []string{"ze.l2tp.cqm.echo-interval=5s"}
	}
	run.ops.Run = func(_ context.Context, spec commandSpec) (commandResult, error) {
		calls++
		if spec.Name != "ssh" || !strings.Contains(spec.Args[len(spec.Args)-1], "7.2|7.2.*") {
			t.Fatalf("kernel probe command = %#v", spec)
		}
		if !reflect.DeepEqual(spec.Env, []string{"ze.l2tp.cqm.echo-interval=5s"}) {
			t.Fatalf("dotted environment changed: %#v", spec.Env)
		}
		return commandResult{Code: 1}, nil
	}
	failure, err := run.assertRuntimeKernel(context.Background(), &RunPlan{SSHPort: 2222})
	if err != nil || failure == "" || calls != 1 {
		t.Fatalf("kernel assertion = failure %q, err %v, calls %d", failure, err, calls)
	}
}

// VALIDATES: the guest kernel probe accepts the pinned release, a longer
// version of it, and the pinned release with a CONFIG_LOCALVERSION suffix
// (deploy/kernel/runtime/runtime.config sets -ze), and refuses any other kernel. The
// probe runs in sh against a stand-in uname, so the case pattern itself is
// what is judged.
// PREVENTS: Ze's own suffixed runtime kernel (7.2.9-ze) being refused as a
// stock kernel, and a 7.20 kernel being accepted as 7.2.
func TestRuntimeKernelProbeAcceptsTheZeSuffix(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	versionDir := filepath.Join(run.Tree, "internal", "appliance")
	if err := os.MkdirAll(versionDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(versionDir, "kernel.version"), []byte("7.2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	probe := ""
	run.ops.Run = func(_ context.Context, spec commandSpec) (commandResult, error) {
		probe = spec.Args[len(spec.Args)-1]
		return commandResult{Code: 1}, nil
	}
	if _, err := run.assertRuntimeKernel(context.Background(), &RunPlan{SSHPort: 2222}); err != nil {
		t.Fatalf("kernel assertion: %v", err)
	}

	for release, accepted := range map[string]bool{
		"7.2": true, "7.2.9": true, "7.2-ze": true, "7.2.9-ze": true,
		"7.20": false, "6.8.0-117-generic": false,
	} {
		bin := t.TempDir()
		uname := "#!/bin/sh\necho " + release + "\n"
		if err := os.WriteFile(filepath.Join(bin, "uname"), []byte(uname), 0o700); err != nil { //nolint:gosec // an executable stand-in for uname
			t.Fatal(err)
		}
		command := exec.CommandContext(context.Background(), "/bin/sh", "-c", probe)
		command.Env = []string{"PATH=" + bin}
		err := command.Run()
		if accepted && err != nil {
			t.Errorf("release %s refused: %v", release, err)
		}
		if !accepted && err == nil {
			t.Errorf("release %s accepted as 7.2", release)
		}
	}
}

// VALIDATES: an unassigned verdict cannot serialize as a plausible report.
// PREVENTS: an operating failure becoming structured success by zero value.
func TestRunVerdictZeroIsInvalid(t *testing.T) {
	if _, err := json.Marshal(RunReport{}); err == nil {
		t.Fatal("an unspecified run verdict marshaled without error")
	}
}

// VALIDATES: guest and proof failures keep the script's exit semantics, and
// signal exits use the conventional 128+signal status.
// PREVENTS: flattening every failure to one or treating zero verdict as pass.
func TestRunExitMapping(t *testing.T) {
	cases := []struct {
		report RunReport
		want   int
	}{
		{RunReport{Verdict: RunVerdictPass}, 0},
		{RunReport{Verdict: RunVerdictFail, GuestExitCode: 3}, 3},
		{RunReport{Verdict: RunVerdictFail, ProofFailure: "kernel"}, 1},
		{RunReport{}, 1},
	}
	for _, one := range cases {
		if got := runExitCode(&one.report); got != one.want {
			t.Errorf("runExitCode(%#v) = %d, want %d", one.report, got, one.want)
		}
	}
	if got := signalExitCode(os.Interrupt); got != 130 {
		t.Errorf("interrupt exit = %d, want 130", got)
	}
	if got := signalExitCode(nil); got != 1 {
		t.Errorf("unknown signal exit = %d, want 1", got)
	}
}

// VALIDATES: a corrupt Alpine ISO is removed, downloaded through two curl
// calls, verified, atomically published, and paired with the exact sidecar.
// PREVENTS: a truncated or substituted ISO surviving a cache hit.
func TestEnsureISORepairsTheCacheWithTwoAbsoluteCommands(t *testing.T) {
	run := fixtureRun(t, ArchAMD64)
	cache, err := run.durableCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	name := alpineISOName("x86_64")
	iso := filepath.Join(cache, "alpine-iso", name)
	if err := os.WriteFile(iso, []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	payload := []byte("verified replacement")
	digest := sha256.Sum256(payload)
	want := hex.EncodeToString(digest[:])
	calls := 0
	run.ops.Run = func(_ context.Context, spec commandSpec) (commandResult, error) {
		calls++
		if calls == 1 {
			return commandResult{Stdout: want + "  " + name + "\n"}, nil
		}
		if calls != 2 {
			t.Fatalf("host command count exceeded 2: %#v", spec)
		}
		output := ""
		for index, arg := range spec.Args {
			if arg == "-o" && index+1 < len(spec.Args) {
				output = spec.Args[index+1]
			}
		}
		if output == "" {
			t.Fatalf("download argv has no output: %#v", spec.Args)
		}
		if err := os.WriteFile(output, payload, 0o600); err != nil {
			t.Fatal(err)
		}
		return commandResult{}, nil
	}
	got, err := run.ensureISO(context.Background(), "x86_64")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || got != iso {
		t.Fatalf("ensure ISO = %q, calls %d", got, calls)
	}
	if data, err := os.ReadFile(iso); err != nil || !reflect.DeepEqual(data, payload) {
		t.Fatalf("published ISO = %q, %v", data, err)
	}
	sidecar, err := os.ReadFile(iso + ".sha256")
	if err != nil || string(sidecar) != want+"  "+name+"\n" {
		t.Fatalf("sidecar = %q, %v", sidecar, err)
	}
}

// VALIDATES: brew_files uses the exported prefix, then the brew binary's
// prefix, drops duplicates, and returns only existing files.
// PREVENTS: an Apple Silicon literal or symlink-resolved brew path taking over.
func TestBrewFilesPreservesAuthoritativePrefixOrder(t *testing.T) {
	run := fixtureRun(t, ArchARM64)
	exported := filepath.Join(run.Tree, "relocated")
	discovered := filepath.Join(run.Tree, "discovered")
	relative := filepath.Join("share", "qemu", "edk2-aarch64-code.fd")
	for _, prefix := range []string{exported, discovered} {
		if err := os.MkdirAll(filepath.Join(prefix, "share", "qemu"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(prefix, relative), []byte(prefix), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	priorGetenv := run.ops.Getenv
	run.ops.Getenv = func(name string) string {
		if name == "HOMEBREW_PREFIX" {
			return exported
		}
		return priorGetenv(name)
	}
	run.ops.Look = func(name string) (string, error) {
		if name == "brew" {
			return filepath.Join(discovered, "bin", "brew"), nil
		}
		return name, nil
	}
	wantFiles := []string{filepath.Join(exported, relative), filepath.Join(discovered, relative)}
	if got := run.brewFiles(filepath.ToSlash(relative)); !reflect.DeepEqual(got, wantFiles) {
		t.Fatalf("brew files = %#v, want %#v", got, wantFiles)
	}
}

// VALIDATES: a boot timeout stops and waits for the QEMU process and removes
// the per-run diagnostics file before Execute returns.
// PREVENTS: a timed-out VM or temporary resource surviving its owner.
func TestBootTimeoutCleansUpTheQEMUProcess(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "tmp", "qemu")
	if err := os.MkdirAll(cache, 0o750); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	qemu := filepath.Join(bin, "qemu-system-x86_64")
	marker := filepath.Join(root, "stopped")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// The fake QEMU is this test binary, re-exec'd under the name
	// qemu-system-x86_64: exec.Command keeps that literal string as argv[0]
	// no matter which file it resolves to, so fakeqemu_test.go's init()
	// recognizes it and runs fakeQEMUProcess instead of the test suite. That
	// installs its SIGINT/SIGTERM handler with no shell to fork and no script
	// to parse, which removes the startup latency the earlier /bin/sh fixture
	// raced against, rather than out-waiting it with a longer boot budget.
	if err := os.Symlink(self, qemu); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("MARKER", marker)

	run := NewRun(root, RunOptions{Boot: 2 * time.Second, Timeout: time.Second})
	report := RunReport{Plan: RunPlan{
		QEMUBinary: "qemu-system-x86_64",
		QEMUArgv:   []string{"qemu-system-x86_64"},
		SSHPort:    2222,
	}}
	_, bootErr := run.executePlan(context.Background(), &report)
	if bootErr == nil {
		t.Fatal("boot timeout returned no error")
	}
	if data, err := os.ReadFile(marker); err != nil || string(data) != "stopped" {
		t.Fatalf("QEMU cleanup marker = %q, %v", data, err)
	}
	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	// The guest's serial log is the one file a failed boot keeps, on purpose,
	// and the error names it; the per-run QEMU stderr file must be gone.
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "serial-") && strings.HasSuffix(entry.Name(), ".log") {
			if !strings.Contains(bootErr.Error(), filepath.Join(cache, entry.Name())) {
				t.Fatalf("boot error %q does not name the kept serial log %s", bootErr, entry.Name())
			}
			continue
		}
		t.Fatalf("QEMU diagnostics survived cleanup: %s", entry.Name())
	}
	if !strings.Contains(bootErr.Error(), "no login prompt within 2s") {
		t.Fatalf("boot error %q does not name the boot timeout as the cause", bootErr)
	}
}

// VALIDATES: a HardwareOnly run names the one hypervisor the host opens, on
// both architectures, and refuses a host that offers only TCG.
// PREVENTS: a stress measurement that QEMU silently ran under software
// emulation, which measures the emulator rather than Ze.
func TestRunPlanHardwareOnlyRefusesSoftwareEmulation(t *testing.T) {
	cases := []struct {
		arch, offered, machine string
	}{
		{ArchAMD64, acceleratorKVM, "accel=kvm"},
		{ArchARM64, acceleratorHVF, "virt,highmem=on,accel=hvf"},
	}
	for _, tc := range cases {
		run := fixtureRun(t, tc.arch)
		if tc.arch == ArchARM64 {
			bios := filepath.Join(run.Tree, "brew", "share", "qemu", "edk2-aarch64-code.fd")
			if err := os.MkdirAll(filepath.Dir(bios), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(bios, []byte("firmware"), 0o600); err != nil {
				t.Fatal(err)
			}
			priorGetenv := run.ops.Getenv
			run.ops.Getenv = func(name string) string {
				if name == "HOMEBREW_PREFIX" {
					return filepath.Join(run.Tree, "brew")
				}
				return priorGetenv(name)
			}
		}
		run.Options.HardwareOnly = true
		offered := tc.offered
		run.ops.Accelerator = func() string { return offered }
		plan, err := run.Plan(context.Background())
		if err != nil {
			t.Fatalf("%s with %s: %v", tc.arch, tc.offered, err)
		}
		if !containsPair(plan.QEMUArgv, "-machine", tc.machine) {
			t.Errorf("%s argv lacks -machine %q: %#v", tc.arch, tc.machine, plan.QEMUArgv)
		}

		run.ops.Accelerator = func() string { return acceleratorTCG }
		if _, err := run.Plan(context.Background()); err == nil || !strings.Contains(err.Error(), "emulat") {
			t.Errorf("%s with only TCG: got %v, want a refusal naming emulation", tc.arch, err)
		}
	}
}
