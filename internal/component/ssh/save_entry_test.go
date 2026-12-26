package ssh

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/sshclient"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// synchronizedBuffer collects the stdout and the stderr of one SSH session,
// which x/crypto/ssh copies from two goroutines, and lets the test read the
// screen from a third. Safe for concurrent use.
//
// The buffer is a named field rather than an embedded type. Embedding promotes
// bytes.Buffer.ReadFrom, io.Copy prefers a ReaderFrom over Write, and the
// promoted method takes no lock, so both copier goroutines would grow the same
// buffer unsynchronized.
type synchronizedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *synchronizedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *synchronizedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

// TestSSHExecRefusesSaveAtTheEntryPoint drives a real authenticated SSH exec
// channel through execMiddleware. The refusal must happen before dispatch,
// because honoring save there would write as the daemon.
//
// VALIDATES: IR-18 -- remote SSH save exits with an error naming save and writes nothing.
// PREVENTS: the SSH entry point using the local-allowed pipe validator.
func TestSSHExecRefusesSaveAtTheEntryPoint(t *testing.T) {
	var dispatched atomic.Bool
	server := answerServer(t, func(string) (*plugin.Response, error) {
		dispatched.Store(true)
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"version":"test"}`)), nil
	})
	path := filepath.Join(t.TempDir(), "ssh-save.json")

	var commandLine textbuf.Buffer
	output, err := sshclient.ExecCommand(answerCredentials(t, server),
		commandLine.Str("show version | save ").Str(path).String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "save")
	assert.Contains(t, err.Error(), "refused")
	assert.Empty(t, output)
	assert.False(t, dispatched.Load(), "a refused save must not reach the command dispatcher")
	_, statErr := os.Stat(path)
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

func runRawSSHExec(t *testing.T, server *Server, command string) (stdout, stderr string, runErr error) {
	t.Helper()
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
	var out bytes.Buffer
	var errOut bytes.Buffer
	session.Stdout = &out
	session.Stderr = &errOut
	runErr = session.Run(command)
	return out.String(), errOut.String(), runErr
}

// TestSSHRawExecFormatsStreamEventsAndConsumesLog drives an authenticated exec
// channel with a registered streaming base command. Pipe tokens must be removed
// before the production-shaped stream executor receives its handler input, and
// the requested renderer must run once for every newline-delimited event.
// The fixture command takes free text, declared as one ze:rest-of-line leaf
// (withModelFreeText), so `peer Blue` reaches its handler rather than being
// refused as words the command does not take.
func TestSSHRawExecFormatsStreamEventsAndConsumesLog(t *testing.T) {
	const streamCommand = "monitor ssh-pipe-test"
	withModelFreeText(t, streamCommand)
	var received [][]string
	var dispatched atomic.Bool
	plugindispatch.RegisterStreamingHandler(streamCommand, plugindispatch.OneShotSample, func(_ context.Context, _ plugindispatch.Runtime, output io.Writer, _ string, args command.ValidatedArgs) error {
		dispatched.Store(true)
		received = append(received, args.Tokens())
		if _, err := io.WriteString(output, `{"event":"fir`); err != nil {
			return err
		}
		_, err := io.WriteString(output, "st\"}\n{\"event\":\"second\"}")
		return err
	})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(streamCommand) })

	server := answerServer(t, func(string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	})
	var lines []StreamRequest
	server.SetStreamingExecutorFactory(func(_, _ string, _ plugin.Authorizer) StreamingExecutor {
		return lookupStreamExecutor(&lines)
	})

	stdout, stderr, err := runRawSSHExec(t, server, streamCommand+" peer Blue | json | log")

	require.NoError(t, err)
	assert.Empty(t, stderr)
	assert.True(t, dispatched.Load(), "| log must retain streaming dispatch")
	assert.Equal(t, []StreamRequest{{Line: streamCommand + " peer Blue | json | log", Rendering: command.StreamRenderingTerminal}}, lines,
		"the exec channel hands the daemon the line as typed")
	assert.Equal(t, [][]string{{"peer", "Blue"}}, received, "no chain word reached the handler")
	assert.Equal(t, "{\n  \"event\": \"first\"\n}\n{\n  \"event\": \"second\"\n}\n", stdout)
}

