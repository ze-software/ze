// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the bound on each VPP reply
// Related: register.go -- openFibVPPWriterOn, which sets the bound on the writer's channel
// Related: route_failure.go -- what the writer records when a reply does not come

package fibvpp

import (
	"errors"
	"fmt"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/core/env"
)

const (
	// replyTimeoutDefault bounds the wait for one VPP binary-API reply. The
	// default of govpp is 0, which means no bound: the writer waits for each
	// reply under the lifecycle lock, so one lost reply would stop every route,
	// `show fib vpp` and the next reconnect until Ze restarts.
	replyTimeoutDefault = 10 * time.Second
	// replyTimeoutMin is the floor. Zero is not accepted, because it is how
	// govpp spells "no bound".
	replyTimeoutMin = 1 * time.Second
	// replyTimeoutMax is the ceiling the firewall and traffic VPP backends use.
	replyTimeoutMax = 60 * time.Second
)

const replyTimeoutKey = "ze.fib.vpp.reply-timeout"

var _ = env.MustRegister(env.EnvEntry{
	Key:     replyTimeoutKey,
	Type:    "duration",
	Default: "10s",
	Description: "Bound on each VPP binary-API reply fib-vpp waits for, from 1s to 60s; " +
		"a silent VPP fails the call instead of stopping route programming",
})

// vppReplyTimeout returns the bound, held between replyTimeoutMin and
// replyTimeoutMax. A value outside that range is moved to the nearest end and
// never removes the bound. Safe for concurrent use.
func vppReplyTimeout() time.Duration {
	return min(max(env.GetDuration(replyTimeoutKey, replyTimeoutDefault), replyTimeoutMin), replyTimeoutMax)
}

var (
	// errVPPMutationUncertain marks a mutation whose answer is missing or cannot
	// be read, so Ze does not know if VPP made the change. A refusal is an answer
	// and never carries it.
	errVPPMutationUncertain = errors.New("VPP mutation result is uncertain")
	// errConnectionLost marks a request the writer did not send, because the
	// connection it opened on is gone. VPP did not make the change.
	errConnectionLost = errors.New("VPP did not answer and its connection is gone, so Ze did not send this request")
)

// mutationError says what err, the answer to a request that changes VPP, means
// for that change. op names the request. GoVPP returns the refusal of VPP, the
// non-zero retval of a reply, as an api.VPPApiError.
//
// REQUIRES: err is not nil.
func mutationError(op string, err error) error {
	if refusal, refused := errors.AsType[api.VPPApiError](err); refused {
		return fmt.Errorf("%s retval=%d: %w", op, int32(refusal), err)
	}
	if errors.Is(err, errConnectionLost) {
		return fmt.Errorf("%s: %w", op, err)
	}
	return fmt.Errorf("%s: %w: %w", op, errVPPMutationUncertain, err)
}

// writerChannel is the GoVPP channel of one writer, or of one drift check of it.
// Every request of the writer goes through one, so it is the one place that counts
// a missing reply. It also
// sends nothing once the connection is gone: GoVPP does not notice that, and
// each request would wait for the whole bound. NOT safe for concurrent use: the
// writer serializes its requests.
type writerChannel struct {
	api.Channel
	lost func() bool
}

// newWriterChannel binds ch to lost, which reports whether the connection ch
// belongs to is gone.
func newWriterChannel(ch api.Channel, lost func() bool) *writerChannel {
	return &writerChannel{Channel: ch, lost: lost}
}

// connectionEpoch is the part of the VPP connector that names its connection:
// a number that changes when the connection is lost or made again, or an error
// while there is none.
type connectionEpoch interface {
	ConnectionGeneration() (uint64, error)
}

// connectionLostSince reports, each time it is called, whether the connection
// numbered generation is gone. A connector that has connected again has another
// connection, so the one of the writer is gone then too.
func connectionLostSince(connector connectionEpoch, generation uint64) func() bool {
	return func() bool {
		current, err := connector.ConnectionGeneration()
		if err != nil {
			return true
		}
		return current != generation
	}
}

// SendRequest sends msg, or answers errConnectionLost when the connection is gone.
func (c *writerChannel) SendRequest(msg api.Message) api.RequestCtx {
	if c.lost() {
		return unsentRequest{}
	}
	return writerRequest{ctx: c.Channel.SendRequest(msg)}
}

// SendMultiRequest is SendRequest for a dump.
func (c *writerChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	if c.lost() {
		return unsentDump{}
	}
	return writerDump{ctx: c.Channel.SendMultiRequest(msg)}
}

// writerRequest is one request VPP was sent.
type writerRequest struct{ ctx api.RequestCtx }

func (r writerRequest) ReceiveReply(reply api.Message) error {
	err := r.ctx.ReceiveReply(reply)
	countReplyTimeout(err)
	return err
}

// writerDump is one dump VPP was sent.
type writerDump struct{ ctx api.MultiRequestCtx }

func (d writerDump) ReceiveReply(details api.Message) (bool, error) {
	last, err := d.ctx.ReceiveReply(details)
	countReplyTimeout(err)
	return last, err
}

// unsentRequest answers a request that was not sent.
type unsentRequest struct{}

func (unsentRequest) ReceiveReply(api.Message) error { return errConnectionLost }

// unsentDump answers a dump that was not sent.
type unsentDump struct{}

func (unsentDump) ReceiveReply(api.Message) (bool, error) { return false, errConnectionLost }

// countReplyTimeout counts err when it says that VPP left a request unanswered.
func countReplyTimeout(err error) {
	if !errors.Is(err, core.ErrReplyTimeout) {
		return
	}
	if m := fibVPPMetricsPtr.Load(); m != nil {
		m.replyTimeouts.Inc()
	}
}
