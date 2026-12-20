// Design: docs/architecture/testing/qemu-integration.md -- a proof that boots an image
// Overview: actions.go -- the area table that reaches this run
// Related: mplsboot.go -- the seeded boot proof whose structure and helpers this run mirrors
// Related: hugepages.go -- the proof whose settings and machinery this run reuses
// Related: boot.go -- the virtual machine and the SSH it is asked over
//
// containerboot.go proves that an appliance image exposes the host primitives
// Ze's container runtime requires.
//
// This run builds an image whose seed configuration is the default appliance
// configuration plus a minimal container instance (`set container instance
// boot-probe image probe`), boots it in QEMU, and asks the Ze CLI
// `show doctor | json` over SSH. The appliance's SSH server is the Ze daemon,
// and the doctor checks inspect the running appliance kernel and binary:
//
//   - cgroup v2 unified hierarchy with memory, pids, and cpu controllers
//     (no `doctor-container-cgroup-unavailable`)
//   - zero-copy overlay sealing of /proc/self/exe (no
//     `doctor-container-seal-copies-binary`)
//   - effective UID 0 for the appliance daemon (no
//     `doctor-container-not-privileged`)
//
// The self-skip contract is the hugepage proof's: a machine without QEMU,
// sshpass, e2fsprogs or Go answers SKIP, and an appliance that never answers is
// a SKIP only under software emulation.

package testqemu

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// ContainerQuery is the one question the container boot proof asks. It runs
// the daemon's doctor checks, including the container plugin's host checks.
const ContainerQuery = "show doctor | json"

// ContainerReportPrefix opens every line the container boot proof prints. It
// is the word the functional suite greps for.
const ContainerReportPrefix = "APPLIANCE-CONTAINER-QEMU: "

// containerSeedLines are what the proof adds to the default appliance seed.
// Having an enabled container instance makes the container plugin's host
// doctor checks execute against the appliance kernel and daemon process.
const containerSeedLines = "set container instance boot-probe image probe\n"

// The container plugin host doctor codes that must be absent on a healthy
// appliance (internal/plugins/container/doctor.go).
//
// enumeration: exempt (this proof chooses the three host checks its seed's one enabled instance makes the appliance run; the plugin's other codes report what happened to a container or its image store, the absent code of its kernel enrolment refuses the daemon start this proof already fails on, and le does not link the plugin, whose code table is unexported)
const (
	codeContainerCgroupUnavailable = "doctor-container-cgroup-unavailable"
	codeContainerSealCopiesBinary  = "doctor-container-seal-copies-binary"
	codeContainerNotPrivileged     = "doctor-container-not-privileged"
)

// ContainerBootReport is one run of the appliance container boot proof.
//
// Answer carries the raw doctor JSON returned over SSH. Findings carries any
// forbidden container doctor codes observed. ConsoleTail carries the serial
// console only when the appliance never answered under a hardware accelerator.
type ContainerBootReport struct {
	Verdict     Verdict  `json:"verdict"`
	Reason      string   `json:"reason,omitempty"`
	Arch        string   `json:"arch"`
	Accelerator string   `json:"accelerator"`
	Seed        string   `json:"seed"`
	Answer      string   `json:"answer,omitempty"`
	Findings    []string `json:"findings,omitempty"`
	ConsoleTail []string `json:"console-tail,omitempty"`
}

// Text renders the run for a person: one prefixed verdict line, then the
// serial console of an appliance that never answered.
func (r ContainerBootReport) Text() string {
	var tb textbuf.Buffer
	tb.Str(ContainerReportPrefix)

	switch r.Verdict {
	case VerdictPass:
		tb.Str("PASS appliance doctor reports healthy container runtime primitives; `").Str(ContainerQuery).Str("` answered with no forbidden findings\n")
		return tb.String()
	case VerdictSkip:
		tb.Str("SKIP ").Str(r.Reason).Byte('\n')
		return tb.String()
	case VerdictFail, VerdictUnspecified:
		tb.Str("FAIL ").Str(r.Reason).Byte('\n')
	default:
		panic("BUG: invalid container boot verdict")
	}

	if len(r.ConsoleTail) > 0 {
		tb.Str("  serial console tail:\n")
		for _, line := range r.ConsoleTail {
			tb.Str("    ").Str(line).Byte('\n')
		}
	}
	return tb.String()
}

