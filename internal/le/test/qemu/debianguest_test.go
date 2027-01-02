// Design: docs/architecture/testing/qemu-integration.md -- The Debian 13 guest
// Related: debianguest.go -- the boot under test
// Related: debianguest_checks.go -- the judges under test

package testqemu

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	leaction "github.com/ze-software/ze/internal/le/le/action"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const debianFixtureImage = "a Debian image"

// debianFixturePin is a pin whose sum is that of debianFixtureImage.
func debianFixturePin() debianImagePin {
	sum := sha512.Sum512([]byte(debianFixtureImage))
	return debianImagePin{url: "https://example.invalid/debian.qcow2", sha512: hex.EncodeToString(sum[:])}
}

// debianDownloadRun answers a run whose cache is empty and whose curl writes
// body, the path of the cached image, and the count of downloads.
func debianDownloadRun(t *testing.T, body string) (*Run, string, *int) {
	t.Helper()
	cache := t.TempDir()
	downloads := 0
	run := NewRun(t.TempDir(), RunOptions{})
	run.ops.Look = func(name string) (string, error) { return name, nil }
	run.ops.Getenv = func(name string) string {
		if name == "XDG_CACHE_HOME" {
			return cache
		}
		return ""
	}
	run.ops.Run = func(_ context.Context, spec commandSpec) (commandResult, error) {
		if spec.Name != "curl" {
			t.Fatalf("unexpected command %s", spec.Name)
		}
		downloads++
		output := spec.Args[slices.Index(spec.Args, "-o")+1]
		return commandResult{}, os.WriteFile(output, []byte(body), 0o600)
	}
	return run, filepath.Join(cache, "ze", "debian-image", "debian.qcow2"), &downloads
}

// VALIDATES: a download with the pinned sum is cached, and the next run takes it
// from the cache.
// PREVENTS: 415 MB downloaded on every run.
func TestDebianImageIsCached(t *testing.T) {
	run, cached, downloads := debianDownloadRun(t, debianFixtureImage)
	for range 2 {
		image, err := run.ensureDebianImage(t.Context(), debianFixturePin(), "./le rerun")
		if err != nil {
			t.Fatal(err)
		}
		if image != cached {
			t.Errorf("image = %s, want %s", image, cached)
		}
	}
	if *downloads != 1 {
		t.Errorf("%d downloads, want 1", *downloads)
	}
}

// VALIDATES: a download with another sum is refused, and no file of it stays.
// PREVENTS: a guest that boots an image nobody pinned, now or on the next run.
func TestDebianImageWithAWrongSumIsRefused(t *testing.T) {
	run, cached, _ := debianDownloadRun(t, "another image")
	image, err := run.ensureDebianImage(t.Context(), debianFixturePin(), "./le rerun")
	if err == nil {
		t.Fatalf("a wrong image was accepted: %s", image)
	}
	for _, want := range []string{"wrong SHA-512", debianFixturePin().sha512, "SHA512SUMS"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal lacks %q: %v", want, err)
		}
	}
	left, readErr := os.ReadDir(filepath.Dir(cached))
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(left) != 0 {
		t.Errorf("the cache holds %v after a refusal, want nothing", left)
	}
}

