// Design: docs/architecture/api/architecture.md -- gRPC bidirectional Session RPC
// Related: server.go -- zeServiceImpl.Session implementation

package grpc

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
)

const testSessionToken = "session-secret"

type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

// pipeListener provides an in-memory net.Listener without requiring bufconn
// (which is not vendored in this repository).
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newPipeListener() *pipeListener {
	return &pipeListener{
		conns:  make(chan net.Conn),
		closed: make(chan struct{}),
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() {
		close(l.closed)
	})
	return nil
}

func (l *pipeListener) Addr() net.Addr {
	return pipeAddr("mem")
}

func (l *pipeListener) dial(ctx context.Context, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.closed:
		_ = client.Close()
		_ = server.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		_ = client.Close()
		_ = server.Close()
		return nil, ctx.Err()
	}
}

type fakeSessionHandle struct {
	id     string
	limits api.SessionLimits
	output api.SessionOutputFunc

	mu          sync.Mutex
	input       []byte
	inputClosed bool
	resizedCols int
	resizedRows int
	signals     []string
	closeReason string

	doneOnce sync.Once
	done     chan struct{}
	exit     api.SessionExit
}

func newFakeSessionHandle(id string, limits api.SessionLimits, output api.SessionOutputFunc) *fakeSessionHandle {
	return &fakeSessionHandle{
		id:     id,
		limits: limits,
		output: output,
		done:   make(chan struct{}),
	}
}

func (h *fakeSessionHandle) ID() string                { return h.id }
func (h *fakeSessionHandle) Limits() api.SessionLimits { return h.limits }

func (h *fakeSessionHandle) WriteInput(data []byte) error {
	h.mu.Lock()
	h.input = append(h.input, data...)
	h.mu.Unlock()
	if h.output != nil {
		return h.output("pty", append([]byte("echo:"), data...))
	}
	return nil
}

func (h *fakeSessionHandle) CloseInput() error {
	h.mu.Lock()
	h.inputClosed = true
	h.mu.Unlock()
	h.finish(api.SessionExit{
		ExitStatus:    3,
		HasExitStatus: true,
		Reason:        "exited",
	})
	return nil
}

func (h *fakeSessionHandle) Resize(cols, rows int) error {
	h.mu.Lock()
	h.resizedCols = cols
	h.resizedRows = rows
	h.mu.Unlock()
	return nil
}

func (h *fakeSessionHandle) Signal(sig string) error {
	h.mu.Lock()
	h.signals = append(h.signals, sig)
	h.mu.Unlock()
	return nil
}

func (h *fakeSessionHandle) Close(reason string) error {
	h.mu.Lock()
	if h.closeReason == "" {
		h.closeReason = reason
	}
	h.mu.Unlock()
	h.finish(api.SessionExit{Reason: reason})
	return nil
}

func (h *fakeSessionHandle) Wait() api.SessionExit {
	<-h.done
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.exit
}

func (h *fakeSessionHandle) finish(exit api.SessionExit) {
	h.doneOnce.Do(func() {
		h.mu.Lock()
		h.exit = exit
		h.mu.Unlock()
		close(h.done)
	})
}

func startInMemorySessionServer(t *testing.T, engine *api.APIEngine) zepb.ZeServiceClient {
	t.Helper()
	srv, err := NewGRPCServer(GRPCConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication(testSessionToken, nil, nil),
	}, engine, nil)
	require.NoError(t, err)

	ln := newPipeListener()
	serveDone := make(chan error, 1)
	go func() {
		defer close(serveDone)
		if serveErr := srv.srv.Serve(ln); serveErr != nil && !errors.Is(serveErr, grpc.ErrServerStopped) {
			serveDone <- serveErr
		}
	}()
	t.Cleanup(func() {
		srv.Stop()
		_ = ln.Close()
		assert.NoError(t, <-serveDone)
	})

	conn, err := grpc.NewClient(
		"passthrough:///mem",
		grpc.WithContextDialer(ln.dial),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, conn.Close())
	})
	return zepb.NewZeServiceClient(conn)
}

func sessionAuthContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+testSessionToken))
}

