// Design: docs/architecture/api/process-protocol.md -- "A restart is bounded"
// Overview: register_crash_loop.go -- the fixture name this file serves
// Related: plugin_fixture_failure_policy.go -- the plugin that dies once, and the grace it leaves
// Related: plugin_fixture_restart_generation.go -- countGeneration

package fixture

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	crashLoopUsage   = "usage: plugin/crash-loop <deaths>, 1 to 100"
	crashLoopCommand = "show crash-loop status"
	crashLoopAlive   = "crash-loop-alive"
	// crashLoopMarker counts the generations that reached post-startup.
	crashLoopMarker    = "crash-loop.generations"
	crashLoopDeathsMax = 100
)

// parseCrashLoop answers how many generations die before one stays.
func parseCrashLoop(args []string) (int, error) {
	if len(args) != 1 {
		return 0, errors.New(crashLoopUsage)
	}
	deaths, err := strconv.Atoi(args[0])
	if err != nil {
		return 0, fmt.Errorf("deaths: %w; %s", err, crashLoopUsage)
	}
	if deaths < 1 {
		return 0, fmt.Errorf("deaths %d; %s", deaths, crashLoopUsage)
	}
	if deaths > crashLoopDeathsMax {
		return 0, fmt.Errorf("deaths %d; %s", deaths, crashLoopUsage)
	}
	return deaths, nil
}

// crashLoopServe runs the plugin transport and reports why it ended. One
// goroutine for one plugin lifecycle, ended by the send; the channel is
// buffered, so it never blocks.
func crashLoopServe(ctx context.Context, plugin *sdk.Plugin, registration *sdk.Registration, ended chan<- error) {
	ended <- plugin.Run(ctx, registration)
}

// crashLoopDriver implements `le test fixture plugin/crash-loop <deaths>`, an
// external plugin that declares the restart failure policy. Each of its first
// <deaths> generations completes the startup, answers post-startup, and exits
// with status 0. Later generations stay and serve crashLoopCommand.
func crashLoopDriver(ctx context.Context, args []string) error {
	deaths, err := parseCrashLoop(args)
	if err != nil {
		return err
	}
	registration := &sdk.Registration{
		FailurePolicy: sdk.FailureRestart,
		Commands:      []sdk.CommandDecl{{Name: crashLoopCommand}},
	}
	registration.Schemas = fixtureCommandSchemas("crash-loop", registration.Commands)
	if declared, err := answerQuery(registration); declared {
		return err
	}
	plugin, err := newObserver("crash-loop")
	if err != nil {
		return fmt.Errorf("connect crash-loop: %w", err)
	}
	defer plugin.Close() //nolint:errcheck // the run result carries the useful transport error

	var generation atomic.Int64
	dying := make(chan struct{})
	// One process is one generation, however often post-startup reaches it.
	arrive := sync.OnceValue(func() error {
		count, countErr := countGeneration(crashLoopMarker)
		if countErr != nil {
			return countErr
		}
		generation.Store(int64(count))
		if count <= deaths {
			close(dying)
		}
		return nil
	})
	plugin.OnAllPluginsReady(arrive)
	plugin.OnExecuteCommand(func(_ string, command string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
		if command != crashLoopCommand {
			return statusError, nil, fmt.Errorf("crash-loop serves %q, not %q", crashLoopCommand, command)
		}
		return statusDone, map[string]any{
			fieldStatus:          crashLoopAlive,
			restartGenerationKey: generation.Load(),
		}, nil
	})

	ended := make(chan error, 1)
	go crashLoopServe(ctx, plugin, registration, ended)
	select {
	case <-dying:
		// The SDK answers post-startup once the callback has returned. The
		// grace lets that answer leave before the process does.
		time.Sleep(failurePolicyStopGrace)
		return nil
	case runErr := <-ended:
		return runErr
	}
}
