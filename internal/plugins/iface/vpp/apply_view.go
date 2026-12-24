// Design: docs/research/vpp-deployment-reference.md -- a commit fails on the first answer VPP does not give
// Overview: ifacevpp.go -- vppBackendImpl and backendState, which a view shares
// Related: channels.go -- the channels that carry the requests of a view
// Related: lcp_query.go -- readLCP, whose streams go through the view too
//
// Several reads of this backend log their error or drop it, so a commit can
// succeed although VPP left a request unanswered. A view sees every request of
// one step of a commit, keeps the first one that got no answer, and sends no
// request after it. `show` and the monitor use the backend itself, so what they
// miss fails no commit.

package ifacevpp

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"go.fd.io/govpp/api"

	"github.com/ze-software/ze/internal/component/iface"
)

// commitView is the iface.CommitView of this backend: a handle on its state
// whose requests all go through one commitChannel.
type commitView struct {
	*vppBackendImpl
	requests *commitChannel
}

var (
	_ iface.CommitViewBackend = (*vppBackendImpl)(nil)
	_ iface.CommitView        = (*commitView)(nil)
)

// errViewClosed answers a request on a view whose step has ended.
var errViewClosed = errors.New("ifacevpp: this step of the commit has ended")

// errChannelSetMissing answers a view of a backend that was given a channel of
// another kind, which only a test does.
var errChannelSetMissing = errors.New("ifacevpp: BUG: a commit view needs a channel set")

// OpenCommitView implements iface.CommitViewBackend. When VPP is connected, the
// view holds on to that connection from here.
func (b *vppBackendImpl) OpenCommitView() iface.CommitView {
	requests := &commitChannel{base: b.shared()}
	requests.pin()
	handle := &vppBackendImpl{backendState: b.backendState, ch: requests, view: requests}
	return &commitView{vppBackendImpl: handle, requests: requests}
}

// Close ends the view. The backend it was opened from stays open.
func (v *commitView) Close() error {
	v.requests.Close()
	return nil
}

// MissingAnswer implements iface.CommitView.
func (v *commitView) MissingAnswer() error {
	v.requests.mu.Lock()
	defer v.requests.mu.Unlock()
	return v.requests.kept
}

// BeginUndo implements iface.CommitView.
func (v *commitView) BeginUndo() bool { return v.requests.beginUndo() }

// commitChannel sends the requests of one view on the channels of its backend.
// It is safe for concurrent use.
type commitChannel struct {
	base *vppBackendImpl

	mu     sync.Mutex
	kept   error // the first request that got no answer or could not be sent
	closed bool
	undo   bool // every request is sent, whatever kept holds
	// bound says that the view works on the connection called generation.
	bound      bool
	generation uint64
}

var _ api.Channel = (*commitChannel)(nil)

// pin binds the view to the connection in use, when there is one to the process
// this backend programmed. Without one, the first request decides.
func (c *commitChannel) pin() {
	set, err := c.base.channels()
	if err != nil {
		return // No connection yet, or a closed backend: the first request says which.
	}
	generation, err := set.connection()
	if err != nil {
		return // The first request finds the connection, or keeps the error.
	}
	if !c.base.programmed(generation) {
		return // A new VPP process: the first request is refused.
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bound, c.generation = true, generation
}

// refusal answers the error that keeps the view from sending anything.
func (c *commitChannel) refusal() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refusalLocked()
}

func (c *commitChannel) refusalLocked() error {
	if c.closed {
		return errViewClosed
	}
	if c.undo {
		return nil
	}
	return c.kept
}

// allow says whether the view can send a request on the connection called
// generation, and binds the view to it.
func (c *commitChannel) allow(generation uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.refusalLocked(); err != nil {
		return err
	}
	if c.bound && c.generation == generation {
		return nil
	}
	if c.bound && !c.undo {
		return fmt.Errorf("ifacevpp: Ze connected to VPP again during this step of the commit: %w", iface.ErrBackendNotConnected)
	}
	if !c.base.programmed(generation) {
		return fmt.Errorf("ifacevpp: VPP restarted, and holds none of the interfaces this step of the commit works on: %w", iface.ErrBackendNotConnected)
	}
	c.bound, c.generation = true, generation
	return nil
}

// connect answers the channels of the backend and the connection that the view
// can use now.
func (c *commitChannel) connect() (*channelSet, uint64, error) {
	if err := c.refusal(); err != nil {
		return nil, 0, err
	}
	set, err := c.base.channels()
	if err != nil {
		return nil, 0, c.fail(err)
	}
	generation, err := set.connection()
	if err != nil {
		return nil, 0, c.fail(err)
	}
	if err := c.allow(generation); err != nil {
		return nil, 0, c.fail(err)
	}
	return set, generation, nil
}