// TestStreamPipeWriterFormatsEachEventOnce uses a formatter whose output is not
// idempotent, so a second application is observable rather than hidden by JSON
// pretty-printing. Delimited and final unterminated events share the same rule.
func TestStreamPipeWriterFormatsEachEventOnce(t *testing.T) {
	var output bytes.Buffer
	var calls []string
	err := command.RunStreamPipes(&output, func(event string) string {
		calls = append(calls, event)
		return "formatted[" + event + "]"
	}, func(writer io.Writer) error {
		n, err := writer.Write([]byte(`{"event":"fir`))
		require.NoError(t, err)
		assert.Equal(t, len(`{"event":"fir`), n)
		assert.Empty(t, calls, "a split event must wait for its delimiter")

		const remainder = "st\"}\n{\"event\":\"second\"}"
		n, err = writer.Write([]byte(remainder))
		require.NoError(t, err)
		assert.Equal(t, len(remainder), n)
		return nil
	})
	require.NoError(t, err)

	assert.Equal(t, []string{`{"event":"first"}`, `{"event":"second"}`}, calls)
	assert.Equal(t,
		"formatted[{\"event\":\"first\"}]\nformatted[{\"event\":\"second\"}]\n",
		output.String())
}

// TestSSHRawExecReturnsLateStreamRefusalOnStderr drives an authenticated raw
// SSH exec whose first event is a document, not rows. Count can be accepted
// from the undeclared stream command but must refuse that actual event shape.
//
// VALIDATES: IR4-8 -- formatter sentinels are stderr/nonzero, never stream data.
// PREVENTS: a late refusal reaching stdout before a later handler event.
func TestSSHRawExecReturnsLateStreamRefusalOnStderr(t *testing.T) {
	const streamCommand = "monitor ssh-late-refusal-test"
	plugindispatch.RegisterStreamingHandler(streamCommand, plugindispatch.OneShotSample, func(_ context.Context, _ plugindispatch.Runtime, output io.Writer, _ string, _ command.ValidatedArgs) error {
		_, err := io.WriteString(output,
			"{\"event\":\"document\"}\n{\"items\":[{\"event\":\"continued\"}]}\n")
		return err
	})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(streamCommand) })

	server := answerServer(t, func(string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	})
	server.SetStreamingExecutorFactory(func(_, _ string, _ plugin.Authorizer) StreamingExecutor {
		return lookupStreamExecutor(nil)
	})

	stdout, stderr, err := runRawSSHExec(t, server, streamCommand+" | count")

	require.Error(t, err)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "count")
	assert.Contains(t, stderr, "needs rows")
	assert.NotContains(t, stderr, "continued")
}

// TestSSHRawExecRefusesStreamSaveBeforeDispatch proves the stream branch uses
// the remote pipe boundary to refuse `| save` before the streaming handler runs.
func TestSSHRawExecRefusesStreamSaveBeforeDispatch(t *testing.T) {
	const streamCommand = "monitor ssh-save-test"
	var dispatched atomic.Bool
	plugindispatch.RegisterStreamingHandler(streamCommand, plugindispatch.OneShotSample, func(context.Context, plugindispatch.Runtime, io.Writer, string, command.ValidatedArgs) error {
		dispatched.Store(true)
		return nil
	})
	t.Cleanup(func() { plugindispatch.UnregisterStreamingHandler(streamCommand) })

	server := answerServer(t, func(string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, nil), nil
	})
	server.SetStreamingExecutorFactory(func(_, _ string, _ plugin.Authorizer) StreamingExecutor {
		return lookupStreamExecutor(nil)
	})
	path := filepath.Join(t.TempDir(), "raw-stream-save.json")

	stdout, stderr, err := runRawSSHExec(t, server, streamCommand+" | save "+path)

	require.Error(t, err)
	assert.Empty(t, stdout)
	assert.Contains(t, stderr, "save")
	assert.Contains(t, stderr, "refused")
	assert.False(t, dispatched.Load(), "a refused save must not run the streaming handler")
	_, statErr := os.Stat(path)
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

