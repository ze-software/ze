// Design: docs/functional-tests.md -- smoke case verdict classification and running-set verification
// Related: types.go -- FailureClass, SubsystemRow, CaseEvidence, CaseVerdict
// Related: verdict_test.go -- AC-3..AC-9 and AC-22 unit tests
package testsmoke

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/test/crashsig"
)

const (
	stageRunning = "Running"
	pluginPrefix = "plugin "

	crashFilePrefix     = "crash-"
	crashFileSuffix     = ".log"
	recoveredFileSuffix = "-recovered.log"
	pendingDirName      = ".pending"
	panicSectionHeader  = "=== Panic ==="
	runtimeOutputMarker = "\n=== Runtime Output ===\n"
)

// startupRefusalMarkers identify daemon stderr lines emitted when a plugin
// refuses its configuration or fails validation during startup.
var startupRefusalMarkers = []string{
	"deliverConfigRPC failed",
	"configure failed:",
	"PluginFailed",
	"config validation failed",
	"simulated configuration refusal",
}

// uncleanStopMarkers identify daemon stderr lines emitted when a plugin exits
// with a non-zero status or fails its bye handler during shutdown.
var uncleanStopMarkers = []string{
	"internal plugin exited with a non-zero status",
	"forked plugin exited with a non-zero status",
	"exited with a non-zero status",
	"exited with non-zero code",
	"simulated unclean stop",
}

// CrashDirFinding describes one crash artifact discovered inside a case's
// private ze.crash.dir.
type CrashDirFinding struct {
	Path       string
	Name       string
	Recovered  bool
	PanicValue string
}

// JudgeRunningSet verifies that pluginName appears in rows with stage
// "Running", running == true, the expected process-mode ("internal" or
// "external"), and the matching PID contract (live pid > 0 for external;
// pid == 0 for internal). Rows are always matched by Name, never by index.
func JudgeRunningSet(rows []SubsystemRow, pluginName, expectedProcessMode string, checkLivePID func(int) bool) (FailureClass, string) {
	idx := -1
	for i := range rows {
		if rows[i].Name == pluginName {
			idx = i
			break
		}
	}
	if idx < 0 {
		return FailureAbsentPlugin, pluginPrefix + pluginName + " is absent from show system subsystem list"
	}

	row := rows[idx]
	if row.Stage != stageRunning {
		var tb textbuf.Buffer
		tb.Str(pluginPrefix).Str(pluginName).Str(" stage is ").Quoted(row.Stage).Str(", want ").Quoted(stageRunning)
		return FailureAbsentPlugin, tb.String()
	}
	if !row.Running {
		return FailureAbsentPlugin, pluginPrefix + pluginName + " reports running=false, want true"
	}
	if row.ProcessMode != expectedProcessMode {
		var tb textbuf.Buffer
		tb.Str(pluginPrefix).Str(pluginName).Str(" process-mode is ").Quoted(row.ProcessMode).
			Str(", want ").Quoted(expectedProcessMode)
		return FailureWrongProcessMode, tb.String()
	}

	if expectedProcessMode == ProcessModeExternal {
		if row.PID <= 0 {
			return FailureMissingPID, "separate-process plugin " + pluginName + " reported no positive OS pid"
		}
		if checkLivePID != nil {
			if !checkLivePID(row.PID) {
				var tb textbuf.Buffer
				tb.Str("separate-process plugin ").Str(pluginName).Str(" pid ").
					Int(int64(row.PID)).Str(" is not a live OS process")
				return FailureMissingPID, tb.String()
			}
		}
		return FailureNone, ""
	}

	if expectedProcessMode == ProcessModeInternal {
		if row.PID != 0 {
			var tb textbuf.Buffer
			tb.Str("in-daemon plugin ").Str(pluginName).Str(" leaked non-zero pid ").Int(int64(row.PID))
			return FailureWrongProcessMode, tb.String()
		}
	}

	return FailureNone, ""
}

// IsLivePID reports whether pid refers to a currently live OS process.
func IsLivePID(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM)
}

