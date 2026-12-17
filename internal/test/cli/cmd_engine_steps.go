// Design: docs/architecture/testing/ci-format.md -- engine-step executor plugin

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/cliio"
	"github.com/ze-software/ze/internal/test/runner"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// engineStepsPluginName is the plugin name .ci files must declare:
//
//	bus { endpoint engine-steps { external { run "le mock engine-steps ./engine-steps.json" } } }
//
// The spawn env binds the connect-back token to this exact name.
const engineStepsPluginName = "engine-steps"

var engineStepsDefaultSends = []sdk.MessageSendDecl{
	{Message: "cli:show"},
	{Message: "cli:request"},
	{Message: "cli:send"},
	{Message: "cli:update"},
	{Message: "cli:clear"},
	{Message: "cli:create"},
	{Message: "cli:delete"},
	{Message: "cli:set"},
	{Message: "cli:config"},
	{Message: "cli:system"},
	{Message: "cli:ping"},
	{Message: "cli:traceroute"},
	{Message: "cli:help"},
	{Message: "cli:debug"},
	{Message: "cli:monitor"},
	{Message: "cli:resolve"},
	{Message: "cli:batch-validate"},
	{Message: "bgp:update"},
	{Message: "bgp:refresh"},
	{Message: "bgp:raw"},
	{Message: "bgp:enhanced-refresh"},
	{Message: "system-rib:route-install"},
	{Message: "system-rib:route-metrics"},
}

