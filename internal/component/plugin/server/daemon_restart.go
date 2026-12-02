// Design: docs/architecture/api/commands.md -- shared daemon lifecycle commands.
// Related: system.go -- shutdown and reboot response completion contract.
package server

import (
	"context"
	"errors"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

// CaptureRestartCompletion prepares an ordinary restart. Only the transport
// completing the accepted reply releases the captured daemon action.
func (s *Server) CaptureRestartCompletion(ctx context.Context) (func(), error) {
	return s.acceptStop(ctx, stopRestart, "")
}

type stopKind uint8

const (
	stopShutdown stopKind = iota + 1
	stopRestart
	stopReboot
	stopRestore
)

type terminalStop struct {
	kind     stopKind
	complete func()
}

// CaptureRestoreRestart checks that this daemon has an installed restart action
// before reading the backup. The recovery owner calls prepare with the verified
// stage identity immediately before accepting it; prepare reads the current
// restart action alongside restartPreparation under lifecycleMu so a post-start
// upgrade cannot pair GR preparation with a stale pre-staging action. Only an
// accepted restore may invoke complete, after its response has been written.
func (s *Server) CaptureRestoreRestart(ctx context.Context) (prepare func(string) error, complete func(), err error) {
	if err := s.checkRestartAvailable(ctx); err != nil {
		return nil, nil, err
	}
	var accepted func()
	return func(recoveryID string) error {
			if recoveryID == "" {
				return errors.New("the verified recovery identity is missing")
			}
			var prepareErr error
			accepted, prepareErr = s.acceptStop(ctx, stopRestore, recoveryID)
			return prepareErr
		}, func() {
			if accepted != nil {
				accepted()
			}
		}, nil
}

func (s *Server) checkRestartAvailable(ctx context.Context) error {
	if s == nil {
		return daemonRestartUnavailableError()
	}
	if ctx == nil {
		return daemonRestartUnavailableError()
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if err := ctx.Err(); err != nil {
		return opererr.Wrap(err, "daemon restart canceled",
			"the caller's request ended before restart was accepted", "ze request restart")
	}
	if err := s.CheckAdmission(); err != nil {
		return opererr.Wrap(err, "daemon restart not accepted",
			"the daemon already entered its terminal shutdown", "ze status")
	}
	if s.daemonRestart.Load() == nil {
		return daemonRestartUnavailableError()
	}
	return nil
}

func (s *Server) currentStopActionLocked(kind stopKind) (func(), error) {
	switch kind {
	case stopShutdown:
		if s.shutdownFunc == nil {
			return nil, errShutdownNotConfigured
		}
		return s.shutdownFunc, nil
	case stopReboot:
		if s.rebootFunc == nil {
			return nil, errRebootFunctionNotConfigured
		}
		return s.rebootFunc, nil
	case stopRestart, stopRestore:
		action := s.daemonRestart.Load()
		if action == nil {
			return nil, daemonRestartUnavailableError()
		}
		return *action, nil
	default:
		return nil, daemonRestartUnavailableError()
	}
}

// acceptStop serializes the last fallible preparation with terminal admission
// and captures the currently installed stop action under the same lifecycleMu
// hold as restartPreparation. A second ordinary restart can share the accepted
// receipt. A different kind of stop cannot replace it while the first
// transport still owes its reply.
func (s *Server) acceptStop(ctx context.Context, kind stopKind, recoveryID string) (func(), error) {
	if s == nil {
		return nil, daemonRestartUnavailableError()
	}
	if ctx == nil {
		return nil, daemonRestartUnavailableError()
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if err := ctx.Err(); err != nil {
		if kind == stopRestart {
			return nil, opererr.Wrap(err, "daemon restart canceled",
				"the caller's request ended before restart was accepted", "ze request restart")
		}
		return nil, err
	}
	if err := s.CheckAdmission(); err != nil {
		if kind == stopRestart {
			return nil, opererr.Wrap(err, "daemon restart not accepted",
				"the daemon already entered its terminal shutdown", "ze status")
		}
		return nil, err
	}
	if s.stopUnderWay() {
		return nil, errServerStopped
	}
	if s.acceptedStop.complete != nil {
		if kind == s.acceptedStop.kind && kind != stopRestore {
			return s.acceptedStop.complete, nil
		}
		return nil, opererr.New("another daemon stop was already accepted",
			"the daemon is completing the earlier request", "ze status")
	}
	action, err := s.currentStopActionLocked(kind)
	if err != nil {
		return nil, err
	}
	if kind != stopShutdown && s.restartPreparation != nil {
		if err := s.restartPreparation(ctx, recoveryID); err != nil {
			return nil, opererr.Wrap(err, "graceful restart preparation failed",
				"the current daemon and peers are still running", "ze doctor")
		}
	}
	complete := sync.OnceFunc(func() {
		action()
		s.SignalShutdownRequested()
	})
	s.acceptedStop = terminalStop{kind: kind, complete: complete}
	return complete, nil
}

// SetRestartPreparation installs the durable precondition used for restart,
// reboot and recovery. recoveryID is empty for a plain restart or reboot.
func (s *Server) SetRestartPreparation(prepare func(context.Context, string) error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.restartPreparation = prepare
}

// SetLifecycleHandlers atomically installs restart preparation, restart, and
// reboot handlers under lifecycleMu so a concurrent request never observes a
// mixed generation.
func (s *Server) SetLifecycleHandlers(prepare func(context.Context, string) error, restart, reboot func()) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.restartPreparation = prepare
	s.setRestartFuncLocked(restart)
	s.rebootFunc = reboot
}

func (s *Server) setRestartFuncLocked(action func()) {
	if action == nil {
		s.daemonRestart.Store(nil)
		return
	}
	once := sync.OnceFunc(action)
	s.daemonRestart.Store(&once)
}

// SetRestartFunc installs the daemon's in-place restart action. It MUST record
// the restart cause and prepare the graceful stop; it MUST NOT reboot the host.
// Command transports MUST complete the accepted response before this action
// runs. The daemon wires it before serving restart commands. Safe for concurrent
// use; each installed action runs at most once across accepted requests.
// A nil function withdraws restart admission without revoking accepted actions.
func (s *Server) SetRestartFunc(action func()) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.setRestartFuncLocked(action)
}

// handleDaemonRestart captures the installed action at acceptance. A caller
// canceled before acceptance cannot request teardown; cancellation after the
// success answer cannot retract an action whose receipt can already be lost.
// The transport MUST call TransportComplete after its response write attempt.
func handleDaemonRestart(ctx *CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if len(validated.Tokens()) > 0 {
		refusal := opererr.New("request restart does not take arguments",
			"no daemon restart was accepted", "ze request restart")
		return plugin.OperatorErrorResponse(refusal), refusal
	}
	if ctx == nil {
		return daemonRestartUnavailable()
	}
	complete, err := ctx.Server.CaptureRestartCompletion(ctx.Context())
	if err != nil {
		refusal, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			refusal = opererr.Wrap(err, "daemon restart was not accepted",
				"the restart action did not run", "ze request restart")
		}
		return plugin.OperatorErrorResponse(refusal), err
	}
	resp := &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldMessage: "restart initiated"},
	}
	resp.OnTransportComplete(complete)
	return resp, nil
}

func daemonRestartUnavailable() (*plugin.Response, error) {
	refusal := daemonRestartUnavailableError()
	return plugin.OperatorErrorResponse(refusal), refusal
}

func lifecycleRefusal(err error) (*plugin.Response, error) {
	refusal, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		refusal = opererr.Wrap(err, "daemon stop was not accepted",
			"the requested action did not run", "ze status")
	}
	return plugin.OperatorErrorResponse(refusal), err
}

func daemonRestartUnavailableError() *opererr.Error {
	return opererr.New("daemon restart not available",
		"daemon startup has not installed a restart action; wait for startup to finish",
		"ze request restart")
}
