// Design: docs/architecture/api/process-protocol.md -- "Runtime inspection"
// Overview: register_runtime_inspect_check.go -- the fixture name this file serves
// Related: raw_no_inspect_fixture.go -- the plugin whose answers are the host fallback
// Related: live_answer_fixture.go -- askLiveJSON and the claims

package fixture

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	endpointNoInspect = "ext-norpc"
	// inspectMutexRate is the mutex sampling rate a plugin process starts with.
	inspectMutexRate = 10
	// inspectSameProcess is the claim that an answer comes from the external
	// process the first answer named.
	inspectSameProcess = "the answer is that of the same external process"
	// inspectPIDAboveZero is the claim that an answer names a real process id.
	inspectPIDAboveZero = "pid is above 0"
)

// inspectIdentity is what every `| limit plugin` answer says about the process
// it read.
type inspectIdentity struct {
	Plugin      string `json:"plugin"`
	ProcessMode string `json:"process-mode"`
	PID         int    `json:"pid"`
}

// runsAs answers whether the answer names this mode and this process.
func (i *inspectIdentity) runsAs(mode string, pid int) bool {
	return i.ProcessMode == mode && i.PID == pid
}

type inspectRuntimeMemory struct {
	inspectIdentity
	Alloc         uint64 `json:"alloc"`
	NumGoroutines int    `json:"num-goroutines"`
	GoVersion     string `json:"go-version"`
}

type inspectSystemMemory struct {
	inspectIdentity
	Shared  bool   `json:"shared-daemon-process"`
	RSSKB   uint64 `json:"vm-rss-kb"`
	Threads int    `json:"threads"`
}

type inspectGoroutines struct {
	inspectIdentity
	Mode    string                     `json:"mode"`
	Total   int                        `json:"total"`
	ByState map[string]json.RawMessage `json:"by-state"`
}

type inspectProfile struct {
	inspectIdentity
	Format       string `json:"format"`
	Type         string `json:"type"`
	SamplingRate int    `json:"sampling-rate"`
}

type inspectLog struct {
	inspectIdentity
	Entries []json.RawMessage `json:"entries"`
}

// inspectFallback is the answer for a plugin that refused the callback: what
// the daemon read about its process from outside.
type inspectFallback struct {
	inspectIdentity
	Fallback bool   `json:"fallback"`
	Reason   string `json:"fallback-reason"`
	Running  bool   `json:"running"`
	Host     struct {
		Threads int    `json:"threads"`
		RSSKB   uint64 `json:"vm-rss-kb"`
		FDCount int    `json:"fd-count"`
	} `json:"host"`
	StderrTail []string `json:"stderr-tail"`
}

// tailHolds answers whether one line of the tail holds text.
func (f *inspectFallback) tailHolds(text string) bool {
	return slices.ContainsFunc(f.StderrTail, func(line string) bool { return strings.Contains(line, text) })
}

// inspectInDaemon reads the plugin inside the daemon, and answers the daemon's
// pid, which the other two plugins must not report.
func inspectInDaemon(ctx context.Context) (int, error) {
	var memory inspectRuntimeMemory
	answer, err := askLiveJSON(ctx, "show runtime memory | limit plugin in-hostname", &memory)
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"plugin is in-hostname", memory.Plugin == endpointInDaemon},
		liveClaim{"process-mode is internal", memory.ProcessMode == pluginModeInternal},
		liveClaim{inspectPIDAboveZero, memory.PID > 0},
		liveClaim{"alloc is above 0", memory.Alloc > 0},
		liveClaim{"num-goroutines is above 0", memory.NumGoroutines > 0},
	); err != nil {
		return 0, err
	}
	var system inspectSystemMemory
	answer, err = askLiveJSON(ctx, "show system memory | limit plugin in-hostname", &system)
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"the process is the daemon's own", system.runsAs(pluginModeInternal, memory.PID)},
		liveClaim{"shared-daemon-process is true", system.Shared},
		liveClaim{"vm-rss-kb is above 0", system.RSSKB > 0},
	); err != nil {
		return 0, err
	}
	return memory.PID, nil
}

// inspectSeparate reads the SDK plugin in its own process with each of the five
// commands, and answers its pid.
func inspectSeparate(ctx context.Context, daemonPID int) (int, error) {
	var summary inspectGoroutines
	answer, err := askLiveJSON(ctx, "show system goroutines | limit mode summary | limit plugin my-ddos", &summary)
	if err != nil {
		return 0, err
	}
	pid := summary.PID
	if err := answer.require(
		liveClaim{"plugin is my-ddos", summary.Plugin == endpointSeparate},
		liveClaim{"process-mode is external", summary.ProcessMode == pluginModeExternal},
		liveClaim{inspectPIDAboveZero, pid > 0},
		liveClaim{"pid is not the daemon's", pid != daemonPID},
		liveClaim{"total is above 0", summary.Total > 0},
		liveClaim{"by-state holds a state", len(summary.ByState) > 0},
	); err != nil {
		return 0, err
	}
	for _, read := range []func(context.Context, int) error{
		inspectSeparateBlocked, inspectSeparateProfiles, inspectSeparateMemory, inspectSeparateLog,
	} {
		if err := read(ctx, pid); err != nil {
			return 0, err
		}
	}
	return pid, nil
}

func inspectSeparateBlocked(ctx context.Context, pid int) error {
	var blocked inspectGoroutines
	answer, err := askLiveJSON(ctx, "show system goroutines | limit mode blocked | limit plugin my-ddos", &blocked)
	if err != nil {
		return err
	}
	return answer.require(
		liveClaim{"mode is blocked", blocked.Mode == goroutineModeBlocked},
		liveClaim{"pid is the same", blocked.PID == pid},
	)
}

