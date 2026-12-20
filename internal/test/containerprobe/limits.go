// Design: docs/architecture/container/runtime.md -- resource limit verification modes for the fixture probe
// Related: main.go -- dispatches run-oom, run-forkbomb, hold, run-cpuburn, limit-finding, process-limit-ok, and cpu-limit
// Related: talk.go -- reuses commandDoctorJSON, doctorStep, and holdsEvery

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Constants for the limit probes. The two codes are the findings the limit
// verifiers wait for in the daemon's doctor answer.
// enumeration: exempt (ze-containerprobe links no ze package, so it cannot read the diagnostic registry; a renamed code is never found, and the verifier waiting for it fails rather than passes)
const (
	oomChunkBytes       = 1 << 20
	oomMaxChunks        = 256
	oomPageBytes        = 4096
	forkMaxAttempts     = 96
	cpuBurnDuration     = 20 * time.Second
	cpuMeasureWindow    = 10 * time.Second
	cpuPeriodMicros     = 100000
	codeOutOfMemoryText = "doctor-container-out-of-memory"
	codeProcessLimitTxt = "doctor-container-process-limit"
)

// formatUint formats v in base 10 without importing internal/core/textbuf
// (ze-containerprobe links no ze package).
func formatUint(v uint64) string {
	var buf [20]byte
	return string(strconv.AppendUint(buf[:0], v, 10))
}

// writeReport writes content atomically to /report so host verifiers never see
// a partial file.
func writeReport(content string) error {
	if err := os.WriteFile(reportStaging, []byte(content), 0o600); err != nil {
		return err
	}
	return os.Rename(reportStaging, reportPath)
}

// runOOM allocates and dirties 1 MiB chunks until the kernel OOM-kills the
// process. Reaching oomMaxChunks without being killed exits with status 0 and
// writes a report so the test fails loudly instead of hanging.
func runOOM() error {
	var hold [][]byte
	for i := range oomMaxChunks {
		chunk := make([]byte, oomChunkBytes)
		for off := 0; off < len(chunk); off += oomPageBytes {
			chunk[off] = byte(i + 1)
		}
		hold = append(hold, chunk)
		if err := writeReport("allocated-mib=" + strconv.Itoa(len(hold)) + "\n"); err != nil {
			return err
		}
	}
	return nil
}

// runHold blocks until a termination signal arrives. Used as the child process
// spawned by runForkbomb so each child holds a PID slot cleanly.
func runHold() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, stopSignals...)
	<-sig
}

// runForkbomb re-executes the probe in hold mode until the kernel refuses a
// fork with EAGAIN, writes the result to /report, and stays running until
// signaled so the host can verify both the live cgroup event and doctor check.
func runForkbomb() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, stopSignals...)

	var children []*exec.Cmd
	defer func() {
		cancel()
		for _, child := range children {
			_ = child.Process.Kill() //nolint:errcheck // best-effort cleanup of test helper children on stop
			_ = child.Wait()         //nolint:errcheck // reap test helper child
		}
	}()

	forkErr := ""
	for range forkMaxAttempts {
		cmd := exec.CommandContext(ctx, os.Args[0], "hold") // #nosec G204 G702 -- self-exec of the fixture probe inside its container
		cmd.Env = []string{"GOMAXPROCS=1"}
		if err := cmd.Start(); err != nil {
			if errors.Is(err, syscall.EAGAIN) {
				forkErr = "eagain"
				break
			}
			forkErr = err.Error()
			break
		}
		children = append(children, cmd)
	}
	var report strings.Builder
	report.WriteString("started=")
	report.WriteString(strconv.Itoa(len(children)))
	report.WriteString("\nfork-error=")
	report.WriteString(forkErr)
	report.WriteByte('\n')
	if err := writeReport(report.String()); err != nil {
		return err
	}
	<-sig
	return nil
}

// burnWorker spins until stop is closed and then marks wg done.
func burnWorker(stop <-chan struct{}, wg *sync.WaitGroup) {
	defer wg.Done()
	var sink uint64
	for {
		select {
		case <-stop:
			return
		default:
			for range 100000 {
				sink++
			}
			if sink == 0 {
				fmt.Fprintln(os.Stderr, "unreachable") //nolint:errcheck // prevents dead-code elimination
			}
		}
	}
}

// runCPUBurn reports start and spins one burnWorker per processor for
// cpuBurnDuration (or until signaled) so the host can measure CFS throttling.
func runCPUBurn() error {
	cpus := max(runtime.NumCPU(), 1)
	var report strings.Builder
	report.WriteString("burn-started=1\ncpus=")
	report.WriteString(strconv.Itoa(cpus))
	report.WriteByte('\n')
	if err := writeReport(report.String()); err != nil {
		return err
	}

	stop := make(chan struct{})
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, stopSignals...)
	timer := time.NewTimer(cpuBurnDuration)
	defer timer.Stop()

	var wg sync.WaitGroup
	for range cpus {
		wg.Add(1)
		go burnWorker(stop, &wg)
	}

	select {
	case <-sig:
	case <-timer.C:
	}
	close(stop)
	wg.Wait()
	return nil
}

// limitFinding polls show doctor | json until it contains code, the container
// name prefix, and fixSubstr.
func limitFinding(name, code, fixSubstr string, wait time.Duration) bool {
	parts := []string{code, "container " + name + " ", fixSubstr}
	deadline := time.Now().Add(wait)
	var last string
	for time.Now().Before(deadline) {
		answer, err := zeCLI(commandDoctorJSON)
		if err != nil {
			last = "the doctor command answered an error: " + err.Error()
			time.Sleep(doctorStep)
			continue
		}
		last = string(answer)
		if holdsEvery(last, parts) {
			fmt.Println("probe: the doctor answer holds " + code + " for " + name)
			fmt.Println(last)
			return true
		}
		time.Sleep(doctorStep)
	}
	fmt.Println("probe: FAIL the doctor answer holds no " + code + " for " + name + "; last answer: " + oneLine([]byte(last)))
	return false
}