// ContainerBoot is one run of the appliance container boot proof.
//
// It holds a hugepage proof for that proof's settings (architecture, memory,
// password, port, firmware, deadline) and for its machinery (prerequisites,
// host build, appliance commands, QEMU arguments, SSH). The seed it writes,
// the question it asks, and the doctor judgment are its own.
type ContainerBoot struct {
	run *Hugepages
}

// newContainerBoot answers the run the command performs over tree, with every
// setting taken from the environment or from its default.
func newContainerBoot(tree string) *ContainerBoot {
	return &ContainerBoot{run: newHugepages(tree)}
}

// Run performs the proof and answers what happened. A missing prerequisite is
// a SKIP, and a step the run cannot perform is an error.
func (c *ContainerBoot) Run() (ContainerBootReport, error) {
	report := ContainerBootReport{Arch: c.run.Arch, Accelerator: accelerator()}
	if reason := c.run.missingPrerequisite(); reason != "" {
		report.Verdict = VerdictSkip
		report.Reason = reason
		return report, nil
	}
	seed, err := c.seed()
	if err != nil {
		return report, err
	}
	report.Seed = seed
	return c.executeWithSeed(report, seed)
}

// executeWithSeed creates a disposable work directory, builds the host binary
// and seeded appliance image, and runs the QEMU doctor assertion.
func (c *ContainerBoot) executeWithSeed(report ContainerBootReport, seed string) (ContainerBootReport, error) {
	work, err := c.workDir()
	if err != nil {
		return report, err
	}
	if !c.run.Keep {
		defer os.RemoveAll(work) //nolint:errcheck // the run's verdict is what the caller reads
	}

	c.run.note("building the host ze...")
	host, err := c.run.buildHostZe(context.Background(), work)
	if err != nil {
		return report, err
	}

	c.run.note("building the appliance image with a container seed...")
	image, err := c.buildImage(host, work, seed)
	if err != nil {
		return report, err
	}

	c.run.note("booting the appliance...")
	return c.bootAndAssert(report, image)
}

// seed answers the configuration the appliance boots with: the default seed
// followed by a minimal container instance. An appliance overlay replaces the
// default seed rather than adding to it, so the default is carried here.
func (c *ContainerBoot) seed() (string, error) {
	base, err := os.ReadFile(filepath.Join(c.run.Tree, defaultSeedPath)) //nolint:gosec // a fixed path in the checkout
	if err != nil {
		return "", err
	}
	var tb textbuf.Buffer
	return tb.Str(string(base)).Byte('\n').Str(containerSeedLines).String(), nil
}

// workDir answers a fresh directory for one run's files, under the checkout's
// scratch tree for the reason the hugepage proof's workDir gives.
func (c *ContainerBoot) workDir() (string, error) {
	parent := filepath.Join(c.run.Tree, "tmp", "appliance-container-qemu")
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", err
	}
	return os.MkdirTemp(parent, "run-")
}

// buildImage builds the appliance image whose seed is seed.
func (c *ContainerBoot) buildImage(host, work, seed string) (string, error) {
	return buildSeededImage(c.run, host, filepath.Join(work, "appliances"), seed)
}

// bootAndAssert boots the image, asks `show doctor | json`, judges the
// returned diagnostics, and answers the verdict. The VM is stopped on every
// path out of this function.
func (c *ContainerBoot) bootAndAssert(report ContainerBootReport, image string) (ContainerBootReport, error) {
	plan, err := c.run.plan()
	if err != nil {
		return report, err
	}

	port := c.run.SSHPort
	if port == 0 {
		picked, err := reserveForwardPort()
		if err != nil {
			return report, err
		}
		port = picked
	}
	if c.run.Arch == ArchARM64 {
		if !isFile(c.run.Bios) {
			report.Verdict = VerdictSkip
			report.Reason = firmwareSkipReason(c.run.Bios)
			return report, nil
		}
	}

	console, err := c.run.startConsole(image, port)
	if err != nil {
		return report, err
	}
	answer, lastError, err := c.boot(c.run.qemuArgs(image, port, plan), port, console)
	console.Close() //nolint:errcheck // the VM has stopped writing to it by now
	if err != nil {
		return report, err
	}

	if answer == "" {
		return containerNoAnswer(report, console.Name(), lastError), nil
	}

	report.Answer = answer
	findings, reason := judgeContainerDoctor(answer)
	if reason != "" {
		report.Verdict = VerdictFail
		report.Reason = reason
		report.Findings = findings
		return report, nil
	}
	report.Verdict = VerdictPass
	return report, nil
}

