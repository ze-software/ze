// Design: docs/guide/ddos-mitigation.md -- doctor reports a recorded rule after the responder disconnects
// Related: ../../fixture/ddos_flowspec_stopped.go -- the operator checks the live responder before releasing the fault

// Package flowspecdisconnect is an explicitly configured, in-daemon fixture
// in the zetest catalog. Only the captured responder transport can be closed.
package flowspecdisconnect

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const name = "test-flowspec-disconnect"

func init() {
	reg := registry.Registration{
		Name:              name,
		Description:       "Functional test of a stopped FlowSpec responder with a stored announcement",
		RunsInProcessOnly: true,
		RunEngine:         run,
	}
	if err := registry.Register(reg); err != nil {
		panic(err)
	}
}

func run(conn net.Conn) int {
	p := sdk.NewWithConn(name, conn)
	defer p.Close() //nolint:errcheck // SDK teardown
	ctx, cancel := context.WithCancel(context.Background())
	var workers sync.WaitGroup
	p.OnAllPluginsReady(func() error {
		server, ok := registry.GetPluginServer().(interface {
			ProcessManager() *process.ProcessManager
		})
		if !ok {
			return errors.New("FlowSpec disconnect fixture needs the running daemon's process manager")
		}
		pm := server.ProcessManager()
		if pm == nil {
			return errors.New("FlowSpec disconnect fixture found no process manager")
		}
		// The fixture runs its plugin in the default instance only.
		proc := pm.Get(plugin.DefaultKey("ddos-flowspec"))
		target, err := originalTransport(proc)
		if err != nil {
			return err
		}
		// One arming per test directory, including if this fixture restarts.
		if err := os.Mkdir("flowspec-disconnect.armed", 0o700); err != nil {
			return fmt.Errorf("arm the first FlowSpec responder generation: %w", err)
		}
		workers.Go(func() {
			if err := disconnectWhenRequested(ctx, target); err != nil {
				if ctx.Err() == nil {
					fmt.Fprintln(os.Stderr, "ZE-OBSERVER-FAIL: FlowSpec transport:", err)
				}
				return
			}
			if err := confirmOriginalExit(ctx, proc); err != nil {
				fmt.Fprintln(os.Stderr, "ZE-OBSERVER-FAIL: FlowSpec exit:", err)
			}
		})
		fmt.Fprintln(os.Stderr, "FlowSpec fixture captured the configured responder transport")
		return nil
	})
	err := p.Run(ctx, &sdk.Registration{})
	cancel()
	workers.Wait()
	if err != nil {
		return 1
	}
	return 0
}

// Wait on the captured generation's native monitor. Its Wait includes the
// worker which reaps the fork and publishes its ProcessState.
func confirmOriginalExit(ctx context.Context, proc *process.Process) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-proc.Done():
	}
	if err := proc.Wait(ctx); err != nil {
		return err
	}
	cmd := proc.Cmd()
	if cmd == nil {
		return errors.New("captured responder has no forked command")
	}
	if cmd.ProcessState == nil {
		return errors.New("captured responder has no reaped process state")
	}
	return os.WriteFile("flowspec-disconnect.reaped", []byte(cmd.ProcessState.String()+"\n"), 0o600)
}

func originalTransport(proc *process.Process) (*ipc.PluginConn, error) {
	const responder = "ddos-flowspec"
	if proc == nil {
		return nil, errors.New("configured FlowSpec responder is absent")
	}
	if proc.Name() != responder {
		return nil, fmt.Errorf("unexpected FlowSpec endpoint %q", proc.Name())
	}
	if proc.RegistrationName() != responder {
		return nil, fmt.Errorf("unexpected compiled registration %q", proc.RegistrationName())
	}
	if !proc.Config().RunsSeparateProcess() {
		return nil, errors.New("FlowSpec responder must be a separately forked compiled plugin")
	}
	if !proc.Running() {
		return nil, errors.New("FlowSpec responder is not running")
	}
	if proc.Stage() != plugin.StageRunning {
		return nil, fmt.Errorf("FlowSpec responder has startup stage %s", proc.Stage())
	}
	conn := proc.Conn()
	if conn == nil {
		return nil, errors.New("running FlowSpec responder has no authenticated transport")
	}
	return conn, nil
}

// The operator releases the fault in this test's own working directory after
// checking the running responder. The handle is never looked up by name again.
func disconnectWhenRequested(ctx context.Context, captured *ipc.PluginConn) error {
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			info, err := os.Lstat("flowspec-disconnect.request")
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return errors.New("unexpected FlowSpec disconnect request")
			}
			if err := captured.Err(); err != nil {
				return fmt.Errorf("captured responder transport already ended: %w", err)
			}
			if err := captured.Close(); err != nil {
				return err
			}
			fmt.Fprintln(os.Stderr, "FlowSpec fixture closed the captured responder transport")
			return nil
		}
	}
}