// processLimitOK verifies AC-4: the container hit EAGAIN while trying to fork,
// kept running, recorded pids.events max > 0, and doctor reports
// doctor-container-process-limit with the process-limit fix.
func processLimitOK(store, name string, wait time.Duration) bool {
	reportFile := filepath.Join(store, "layer", name, "upper", strings.TrimPrefix(reportPath, "/"))
	facts, err := awaitReport(reportFile)
	if err != nil {
		return judge("the forkbomb report is written", false, err.Error())
	}
	passed := judge("a fork failed with EAGAIN", facts["fork-error"] == "eagain", facts["fork-error"])
	started, parseErr := strconv.Atoi(facts["started"])
	passed = judge("at least one child started before EAGAIN", parseErr == nil && started >= 1, facts["started"]) && passed

	groupDir := filepath.Join(pluginControlGroups, name)
	pidsEvents, readErr := os.ReadFile(filepath.Join(groupDir, "pids.events")) //nolint:gosec // test helper reads container cgroup
	if readErr != nil {
		passed = judge("pids.events is readable while running", false, readErr.Error()) && passed
	} else {
		maxCount, found := parseStatKey(string(pidsEvents), "max")
		passed = judge("pids.events max is above zero", found && maxCount > 0, strings.TrimSpace(string(pidsEvents))) && passed
	}

	cgroupEvents, cgErr := os.ReadFile(filepath.Join(groupDir, "cgroup.events")) //nolint:gosec // test helper reads container cgroup
	if cgErr != nil {
		passed = judge("the container keeps running after EAGAIN", false, cgErr.Error()) && passed
	} else {
		populated, found := parseStatKey(string(cgroupEvents), "populated")
		passed = judge("the container keeps running after EAGAIN", found && populated == 1, strings.TrimSpace(string(cgroupEvents))) && passed
	}

	doctorOK := limitFinding(name, codeProcessLimitTxt, "set container instance "+name+" process-limit", wait)
	return passed && doctorOK
}

// cpuLimit verifies AC-5: cpu.max matches expectedQuota, nr_throttled advances
// above zero during a 10-second busy window, and CPU usage stays at or below
// half the elapsed window plus one period (for cpu 50).
func cpuLimit(store, name string, expectedQuota uint64) bool {
	reportFile := filepath.Join(store, "layer", name, "upper", strings.TrimPrefix(reportPath, "/"))
	facts, err := awaitReport(reportFile)
	if err != nil {
		return judge("the cpuburn report is written", false, err.Error())
	}
	passed := judge("the cpuburn started", facts["burn-started"] == "1", facts["burn-started"])

	groupDir := filepath.Join(pluginControlGroups, name)
	maxBytes, err := os.ReadFile(filepath.Join(groupDir, "cpu.max")) //nolint:gosec // test helper reads container cgroup
	wantMax := formatUint(expectedQuota) + " " + strconv.Itoa(cpuPeriodMicros)
	if err != nil {
		return judge("cpu.max matches "+wantMax, false, err.Error())
	}
	gotMax := strings.TrimSpace(string(maxBytes))
	passed = judge("cpu.max matches "+wantMax, gotMax == wantMax, gotMax) && passed

	before, err := readCPUStat(groupDir)
	if err != nil {
		return judge("baseline cpu.stat is readable", false, err.Error())
	}
	start := time.Now()
	time.Sleep(cpuMeasureWindow)
	elapsed := time.Since(start)
	after, err := readCPUStat(groupDir)
	if err != nil {
		return judge("final cpu.stat is readable", false, err.Error())
	}

	throttledDelta := after.throttled - before.throttled
	usageDelta := after.usageUsec - before.usageUsec
	bound := uint64(elapsed.Microseconds())/2 + cpuPeriodMicros
	passed = judge("throttled periods increased above zero", throttledDelta > 0, formatUint(throttledDelta)) && passed
	detail := "usage_usec=" + formatUint(usageDelta) + " bound=" + formatUint(bound) + " elapsed_usec=" + formatUint(uint64(elapsed.Microseconds()))
	passed = judge("cpu usage stays within limit plus one period", usageDelta <= bound, detail) && passed
	return passed
}

type cpuStatSample struct {
	usageUsec uint64
	throttled uint64
}

func readCPUStat(groupDir string) (cpuStatSample, error) {
	data, err := os.ReadFile(filepath.Join(groupDir, "cpu.stat")) //nolint:gosec // test helper reads container cgroup
	if err != nil {
		return cpuStatSample{}, err
	}
	usage, ok := parseStatKey(string(data), "usage_usec")
	if !ok {
		return cpuStatSample{}, errors.New("cpu.stat missing usage_usec")
	}
	throttled, ok := parseStatKey(string(data), "nr_throttled")
	if !ok {
		return cpuStatSample{}, errors.New("cpu.stat missing nr_throttled")
	}
	return cpuStatSample{usageUsec: usage, throttled: throttled}, nil
}

func parseStatKey(content, key string) (uint64, bool) {
	prefix := key + " "
	for line := range strings.SplitSeq(content, "\n") {
		raw, found := strings.CutPrefix(line, prefix)
		if !found {
			continue
		}
		v, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return 0, false
		}
		return v, true
	}
	return 0, false
}