func inspectSeparateProfiles(ctx context.Context, pid int) error {
	var heap inspectProfile
	answer, err := askLiveJSON(ctx, "show system profile type heap | limit plugin my-ddos | summary", &heap)
	if err != nil {
		return err
	}
	if err := answer.require(
		liveClaim{inspectSameProcess, heap.runsAs(pluginModeExternal, pid)},
		liveClaim{"format is summary", heap.Format == "summary"},
		liveClaim{"type is heap", heap.Type == profileHeap},
	); err != nil {
		return err
	}
	var mutex inspectProfile
	answer, err = askLiveJSON(ctx, "show system profile type mutex | limit plugin my-ddos | summary", &mutex)
	if err != nil {
		return err
	}
	return answer.require(
		liveClaim{inspectSameProcess, mutex.runsAs(pluginModeExternal, pid)},
		liveClaim{"sampling-rate is 10", mutex.SamplingRate == inspectMutexRate},
	)
}

func inspectSeparateMemory(ctx context.Context, pid int) error {
	var memory inspectRuntimeMemory
	answer, err := askLiveJSON(ctx, "show runtime memory | limit plugin my-ddos", &memory)
	if err != nil {
		return err
	}
	if err := answer.require(
		liveClaim{inspectSameProcess, memory.runsAs(pluginModeExternal, pid)},
		liveClaim{"alloc is above 0", memory.Alloc > 0},
		liveClaim{"num-goroutines is above 0", memory.NumGoroutines > 0},
		liveClaim{"go-version is set", memory.GoVersion != ""},
	); err != nil {
		return err
	}
	var system inspectSystemMemory
	answer, err = askLiveJSON(ctx, "show system memory | limit plugin my-ddos", &system)
	if err != nil {
		return err
	}
	return answer.require(
		liveClaim{inspectSameProcess, system.runsAs(pluginModeExternal, pid)},
		liveClaim{"vm-rss-kb is above 0", system.RSSKB > 0},
		liveClaim{"threads is above 0", system.Threads > 0},
	)
}

func inspectSeparateLog(ctx context.Context, pid int) error {
	var log inspectLog
	answer, err := askLiveJSON(ctx, "show log recent | limit plugin my-ddos", &log)
	if err != nil {
		return err
	}
	return answer.require(
		liveClaim{inspectSameProcess, log.runsAs(pluginModeExternal, pid)},
		liveClaim{"entries is a list", log.Entries != nil},
	)
}

// inspectNoInspect reads the plugin that refuses the callback: the daemon
// answers from outside the process, and the process is still running after it.
func inspectNoInspect(ctx context.Context, daemonPID, separatePID int) (int, error) {
	var goroutines inspectFallback
	answer, err := askLiveJSON(ctx, "show system goroutines | limit plugin ext-norpc", &goroutines)
	if err != nil {
		return 0, err
	}
	pid := goroutines.PID
	if err := answer.require(
		liveClaim{"fallback is true", goroutines.Fallback},
		liveClaim{"fallback-reason is unsupported", goroutines.Reason == "unsupported"},
		liveClaim{"process-mode is external", goroutines.ProcessMode == pluginModeExternal},
		liveClaim{inspectPIDAboveZero, pid > 0},
		liveClaim{"pid is not the daemon's", pid != daemonPID},
		liveClaim{"pid is not that of my-ddos", pid != separatePID},
		liveClaim{"running is true", goroutines.Running},
		liveClaim{"host threads is above 0", goroutines.Host.Threads > 0},
		liveClaim{"host vm-rss-kb is above 0", goroutines.Host.RSSKB > 0},
		liveClaim{"host fd-count is above 0", goroutines.Host.FDCount > 0},
		liveClaim{"stderr-tail holds the plugin's line", goroutines.tailHolds(rawNoInspectMarker)},
	); err != nil {
		return 0, err
	}

	var log inspectFallback
	answer, err = askLiveJSON(ctx, "show log recent | limit plugin ext-norpc", &log)
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"fallback is true", log.Fallback},
		liveClaim{"pid is the same", log.PID == pid},
		liveClaim{"stderr-tail holds the plugin's line", log.tailHolds(rawNoInspectMarker)},
	); err != nil {
		return 0, err
	}

	answer, list, err := askSubsystemList(ctx)
	if err != nil {
		return 0, err
	}
	row, listed := list.row(endpointNoInspect)
	if err := answer.require(
		liveClaim{"ext-norpc is listed after the inspections", listed},
		liveClaim{"ext-norpc is running after the inspections", row.Running},
	); err != nil {
		return 0, err
	}
	return pid, nil
}

// runtimeInspectCheck implements `le test fixture plugin/runtime-inspect-check`.
// It reads a daemon that runs in-hostname inside itself, my-ddos as a process
// of its own, and ext-norpc as plugin/raw-no-inspect.
func runtimeInspectCheck(ctx context.Context, args []string) error {
	if err := refuseArguments("plugin/runtime-inspect-check", args); err != nil {
		return err
	}
	daemonPID, err := inspectInDaemon(ctx)
	if err != nil {
		return err
	}
	separatePID, err := inspectSeparate(ctx, daemonPID)
	if err != nil {
		return err
	}
	fallbackPID, err := inspectNoInspect(ctx, daemonPID, separatePID)
	if err != nil {
		return err
	}
	if err := requireLiveRefusal(ctx, "show system goroutines | limit plugin does-not-exist",
		"does-not-exist", "ze show system subsystem list"); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: verified internal pid=").Int(int64(daemonPID)).Str(", separate pid=").Int(int64(separatePID)).
		Str(", fallback pid=").Int(int64(fallbackPID)).Byte('\n').StdOut()
}
