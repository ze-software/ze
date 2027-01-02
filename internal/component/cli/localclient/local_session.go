// Design: docs/architecture/cli/README.md -- local Bubble Tea session over ze-cli SSH subsystem
// Related: ../remote_session.go -- cli.NewRemoteModelSession wiring over protocol.ClientSession.
// Related: ../sshclient/subsystem.go -- sshclient.OpenCLISubsystem and ErrCLISubsystemUnsupported.

// Package localclient runs a locally rendered interactive cli.Model session
// over the ze-cli SSH subsystem, shared by `ze cli` and live stored `ze config edit`.
package localclient

import (
	"context"
	"errors"
	"io"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/term"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/protocol"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultTermCols = 80
	defaultTermRows = 24
)

// LocalSessionOptions configures one locally rendered interactive CLI session
// backed by the daemon's ze-cli SSH subsystem.
type LocalSessionOptions struct {
	Mode             string
	ConfigName       string
	AIConfig         *sshclient.AIForwardConfig
	InteractiveMatch func(string) bool
}

// RunLocalInteractiveSession opens the ze-cli SSH subsystem, wires a local
// cli.Model with optional AI relay and secondary interactive command execution,
// and runs Bubble Tea locally on /dev/tty.
//
// When the target router does not support ze-cli, it returns
// sshclient.ErrCLISubsystemUnsupported directly without opening /dev/tty or a
// fallback shell PTY.
func RunLocalInteractiveSession(ctx context.Context, creds sshclient.Credentials, opts LocalSessionOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}

	subCh, sshClient, err := sshclient.OpenCLISubsystem(ctx, creds)
	if err != nil {
		return err
	}

	tty, err := sshclient.OpenInteractiveTTY()
	if err != nil {
		_ = subCh.Close()     //nolint:errcheck // Cleanup subsystem channel after tty open failure.
		_ = sshClient.Close() //nolint:errcheck // Cleanup SSH connection after tty open failure.
		return err
	}
	defer func() {
		_ = tty.Close() //nolint:errcheck // Final TTY cleanup after SSH shutdown.
	}()

	sshDone := make(chan struct{})
	sshErrCh := make(chan error, 1)
	go waitSSHClientExit(sshClient, sshErrCh, sshDone)
	defer func() {
		<-sshDone
	}()
	defer func() {
		_ = sshClient.Close() //nolint:errcheck // Close SSH connection before waiting for Wait().
	}()

	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()

	if opts.AIConfig != nil {
		cleanupAI, aiErr := sshclient.RegisterAIRelay(sessionCtx, sshClient, opts.AIConfig)
		if aiErr != nil {
			_ = subCh.Close() //nolint:errcheck // Cleanup subsystem channel after AI relay failure.
			return aiErr
		}
		defer func() {
			cancelSession()
			cleanupAI()
		}()
	}

	protoSess, err := protocol.NewClientSession(subCh)
	if err != nil {
		_ = subCh.Close() //nolint:errcheck // Cleanup subsystem channel after protocol init failure.
		return err
	}
	defer func() {
		_ = protoSess.Close() //nolint:errcheck // Close protocol session before AI relay and SSH client.
	}()

	cols, rows, sizeErr := term.GetSize(int(tty.Fd()))
	if sizeErr != nil || cols <= 0 || rows <= 0 {
		cols, rows = defaultTermCols, defaultTermRows
	}

	interactiveRunner := func(runCtx context.Context, commandLine string, _, _ int, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
		execCtx, cancelExec := context.WithCancel(sessionCtx)
		defer cancelExec()
		if runCtx != nil {
			stopFwd := context.AfterFunc(runCtx, cancelExec)
			defer stopFwd()
		}
		return sshclient.ExecInteractiveCommandOnClient(execCtx, sshClient, commandLine, stdin, stdout, stderr)
	}

	sess, err := cli.NewRemoteModelSession(sessionCtx, protoSess, cli.RemoteSessionOptions{
		Mode:              opts.Mode,
		ConfigName:        opts.ConfigName,
		TermCols:          cols,
		TermRows:          rows,
		AIEnabled:         opts.AIConfig != nil,
		InteractiveRunner: interactiveRunner,
		InteractiveMatch:  opts.InteractiveMatch,
		Heartbeat:         heartbeatReading(subCh.Heartbeat()),
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = sess.Close() //nolint:errcheck // Close local model session before protocol stream.
	}()

	progCtx, cancelProg := context.WithCancel(sessionCtx)
	defer cancelProg()

	var eofDisconnect atomic.Bool
	stopWatch := make(chan struct{})
	watchDone := make(chan struct{})
	go watchSessionDisconnect(protoSess, sshDone, sshErrCh, &eofDisconnect, cancelProg, stopWatch, watchDone)

	model := sess.Model()
	model.AddLoginWarnings(settingsLoginWarnings(subCh.SettingsWarnings()))
	prog := tea.NewProgram(model, tea.WithContext(progCtx), tea.WithInput(tty), tea.WithOutput(tty))
	_, runErr := prog.Run()
	close(stopWatch)
	<-watchDone

	if errors.Is(runErr, tea.ErrProgramPanic) {
		crashlog.HandleCaughtPanic(runErr)
		return runErr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if protoErr := protoSess.Err(); protoErr != nil && !errors.Is(protoErr, io.EOF) {
		return protoErr
	}
	if eofDisconnect.Load() && errors.Is(runErr, tea.ErrProgramKilled) {
		return nil
	}
	return runErr
}

// heartbeatReading gives the session what the connection knows of its heartbeats, which
// it counts itself and so also while the router cannot be reached.
func heartbeatReading(responder *sshclient.HeartbeatResponder) func() cli.HeartbeatReading {
	return func() cli.HeartbeatReading {
		state := responder.State()
		return cli.HeartbeatReading{
			Apply:     state.Apply,
			Losses:    state.Losses,
			LossLimit: state.Timing.LossLimit(),
		}
	}
}

// settingsLoginWarnings words each refused setting of the operator's own machine
// for the login warnings, which give one line to the problem and one to the fix. The
// cause joins the problem, because it is often all that tells the operator what to do.
func settingsLoginWarnings(refused []*opererr.Error) []cli.LoginWarning {
	warnings := make([]cli.LoginWarning, 0, len(refused))
	for _, setting := range refused {
		var message textbuf.Buffer
		message.Str(setting.Problem())
		if cause := setting.Unwrap(); cause != nil {
			message.Str(": ").Err(cause)
		}
		warnings = append(warnings, cli.LoginWarning{Message: message.String(), Command: setting.Fix()})
	}
	return warnings
}

func waitSSHClientExit(sshClient *gossh.Client, errCh chan<- error, done chan struct{}) {
	defer close(done)
	errCh <- sshClient.Wait()
}

func watchSessionDisconnect(
	protoSess *protocol.ClientSession,
	sshDone <-chan struct{},
	sshErrCh <-chan error,
	eofDisconnect *atomic.Bool,
	cancelProg context.CancelFunc,
	stop, done chan struct{},
) {
	defer close(done)
	select {
	case <-stop:
	case <-protoSess.Done():
		if errors.Is(protoSess.Err(), io.EOF) {
			eofDisconnect.Store(true)
		}
		cancelProg()
	case <-sshDone:
		var waitErr error
		select {
		case waitErr = <-sshErrCh:
		default:
		}
		if waitErr == nil || errors.Is(waitErr, io.EOF) {
			eofDisconnect.Store(true)
		}
		cancelProg()
	}
}
