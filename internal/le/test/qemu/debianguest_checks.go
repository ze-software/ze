// Design: docs/architecture/testing/qemu-integration.md -- The Debian 13 guest
// Overview: debianguest.go -- the boot these checks run in
//
// debianguest_checks.go holds each question the Debian guest is asked, and the
// function that judges the answer. The judges read text alone, so a unit test
// decides them without a guest.

package testqemu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ze-software/ze/internal/core/kernelrelease"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// debianTestPackages are the packages this guest runs a test of. Each has a test
// whose answer can differ between Debian's kernel and Ze's.
var debianTestPackages = []string{
	"./internal/plugins/policyroute",
	"./internal/plugins/firewall/nft",
}

const (
	// debianTestTimeout is Go's own bound on the test in the guest.
	debianTestTimeout = "5m"

	// The files the run writes in the guest, on its tmpfs.
	debianGuestZe     = "/tmp/ze"
	debianGuestTest   = "/tmp/debian-guest.test"
	debianGuestConfig = "/tmp/vrf.conf"

	// debianVRFConfig is the smallest config that uses a VRF device.
	debianVRFConfig = "network { instance red { table 1001; } }"
	// debianVRFModule is the kernel module of that device, and
	// debianVRFSubsystem the capability Ze enrolls for it.
	debianVRFModule    = "vrf"
	debianVRFSubsystem = "iface-vrf"

	// debianKernelSeries starts the release of the kernel this guest exists for.
	debianKernelSeries = "6.12."
	// sshFailed is the exit status ssh itself answers when it lost the guest.
	sshFailed = 255

	capabilityAbsent  = "absent"
	capabilityPresent = "present"
	moduleLoaded      = "loaded"
)

// debianCheck is one question: a guest shell command, and the judge of its
// answer.
type debianCheck struct {
	name    string
	command string
	// stream shows the answer to the operator while the command runs.
	stream bool
	judge  func(commandResult) error
}

// DebianCheckReport is the answer to one question.
type DebianCheckReport struct {
	Name     string     `json:"name"`
	Verdict  RunVerdict `json:"verdict"`
	Observed string     `json:"observed"`
	Reason   string     `json:"reason,omitempty"`
}

// DebianGuestReport is what `test qemu debian-guest` answers. A question that is
// not in Checks was not asked, because one before it failed.
type DebianGuestReport struct {
	Verdict     RunVerdict          `json:"verdict"`
	Image       string              `json:"image"`
	Accelerator string              `json:"accelerator"`
	Console     string              `json:"console"`
	Test        string              `json:"test"`
	Checks      []DebianCheckReport `json:"checks"`
}

// Text renders the report for a person.
func (d *DebianGuestReport) Text() string {
	var b textbuf.Buffer
	b.Str("Debian guest: ").Str(d.Verdict.String()).Byte('\n')
	for i := range d.Checks {
		check := &d.Checks[i]
		b.Str("  ").Str(check.Verdict.String()).Str("  ").Str(check.Name)
		if check.Reason != "" {
			b.Str(": ").Str(check.Reason)
		}
		b.Byte('\n')
	}
	if d.Verdict != RunVerdictPass {
		b.Str("guest console: ").Str(d.Console).Byte('\n')
	}
	return b.String()
}

// ask puts checks to the guest in order, records each answer, and stops at the
// first wrong one. It answers whether every answer was right.
func (d *DebianGuestReport) ask(ctx context.Context, session dockerLabSession, checks []debianCheck) (bool, error) {
	for i := range checks {
		check := &checks[i]
		var stream io.Writer
		if check.stream {
			stream = os.Stderr
		}
		result, err := session.remote(ctx, check.command, stream)
		if err != nil {
			return false, fmt.Errorf("ask the Debian guest for %s: %w", check.name, err)
		}
		if result.Code == sshFailed {
			return false, fmt.Errorf("ask the Debian guest for %s: ssh lost the guest: %s (guest console: %s)",
				check.name, strings.TrimSpace(result.Stderr), d.Console)
		}
		row := DebianCheckReport{Name: check.name, Verdict: RunVerdictPass, Observed: strings.TrimSpace(result.Stdout)}
		if wrong := check.judge(result); wrong != nil {
			row.Verdict, row.Reason = RunVerdictFail, wrong.Error()
		}
		d.Checks = append(d.Checks, row)
		if row.Verdict != RunVerdictPass {
			return false, nil
		}
	}
	return true, nil
}