// VALIDATES: a cached image whose bytes changed is downloaded again.
// PREVENTS: a sum that is checked at the download and never again.
func TestDebianImageChangedInTheCacheIsReplaced(t *testing.T) {
	run, cached, downloads := debianDownloadRun(t, debianFixtureImage)
	if err := os.MkdirAll(filepath.Dir(cached), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cached, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := run.ensureDebianImage(t.Context(), debianFixturePin(), "./le rerun"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cached)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != debianFixtureImage || *downloads != 1 {
		t.Errorf("cache = %q after %d downloads, want the pinned image after 1", data, *downloads)
	}
}

// VALIDATES: each architecture has its own image, of one dated build, with a
// whole SHA-512.
// PREVENTS: a truncated sum, and a pin on `latest`, whose bytes change.
func TestDebianImagePins(t *testing.T) {
	for _, arch := range []string{ArchAMD64, ArchARM64} {
		pin, ok := debianImagePins[arch]
		if !ok {
			t.Errorf("no pin for %s", arch)
			continue
		}
		if !strings.HasPrefix(pin.url, debianImageDir) || !strings.Contains(pin.url, "-generic-"+arch+"-") {
			t.Errorf("%s: url %s is not the generic image of that architecture in %s", arch, pin.url, debianImageDir)
		}
		if sum, err := hex.DecodeString(pin.sha512); err != nil || len(sum) != sha512.Size {
			t.Errorf("%s: %q is not a SHA-512", arch, pin.sha512)
		}
	}
	if debianImagePins[ArchAMD64].sha512 == debianImagePins[ArchARM64].sha512 {
		t.Error("both architectures have one sum")
	}
}

// VALIDATES: the guest's login is the run's public key and nothing else.
// PREVENTS: a password in the repository, or a guest that takes one.
func TestDebianCidataHoldsNoSecret(t *testing.T) {
	files := map[string]string{}
	for _, file := range debianCidata("debian-guest-1", "ssh-ed25519 AAAAtest ze-debian-guest", nil) {
		files[file.name] = string(file.body)
	}
	user := files["user-data"]
	if !strings.HasPrefix(user, "#cloud-config\n") {
		t.Errorf("cloud-init ignores user-data without its first line:\n%s", user)
	}
	for _, want := range []string{
		"ssh_pwauth: false", "lock_passwd: true", "- name: " + dockerLabUser + "\n", `- "ssh-ed25519 AAAAtest ze-debian-guest"`,
	} {
		if !strings.Contains(user, want) {
			t.Errorf("user-data lacks %q:\n%s", want, user)
		}
	}
	for _, secret := range []string{"plain_text_passwd", "hashed_passwd", "chpasswd", "PRIVATE KEY"} {
		if strings.Contains(user, secret) {
			t.Errorf("user-data holds %q:\n%s", secret, user)
		}
	}
	if !strings.Contains(files["meta-data"], "instance-id: debian-guest-1\n") {
		t.Errorf("meta-data has no instance-id:\n%s", files["meta-data"])
	}
}

// VALIDATES: Debian's image boots as qcow2, stays unchanged, and writes its
// console to the serial port, on both architectures.
// PREVENTS: QEMU reading a qcow2 file as a raw disk, and an empty console log.
func TestDebianGuestVM(t *testing.T) {
	for _, arch := range []string{ArchAMD64, ArchARM64} {
		vm := dockerLabVM{
			goarch: arch, accelerator: "hvf", firmware: "/fw.fd", image: "/cache/debian.qcow2", imageFormat: "qcow2",
			cidata: "/run/cidata.iso", console: "/run/console.log", serialConsole: true, memory: "4096", cpus: "4", sshPort: 2222,
		}
		argv := strings.Join(vm.argv(), " ")
		for _, want := range []string{
			"file=/cache/debian.qcow2,format=qcow2,if=virtio,snapshot=on",
			"-chardev file,id=console0,path=/run/console.log -serial chardev:console0",
		} {
			if !strings.Contains(argv, want) {
				t.Errorf("%s argv lacks %q:\n%s", arch, want, argv)
			}
		}
		for _, banned := range []string{"-virtfs", "-serial none", "virtconsole"} {
			if strings.Contains(argv, banned) {
				t.Errorf("%s argv has %q:\n%s", arch, banned, argv)
			}
		}
	}
}

// VALIDATES: only a v6.12 kernel that is not Ze's is the kernel of this guest.
func TestDebianKernelJudge(t *testing.T) {
	for release, right := range map[string]bool{
		"6.12.57+deb13-arm64\n": true,
		"6.12.57+deb13-amd64\n": true,
		"6.1.0-40-amd64\n":      false,
		"6.120.1\n":             false,
		"7.3.0-ze\n":            false,
		"6.12.57-ze\n":          false,
		"":                      false,
	} {
		if err := judgeDebianKernel(commandResult{Stdout: release}); (err == nil) != right {
			t.Errorf("kernel %q: %v, want accepted = %t", release, err, right)
		}
	}
}

// VALIDATES: a test passes only when it ran and passed. A skip fails, a skipped
// subtest too, and so does a name that selected no test.
// PREVENTS: a green guest that proved nothing.
func TestDebianGuestTestJudge(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		code         int
		right        bool
	}{
		{"passed", "=== RUN   TestGuard\n--- PASS: TestGuard (0.10s)\nPASS\n", 0, true},
		{"passed in its own namespace", "=== RUN   TestGuard\n    userns.go:95: namespace output:\n        --- PASS: TestGuard (0.10s)\n        PASS\n--- PASS: TestGuard (0.20s)\nPASS\n", 0, true},
		{"skipped", "=== RUN   TestGuard\n--- SKIP: TestGuard (0.00s)\nPASS\n", 0, false},
		{"skipped subtest", "--- PASS: TestGuard (0.10s)\n    --- SKIP: TestGuard/ipv6 (0.00s)\nPASS\n", 0, false},
		{"no test", "testing: warning: no tests to run\nPASS\n", 0, false},
		{"another test", "--- PASS: TestGuardOther (0.10s)\nPASS\n", 0, false},
		{"failed", "--- FAIL: TestGuard (0.10s)\nFAIL\n", 1, false},
		{"crashed after the pass", "--- PASS: TestGuard (0.10s)\npanic: x\n", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := judgeGuestTest("TestGuard")(commandResult{Code: tc.code, Stdout: tc.output})
			if (err == nil) != tc.right {
				t.Errorf("judge answers %v, want accepted = %t", err, tc.right)
			}
		})
	}
}

