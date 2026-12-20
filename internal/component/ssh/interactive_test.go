// Design: docs/architecture/api/commands.md -- a command that holds a session
// Design: docs/architecture/api/ipc_protocol.md -- interactive sessions carry raw streams without answer frames
// Related: interactive.go -- SSH exec interactive session routing and relays

package ssh

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
)

type fakeSSHInteractiveSession struct {
	mu          sync.Mutex
	input       bytes.Buffer
	eofSeen     chan struct{}
	eofOnce     sync.Once
	resizes     []InteractiveTerminal
	resizeCh    chan InteractiveTerminal
	signals     []string
	signalCh    chan string
	closeReason string
	exit        InteractiveExit
	exitCh      chan struct{}
	exitOnce    sync.Once
}

func newFakeSSHInteractiveSession(exit InteractiveExit) *fakeSSHInteractiveSession {
	return &fakeSSHInteractiveSession{
		eofSeen:  make(chan struct{}),
		resizeCh: make(chan InteractiveTerminal, 8),
		signalCh: make(chan string, 8),
		exit:     exit,
		exitCh:   make(chan struct{}),
	}
}

func (f *fakeSSHInteractiveSession) WriteInput(data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, err := f.input.Write(data)
	return err
}

func (f *fakeSSHInteractiveSession) CloseInput() error {
	f.eofOnce.Do(func() { close(f.eofSeen) })
	return nil
}

func (f *fakeSSHInteractiveSession) Resize(cols, rows int) error {
	t := InteractiveTerminal{Cols: cols, Rows: rows}
	f.mu.Lock()
	f.resizes = append(f.resizes, t)
	f.mu.Unlock()
	select {
	case f.resizeCh <- t:
	default:
	}
	return nil
}

func (f *fakeSSHInteractiveSession) Signal(sig string) error {
	f.mu.Lock()
	f.signals = append(f.signals, sig)
	f.mu.Unlock()
	select {
	case f.signalCh <- sig:
	default:
	}
	return nil
}

func (f *fakeSSHInteractiveSession) Close(reason string) error {
	f.mu.Lock()
	if f.closeReason == "" {
		f.closeReason = reason
	}
	f.mu.Unlock()
	f.finish()
	return nil
}

func (f *fakeSSHInteractiveSession) Wait() InteractiveExit {
	<-f.exitCh
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.exit
}

func (f *fakeSSHInteractiveSession) finish() {
	f.exitOnce.Do(func() { close(f.exitCh) })
}

func (f *fakeSSHInteractiveSession) inputString() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.input.String()
}

func dialTestSSH(t *testing.T, server *Server) *gossh.Client {
	t.Helper()
	client, err := gossh.Dial("tcp", server.Address(), &gossh.ClientConfig{
		User:            "operator",
		Auth:            []gossh.AuthMethod{gossh.Password("read-pass")},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), //nolint:gosec // test server key is generated per run.
		Timeout:         5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func waitSignalSeen(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline.C:
			t.Fatalf("timed out waiting for signal %q", want)
		}
	}
}

func waitResizeSeen(t *testing.T, ch <-chan InteractiveTerminal, wantCols, wantRows int) {
	t.Helper()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case got := <-ch:
			if got.Cols == wantCols && got.Rows == wantRows {
				return
			}
		case <-deadline.C:
			t.Fatalf("timed out waiting for resize %dx%d", wantCols, wantRows)
		}
	}
}