// debianIdentityChecks prove the guest is the one this action exists for: Debian
// 13, on Debian's v6.12 kernel, which packages the VRF driver as a module.
func debianIdentityChecks() []debianCheck {
	return []debianCheck{
		{name: "the kernel is Debian's v6.12", command: "uname -r", judge: judgeDebianKernel},
		{name: "the system is Debian 13", command: `. /etc/os-release && printf '%s %s\n' "$ID" "$VERSION_ID"`, judge: judgeAnswer("debian 13")},
		{name: "the kernel has CONFIG_NET_VRF as a module", command: `grep '^CONFIG_NET_VRF=' "/boot/config-$(uname -r)"`, judge: judgeAnswer("CONFIG_NET_VRF=m")},
	}
}

// debianModuleChecks prove that Ze's own loader makes the VRF driver present.
// Nothing between the two probes can load it but `ze kernel module load`.
func debianModuleChecks() []debianCheck {
	probe := debianGuestZe + " doctor kernel-capabilities subsystem " + debianVRFSubsystem + " '|' json compact"
	load := "printf '%s\\n' " + shellQuote(debianVRFConfig) + " > " + debianGuestConfig +
		" && sudo -n " + debianGuestZe + " kernel module load --config " + debianGuestConfig + " '|' json compact"
	return []debianCheck{
		{name: "ze finds the VRF driver absent before the load", command: probe, judge: judgeCapability(capabilityAbsent)},
		{name: "ze kernel module load loads vrf", command: load, judge: judgeModuleLoad},
		{name: "ze finds the VRF driver present after the load", command: probe, judge: judgeCapability(capabilityPresent)},
	}
}

// debianTestCheck runs the one test as root and wants it to have passed.
func debianTestCheck(test string) debianCheck {
	return debianCheck{name: "the test " + test, command: debianTestCommand(test), stream: true, judge: judgeGuestTest(test)}
}

// debianTestCommand is the guest command line of test. Its two streams are one,
// so the judge reads what the test binary wrote in order.
func debianTestCommand(test string) string {
	return "cd /tmp && sudo -n env HOME=/tmp TMPDIR=/tmp " + debianGuestTest + " -test.run " + shellQuote("^"+test+"$") +
		" -test.v -test.count=1 -test.timeout " + debianTestTimeout + " 2>&1"
}

// answerFailure is the reason for a command that failed: its exit status and
// what it wrote.
func answerFailure(result commandResult) error {
	return fmt.Errorf("the command exited %d: %s", result.Code,
		strings.TrimSpace(strings.TrimSpace(result.Stdout)+"\n"+strings.TrimSpace(result.Stderr)))
}

// judgeAnswer wants exactly want.
func judgeAnswer(want string) func(commandResult) error {
	return func(result commandResult) error {
		if result.Code != 0 {
			return answerFailure(result)
		}
		if got := strings.TrimSpace(result.Stdout); got != want {
			return fmt.Errorf("got %q, want %q", got, want)
		}
		return nil
	}
}

// judgeDebianKernel wants a v6.12 release that is not Ze's own kernel.
func judgeDebianKernel(result commandResult) error {
	if result.Code != 0 {
		return answerFailure(result)
	}
	release := strings.TrimSpace(result.Stdout)
	if !strings.HasPrefix(release, debianKernelSeries) {
		return fmt.Errorf("the guest runs kernel %q, want a %sx release", release, debianKernelSeries)
	}
	if kernelrelease.IsZe(release) {
		return fmt.Errorf("the guest runs Ze's kernel %q, where the VRF driver is built in", release)
	}
	return nil
}

// judgeCapability wants the probe of the VRF driver to answer state. The probe
// exits 1 for each state but present, so the exit status alone decides nothing.
func judgeCapability(state string) func(commandResult) error {
	return func(result commandResult) error {
		var answer struct {
			Capabilities []struct {
				Subsystem string `json:"subsystem"`
				State     string `json:"state"`
				Reason    string `json:"reason"`
			} `json:"capabilities"`
		}
		if err := json.Unmarshal([]byte(result.Stdout), &answer); err != nil {
			return fmt.Errorf("the probe gave no JSON (%w): %w", err, answerFailure(result))
		}
		if len(answer.Capabilities) != 1 {
			return fmt.Errorf("the probe answers %d capabilities, want %s alone", len(answer.Capabilities), debianVRFSubsystem)
		}
		got := answer.Capabilities[0]
		if got.Subsystem != debianVRFSubsystem {
			return fmt.Errorf("the probe answers for %q, want %s", got.Subsystem, debianVRFSubsystem)
		}
		if got.State != state {
			return fmt.Errorf("ze answers %q (%s), want %q", got.State, got.Reason, state)
		}
		return nil
	}
}

