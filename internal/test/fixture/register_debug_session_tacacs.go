// Design: docs/architecture/aaa-tacacs.md -- the TACACS+ server judges the plugin debug session as its user
// Related: plugin_shell_extra_4.go -- the TACACS+ mock and the observer these fixtures start
// Related: plugin_shell_extra_3.go -- the debug session of an administrator

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/cli/sshclient"
	tacacsmock "github.com/ze-software/ze/internal/test/mock/tacacs"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	debugSessionUser    = "admin"
	debugSessionLine    = "plugin protocol"
	debugSessionCommand = "request shutdown"
	debugSessionRefusal = "command restricted by access control"
)

func init() {
	Register("plugin/debug-session-door-denied", debugSessionDoorDenied, StopsDaemon)
	Register("plugin/debug-session-command-denied", debugSessionCommandDenied, StopsDaemon)
}

// debugSessionResult is what one run of the session showed: whether it started,
// what the command it gave answered, and what the daemon wrote on stderr when it
// did not start.
type debugSessionResult struct {
	started    bool
	commandErr error
	refusal    string
}

// debugSessionDoorDenied opens the plugin debug session as a user the TACACS+
// server refuses that line.
func debugSessionDoorDenied(ctx context.Context, args []string) error {
	return debugSessionObserve(ctx, args, debugSessionLine, func(ctx context.Context, port string) error {
		result, err := runDebugSession(ctx, port)
		if err != nil {
			return err
		}
		if result.started {
			return errors.New("the plugin debug session opened for a user the TACACS+ server refused it")
		}
		for _, want := range []string{`user "admin" may not open a plugin debug session`, debugSessionRefusal, "fix: "} {
			if !strings.Contains(result.refusal, want) {
				return fmt.Errorf("the refusal of the session does not say %q: %q", want, result.refusal)
			}
		}
		fmt.Fprintln(os.Stderr, "OK: the plugin debug session was refused")
		return debugSessionAwait(ctx, debugSessionLine)
	})
}

// debugSessionCommandDenied opens the session as a user the server allows it, and
// gives a command there that the session declares and the server refuses.
func debugSessionCommandDenied(ctx context.Context, args []string) error {
	return debugSessionObserve(ctx, args, debugSessionCommand, func(ctx context.Context, port string) error {
		result, err := runDebugSession(ctx, port)
		if err != nil {
			return err
		}
		if !result.started {
			return fmt.Errorf("the plugin debug session did not open: %q", result.refusal)
		}
		if result.commandErr == nil {
			return errors.New("the session ran a command the TACACS+ server refuses its user")
		}
		if !strings.Contains(result.commandErr.Error(), debugSessionRefusal) {
			return fmt.Errorf("expected %q, got: %w", debugSessionRefusal, result.commandErr)
		}
		fmt.Fprintln(os.Stderr, "OK: a command of the plugin debug session was refused")
		return debugSessionAwait(ctx, debugSessionCommand)
	})
}

// debugSessionObserve starts a TACACS+ server that allows every command but deny,
// and runs scenario with the SSH port once the daemon is ready.
func debugSessionObserve(ctx context.Context, args []string, deny string, scenario func(context.Context, string) error) error {
	if len(args) != 2 {
		return fmt.Errorf("got %d arguments, want TACACS and SSH ports", len(args))
	}
	registration := &sdk.Registration{}
	if declared, err := answerQuery(mergeObserverSends(registration)); declared {
		return err
	}
	if err := pluginShellExtra4StartTacacs(ctx, args[0], debugSessionUser+":testpass:15", "--author-deny", deny); err != nil {
		return err
	}
	return Observe(ctx, "fixture-debug-session", registration, func(ctx context.Context, _ *sdk.Plugin) error {
		return scenario(ctx, args[1])
	})
}

// runDebugSession opens the session, gives debugSessionCommand as it starts, and
// closes it.
func runDebugSession(ctx context.Context, port string) (debugSessionResult, error) {
	session, err := sshclient.OpenProtocolSession(passwordCredentialsExtra3(port, debugSessionUser, "testpass"), debugSessionLine)
	if err != nil {
		return debugSessionResult{}, fmt.Errorf("open the SSH session: %w", err)
	}
	defer session.Close() //nolint:errcheck // fixture cleanup

	plugin := sdk.NewWithIO("debug-session", io.NopCloser(session.Stdout), session.Stdin)
	defer plugin.Close() //nolint:errcheck // fixture cleanup
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var result debugSessionResult
	plugin.OnStarted(func(startCtx context.Context) error {
		defer cancel() // The answer ends the session.
		_, _, result.commandErr = plugin.DispatchCommand(startCtx, debugSessionCommand)
		result.started = true
		return nil
	})
	runErr := plugin.Run(runCtx, &sdk.Registration{Sends: []sdk.MessageSendDecl{{Message: "cli:request"}}})
	if result.started {
		return result, nil
	}
	result.refusal = session.Refusal()
	if result.refusal == "" {
		return debugSessionResult{}, fmt.Errorf("the session ended and the daemon gave no reason: %w", runErr)
	}
	return result, nil
}

// debugSessionAwait waits until the server was asked about line and refused it,
// and holds both accounting records of it, each under the login name. Accounting
// is queued, so the records can arrive after the answer.
func debugSessionAwait(ctx context.Context, line string) error {
	missing := ""
	Poll(ctx, WaitAttempts(80, tacacsAwaitDelay, 400), tacacsAwaitDelay, func() bool {
		missing = debugSessionMissing(tacacsmock.Received(), line)
		return missing == ""
	})
	if missing != "" {
		return fmt.Errorf("the TACACS+ mock never took, for user %s: %s", debugSessionUser, missing)
	}
	fmt.Fprintln(os.Stderr, "OK: the line was judged and accounted as "+debugSessionUser)
	return nil
}

// debugSessionMissing names the first record of line that records does not hold,
// or answers "".
func debugSessionMissing(records []tacacsmock.Record, line string) string {
	for _, kind := range []tacacsmock.Kind{tacacsmock.KindAuthor, tacacsmock.KindAcctStart, tacacsmock.KindAcctStop} {
		held := slices.ContainsFunc(records, func(record tacacsmock.Record) bool {
			if record.Kind != kind {
				return false
			}
			if record.User != debugSessionUser {
				return false
			}
			// An accounting record never passes, so this reads the refusal of
			// the request alone.
			return record.Command == line && !record.Pass
		})
		if !held {
			return tacacsmock.Record{Kind: kind, User: debugSessionUser, Command: line, CommandSent: true}.Line()
		}
	}
	return ""
}