// TestExecMiddlewareRoutesInteractiveByRegistry proves execMiddleware routes
// strictly by the registered interactive matcher, relays PTY/resize/signals,
// separates stdout/stderr without answer envelopes in piped mode, delivers EOF,
// and propagates exit status and open errors.
//
// VALIDATES: registered prefix enters interactive branch; non-registered and
// piped commands fall through to one-shot executor; PTY size, resize, signals,
// EOF, stdout/stderr separation, exit status 3, and open failure error text.
// PREVENTS: hardcoded command matching, answer envelopes leaking onto stderr,
// dropped resize/signal/EOF events, or swallowed exit statuses.
func TestExecMiddlewareRoutesInteractiveByRegistry(t *testing.T) {
	var oneShotCalls atomic.Int32
	server := answerServer(t, func(string) (*plugin.Response, error) {
		oneShotCalls.Add(1)
		return plugin.NewResponse(plugin.StatusDone, plugin.Map{"ok": true}), nil
	})

	const prefix = "request test-interactive"
	server.SetInteractiveMatcher(func(cmdLine string) bool {
		return strings.HasPrefix(strings.ToLower(strings.TrimSpace(cmdLine)), prefix)
	})

	t.Run("non-registered command uses one-shot executor", func(t *testing.T) {
		oneShotCalls.Store(0)
		var interactiveOpened atomic.Int32
		server.SetInteractiveExecutorFactory(func(_, _ string, _ plugin.Authorizer) InteractiveExecutor {
			return func(context.Context, InteractiveRequest, InteractiveOutputFunc) (InteractiveSession, error) {
				interactiveOpened.Add(1)
				return nil, errors.New("unexpected interactive open")
			}
		})

		_, stderr, err := runRawSSHExec(t, server, "show version")
		require.NoError(t, err, stderr)
		assert.Equal(t, int32(1), oneShotCalls.Load())
		assert.Equal(t, int32(0), interactiveOpened.Load())
	})

	t.Run("piped interactive line falls through to one-shot executor", func(t *testing.T) {
		oneShotCalls.Store(0)
		var interactiveOpened atomic.Int32
		server.SetInteractiveExecutorFactory(func(_, _ string, _ plugin.Authorizer) InteractiveExecutor {
			return func(context.Context, InteractiveRequest, InteractiveOutputFunc) (InteractiveSession, error) {
				interactiveOpened.Add(1)
				return nil, errors.New("unexpected interactive open")
			}
		})

		_, stderr, err := runRawSSHExec(t, server, prefix+" name box | json")
		require.NoError(t, err, stderr)
		assert.Equal(t, int32(1), oneShotCalls.Load())
		assert.Equal(t, int32(0), interactiveOpened.Load())
	})

	t.Run("piped mode separates stdout stderr delivers EOF and propagates exit status", func(t *testing.T) {
		oneShotCalls.Store(0)
		sess := newFakeSSHInteractiveSession(InteractiveExit{ExitStatus: 3, Reason: "exited"})
		var gotReq InteractiveRequest
		server.SetInteractiveExecutorFactory(func(username, _ string, _ plugin.Authorizer) InteractiveExecutor {
			assert.Equal(t, "operator", username)
			return func(_ context.Context, req InteractiveRequest, out InteractiveOutputFunc) (InteractiveSession, error) {
				gotReq = req
				require.NoError(t, out(InteractiveStreamStdout, []byte("out-bytes\n")))
				require.NoError(t, out(InteractiveStreamStderr, []byte("err-bytes\n")))
				return sess, nil
			}
		})

		client := dialTestSSH(t, server)
		sshSess, err := client.NewSession()
		require.NoError(t, err)
		t.Cleanup(func() { _ = sshSess.Close() })

		sshSess.Stdin = strings.NewReader("piped-in")
		var stdout, stderr bytes.Buffer
		sshSess.Stdout = &stdout
		sshSess.Stderr = &stderr

		require.NoError(t, sshSess.Start(prefix+" name box"))

		select {
		case <-sess.eofSeen:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for EOF on interactive session")
		}
		sess.finish()

		waitErr := sshSess.Wait()
		exitErr, ok := errors.AsType[*gossh.ExitError](waitErr)
		require.True(t, ok, "expected ExitError, got %v", waitErr)
		assert.Equal(t, 3, exitErr.ExitStatus())
		assert.Equal(t, int32(0), oneShotCalls.Load())
		assert.Nil(t, gotReq.Terminal)
		assert.Equal(t, "piped-in", sess.inputString())
		assert.Equal(t, "out-bytes\n", stdout.String())
		assert.Equal(t, "err-bytes\n", stderr.String(), "stderr must carry raw bytes with no answer envelope")
	})

	t.Run("PTY request window changes and signals reach session", func(t *testing.T) {
		sess := newFakeSSHInteractiveSession(InteractiveExit{ExitStatus: 0, Reason: "exited"})
		var gotReq InteractiveRequest
		opened := make(chan struct{})
		server.SetInteractiveExecutorFactory(func(_, _ string, _ plugin.Authorizer) InteractiveExecutor {
			return func(_ context.Context, req InteractiveRequest, out InteractiveOutputFunc) (InteractiveSession, error) {
				gotReq = req
				close(opened)
				require.NoError(t, out(InteractiveStreamPTY, []byte("prompt> ")))
				return sess, nil
			}
		})

		client := dialTestSSH(t, server)
		sshSess, err := client.NewSession()
		require.NoError(t, err)
		t.Cleanup(func() { _ = sshSess.Close() })

		var stdout bytes.Buffer
		sshSess.Stdout = &stdout
		require.NoError(t, sshSess.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}))
		require.NoError(t, sshSess.Start(prefix+" name ptybox"))

		select {
		case <-opened:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for interactive session open")
		}

		require.NotNil(t, gotReq.Terminal)
		assert.Equal(t, "xterm-256color", gotReq.Terminal.Term)
		assert.Equal(t, 80, gotReq.Terminal.Cols)
		assert.Equal(t, 24, gotReq.Terminal.Rows)

		require.NoError(t, sshSess.WindowChange(40, 120))
		waitResizeSeen(t, sess.resizeCh, 120, 40)

		require.NoError(t, sshSess.Signal(gossh.SIGINT))
		waitSignalSeen(t, sess.signalCh, string(gossh.SIGINT))

		sess.finish()
		require.NoError(t, sshSess.Wait())
		assert.Equal(t, "prompt> ", stdout.String())
	})

	t.Run("open failure writes operator error to stderr and exits 1", func(t *testing.T) {
		server.SetInteractiveExecutorFactory(func(_, _ string, _ plugin.Authorizer) InteractiveExecutor {
			return func(context.Context, InteractiveRequest, InteractiveOutputFunc) (InteractiveSession, error) {
				return nil, opererr.New("container stopped", "cannot enter a stopped container", "request container start name box")
			}
		})

		_, stderr, err := runRawSSHExec(t, server, prefix+" name box")
		exitErr, ok := errors.AsType[*gossh.ExitError](err)
		require.True(t, ok, "expected ExitError, got %v", err)
		assert.Equal(t, 1, exitErr.ExitStatus())
		assert.Contains(t, stderr, "container stopped")
		assert.Contains(t, stderr, "request container start name box")
		assert.NotContains(t, stderr, "top ")
		assert.NotContains(t, stderr, "end ")
	})

	t.Run("idle-timeout writes close notice naming config leaf while normal exit writes none", func(t *testing.T) {
		idleSess := newFakeSSHInteractiveSession(InteractiveExit{ExitStatus: 0, Reason: "idle-timeout"})
		server.SetInteractiveExecutorFactory(func(_, _ string, _ plugin.Authorizer) InteractiveExecutor {
			return func(context.Context, InteractiveRequest, InteractiveOutputFunc) (InteractiveSession, error) {
				idleSess.finish()
				return idleSess, nil
			}
		})
		_, stderr, err := runRawSSHExec(t, server, prefix+" name idlebox")
		require.NoError(t, err)
		assert.Contains(t, stderr, "idle-timeout")
		assert.Contains(t, stderr, "container shell idle-timeout")

		normalSess := newFakeSSHInteractiveSession(InteractiveExit{ExitStatus: 0, Reason: "exited"})
		server.SetInteractiveExecutorFactory(func(_, _ string, _ plugin.Authorizer) InteractiveExecutor {
			return func(context.Context, InteractiveRequest, InteractiveOutputFunc) (InteractiveSession, error) {
				normalSess.finish()
				return normalSess, nil
			}
		})
		_, normalStderr, err := runRawSSHExec(t, server, prefix+" name normalbox")
		require.NoError(t, err)
		assert.Empty(t, normalStderr)
	})
}