// judgeModuleLoad wants the loader to have loaded vrf itself. The loader exits 0
// when a module fails, and "present" means something else had loaded it.
func judgeModuleLoad(result commandResult) error {
	if result.Code != 0 {
		return answerFailure(result)
	}
	var answer struct {
		Precondition string `json:"precondition"`
		Reason       string `json:"precondition-reason"`
		Modules      []struct {
			Module string `json:"module"`
			Status string `json:"status"`
			Stderr string `json:"stderr"`
			Error  string `json:"error"`
		} `json:"modules"`
	}
	if err := json.Unmarshal([]byte(result.Stdout), &answer); err != nil {
		return fmt.Errorf("the loader gave no JSON (%w): %w", err, answerFailure(result))
	}
	for i := range answer.Modules {
		module := &answer.Modules[i]
		if module.Module != debianVRFModule {
			continue
		}
		if module.Status != moduleLoaded {
			return fmt.Errorf("the loader answers %q for %s, want %q (precondition %s %s): %s %s", module.Status, debianVRFModule,
				moduleLoaded, answer.Precondition, answer.Reason, module.Error, module.Stderr)
		}
		return nil
	}
	return fmt.Errorf("the loader did not name %s (precondition %s %s)", debianVRFModule, answer.Precondition, answer.Reason)
}

// judgeGuestTest wants test to have run and passed. A skip is a failure, a
// skipped subtest too, and so is a run that selected no test: Go exits 0 for all
// three.
func judgeGuestTest(test string) func(commandResult) error {
	return func(result commandResult) error {
		if result.Code != 0 {
			return fmt.Errorf("the test failed: the test binary exited %d; its output is above and under observed in the JSON", result.Code)
		}
		passed := false
		for line := range strings.SplitSeq(result.Stdout, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "--- SKIP: ") {
				return errors.New("the test skipped, so it proved nothing: " + strings.TrimSpace(line))
			}
			if strings.HasPrefix(line, "--- PASS: "+test+" (") {
				passed = true
			}
		}
		if !passed {
			return errors.New("the test did not run: the output has no line `--- PASS: " + test + "`")
		}
		return nil
	}
}

// debianTestPackage answers the one of debianTestPackages that holds test. It
// refuses a name that is no Go test, one that no package holds, and one that more
// than one holds.
func debianTestPackage(root, test string) (string, error) {
	// Without -h, grep puts the file, and so the package, before each name.
	list := "grep -oE '^func Test[A-Za-z0-9_]+' " + strings.Join(debianTestPackages, "/*_test.go ") + "/*_test.go"
	testName := strings.HasPrefix(test, "Test") && token.IsIdentifier(test)
	if !testName {
		return "", opererr.New("\""+test+"\" is not the name of a Go test",
			"the Debian guest runs one top-level test by its exact name, without a pattern or a subtest; the command below lists the names",
			list)
	}
	var holders []string
	for _, pkg := range debianTestPackages {
		holds, err := packageHoldsTest(filepath.Join(root, pkg), test)
		if err != nil {
			return "", err
		}
		if holds {
			holders = append(holders, pkg)
		}
	}
	switch len(holders) {
	case 0:
		return "", opererr.New("no package of the Debian guest has a test "+test,
			"the Debian guest runs a test of one of these packages: "+strings.Join(debianTestPackages, ", ")+
				"; the command below lists their tests",
			list)
	case 1:
		return holders[0], nil
	default:
		return "", opererr.New("more than one package of the Debian guest has a test "+test,
			"the name does not say which test to run, because each of these packages has one: "+strings.Join(holders, ", ")+
				"; rename one of them. The command below lists the names in use",
			list)
	}
}

// packageHoldsTest answers whether a test file of the package in dir declares
// test, whatever its build tags.
func packageHoldsTest(dir, test string) (bool, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil {
		return false, err
	}
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // a test file of this checkout
		if err != nil {
			return false, err
		}
		if strings.Contains(string(data), "\nfunc "+test+"(") {
			return true, nil
		}
	}
	return false, nil
}