// VALIDATES: AC-7 over an in-memory connection: open -> opened -> input -> output -> resize -> signal -> EOF -> exit status, plus distinct stdout/stderr without a terminal.
// PREVENTS: gRPC Session dropping control frames, reordering opened/exit, or refusing non-terminal streams.
func TestGRPCSessionCarriesInputAndExit(t *testing.T) {
	t.Run("terminal session", func(t *testing.T) {
		var (
			gotMu      sync.Mutex
			gotCommand string
			gotTerm    *api.SessionTerminal
			gotHandle  *fakeSessionHandle
		)
		engine := testEngine()
		engine.SetSessionOpener(func(
			_ context.Context,
			_ api.CallerIdentity,
			commandLine string,
			term *api.SessionTerminal,
			output api.SessionOutputFunc,
		) (api.SessionHandle, error) {
			handle := newFakeSessionHandle("sess-1", api.SessionLimits{
				IdleTimeout:     15 * time.Minute,
				AbsoluteTimeout: 8 * time.Hour,
			}, output)
			gotMu.Lock()
			gotCommand = commandLine
			gotTerm = term
			gotHandle = handle
			gotMu.Unlock()
			return handle, nil
		})

		client := startInMemorySessionServer(t, engine)
		stream, err := client.Session(sessionAuthContext(t))
		require.NoError(t, err)

		require.NoError(t, stream.Send(&zepb.SessionClientMessage{
			Payload: &zepb.SessionClientMessage_Open{
				Open: &zepb.SessionOpenRequest{
					Command: "request container shell name web",
					Terminal: &zepb.SessionTerminal{
						Term: "xterm-256color",
						Cols: 80,
						Rows: 24,
					},
				},
			},
		}))

		openedMsg, err := stream.Recv()
		require.NoError(t, err)
		opened := openedMsg.GetOpened()
		require.NotNil(t, opened, "first server frame must be opened")
		assert.Equal(t, "sess-1", opened.GetSessionId())
		assert.Equal(t, int32(900), opened.GetIdleTimeoutSeconds())
		assert.Equal(t, int32(28800), opened.GetAbsoluteTimeoutSeconds())

		require.NoError(t, stream.Send(&zepb.SessionClientMessage{
			Payload: &zepb.SessionClientMessage_Resize{
				Resize: &zepb.SessionResize{Cols: 120, Rows: 40},
			},
		}))
		require.NoError(t, stream.Send(&zepb.SessionClientMessage{
			Payload: &zepb.SessionClientMessage_Signal{
				Signal: &zepb.SessionSignal{Signal: "USR1"},
			},
		}))
		require.NoError(t, stream.Send(&zepb.SessionClientMessage{
			Payload: &zepb.SessionClientMessage_Input{
				Input: &zepb.SessionInput{Data: []byte("hello\n")},
			},
		}))
		require.NoError(t, stream.Send(&zepb.SessionClientMessage{
			Payload: &zepb.SessionClientMessage_Input{
				Input: &zepb.SessionInput{Eof: true},
			},
		}))

		var gotOutput []byte
		var exit *zepb.SessionExit
		for {
			msg, recvErr := stream.Recv()
			require.NoError(t, recvErr)
			switch payload := msg.GetPayload().(type) {
			case *zepb.SessionServerMessage_Output:
				assert.Equal(t, "pty", payload.Output.GetStream())
				gotOutput = append(gotOutput, payload.Output.GetData()...)
			case *zepb.SessionServerMessage_Exit:
				exit = payload.Exit
			default:
				t.Fatalf("unexpected server frame %T", payload)
			}
			if exit != nil {
				break
			}
		}
		require.NoError(t, stream.CloseSend())

		assert.Equal(t, "echo:hello\n", string(gotOutput))
		require.NotNil(t, exit.ExitStatus)
		assert.Equal(t, int32(3), exit.GetExitStatus())
		assert.Equal(t, "exited", exit.GetReason())
		assert.Empty(t, exit.GetSignal())
		assert.Empty(t, exit.GetError())

		gotMu.Lock()
		defer gotMu.Unlock()
		assert.Equal(t, "request container shell name web", gotCommand)
		require.NotNil(t, gotTerm)
		assert.Equal(t, "xterm-256color", gotTerm.Term)
		assert.Equal(t, 80, gotTerm.Cols)
		assert.Equal(t, 24, gotTerm.Rows)
		require.NotNil(t, gotHandle)

		gotHandle.mu.Lock()
		defer gotHandle.mu.Unlock()
		assert.Equal(t, []byte("hello\n"), gotHandle.input)
		assert.True(t, gotHandle.inputClosed)
		assert.Equal(t, 120, gotHandle.resizedCols)
		assert.Equal(t, 40, gotHandle.resizedRows)
		assert.Equal(t, []string{"USR1"}, gotHandle.signals)
	})

	t.Run("non-terminal distinguishes stdout and stderr", func(t *testing.T) {
		engine := testEngine()
		engine.SetSessionOpener(func(
			_ context.Context,
			_ api.CallerIdentity,
			_ string,
			term *api.SessionTerminal,
			output api.SessionOutputFunc,
		) (api.SessionHandle, error) {
			assert.Nil(t, term)
			handle := newFakeSessionHandle("sess-2", api.SessionLimits{
				IdleTimeout:     time.Minute,
				AbsoluteTimeout: time.Hour,
			}, output)
			go func() {
				_ = output("stdout", []byte("out"))
				_ = output("stderr", []byte("err"))
				handle.finish(api.SessionExit{
					ExitStatus:    0,
					HasExitStatus: true,
					Reason:        "exited",
				})
			}()
			return handle, nil
		})

		client := startInMemorySessionServer(t, engine)
		stream, err := client.Session(sessionAuthContext(t))
		require.NoError(t, err)
		require.NoError(t, stream.Send(&zepb.SessionClientMessage{
			Payload: &zepb.SessionClientMessage_Open{
				Open: &zepb.SessionOpenRequest{Command: "request container shell name web"},
			},
		}))

		first, err := stream.Recv()
		require.NoError(t, err)
		require.NotNil(t, first.GetOpened())

		streams := make(map[string]string)
		var exit *zepb.SessionExit
		for exit == nil {
			msg, recvErr := stream.Recv()
			require.NoError(t, recvErr)
			switch payload := msg.GetPayload().(type) {
			case *zepb.SessionServerMessage_Output:
				streams[payload.Output.GetStream()] += string(payload.Output.GetData())
			case *zepb.SessionServerMessage_Exit:
				exit = payload.Exit
			default:
				t.Fatalf("unexpected server frame %T", payload)
			}
		}
		require.NoError(t, stream.CloseSend())
		assert.Equal(t, "out", streams["stdout"])
		assert.Equal(t, "err", streams["stderr"])
		require.NotNil(t, exit.ExitStatus)
		assert.Equal(t, int32(0), exit.GetExitStatus())
	})

	t.Run("client EOF closes active session", func(t *testing.T) {
		var (
			gotMu     sync.Mutex
			gotHandle *fakeSessionHandle
		)
		engine := testEngine()
		engine.SetSessionOpener(func(
			_ context.Context,
			_ api.CallerIdentity,
			_ string,
			_ *api.SessionTerminal,
			output api.SessionOutputFunc,
		) (api.SessionHandle, error) {
			handle := newFakeSessionHandle("sess-3", api.SessionLimits{
				IdleTimeout:     time.Minute,
				AbsoluteTimeout: time.Hour,
			}, output)
			gotMu.Lock()
			gotHandle = handle
			gotMu.Unlock()
			return handle, nil
		})

		client := startInMemorySessionServer(t, engine)
		stream, err := client.Session(sessionAuthContext(t))
		require.NoError(t, err)
		require.NoError(t, stream.Send(&zepb.SessionClientMessage{
			Payload: &zepb.SessionClientMessage_Open{
				Open: &zepb.SessionOpenRequest{Command: "request container shell name web"},
			},
		}))
		first, err := stream.Recv()
		require.NoError(t, err)
		require.NotNil(t, first.GetOpened())

		require.NoError(t, stream.CloseSend())
		exitMsg, err := stream.Recv()
		require.NoError(t, err)
		require.NotNil(t, exitMsg.GetExit())
		assert.Equal(t, sessionEndClientClosed, exitMsg.GetExit().GetReason())

		gotMu.Lock()
		defer gotMu.Unlock()
		require.NotNil(t, gotHandle)
		gotHandle.mu.Lock()
		defer gotHandle.mu.Unlock()
		assert.Equal(t, sessionEndClientClosed, gotHandle.closeReason)
	})
}