const (
	debianAbsentAnswer  = `{"ready":false,"capabilities":[{"subsystem":"iface-vrf","kernel":"CONFIG_NET_VRF","state":"absent","reason":"not loaded"}]}`
	debianPresentAnswer = `{"ready":true,"capabilities":[{"subsystem":"iface-vrf","kernel":"CONFIG_NET_VRF","state":"present"}]}`
	debianLoadedAnswer  = `{"kernel-release":"6.12.57+deb13-arm64","kernel-identity":"vendor","precondition":"ok","modules":[{"module":"vrf","status":"loaded","subsystems":["iface-vrf"]}]}`
)

// VALIDATES: the probe has to answer the one state asked for, about the one
// capability asked for.
func TestDebianCapabilityJudge(t *testing.T) {
	unknown := strings.Replace(debianAbsentAnswer, "absent", "unknown", 1)
	other := strings.Replace(debianPresentAnswer, "iface-vrf", "iface-veth", 1)
	for _, tc := range []struct {
		name, state, output string
		code                int
		right               bool
	}{
		{"absent", capabilityAbsent, debianAbsentAnswer, 1, true},
		{"present", capabilityPresent, debianPresentAnswer, 0, true},
		{"present where absent is wanted", capabilityAbsent, debianPresentAnswer, 0, false},
		{"absent where present is wanted", capabilityPresent, debianAbsentAnswer, 1, false},
		{"unknown is not absent", capabilityAbsent, unknown, 1, false},
		{"another capability", capabilityPresent, other, 0, false},
		{"no row", capabilityAbsent, `{"ready":false,"capabilities":[]}`, 1, false},
		{"no JSON", capabilityAbsent, "", 127, false},
	} {
		if err := judgeCapability(tc.state)(commandResult{Code: tc.code, Stdout: tc.output}); (err == nil) != tc.right {
			t.Errorf("%s: judge answers %v, want accepted = %t", tc.name, err, tc.right)
		}
	}
}

// VALIDATES: the loader has to have loaded vrf itself.
// PREVENTS: a pass on its exit status, which is 0 when the module failed, and
// on a module that something else had loaded.
func TestDebianModuleLoadJudge(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		code         int
		right        bool
	}{
		{"loaded", debianLoadedAnswer, 0, true},
		{"already present", strings.Replace(debianLoadedAnswer, `"loaded"`, `"present"`, 1), 0, false},
		{"failed", strings.Replace(debianLoadedAnswer, `"loaded"`, `"failed"`, 1), 0, false},
		{"not named", `{"precondition":"ok","modules":[]}`, 0, false},
		{"config refused", "", 1, false},
	} {
		if err := judgeModuleLoad(commandResult{Code: tc.code, Stdout: tc.output}); (err == nil) != tc.right {
			t.Errorf("%s: judge answers %v, want accepted = %t", tc.name, err, tc.right)
		}
	}
}

