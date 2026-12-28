// Design: docs/architecture/fleet-config.md -- a first start whose hub has no configuration for it
// Related: client_wait.go -- the same answer for a device that runs a configuration, and its words
// Related: client.go -- startSessionHeartbeat and FetchConfig, which the wait uses as a running client does
// Related: reconnect.go -- the delay between two connections

package managed

import (
	"context"
	"fmt"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// firstWaitWhy is what the device does while it waits, for the operator who
// reads the notice at its console.
const firstWaitWhy = "this device has nothing to start from, so it stays connected, waits, " +
	"and starts by itself when its hub has a configuration for it"

// FirstSession is one authenticated session of a first start with its hub.
// Close ends it and MUST be safe to call once Conn is already closed.
type FirstSession struct {
	Conn  *rpc.MuxConn
	Close func()
}

// FirstWait is the wait of a device that has no configuration yet and whose
// hub answered that it has none for it. It writes nothing, starts nothing and
// sends no report and no acknowledgement: the caller starts the device with the
// answer that ends the wait.
//
// Connect, Say and Lost MUST be set. They are called one at a time, from the
// goroutine that runs Run.
type FirstWait struct {
	Name   string // Client name.
	Server string // Hub address, which the fix of a notice names.
	// Connect opens and authenticates a new session. It MUST end when ctx does.
	Connect func(ctx context.Context) (FirstSession, error)
	// Say tells the operator why the device waits and what to run on the hub.
	// It is called once for each reason and label of a session.
	Say func(notice *opererr.Error)
	// Lost tells the operator that a session ended, or that a connection
	// failed, and after which delay the device connects again.
	Lost func(cause error, delay time.Duration)

	// pingInterval overrides heartbeatInterval and backoff the delays of
	// newHubBackoff. Zero outside tests.
	pingInterval time.Duration
	backoff      *Backoff
}

// Run waits in session, whose first fetch the hub answered with answer, and
// returns the first answer that is not no-config. The caller MUST check that
// answer as it checks any first fetch: Run does not look inside it. Run closes
// every session, the one it was given included.
//
// The wait has no bound of its own: the hub's operator decides when the device
// gets a configuration. Only an answer of the hub or the end of ctx ends it,
// and Run then returns ctx's error. A session that ends, for any cause, is
// replaced after the delay a running client uses.
func (w *FirstWait) Run(ctx context.Context, session FirstSession, answer fleet.ConfigFetchResponse) (fleet.ConfigFetchResponse, error) {
	if w.backoff == nil {
		w.backoff = newHubBackoff()
	}
	cfg := &ClientConfig{Name: w.Name, Server: w.Server, pingInterval: w.pingInterval, backoff: w.backoff}
	for {
		given, cause := w.waitIn(ctx, cfg, session, answer)
		if cause == nil {
			return given, nil
		}
		var err error
		session, answer, err = w.reconnect(ctx, cfg, cause)
		if err != nil {
			return fleet.ConfigFetchResponse{}, err
		}
	}
}

// waitIn waits in one session. It returns the hub's first answer that is not
// no-config, answer itself included, or why the session ended without one. It
// closes the session.
func (w *FirstWait) waitIn(ctx context.Context, cfg *ClientConfig, session FirstSession, answer fleet.ConfigFetchResponse) (fleet.ConfigFetchResponse, error) {
	defer session.Close()
	if answer.Status != fleet.FetchStatusNoConfig {
		return answer, nil
	}
	mc := session.Conn
	cfg.initChainRuntime()
	// The next session says again why the device waits.
	defer cfg.chain().endWait()
	w.say(cfg, answer)

	// No drift channel: a device with no configuration has none to resync.
	dead, stopHeartbeat := startSessionHeartbeat(ctx, mc, cfg, nil)
	defer stopHeartbeat()

	for {
		select {
		case req, ok := <-mc.Requests():
			if !ok {
				return fleet.ConfigFetchResponse{}, errConnectionClosed
			}
			next, fetched, err := answerWhileWaiting(ctx, mc, cfg, req)
			if err != nil {
				return fleet.ConfigFetchResponse{}, err
			}
			if !fetched {
				continue
			}
			if next.Status != fleet.FetchStatusNoConfig {
				return next, nil
			}
			w.say(cfg, next)
		case <-dead:
			return fleet.ConfigFetchResponse{}, errHeartbeatTimeout
		case <-mc.Done():
			return fleet.ConfigFetchResponse{}, errConnectionClosed
		case <-ctx.Done():
			return fleet.ConfigFetchResponse{}, ctx.Err()
		}
	}
}

// answerWhileWaiting serves one request of the hub. A config-changed makes the
// device fetch: resp is then the answer of that fetch, and fetched is true. For
// every other request fetched is false: a ping is answered, and any other verb
// is refused as a running client refuses one it does not serve. That includes
// relay-command, because a device that waits runs no command for its hub.
//
// A fetch that gets no answer is an error, which ends the session: the hub
// announced something, and nothing else would make the device fetch it.
func answerWhileWaiting(ctx context.Context, mc *rpc.MuxConn, cfg *ClientConfig, req *rpc.Request) (resp fleet.ConfigFetchResponse, fetched bool, err error) {
	if req.Method == fleet.VerbPing {
		_ = mc.SendResult(ctx, req.ID, fleet.ManagedReply{})
		return resp, false, nil
	}
	if req.Method != fleet.VerbConfigChanged {
		refuseUnknownMethod(ctx, mc, req)
		return resp, false, nil
	}
	_ = mc.SendResult(ctx, req.ID, fleet.ManagedReply{})
	resp, err = FetchConfig(ctx, mc, "")
	if err != nil {
		return resp, false, fmt.Errorf("%w: %w", errNoticeUnanswered, err)
	}
	cfg.fetchAnswered()
	return resp, true, nil
}

// reconnect opens the next session after one ended for cause, and makes its
// first fetch. It tries until the hub answers a fetch, with a delay that grows
// up to a minute, and returns an error only when ctx ended. A hub that refuses
// the login or presents a certificate the device cannot verify is tried again
// too: it admitted this device before, and its operator can correct it.
func (w *FirstWait) reconnect(ctx context.Context, cfg *ClientConfig, cause error) (FirstSession, fleet.ConfigFetchResponse, error) {
	for {
		if err := ctx.Err(); err != nil {
			return FirstSession{}, fleet.ConfigFetchResponse{}, err
		}
		delay := w.backoff.Next()
		w.Lost(cause, delay)
		if !waitBackoff(ctx, delay) {
			return FirstSession{}, fleet.ConfigFetchResponse{}, ctx.Err()
		}
		session, err := w.Connect(ctx)
		if err != nil {
			cause = err
			continue
		}
		resp, err := FetchConfig(ctx, session.Conn, "")
		if err != nil {
			session.Close()
			cause = err
			continue
		}
		cfg.fetchAnswered()
		return session, resp, nil
	}
}

// say tells the operator why the device waits. The same reason and label again
// in one session says nothing: only a change is news.
func (w *FirstWait) say(cfg *ClientConfig, answer fleet.ConfigFetchResponse) {
	wait, text := configWaitOf(answer)
	if !cfg.chain().startWait(wait) {
		return
	}
	w.Say(opererr.New(wait.problem(text), firstWaitWhy, configWaitFix(w.Server)))
}