// VALIDATES: first frame on ZeService.Session must be a valid open message.
// PREVENTS: opening sessions or invoking SessionOpener from non-open frames or empty streams.
func TestGRPCSessionRefusesNonOpenFirstFrame(t *testing.T) {
	called := false
	engine := testEngine()
	engine.SetSessionOpener(func(
		_ context.Context,
		_ api.CallerIdentity,
		_ string,
		_ *api.SessionTerminal,
		_ api.SessionOutputFunc,
	) (api.SessionHandle, error) {
		called = true
		return nil, errors.New("should not be called")
	})
	client := startInMemorySessionServer(t, engine)

	cases := []struct {
		name string
		send *zepb.SessionClientMessage
	}{
		{
			name: "input before open",
			send: &zepb.SessionClientMessage{
				Payload: &zepb.SessionClientMessage_Input{
					Input: &zepb.SessionInput{Data: []byte("early")},
				},
			},
		},
		{
			name: "empty payload",
			send: &zepb.SessionClientMessage{},
		},
		{
			name: "empty command",
			send: &zepb.SessionClientMessage{
				Payload: &zepb.SessionClientMessage_Open{
					Open: &zepb.SessionOpenRequest{Command: ""},
				},
			},
		},
		{
			name: "EOF without frame",
			send: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stream, err := client.Session(sessionAuthContext(t))
			require.NoError(t, err)
			if tc.send != nil {
				require.NoError(t, stream.Send(tc.send))
			}
			require.NoError(t, stream.CloseSend())
			_, recvErr := stream.Recv()
			require.Error(t, recvErr)
			assert.Equal(t, codes.InvalidArgument, status.Code(recvErr))
		})
	}
	assert.False(t, called, "SessionOpener must not run when the first frame is invalid")
}