// debianFakeGuest answers each guest command of a run and records in asked what
// it was asked. The first probe answers absent and the next one present.
type debianFakeGuest struct {
	kernel string
	load   commandResult
	test   string
	asked  []string
	probes int
}

func (g *debianFakeGuest) run(_ context.Context, spec commandSpec) (commandResult, error) {
	command := spec.Args[len(spec.Args)-1]
	switch {
	case strings.HasPrefix(command, "cat > "):
		data, err := io.ReadAll(spec.Stdin)
		g.asked = append(g.asked, "copy "+string(data))
		return commandResult{}, err
	case command == "uname -r":
		g.asked = append(g.asked, "kernel")
		return commandResult{Stdout: g.kernel}, nil
	case strings.Contains(command, "/etc/os-release"):
		g.asked = append(g.asked, "system")
		return commandResult{Stdout: "debian 13\n"}, nil
	case strings.Contains(command, "/boot/config-"):
		g.asked = append(g.asked, "config")
		return commandResult{Stdout: "CONFIG_NET_VRF=m\n"}, nil
	case strings.Contains(command, "kernel-capabilities"):
		g.asked = append(g.asked, "probe")
		g.probes++
		if g.probes == 1 {
			return commandResult{Code: 1, Stdout: debianAbsentAnswer}, nil
		}
		return commandResult{Stdout: debianPresentAnswer}, nil
	case strings.Contains(command, "kernel module load"):
		g.asked = append(g.asked, "load")
		return g.load, nil
	default:
		g.asked = append(g.asked, "test")
		return commandResult{Stdout: g.test}, nil
	}
}

// VALIDATES: the order of the questions, and what each wrong answer leaves out.
// A wrong kernel ends the run before a file is copied. A failed load fails the
// run and still runs the test, because they are two proofs.
// PREVENTS: a test that makes a VRF device, and so loads the module, before the
// probe that has to find it absent.
func TestDebianQuestions(t *testing.T) {
	const passed = "--- PASS: TestGuard (0.10s)\nPASS\n"
	loaded := commandResult{Stdout: debianLoadedAnswer}
	identity := []string{"kernel", "system", "config", "copy ze", "copy test"}
	cases := []struct {
		name  string
		guest debianFakeGuest
		asked []string
		want  RunVerdict
	}{
		{"all right", debianFakeGuest{kernel: "6.12.57+deb13-arm64", load: loaded, test: passed},
			append(slices.Clone(identity), "probe", "load", "probe", "test"), RunVerdictPass},
		{"wrong kernel", debianFakeGuest{kernel: "6.1.0-40-arm64", load: loaded, test: passed},
			[]string{"kernel"}, RunVerdictFail},
		{"load refused", debianFakeGuest{kernel: "6.12.57+deb13-arm64", load: commandResult{Code: 1, Stderr: "error: refused"}, test: passed},
			append(slices.Clone(identity), "probe", "load", "test"), RunVerdictFail},
		{"test skipped", debianFakeGuest{kernel: "6.12.57+deb13-arm64", load: loaded, test: "--- SKIP: TestGuard (0.00s)\nPASS\n"},
			append(slices.Clone(identity), "probe", "load", "probe", "test"), RunVerdictFail},
	}
	for i := range cases {
		tc := &cases[i]
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			request := debianGuestRequest{ze: filepath.Join(dir, "ze"), testBinary: filepath.Join(dir, "test"), test: "TestGuard"}
			for _, file := range []string{request.ze, request.testBinary} {
				if err := os.WriteFile(file, []byte(filepath.Base(file)), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			run := NewRun(dir, RunOptions{Boot: time.Second, Timeout: time.Second})
			run.ops.Look = func(name string) (string, error) { return name, nil }
			run.ops.Run = tc.guest.run
			report := &DebianGuestReport{}
			if err := run.debianQuestions(t.Context(), dockerLabSession{run: run, key: "/key", port: 2222}, request, report); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(tc.guest.asked, tc.asked) {
				t.Errorf("asked %q, want %q", tc.guest.asked, tc.asked)
			}
			if report.Verdict != tc.want {
				t.Errorf("verdict %s, want %s:\n%s", report.Verdict, tc.want, report.Text())
			}
		})
	}
}

