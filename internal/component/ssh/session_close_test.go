// Design: docs/features/cli-commands.md -- daemon-owned interactive configuration.

package ssh

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestSSHPTYClosesModelAtSessionEnd drives review finding I5: the daemon owns
// a PTY session's model and its transcript, so the SSH server closes the
// model once the session's program returns. The transcript file is closed
// when a write to it fails with os.ErrClosed.
func TestSSHPTYClosesModelAtSessionEnd(t *testing.T) {
	transcript, err := os.Create(filepath.Join(t.TempDir(), "transcript.log"))
	require.NoError(t, err)
	server := answerServer(t, func(string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	})
	server.SetSessionModelFactory(
		func(_ context.Context, username, remoteAddr string, _ plugin.Authorizer, _ SessionRequest) (tea.Model, error) {
			model := cli.NewCommandModel(cli.FilesystemAuthorityUnknown)
			model.SetTranscript(cli.NewTranscriptWriter(transcript, username, remoteAddr))
			return model, nil
		},
	)

	client, err := gossh.Dial("tcp", server.Address(), &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("read-pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // test server key is generated per run.
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	session, err := client.NewSession()
	require.NoError(t, err)
	var screen synchronizedBuffer
	session.Stdout = &screen
	session.Stderr = &screen
	require.NoError(t, session.RequestPty("xterm", 24, 80, gossh.TerminalModes{gossh.ECHO: 0}))
	require.NoError(t, session.Shell())
	require.Eventually(t, func() bool {
		return strings.Contains(screen.String(), "welcome to ze!")
	}, 5*time.Second, 10*time.Millisecond, "PTY model did not render its initial view")
	_, err = transcript.WriteString("open while the session runs\n")
	require.NoError(t, err, "the transcript is open for the session's lifetime")

	require.NoError(t, session.Close())
	require.NoError(t, client.Close())
	require.Eventually(t, func() bool {
		_, writeErr := transcript.WriteString("x")
		return errors.Is(writeErr, os.ErrClosed)
	}, 5*time.Second, 10*time.Millisecond, "the session's end did not close the model's transcript")
}

// TestSSHNoPTYClosesModelAtSessionEnd covers review round-2 I3: a session
// without a PTY (`ssh -T`) is refused by the bubbletea middleware before it
// hands the session on, so the close middleware must sit OUTSIDE it. The
// model's transcript is still closed when the session ends.
func TestSSHNoPTYClosesModelAtSessionEnd(t *testing.T) {
	transcript, err := os.Create(filepath.Join(t.TempDir(), "transcript.log"))
	require.NoError(t, err)
	server := answerServer(t, func(string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	})
	server.SetSessionModelFactory(
		func(_ context.Context, username, remoteAddr string, _ plugin.Authorizer, _ SessionRequest) (tea.Model, error) {
			model := cli.NewCommandModel(cli.FilesystemAuthorityUnknown)
			model.SetTranscript(cli.NewTranscriptWriter(transcript, username, remoteAddr))
			return model, nil
		},
	)

	client, err := gossh.Dial("tcp", server.Address(), &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("read-pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // test server key is generated per run.
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	session, err := client.NewSession()
	require.NoError(t, err)
	var screen synchronizedBuffer
	session.Stdout = &screen
	session.Stderr = &screen
	require.NoError(t, session.Shell())
	// The server ends the session itself: no PTY, no program.
	_ = session.Wait()
	require.Contains(t, screen.String(), "no active terminal")
	require.Eventually(t, func() bool {
		_, writeErr := transcript.WriteString("x")
		return errors.Is(writeErr, os.ErrClosed)
	}, 5*time.Second, 10*time.Millisecond, "a no-PTY session's end did not close the model's transcript")
	require.NoError(t, client.Close())
}

// TestSSHPTYSurvivesSIGTERM proves an active SSH PTY session stays open and
// responsive when SIGTERM arrives at the daemon process, so operators retain
// live management during a stop drain (spec-daemon-drain-before-stop AC-14,
// AC-23). Removing tea.WithoutSignalHandler() from Server.teaHandler causes
// Bubble Tea's process-wide signal handler to exit the session on SIGTERM.
func TestSSHPTYSurvivesSIGTERM(t *testing.T) {
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM)
	t.Cleanup(func() { signal.Stop(sigCh) })

	server := answerServer(t, func(string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{"status": "alive"}), nil
	})
	server.SetSessionModelFactory(
		func(ctx context.Context, username, remoteAddr string, authorizer plugin.Authorizer, _ SessionRequest) (tea.Model, error) {
			model := cli.NewCommandModel(cli.FilesystemAuthorityUnknown)
			execFn := server.ExecutorForUser(ctx, username, remoteAddr, authorizer)
			model.SetCommandExecutor(func(input string) (cli.CommandOutput, error) {
				rendered, err := execFn(input)
				if rendered == nil {
					return cli.CommandOutput{}, err
				}
				return cli.CommandOutput{Text: rendered.Output}, err
			})
			return model, nil
		},
	)

	client, err := gossh.Dial("tcp", server.Address(), &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("read-pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // test server key is generated per run.
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })

	session, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	stdin, err := session.StdinPipe()
	require.NoError(t, err)
	var screen synchronizedBuffer
	session.Stdout = &screen
	session.Stderr = &screen
	require.NoError(t, session.RequestPty("xterm", 24, 80, gossh.TerminalModes{gossh.ECHO: 0}))
	require.NoError(t, session.Shell())
	require.Eventually(t, func() bool {
		return strings.Contains(screen.String(), "welcome to ze!")
	}, 5*time.Second, 10*time.Millisecond, "PTY model did not render its initial view")

	require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGTERM))
	select {
	case <-sigCh:
	case <-time.After(2 * time.Second):
		t.Fatal("SIGTERM was not delivered to the test process")
	}

	_, err = stdin.Write([]byte("show version\r"))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return strings.Contains(screen.String(), "alive")
	}, 5*time.Second, 10*time.Millisecond, "SSH PTY session closed or stopped answering after SIGTERM")
}
