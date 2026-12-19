// Design: docs/guide/command-reference.md -- show system
// Overview: register_subsystem_list_check.go -- the fixture name this file serves
// Related: live_answer_fixture.go -- askLiveJSON and the claims
// Related: signal_plugin_fixture.go -- the other reader of this answer

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"syscall"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	subsystemListCommand  = "show system subsystem list"
	subsystemStageRunning = "Running"
	// The endpoints of the .ci files that run this step and
	// plugin/runtime-inspect-check.
	endpointInDaemon = "in-hostname"
	endpointSeparate = "my-ddos"
)

// subsystemListRow is one row of the answer. PID keeps the raw value, because a
// row that omits the key differs from one that holds a zero or a null.
type subsystemListRow struct {
	Name         string          `json:"name"`
	Stage        string          `json:"stage"`
	Running      bool            `json:"running"`
	CommandCount *int            `json:"command-count"`
	ProcessMode  string          `json:"process-mode"`
	PID          json.RawMessage `json:"pid"`
}

type subsystemListRows struct {
	Subsystems []subsystemListRow `json:"subsystems"`
	Count      *int               `json:"count"`
}

// row answers the row of one endpoint.
func (l *subsystemListRows) row(name string) (subsystemListRow, bool) {
	for index := range l.Subsystems {
		if l.Subsystems[index].Name == name {
			return l.Subsystems[index], true
		}
	}
	return subsystemListRow{}, false
}

// askSubsystemList reads the list and checks that its count is its length.
func askSubsystemList(ctx context.Context) (*liveAnswer, *subsystemListRows, error) {
	var list subsystemListRows
	answer, err := askLiveJSON(ctx, subsystemListCommand, &list)
	if err != nil {
		return nil, nil, err
	}
	if err := answer.require(
		liveClaim{"subsystems is a list", list.Subsystems != nil},
		liveClaim{"count is the number of rows", isValue(list.Count, len(list.Subsystems))},
	); err != nil {
		return nil, nil, err
	}
	return answer, &list, nil
}

// judgeSubsystemRows checks both rows and answers the pid of the plugin that
// runs as its own process.
func judgeSubsystemRows(answer *liveAnswer, list *subsystemListRows) (int, error) {
	inside, insideListed := list.row(endpointInDaemon)
	separate, separateListed := list.row(endpointSeparate)
	if err := answer.require(
		liveClaim{"in-hostname is listed", insideListed},
		liveClaim{"in-hostname is at stage Running", inside.Stage == subsystemStageRunning},
		liveClaim{"in-hostname is running", inside.Running},
		liveClaim{"in-hostname has a command-count", inside.CommandCount != nil},
		liveClaim{"in-hostname has process-mode internal", inside.ProcessMode == pluginModeInternal},
		liveClaim{"in-hostname has no pid key", inside.PID == nil},
		liveClaim{"my-ddos is listed", separateListed},
		liveClaim{"my-ddos is at stage Running", separate.Stage == subsystemStageRunning},
		liveClaim{"my-ddos is running", separate.Running},
		liveClaim{"my-ddos has a command-count", separate.CommandCount != nil},
		liveClaim{"my-ddos has process-mode external", separate.ProcessMode == pluginModeExternal},
	); err != nil {
		return 0, err
	}
	pid, err := strconv.Atoi(string(separate.PID))
	if err != nil {
		return 0, fmt.Errorf("my-ddos has no whole-number pid: %w", err)
	}
	if err := answer.require(liveClaim{"my-ddos has a pid above 0", pid > 0}); err != nil {
		return 0, err
	}
	return pid, nil
}

// requireLiveProcess requires pid to name a process that exists now.
func requireLiveProcess(pid int) error {
	if err := syscall.Kill(pid, 0); err != nil {
		return fmt.Errorf("pid %d names no live process: %w", pid, err)
	}
	if _, err := os.Stat("/proc"); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil // a host with no procfs: the signal above decided
		}
		return fmt.Errorf("look at /proc: %w", err)
	}
	var path textbuf.Buffer
	if _, err := os.Stat(path.Str("/proc/").Int(int64(pid)).String()); err != nil {
		return fmt.Errorf("pid %d has no /proc entry: %w", pid, err)
	}
	return nil
}

// subsystemListCheck implements `le test fixture plugin/subsystem-list-check`.
// It reads a daemon that runs in-hostname inside itself and my-ddos as a
// process of its own.
func subsystemListCheck(ctx context.Context, args []string) error {
	if err := refuseArguments("plugin/subsystem-list-check", args); err != nil {
		return err
	}
	answer, list, err := askSubsystemList(ctx)
	if err != nil {
		return err
	}

	// The retired noun-first spelling is refused and answers no payload.
	retired, err := askLive(ctx, "system subsystem list | json")
	if err != nil {
		return err
	}
	if err := retired.require(
		liveClaim{"the retired spelling is refused", retired.code > 0},
		liveClaim{"the retired spelling answers no payload", !strings.Contains(retired.stdout, `"subsystems"`)},
	); err != nil {
		return err
	}

	pid, err := judgeSubsystemRows(answer, list)
	if err != nil {
		return err
	}
	if err := requireLiveProcess(pid); err != nil {
		return fmt.Errorf("my-ddos: %w", err)
	}

	table, err := askLiveText(ctx, subsystemListCommand+" | table")
	if err != nil {
		return err
	}
	for _, want := range []string{endpointInDaemon, pluginModeInternal, endpointSeparate, pluginModeExternal, strconv.Itoa(pid)} {
		if err := table.require(liveClaim{"the table shows " + want, strings.Contains(table.stdout, want)}); err != nil {
			return err
		}
	}
	var tb textbuf.Buffer
	return tb.Str("OK: verified subsystem list mode in-hostname=internal my-ddos=external pid=").Int(int64(pid)).Byte('\n').StdOut()
}