// boot runs the VM for as long as the doctor query takes and answers the JSON
// returned, or the last reason it gave none.
func (c *ContainerBoot) boot(argv []string, port int, console *os.File) (string, string, error) {
	vm := exec.CommandContext(context.Background(), qemuBinary(c.run.Arch), argv...) //nolint:gosec // the argv is built by this package, never by an operator
	vm.Stdout = console
	vm.Stderr = console
	if err := vm.Start(); err != nil {
		return "", "", err
	}
	defer stopVM(vm)

	answer, lastError := c.askJSON(port)
	return answer, lastError, nil
}

// askJSON asks ContainerQuery until it answers a valid JSON document or the
// deadline passes.
//
// A refused connection means the appliance is still booting. A connected
// session that answers text that is not JSON means the daemon is up and not
// yet serving `show doctor | json`. Both are retried, and the last one seen
// is what a failure reports.
func (c *ContainerBoot) askJSON(port int) (string, string) {
	end := time.Now().Add(c.run.Deadline)
	var lastError string
	for {
		out, stderr, err := c.run.ssh(context.Background(), port, ContainerQuery)
		switch {
		case err != nil:
			lastError = sshFailure(stderr, out, err)
		case json.Valid([]byte(out)):
			return out, ""
		default:
			var tb textbuf.Buffer
			lastError = tb.Str("answered, not JSON: ").Str(sshFailure("", out, errors.New("empty answer"))).String()
		}
		if !time.Now().Before(end) {
			return "", lastError
		}
		time.Sleep(sshRetryPause)
	}
}

type doctorDiagnosticEntry struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Fix      string `json:"fix,omitempty"`
}

type doctorDocument struct {
	Diagnostics []doctorDiagnosticEntry `json:"diagnostics"`
}

var forbiddenContainerDoctorCodes = []string{
	codeContainerCgroupUnavailable,
	codeContainerSealCopiesBinary,
	codeContainerNotPrivileged,
}

// judgeContainerDoctor validates that answer is a `show doctor | json`
// document containing a diagnostics array with none of the forbidden container
// host diagnostics.
func judgeContainerDoctor(answer string) ([]string, string) {
	var doc doctorDocument
	if err := json.Unmarshal([]byte(answer), &doc); err != nil {
		var tb textbuf.Buffer
		return nil, tb.Str("`").Str(ContainerQuery).Str("` returned invalid JSON: ").Str(err.Error()).String()
	}
	if doc.Diagnostics == nil {
		var tb textbuf.Buffer
		return nil, tb.Str("`").Str(ContainerQuery).Str("` JSON omitted a diagnostics array").String()
	}

	var found []string
	var details []string
	for _, entry := range doc.Diagnostics {
		if !slices.Contains(forbiddenContainerDoctorCodes, entry.Code) {
			continue
		}
		found = append(found, entry.Code)
		var tb textbuf.Buffer
		tb.Str(entry.Code).Str(" (").Str(entry.Severity).Str("): ").Str(entry.Message)
		details = append(details, tb.String())
	}
	if len(found) > 0 {
		var tb textbuf.Buffer
		return found, tb.Str("forbidden container doctor finding(s): ").Str(strings.Join(details, "; ")).String()
	}
	return nil, ""
}

// containerNoAnswer answers the verdict for an appliance that never answered
// `show doctor | json`. Under a hardware accelerator that is a failure; only
// software emulation can still skip on it.
func containerNoAnswer(report ContainerBootReport, consolePath, lastError string) ContainerBootReport {
	detail := "no container-boot ssh error captured"
	if lastError != "" {
		var tb textbuf.Buffer
		detail = tb.Str("last ssh error: ").Str(lastError).String()
	}

	var tb textbuf.Buffer
	if Hardware(report.Accelerator) {
		report.Verdict = VerdictFail
		report.Reason = tb.Str("`").Str(ContainerQuery).Str("` never answered (accel=").
			Str(report.Accelerator).Str("); ").Str(detail).String()
		report.ConsoleTail = consoleTail(consolePath)
		return report
	}

	report.Verdict = VerdictSkip
	report.Reason = tb.Str("appliance did not answer within the timeout (accel=").
		Str(report.Accelerator).Str(", software emulation); ").Str(detail).String()
	return report
}