// TestSSHSessionInputDivertInput proves pumpSSHInput routes bytes to pipeR
// before divert, to writeFn during divert, and back to pipeR immediately after
// restore() with zero lost bytes.
func TestSSHSessionInputDivertInput(t *testing.T) {
	srcR, srcW, err := os.Pipe()
	require.NoError(t, err)
	pipeR, pipeW, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = srcR.Close()
		_ = srcW.Close()
		_ = pipeR.Close()
	})

	in := &sshSessionInput{File: pipeR}
	done := make(chan struct{})
	go func() {
		defer close(done)
		pumpSSHInput(srcR, pipeW, in)
	}()

	readFromPipe := func(want string) {
		t.Helper()
		buf := make([]byte, len(want))
		_, readErr := io.ReadFull(in, buf)
		require.NoError(t, readErr)
		assert.Equal(t, want, string(buf))
	}

	_, err = srcW.WriteString("before")
	require.NoError(t, err)
	readFromPipe("before")

	diverted := make(chan string, 1)
	eofSeen := make(chan struct{}, 1)
	restore := in.DivertInput(func(data []byte) error {
		diverted <- string(data)
		return nil
	}, func() error {
		eofSeen <- struct{}{}
		return nil
	})

	_, err = srcW.WriteString("during")
	require.NoError(t, err)
	select {
	case got := <-diverted:
		assert.Equal(t, "during", got)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for diverted input")
	}

	restore()

	_, err = srcW.WriteString("after")
	require.NoError(t, err)
	readFromPipe("after")

	require.NoError(t, srcW.Close())
	<-done
	select {
	case <-eofSeen:
		t.Fatal("eofSink fired after restore()")
	default:
	}
}