// fail keeps err when it is the first missing answer or missing connection of
// the view, and answers it. It answers nil for nil.
func (c *commitChannel) fail(err error) error {
	if errors.Is(err, errBackendClosed) && !errors.Is(err, iface.ErrBackendNotConnected) {
		err = fmt.Errorf("%w: %w", iface.ErrBackendNotConnected, err)
	}
	if !unanswered(err) {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.kept == nil {
		c.kept = err
	}
	return err
}

// beginUndo opens the view for the undo of its step, and reports whether the
// VPP connected now can hold something of that step.
func (c *commitChannel) beginUndo() bool {
	c.mu.Lock()
	c.kept, c.closed, c.undo = nil, false, true
	bound, own := c.bound, c.generation
	c.mu.Unlock()

	set, err := c.base.channels()
	// refuse-by-default: guards BeginUndo -- nothing says that VPP restarted, and each request of the undo answers why it fails
	if err != nil {
		return true
	}
	generation, err := set.connection()
	// refuse-by-default: guards BeginUndo -- the same process can still come back, and until then each request of the undo fails
	if err != nil {
		return true
	}
	if bound && own == generation {
		return true
	}
	return c.base.programmed(generation)
}

// SendRequest implements api.Channel.
func (c *commitChannel) SendRequest(msg api.Message) api.RequestCtx {
	set, _, err := c.connect()
	if err != nil {
		return unsentRequest{err: err}
	}
	return &viewRequest{view: c, reply: set.sendRequest(msg, c.allow)}
}

// SendMultiRequest implements api.Channel.
func (c *commitChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	set, _, err := c.connect()
	if err != nil {
		return unsentDump{err: err}
	}
	return &viewDump{view: c, replies: set.sendDump(msg, c.allow)}
}

// SubscribeNotification implements api.Channel.
func (c *commitChannel) SubscribeNotification(notify chan api.Message, event api.Message) (api.SubscriptionCtx, error) {
	set, _, err := c.connect()
	if err != nil {
		return nil, err
	}
	return set.SubscribeNotification(notify, event)
}

// CheckCompatiblity implements api.Channel. VPP receives nothing for it.
func (c *commitChannel) CheckCompatiblity(msgs ...api.Message) error {
	set, _, err := c.connect()
	if err != nil {
		return err
	}
	return set.CheckCompatiblity(msgs...)
}

// SetReplyTimeout implements api.Channel. The connector sets the limit on each
// channel, so a view has none of its own.
func (c *commitChannel) SetReplyTimeout(time.Duration) {}

// Close ends the view, and closes no channel of the backend.
func (c *commitChannel) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.undo = false
}

// viewRequest is one request of a view.
type viewRequest struct {
	view  *commitChannel
	reply api.RequestCtx
}

func (r *viewRequest) ReceiveReply(msg api.Message) error {
	return r.view.fail(r.reply.ReceiveReply(msg))
}

// viewDump is one dump of a view. The caller MUST call ReceiveReply until it
// answers true or an error, which ends the dump.
type viewDump struct {
	view    *commitChannel
	replies api.MultiRequestCtx
}

func (d *viewDump) ReceiveReply(msg api.Message) (bool, error) {
	last, err := d.replies.ReceiveReply(msg)
	return last, d.view.fail(err)
}

// unanswered reports whether err says that VPP gave no answer, because it stayed
// silent or because there is no connection to it.
func unanswered(err error) bool {
	return errors.Is(err, iface.ErrBackendTimeout) || errors.Is(err, iface.ErrBackendNotConnected)
}

// shared answers the handle that is no view: the one whose channel is the
// channel set, and which lives as long as the backend.
func (b *vppBackendImpl) shared() *vppBackendImpl {
	if b.view != nil {
		return b.view.base
	}
	return b
}

// keep gives err to the view of this handle, if it is one, and answers it.
func (b *vppBackendImpl) keep(err error) error {
	if b.view == nil {
		return err
	}
	return b.view.fail(err)
}

// channels answers the channel set of the backend, or iface.ErrBackendNotReady
// when it never had a connection. b MUST be the shared handle.
func (b *vppBackendImpl) channels() (*channelSet, error) {
	b.chMu.Lock()
	defer b.chMu.Unlock()
	if b.closed {
		return nil, errBackendClosed
	}
	if b.ch == nil {
		return nil, fmt.Errorf("ifacevpp: no channel to VPP yet: %w", iface.ErrBackendNotReady)
	}
	set, ok := b.ch.(*channelSet)
	if !ok {
		return nil, errChannelSetMissing
	}
	return set, nil
}

// programmed reports whether the connection called generation reaches the VPP
// process that this backend programmed. The connection it started on does, also
// when nothing can identify the process.
func (b *vppBackendImpl) programmed(generation uint64) bool {
	b.chMu.Lock()
	first := b.firstGeneration == generation
	b.chMu.Unlock()
	return first || !b.DataplaneRestarted()
}
