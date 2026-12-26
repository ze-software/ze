// Design: docs/architecture/appliance/self-update.md -- the update server under the daemon
// Related: serve.go -- the content the server answers, and the foreground `ze update serve`

package cmd

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// updateServeShutdownMax bounds how long stop lets requests in flight finish
// before it closes their connections.
const updateServeShutdownMax = 5 * time.Second

// updateServer is the daemon's one update server. A daemon runs at most one,
// so a second `update serve start` is refused rather than given a port of
// its own.
var updateServer updateServeOwner

// updateServeOwner owns the update server a daemon runs, and through it the
// server's one goroutine. start opens the listener, registers the server's end
// with the daemon's stop, and starts the goroutine; stop shuts the server down
// and MUST return only after that goroutine ended, which it does by waiting on
// the listener's done channel. A daemon stop ends the server the same way, so
// the goroutine never outlives the daemon that started it. pause toggles the
// held pause the server reads on every request. Safe for concurrent use.
type updateServeOwner struct {
	mu      sync.Mutex
	running *updateServeListener
}

// updateServeListener is one running server. serve is its goroutine, and it
// closes done when Serve returns, so a closed done means no goroutine is left.
type updateServeListener struct {
	srv      *http.Server
	addr     string
	paused   atomic.Bool
	done     chan struct{}
	withdraw func() // removes the daemon-stop hook start registered
}

// daemonStop registers fn to run when the daemon stops, and answers the
// function that withdraws it. The daemon's is (*pluginserver.Server).OnStop,
// which runs fn inside the daemon's ordered shutdown and waits for it.
type daemonStop func(fn func() error) (func(), error)

// serve runs the server until Shutdown or Close ends it, then closes done.
// It MUST be the only goroutine started for the listener (start does).
func (l *updateServeListener) serve(ln net.Listener) {
	defer close(l.done)
	l.srv.Serve(ln) //nolint:errcheck // Serve always answers an error; ErrServerClosed is stop's own, and any other ends the server, which stop then reports as stopped
}

// ended reports whether serve has returned, read from done, so an answer that
// says stopped states what the goroutine did rather than what stop intended.
func (l *updateServeListener) ended() bool {
	select {
	case <-l.done:
		return true
	default:
		return false
	}
}

// updateServeState is what each lifecycle command answers.
type updateServeState struct {
	plugin.DataMarker
	Listen  string `json:"listen"`
	Paused  bool   `json:"paused"`
	Stopped bool   `json:"stopped,omitempty"`
}

// start opens listen and serves archivePath (or the default payload — a
// discovered <exec>.tar.gz release archive or the running binary — when
// archivePath is empty). The listener is opened before start returns, so the
// address it answers already accepts connections, the bound port included when
// listen asked for port 0. The server's end is registered with onStop before
// its goroutine starts, so a daemon that refuses the hook (it is already
// stopping) starts no server.
func (o *updateServeOwner) start(ctx context.Context, listen, archivePath string, onStop daemonStop) (updateServeState, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.running != nil {
		var tb textbuf.Buffer
		return updateServeState{}, errors.New(tb.Str("an update server already listens on ").Str(o.running.addr).
			Str(", and a daemon runs one at a time: stop it first with 'update serve stop'").String())
	}

	if err := validateUpdateServeListenFor(listen, true); err != nil {
		return updateServeState{}, err
	}

	content, err := newUpdateServeContentForArchive(archivePath)
	if err != nil {
		return updateServeState{}, err
	}

	ln, err := network.Listen(ctx, "tcp", listen)
	if err != nil {
		if _, isOpErr := errors.AsType[*opererr.Error](err); isOpErr {
			return updateServeState{}, err
		}
		var tb textbuf.Buffer
		return updateServeState{}, errors.New(tb.Str("cannot listen on ").Str(listen).Str(": ").Str(err.Error()).
			Str(": name a free address with 'update serve start listen <address:port>'").String())
	}

	l := &updateServeListener{addr: ln.Addr().String(), done: make(chan struct{})}
	l.srv = &http.Server{
		Handler:           content.handler(l.paused.Load),
		ReadHeaderTimeout: 5 * time.Second,
	}
	withdraw, err := onStop(func() error { return o.endWithDaemon(l) })
	if err != nil {
		return updateServeState{}, errors.Join(err, ln.Close())
	}
	l.withdraw = withdraw
	go l.serve(ln)
	o.running = l
	return updateServeState{Listen: l.addr}, nil
}

// stop ends the running server and returns once its goroutine has ended.
func (o *updateServeOwner) stop() (updateServeState, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	l := o.running
	if l == nil {
		return updateServeState{}, errNoUpdateServer
	}
	err := o.shutdown(l)
	return updateServeState{Listen: l.addr, Paused: l.paused.Load(), Stopped: l.ended()}, err
}