// InspectCrashDir scans a case's private ze.crash.dir for crash-*.log files and
// non-empty .pending/ runtime crash files (those carrying output after the
// "=== Runtime Output ===" header written by crashlog.Init).
func InspectCrashDir(crashDir string) (recovered, other *CrashDirFinding, err error) {
	if crashDir == "" {
		return nil, nil, nil
	}
	entries, readErr := os.ReadDir(crashDir)
	if readErr != nil {
		if errors.Is(readErr, os.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, readErr
	}

	var crashNames []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, crashFilePrefix) {
			continue
		}
		if !strings.HasSuffix(name, crashFileSuffix) {
			continue
		}
		crashNames = append(crashNames, name)
	}
	slices.Sort(crashNames)

	for _, name := range crashNames {
		fullPath := filepath.Join(crashDir, name)
		data, fileErr := os.ReadFile(fullPath) //nolint:gosec // crashDir is the case's isolated crash directory
		if fileErr != nil {
			return nil, nil, fileErr
		}
		isRec := strings.HasSuffix(name, recoveredFileSuffix)
		finding := &CrashDirFinding{
			Path:       fullPath,
			Name:       name,
			Recovered:  isRec,
			PanicValue: extractCrashPanicValue(string(data)),
		}
		if isRec {
			if recovered == nil {
				recovered = finding
			}
			continue
		}
		if other == nil {
			other = finding
		}
	}

	if other == nil {
		pendingFinding, found, pendingErr := inspectPendingCrashDir(filepath.Join(crashDir, pendingDirName))
		if pendingErr != nil {
			return recovered, nil, pendingErr
		}
		if found {
			other = &pendingFinding
		}
	}

	return recovered, other, nil
}

// inspectPendingCrashDir checks .pending/ for armed runtime crash files that
// actually received runtime output past crashlog's pre-written header marker.
func inspectPendingCrashDir(pendingDir string) (CrashDirFinding, bool, error) {
	entries, err := os.ReadDir(pendingDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return CrashDirFinding{}, false, nil
		}
		return CrashDirFinding{}, false, err
	}

	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		names = append(names, entry.Name())
	}
	slices.Sort(names)

	for _, name := range names {
		fullPath := filepath.Join(pendingDir, name)
		data, readErr := os.ReadFile(fullPath) //nolint:gosec // pendingDir is inside the case's isolated crash dir
		if readErr != nil {
			return CrashDirFinding{}, false, readErr
		}
		body, hasRuntimeOutput := pendingRuntimeBody(string(data))
		if !hasRuntimeOutput {
			continue
		}
		return CrashDirFinding{
			Path:       fullPath,
			Name:       name,
			Recovered:  false,
			PanicValue: extractCrashPanicValue(body),
		}, true, nil
	}
	return CrashDirFinding{}, false, nil
}

// pendingRuntimeBody returns trimmed crash output written after crashlog's
// runtimeOutputMarker, and false when no runtime output follows the marker.
func pendingRuntimeBody(content string) (string, bool) {
	_, after, found := strings.Cut(content, runtimeOutputMarker)
	if !found {
		return "", false
	}
	trimmed := strings.TrimSpace(after)
	if trimmed == "" {
		return "", false
	}
	return trimmed, true
}

// extractCrashPanicValue extracts the panic value line from a Ze crash report
// (the first non-empty line after "=== Panic ==="), falling back to a runtime
// crash signature line or the first non-empty line of the file.
func extractCrashPanicValue(content string) string {
	afterHeader := false
	for rawLine := range strings.SplitSeq(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if afterHeader {
			if line != "" {
				return line
			}
			continue
		}
		if line == panicSectionHeader {
			afterHeader = true
		}
	}
	if _, sigLine, ok := crashsig.MatchLine(content); ok {
		return strings.TrimSpace(sigLine)
	}
	for rawLine := range strings.SplitSeq(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if line != "" {
			return line
		}
	}
	return ""
}