// CmdEngineSteps is the harness command `le mock engine-steps`, registered by
// internal/le/test/enginesteps. It answers the process exit code.
//
// CmdEngineSteps is the spawned executor for .ci engine-step directives
// (command=/stream=/expect=output|event|stream, see
// internal/test/runner/engine_steps.go). It connects back to the daemon as a
// regular external plugin, declares the one event subscription its expect=event
// steps imply, waits for OnAllPluginsReady -- the engine's
// sanctioned point for cross-plugin dispatch -- runs the steps from the JSON
// file the runner materialized into the tmpfs dir, and reports failures via
// the ZE-OBSERVER-FAIL sentinel the runner already gates on
// (internal/test/runner/runner_validate.go). On completion (pass or fail) it
// asks the daemon to shut down so the test finishes.
func CmdEngineSteps(args []string) int {
	if len(args) != 1 {
		slog.Error("engine-steps: usage: le mock engine-steps <steps.json>")
		return 1
	}
	data, err := cliio.ReadFile(args[0]) // "-" reads stdin
	if err != nil {
		slog.Error("ZE-OBSERVER-FAIL: engine-steps: read steps file", "path", args[0], "error", err)
		return 1
	}
	steps, err := runner.UnmarshalEngineSteps(data)
	if err != nil {
		slog.Error("ZE-OBSERVER-FAIL: engine-steps: parse steps file", "path", args[0], "error", err)
		return 1
	}

	// The steps themselves say which events this run must observe, so nothing
	// else declares it. Derived before the dial so a .ci that names two
	// namespaces is refused whether or not the daemon comes up.
	sub, err := runner.EngineStepSubscriptionFor(steps)
	if err != nil {
		slog.Error("ZE-OBSERVER-FAIL: engine-steps: startup event subscription", "path", args[0], "error", err)
		return 1
	}

	conn, err := sdk.DialTLSEnvRaw(engineStepsPluginName)
	if err != nil {
		slog.Error("ZE-OBSERVER-FAIL: engine-steps: TLS connect-back failed", "error", err)
		return 1
	}

	p := sdk.NewWithConn(engineStepsPluginName, conn)
	buf := runner.NewEngineEventBuffer()
	p.OnEvent(buf.OnEvent)

	// Stage 1 Receives declarations are activated during the "ready" RPC,
	// before any plugin's OnAllPluginsReady runs. That is what lets an
	// expect=event step observe the FIRST delivery of an event the daemon
	// emits while it starts, which a late subscribe can never see.
	//
	// Envelope delivery tags each event with its (namespace, event) identity,
	// which is what tells one subscribed event from another once several share
	// this process (rpc.EventEnvelope). Format is deliberately empty:
	// it is the BGP wire format (hex, base64, parsed, full), not an encoding,
	// and these steps subscribe to whichever namespace they named.
	var receives []sdk.MessageReceiveDecl
	if len(sub.Events) > 0 {
		receives = make([]sdk.MessageReceiveDecl, 0, len(sub.Events))
		for _, event := range sub.Events {
			receives = append(receives, sdk.MessageReceiveDecl{
				Message: sub.Namespace + ":" + event,
			})
		}
		p.SetEncoding("json")
		p.SetEnvelope(true)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	stepResult := make(chan error, 1)
	p.OnAllPluginsReady(func() error {
		// The handler must return promptly (it answers an engine RPC); the
		// steps dispatch further RPCs, so they run in their own goroutine.
		go func() {
			dispatch := pipedEngineDispatch(func(dctx context.Context, line string) (string, []byte, error) {
				callCtx, callCancel := context.WithTimeout(dctx, 30*time.Second)
				defer callCancel()
				return p.DispatchCommand(callCtx, line)
			})
			err := runner.RunEngineSteps(ctx, dispatch, buf, steps)
			if err != nil {
				slog.Error("ZE-OBSERVER-FAIL: engine-steps", "error", err)
			} else {
				slog.Info("engine-steps: all steps passed", "steps", len(steps))
			}
			// Pass or fail, end the test: ask the daemon to shut down.
			shutCtx, shutCancel := context.WithTimeout(ctx, 10*time.Second)
			if _, _, shutErr := p.DispatchCommand(shutCtx, "request shutdown"); shutErr != nil {
				slog.Warn("engine-steps: shutdown dispatch failed", "error", shutErr)
			}
			shutCancel()
			stepResult <- err
		}()
		return nil
	})

	runErr := p.Run(ctx, &sdk.Registration{
		Receives: receives,
		Sends:    engineStepsDefaultSends,
	})

	select {
	case err := <-stepResult:
		if err != nil {
			return 1
		}
	default:
		// Run ended before the steps ran (daemon died early); the runner's
		// own expectations report the daemon-side failure.
		if runErr != nil {
			slog.Error("ZE-OBSERVER-FAIL: engine-steps: plugin loop ended before steps ran", "error", runErr)
			return 1
		}
	}
	return 0
}

// pipedEngineDispatch is the executor's dispatch: it sends a step's command
// line to the daemon with its pipe chain, and reads the answer the daemon
// gives every caller that does not render the chain itself. A chain naming no
// format gets the default format stage the one-shot surfaces append
// (command.DefaultFormatStage), so the daemon renders the text `ze cli -c`
// prints; every other line is sent as typed.
//
// Only the daemon can read the chain. Its dispatcher partitions it against the
// operations each command declares, runs the declared ones in the handler and
// applies the residual chain over the answer (Dispatcher.Dispatch). A plugin
// declares its pipe operations, its pipe aliases and its answer shapes to the
// daemon alone, at Stage 1, so this process's registries hold only what its own
// init() declared: a chain read here refuses a view the daemon runs, such as
// `show rib | best`, which the system RIB plugin declares.
//
// A chain holding a format that prints text (`| text`, `| table`, `| yaml`,
// `| ndjson`) answers that text, which the daemon carries as one JSON string:
// the step reads the text, what `ze cli -c` prints for the line. A chain
// naming `| json` or `| raw` answers the JSON document, which json= predicates
// walk (runner.RunEngineSteps), and a line with no pipe keeps the daemon's
// answer byte for byte. A chain the
// daemon refuses, or one the answer cannot satisfy, is the dispatch's error,
// as `ze cli -c` exits 1 for it, so an expect=command-error step can read it.
//
// send MUST return the daemon's status and its raw answer data.
func pipedEngineDispatch(send func(ctx context.Context, line string) (string, []byte, error)) runner.EngineDispatch {
	return func(ctx context.Context, line string) (string, string, error) {
		sent := line
		if format, appended := command.DefaultFormatStage(line); appended {
			// A chain naming no format renders in the default `ze cli -c`
			// renders it in, so a predicate reads the same text: JSON keys
			// such as peers-established would satisfy matches=established
			// before the session is up.
			sent = line + " | " + format
		}
		status, data, err := send(ctx, sent)
		if err != nil {
			return status, string(data), err
		}
		// A quoted pipe is part of a value, never a chain (command.ReadCommandPart).
		// refuse-by-default: guards RunEngineSteps -- a line with no chain has no format to print text, so its answer is the daemon's bytes, which json= predicates walk.
		if _, piped := command.ReadCommandPart(line); !piped {
			return status, string(data), nil
		}
		text, err := chainAnswerText(data)
		if err != nil {
			return status, string(data), err
		}
		return status, text, nil
	}
}

// chainAnswerText answers what a step reads from data, the daemon's answer to
// a piped line: the text a JSON string carries (the answer of a chain holding
// a format that prints text), or data unchanged when it is any other JSON
// value. A JSON string that does not decode is refused: the step cannot tell
// which text the daemon printed.
func chainAnswerText(data []byte) (string, error) {
	answer := bytes.TrimSpace(data)
	// refuse-by-default: guards pipedEngineDispatch -- an empty answer holds no JSON string, so the step reads it as the daemon sent it.
	if len(answer) == 0 {
		return string(data), nil
	}
	// refuse-by-default: guards pipedEngineDispatch -- an answer that is no JSON string is the document json= predicates walk, kept as the daemon sent it.
	if answer[0] != '"' {
		return string(data), nil
	}
	var text string
	if err := json.Unmarshal(answer, &text); err != nil {
		return "", fmt.Errorf("the daemon answered a JSON string that does not decode: %w", err)
	}
	return text, nil
}