// TestAuthenticatedSSHPTYRefusesSaveBeforeModelDispatch drives a real password
// authentication and PTY shell through SessionModelFactory, Bubble Tea, and
// Model.executeOperationalCommand. The model refusal must precede dispatch.
//
// VALIDATES: IR2-1 -- authenticated SSH PTY models cannot write daemon paths.
// PREVENTS: exec being safe while the interactive SSH rail remains writable.
func TestAuthenticatedSSHPTYRefusesSaveBeforeModelDispatch(t *testing.T) {
	var factoryCalled atomic.Bool
	var dispatched atomic.Bool
	path := filepath.Join(t.TempDir(), "ssh-pty-save.json")
	server := answerServer(t, func(string) (*plugin.Response, error) {
		return plugin.NewResponse(plugin.StatusDone, plugin.RawJSON(`{"version":"unused"}`)), nil
	})
	server.SetSessionModelFactory(
		func(_ context.Context, username, _ string, _ plugin.Authorizer, _ SessionRequest) (tea.Model, error) {
			factoryCalled.Store(username == "operator")
			model := cli.NewCommandModel(cli.FilesystemAuthorityUnknown)
			model.SetCommandExecutor(func(string) (cli.CommandOutput, error) {
				dispatched.Store(true)
				return cli.CommandOutput{Text: `{"version":"test"}`}, nil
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
	t.Cleanup(func() { require.NoError(t, client.Close()) })

	session, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = session.Close() })

	var screen synchronizedBuffer
	session.Stdout = &screen
	session.Stderr = &screen
	stdin, err := session.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, session.RequestPty("xterm", 24, 80, gossh.TerminalModes{
		gossh.ECHO: 0,
	}))
	require.NoError(t, session.Shell())
	require.Eventually(t, func() bool {
		return strings.Contains(screen.String(), "welcome to ze!")
	}, 5*time.Second, 10*time.Millisecond, "PTY model did not render its initial view")
	var input textbuf.Buffer
	_, err = io.WriteString(stdin,
		input.Str("show version | json compact | save ").Str(path).Byte('\r').String())
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		output := screen.String()
		return strings.Contains(output, "save") && strings.Contains(output, "refused")
	}, 5*time.Second, 10*time.Millisecond, "PTY did not render the named save refusal")

	assert.True(t, factoryCalled.Load(), "authenticated username did not reach the model factory")
	assert.False(t, dispatched.Load(), "a refused PTY save must not reach the command dispatcher")
	_, statErr := os.Stat(path)
	assert.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestSSHPTYRefusesInvalidSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  [][2]string
		want string
	}{
		{"traversal", [][2]string{{sshclient.EnvConfigName, "../meta/users"}}, "one stored filename"},
		{"duplicate_config", [][2]string{{sshclient.EnvConfigName, "one.conf"}, {sshclient.EnvConfigName, "two.conf"}}, "duplicate configuration"},
		{"unknown_mode", [][2]string{{sshclient.EnvCLIMode, "root"}}, "unknown mode"},
		{"duplicate_mode", [][2]string{{sshclient.EnvCLIMode, sshclient.CLIModeEdit}, {sshclient.EnvCLIMode, sshclient.CLIModeCommand}}, "duplicate mode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dispatched atomic.Bool
			server := answerServer(t, func(string) (*plugin.Response, error) {
				return plugin.NewResponse(plugin.StatusDone, nil), nil
			})
			server.SetSessionModelFactory(func(_ context.Context, _, _ string, _ plugin.Authorizer, _ SessionRequest) (tea.Model, error) {
				dispatched.Store(true)
				return cli.NewCommandModel(cli.FilesystemAuthorityUnknown), nil
			})
			client, err := gossh.Dial("tcp", server.Address(), &gossh.ClientConfig{
				User:            "operator",
				Auth:            []gossh.AuthMethod{gossh.Password("read-pass")},
				HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // Ephemeral test server.
				Timeout:         5 * time.Second,
			})
			require.NoError(t, err)
			t.Cleanup(func() { _ = client.Close() })
			session, err := client.NewSession()
			require.NoError(t, err)
			t.Cleanup(func() { _ = session.Close() })
			var screen synchronizedBuffer
			session.Stdout, session.Stderr = &screen, &screen
			for _, pair := range tc.env {
				require.NoError(t, session.Setenv(pair[0], pair[1]))
			}
			require.NoError(t, session.RequestPty("xterm", 24, 80, gossh.TerminalModes{gossh.ECHO: 0}))
			require.NoError(t, session.Shell())
			result := make(chan error, 1)
			go func() { result <- session.Wait() }()
			select {
			case err := <-result:
				var exit *gossh.ExitError
				require.ErrorAs(t, err, &exit)
				assert.Equal(t, 1, exit.ExitStatus())
			case <-time.After(5 * time.Second):
				t.Fatal("invalid selection did not terminate the SSH session")
			}
			assert.Contains(t, screen.String(), tc.want)
			assert.False(t, dispatched.Load(), "invalid selection must not open a daemon editor")
		})
	}
}