// endWithDaemon is the daemon-stop hook start registers: it ends l when l is
// still the running server, and returns once l's goroutine has ended. An
// operator's stop that ran first already ended l and withdrew this hook, so
// finding another server (or none) means there is nothing of l's left to end.
func (o *updateServeOwner) endWithDaemon(l *updateServeListener) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.running != l {
		return nil
	}
	return o.shutdown(l)
}

// shutdown ends l, waits for its goroutine, withdraws its daemon-stop hook
// and clears the running slot. It retains graceful and forced-close failures.
// The caller MUST hold o.mu.
func (o *updateServeOwner) shutdown(l *updateServeListener) error {
	ctx, cancel := context.WithTimeout(context.Background(), updateServeShutdownMax)
	defer cancel()
	err := l.srv.Shutdown(ctx)
	if err != nil {
		// Requests still in flight at the bound: their connections are closed.
		err = errors.Join(err, l.srv.Close())
	}
	<-l.done
	l.withdraw()
	o.running = nil
	if err != nil {
		return opererr.Wrap(err, "the update server could not stop cleanly",
			"a listener or download failed to finish cleanup", "ze doctor")
	}
	return nil
}

// pause toggles the held pause, as SIGUSR1 does for the foreground server.
func (o *updateServeOwner) pause() (updateServeState, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	l := o.running
	if l == nil {
		return updateServeState{}, errNoUpdateServer
	}
	state := !l.paused.Load()
	l.paused.Store(state)
	return updateServeState{Listen: l.addr, Paused: state}, nil
}

// updateServeStatus is what `update serve` answers: whether the daemon's
// update server runs, and when it does, its address and pause.
type updateServeStatus struct {
	plugin.DataMarker
	Running bool   `json:"running"`
	Listen  string `json:"listen,omitempty"`
	Paused  bool   `json:"paused"`
}

// status reports the daemon's update server. Running is read from the
// server's goroutine, so a server whose Serve ended on its own reads as not
// running even before stop clears the slot.
func (o *updateServeOwner) status() updateServeStatus {
	o.mu.Lock()
	defer o.mu.Unlock()

	l := o.running
	// refuse-by-default: guards updateServeOwner -- a nil running slot is the no-server state stop and a fresh daemon leave, and the answer names it as running false
	if l == nil {
		return updateServeStatus{}
	}
	return updateServeStatus{Running: !l.ended(), Listen: l.addr, Paused: l.paused.Load()}
}

var errNoUpdateServer = errors.New("no update server is running: start one with 'update serve start'")

// handleUpdateServeStart answers `update serve start [listen <host:port>] [archive <path>]`.
func handleUpdateServeStart(ctx *plugindispatch.CommandContext, args command.ValidatedArgs) (*plugin.Response, error) {
	listen, found := args.Value("listen")
	if !found {
		listen = updateServeListenDefault
	}
	archivePath, _ := args.Value("archive")
	if ctx == nil {
		return updateServeResponse(updateServeState{}, errNoDaemonOwner)
	}
	if ctx.Server == nil {
		return updateServeResponse(updateServeState{}, errNoDaemonOwner)
	}
	return updateServeResponse(updateServer.start(reqCtx(ctx), listen, archivePath, ctx.Server.OnStop))
}

// errNoDaemonOwner refuses a start no daemon server dispatched: nothing would
// end the update server when the daemon stops.
var errNoDaemonOwner = errors.New("update serve start reached no daemon, so nothing would stop the server it starts: " +
	"run it through the daemon ('ze cli -c \"update serve start\"'), or run 'ze update serve --listen <host:port>' in the foreground")

// handleUpdateServe answers `update serve`, the daemon's form of the
// foreground `ze update serve`: the status of the server the daemon runs,
// as data. It starts nothing: `update serve start` does.
func handleUpdateServe(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return &plugin.Response{Status: plugin.StatusDone, Data: updateServer.status()}, nil
}

// handleUpdateServeStop answers `update serve stop`.
func handleUpdateServeStop(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return updateServeResponse(updateServer.stop())
}

// handleUpdateServePause answers `update serve pause`.
func handleUpdateServePause(_ *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return updateServeResponse(updateServer.pause())
}

// updateServeResponse answers a lifecycle command's state, or its refusal.
func updateServeResponse(state updateServeState, err error) (*plugin.Response, error) {
	if err != nil {
		if opErr, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(opErr), nil
		}
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // the refusal travels in the Response, the dispatch succeeded
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: state}, nil
}