// JudgeCase evaluates all evidence collected for one smoke case and returns a
// CaseVerdict. It checks recovered crash records, runtime crash signatures, and
// non-recovered crash files first. It then checks startup refusals,
// running-set failures, mid-hold exits, stop timeouts, and unclean stops in
// order.
func JudgeCase(evidence CaseEvidence) CaseVerdict {
	verdict := CaseVerdict{
		Plugin:       evidence.PluginName,
		ProcessMode:  evidence.ProcessMode,
		EvidencePath: evidence.StderrPath,
	}

	recovered, otherCrash, crashErr := InspectCrashDir(evidence.CrashDir)
	if crashErr != nil {
		verdict.Class = FailureCrashRecord
		verdict.Detail = "cannot inspect ze.crash.dir: " + crashErr.Error()
		verdict.EvidencePath = evidence.CrashDir
		return verdict
	}

	if recovered != nil {
		verdict.Class = FailureCrashRecord
		verdict.Match = recovered.PanicValue
		verdict.Detail = "recovered panic crash record in ze.crash.dir: " + recovered.PanicValue
		verdict.EvidencePath = recovered.Path
		return verdict
	}

	if sig, line, matched := crashsig.MatchLine(evidence.Stderr); matched {
		trimmed := strings.TrimSpace(line)
		verdict.Class = FailureCrashSignature
		verdict.Match = trimmed
		verdict.Detail = "runtime crash signature (" + sig + "): " + trimmed
		return verdict
	}

	if otherCrash != nil {
		verdict.Class = FailureCrashRecord
		verdict.Match = otherCrash.PanicValue
		verdict.Detail = "crash record in ze.crash.dir: " + otherCrash.PanicValue
		verdict.EvidencePath = otherCrash.Path
		return verdict
	}

	if evidence.DaemonExitedBeforeReady {
		if refusalLine, ok := matchLineContaining(evidence.Stderr, startupRefusalMarkers); ok {
			verdict.Class = FailureStartupRefusal
			verdict.Match = refusalLine
			verdict.Detail = "plugin startup refused: " + refusalLine
			return verdict
		}
		if evidence.StartupCheckClass != FailureNone {
			verdict.Class = evidence.StartupCheckClass
			verdict.Detail = evidence.StartupCheckDetail
			return verdict
		}
		verdict.Class = FailureAbsentPlugin
		verdict.Detail = "daemon exited before plugin " + evidence.PluginName + " reached Running"
		if last := lastNonEmptyLine(evidence.Stderr); last != "" {
			verdict.Match = last
			verdict.Detail += ": " + last
		}
		return verdict
	}

	if !evidence.StartedVerified {
		if evidence.StartupCheckClass != FailureNone {
			verdict.Class = evidence.StartupCheckClass
			verdict.Detail = evidence.StartupCheckDetail
			return verdict
		}
		if refusalLine, ok := matchLineContaining(evidence.Stderr, startupRefusalMarkers); ok {
			verdict.Class = FailureStartupRefusal
			verdict.Match = refusalLine
			verdict.Detail = "plugin startup refused: " + refusalLine
			return verdict
		}
		verdict.Class = FailureAbsentPlugin
		verdict.Detail = pluginPrefix + evidence.PluginName + " did not reach Running in show system subsystem list"
		return verdict
	}

	if evidence.PostHoldCheckClass != FailureNone {
		verdict.Class = FailureMidHoldExit
		if evidence.PostHoldCheckDetail == "" {
			verdict.Detail = pluginPrefix + evidence.PluginName + " exited during hold window"
		} else {
			verdict.Detail = evidence.PostHoldCheckDetail
		}
		return verdict
	}

	if evidence.StopTimedOut {
		verdict.Class = FailureStopTimeout
		verdict.Detail = "daemon did not exit within stop deadline after SIGTERM"
		return verdict
	}

	if evidence.DaemonExitCode != 0 {
		verdict.Class = FailureUncleanStop
		verdict.Detail = "daemon exited with non-zero code " + strconv.Itoa(evidence.DaemonExitCode) + " after SIGTERM"
		return verdict
	}

	if uncleanLine, ok := matchLineContaining(evidence.Stderr, uncleanStopMarkers); ok {
		verdict.Class = FailureUncleanStop
		verdict.Match = uncleanLine
		verdict.Detail = "plugin stopped uncleanly: " + uncleanLine
		return verdict
	}

	verdict.Passed = true
	verdict.Class = FailureNone
	return verdict
}

func matchLineContaining(text string, markers []string) (string, bool) {
	for rawLine := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}
		for _, marker := range markers {
			if strings.Contains(trimmed, marker) {
				return trimmed, true
			}
		}
	}
	return "", false
}

func lastNonEmptyLine(text string) string {
	last := ""
	for rawLine := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed != "" {
			last = trimmed
		}
	}
	return last
}