const (
	debianFixturePolicy   = "./internal/plugins/policyroute"
	debianFixtureFirewall = "./internal/plugins/firewall/nft"
)

// writeDebianTestFile puts a Go test file with one test in pkg of the checkout
// root.
func writeDebianTestFile(t *testing.T, root, pkg, file, test string) {
	t.Helper()
	dir := filepath.Join(root, pkg)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), []byte("package a\n\nfunc "+test+"(t *testing.T) {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: a name that is no test of a package of this guest, or no test name
// at all, is refused before anything is downloaded or built.
func TestDebianGuestRefusesAnUnknownTest(t *testing.T) {
	root := t.TempDir()
	writeDebianTestFile(t, root, debianFixturePolicy, "a_test.go", "TestGuard")
	for name, right := range map[string]bool{
		"TestGuard": true, "TestGuar": false, "TestGone": false, "TestGuard/ipv6": false, "Test.*": false, "guard": false, "": false,
	} {
		if _, err := debianTestPackage(root, name); (err == nil) != right {
			t.Errorf("test %q: %v, want accepted = %t", name, err, right)
		}
	}
}

// VALIDATES: the package that is built is the one that holds the named test. Two
// files of one package that both hold it, one for each platform, are one package.
// PREVENTS: a test binary of another package, which has no such test.
func TestDebianGuestFindsThePackageOfTheTest(t *testing.T) {
	root := t.TempDir()
	writeDebianTestFile(t, root, debianFixturePolicy, "a_test.go", "TestGuard")
	writeDebianTestFile(t, root, debianFixtureFirewall, "b_linux_test.go", "TestFlowtable")
	writeDebianTestFile(t, root, debianFixtureFirewall, "b_other_test.go", "TestFlowtable")
	for name, want := range map[string]string{"TestGuard": debianFixturePolicy, "TestFlowtable": debianFixtureFirewall} {
		got, err := debianTestPackage(root, name)
		if err != nil {
			t.Errorf("test %q: %v", name, err)
			continue
		}
		if got != want {
			t.Errorf("test %q is in %s, want %s", name, got, want)
		}
	}
}

// VALIDATES: a name that no package holds, or that two hold, is refused with the
// packages and a command that lists their tests.
// PREVENTS: a guest that runs the test of the package that comes first in the
// list, when the operator meant the other one.
func TestDebianGuestRefusalNamesThePackages(t *testing.T) {
	root := t.TempDir()
	writeDebianTestFile(t, root, debianFixturePolicy, "a_test.go", "TestShared")
	writeDebianTestFile(t, root, debianFixtureFirewall, "b_test.go", "TestShared")
	for name, problem := range map[string]string{"TestGone": "no package", "TestShared": "more than one package"} {
		pkg, err := debianTestPackage(root, name)
		if err == nil {
			t.Errorf("test %q was accepted, in %s", name, pkg)
			continue
		}
		for _, want := range []string{
			name, problem, debianFixturePolicy + ", " + debianFixtureFirewall,
			"fix: grep ", debianFixturePolicy + "/*_test.go " + debianFixtureFirewall + "/*_test.go",
		} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("test %q: the refusal lacks %q: %v", name, want, err)
			}
		}
	}
}

// VALIDATES: each package of this guest is in the checkout and has test files.
// PREVENTS: a package that moved, whose tests are then refused as unknown.
func TestDebianGuestPackagesHoldTests(t *testing.T) {
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range debianTestPackages {
		files, err := filepath.Glob(filepath.Join(root, pkg, "*_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Errorf("%s has no test file in this checkout", pkg)
		}
	}
}

// VALIDATES: the action is registered, takes the test by name and requires it.
func TestDebianGuestActionIsRegistered(t *testing.T) {
	for _, action := range Actions().Actions {
		if action.Verb != debianGuestVerb {
			continue
		}
		if len(action.Parameters) == 0 || action.Parameters[0].Keyword != testKeyword || action.Parameters[0].Requirement != leaction.Required {
			t.Errorf("parameters %+v, want a required %s first", action.Parameters, testKeyword)
		}
		return
	}
	t.Errorf("test qemu has no action %s", debianGuestVerb)
}
