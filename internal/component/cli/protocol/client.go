// Design: docs/architecture/api/ipc_protocol.md -- ze-cli transport-agnostic ClientSession.
// Related: session.go -- shared protocol types and constants.
// Related: codec.go -- bounded frame encoding and decoding.
// Related: delta.go -- applies config tree deltas to local candidate mirror.
// Related: stream.go -- ClientStream bounded receiver queues.

package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/version"
)

type callResult struct {
	payload json.RawMessage
	err     error
}

type pendingCall struct {
	ch   chan callResult
	onOK func(json.RawMessage) error
}

// ClientSession owns one client-side ze-cli protocol loop over a bidirectional
// stream, multiplexing correlated #<id> requests and !<sid> push streams.
//
// Safe for concurrent use across goroutines; caller MUST call Close when done.
type ClientSession struct {
	rw          io.ReadWriteCloser
	reader      *FrameReader
	writeMu     sync.Mutex
	pendingMu   sync.Mutex
	pending     map[uint64]*pendingCall
	nextID      uint64
	streamsMu   sync.Mutex
	streams     map[uint64]*ClientStream
	gzipEnabled atomic.Bool

	configMu          sync.Mutex
	configLines       []string
	configGen         uint64
	configHash        string
	configNeedsResync bool

	errMu     sync.Mutex
	readErr   error
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
}

// NewClientSession constructs a client-side ze-cli session over rw and starts
// its bounded reader goroutine. Caller MUST call Close when finished.
func NewClientSession(rw io.ReadWriteCloser) (*ClientSession, error) {
	if rw == nil {
		return nil, opererr.New(
			"ze-cli client stream is missing",
			"a bidirectional stream is required to start the ze-cli protocol client",
			defaultFixCommand,
		)
	}
	cs := &ClientSession{
		rw:      rw,
		reader:  NewFrameReader(rw, MaxFrameBytes),
		pending: make(map[uint64]*pendingCall),
		streams: make(map[uint64]*ClientStream),
		done:    make(chan struct{}),
	}
	go cs.readLoop()
	return cs, nil
}

// Close closes the underlying session stream and waits for the reader loop to
// exit.
func (c *ClientSession) Close() error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		if c.rw != nil {
			c.closeErr = c.rw.Close()
		}
		if c.done != nil {
			<-c.done
		}
	})
	return c.closeErr
}

// Err returns the terminal reader error if the session closed due to a framing
// or I/O error.
func (c *ClientSession) Err() error {
	if c == nil {
		return nil
	}
	c.errMu.Lock()
	defer c.errMu.Unlock()
	return c.readErr
}

// Done returns a channel that closes when the session reader loop exits.
// Returns nil when the receiver is nil.
func (c *ClientSession) Done() <-chan struct{} {
	if c == nil {
		return nil
	}
	return c.done
}

// ConfigMirror returns the client's current locally reconstructed candidate
// configuration lines, generation, canonical hash, and whether a full resync is needed.
func (c *ClientSession) ConfigMirror() (lines []string, generation uint64, hash string, needsResync bool) {
	c.configMu.Lock()
	defer c.configMu.Unlock()
	return slices.Clone(c.configLines), c.configGen, c.configHash, c.configNeedsResync
}

// Hello performs initial protocol negotiation with the daemon.
func (c *ClientSession) Hello(ctx context.Context, req HelloRequest) (HelloResponse, error) {
	if req.ProtocolVersion == 0 {
		req.ProtocolVersion = ProtocolVersion
	}
	if req.ClientVersion == "" {
		req.ClientVersion = version.Release()
	}
	var resp HelloResponse
	if err := c.call(ctx, MethodHello, req, &resp, nil); err != nil {
		return HelloResponse{}, err
	}
	c.gzipEnabled.Store(req.Gzip)
	return resp, nil
}

// SchemaGet fetches the compiled command and YANG completion bundle.
func (c *ClientSession) SchemaGet(ctx context.Context, req SchemaGetRequest) (SchemaGetResponse, error) {
	var resp SchemaGetResponse
	if err := c.call(ctx, MethodSchemaGet, req, &resp, nil); err != nil {
		return SchemaGetResponse{}, err
	}
	return resp, nil
}

// CmdExec executes an operational command through the daemon dispatcher.
func (c *ClientSession) CmdExec(ctx context.Context, req CmdExecRequest) (CmdExecResponse, error) {
	var resp CmdExecResponse
	if err := c.call(ctx, MethodCmdExec, req, &resp, nil); err != nil {
		return CmdExecResponse{}, err
	}
	return resp, nil
}

// CmdComplete asks the daemon for dynamic runtime completion candidates.
func (c *ClientSession) CmdComplete(ctx context.Context, req CmdCompleteRequest) (CmdCompleteResponse, error) {
	var resp CmdCompleteResponse
	if err := c.call(ctx, MethodCmdComplete, req, &resp, nil); err != nil {
		return CmdCompleteResponse{}, err
	}
	return resp, nil
}

// CmdHistory fetches masked persisted command history entries.
func (c *ClientSession) CmdHistory(ctx context.Context, req CmdHistoryRequest) (CmdHistoryResponse, error) {
	var resp CmdHistoryResponse
	if err := c.call(ctx, MethodCmdHistory, req, &resp, nil); err != nil {
		return CmdHistoryResponse{}, err
	}
	return resp, nil
}

// ConfigEnter enters configuration mode on the daemon editor and seeds the
// client's local candidate mirror.
func (c *ClientSession) ConfigEnter(ctx context.Context, req ConfigEnterRequest) (ConfigEnterResponse, error) {
	var resp ConfigEnterResponse
	if err := c.call(ctx, MethodConfigEnter, req, &resp, nil); err != nil {
		return ConfigEnterResponse{}, err
	}
	hash := resp.BaselineHash
	if hash == "" {
		hash = HashLines(resp.Lines)
	}
	c.configMu.Lock()
	c.configLines = slices.Clone(resp.Lines)
	c.configGen = resp.Generation
	c.configHash = hash
	c.configNeedsResync = false
	c.configMu.Unlock()
	return resp, nil
}

// ConfigExec executes one configuration editor verb and applies any returned
// tree-delta onto the client's local candidate mirror.
func (c *ClientSession) ConfigExec(ctx context.Context, req ConfigExecRequest) (ConfigExecResponse, error) {
	var resp ConfigExecResponse
	if err := c.call(ctx, MethodConfigExec, req, &resp, nil); err != nil {
		return ConfigExecResponse{}, err
	}
	c.applyExecMirror(resp)
	return resp, nil
}

func (c *ClientSession) applyExecMirror(resp ConfigExecResponse) {
	c.configMu.Lock()
	defer c.configMu.Unlock()

	if resp.Exited {
		c.configLines = nil
		c.configGen = 0
		c.configHash = ""
		c.configNeedsResync = false
		return
	}
	if resp.Error != nil {
		return
	}
	if resp.TreeDelta == nil {
		return
	}
	nextLines, nextGen, err := ApplyTreeDelta(c.configLines, c.configGen, *resp.TreeDelta)
	if err != nil {
		c.configNeedsResync = true
		return
	}
	c.configLines = nextLines
	c.configGen = nextGen
	c.configHash = HashLines(nextLines)
	c.configNeedsResync = false
}

// ConfigTree requests a full candidate configuration snapshot resync.
func (c *ClientSession) ConfigTree(ctx context.Context, req ConfigTreeRequest) (ConfigTreeResponse, error) {
	var resp ConfigTreeResponse
	if err := c.call(ctx, MethodConfigTree, req, &resp, nil); err != nil {
		return ConfigTreeResponse{}, err
	}
	hash := resp.BaselineHash
	if hash == "" {
		hash = HashLines(resp.Lines)
	}
	c.configMu.Lock()
	c.configLines = slices.Clone(resp.Lines)
	c.configGen = resp.Generation
	c.configHash = hash
	c.configNeedsResync = false
	c.configMu.Unlock()
	return resp, nil
}

// ConfigExit leaves configuration mode cleanly on the daemon session.
func (c *ClientSession) ConfigExit(ctx context.Context, req ConfigExitRequest) (ConfigExitResponse, error) {
	var resp ConfigExitResponse
	if err := c.call(ctx, MethodConfigExit, req, &resp, nil); err != nil {
		return ConfigExitResponse{}, err
	}
	c.configMu.Lock()
	c.configLines = nil
	c.configGen = 0
	c.configHash = ""
	c.configNeedsResync = false
	c.configMu.Unlock()
	return resp, nil
}

// StreamOpen opens a multiplexed server push stream and returns its bounded
// ClientStream receiver along with the initial StreamOpenResponse.
func (c *ClientSession) StreamOpen(ctx context.Context, req StreamOpenRequest) (*ClientStream, StreamOpenResponse, error) {
	var resp StreamOpenResponse
	var openedStream *ClientStream
	onOK := func(raw json.RawMessage) error {
		if err := json.Unmarshal(raw, &resp); err != nil {
			return fmt.Errorf("decode stream.open response: %w", err)
		}
		cs, err := newClientStream(resp.StreamID, resp.Kind, resp.Snapshot)
		if err != nil {
			return err
		}
		c.streamsMu.Lock()
		c.streams[resp.StreamID] = cs
		c.streamsMu.Unlock()
		openedStream = cs
		return nil
	}
	if err := c.call(ctx, MethodStreamOpen, req, nil, onOK); err != nil {
		return nil, StreamOpenResponse{}, err
	}
	return openedStream, resp, nil
}

// StreamClose closes an active server push stream.
func (c *ClientSession) StreamClose(ctx context.Context, sid uint64) (StreamCloseResponse, error) {
	var resp StreamCloseResponse
	err := c.call(ctx, MethodStreamClose, StreamCloseRequest{StreamID: sid}, &resp, nil)
	if err != nil {
		return StreamCloseResponse{}, err
	}
	c.streamsMu.Lock()
	cs := c.streams[sid]
	delete(c.streams, sid)
	c.streamsMu.Unlock()
	if cs != nil {
		cs.queue.closeNow("closed")
	}
	return resp, nil
}

// Ping sends a keepalive probe and returns the daemon timestamp response.
func (c *ClientSession) Ping(ctx context.Context, req PingRequest) (PingResponse, error) {
	var resp PingResponse
	if err := c.call(ctx, MethodPing, req, &resp, nil); err != nil {
		return PingResponse{}, err
	}
	return resp, nil
}

func (c *ClientSession) call(ctx context.Context, method string, reqVal, respVal any, onOK func(json.RawMessage) error) error {
	if c == nil {
		return errors.New("ze-cli client session is nil")
	}
	if c.rw == nil {
		return errors.New("ze-cli client session stream is missing")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	var rawReq []byte
	if reqVal != nil {
		var err error
		rawReq, err = json.Marshal(reqVal)
		if err != nil {
			return fmt.Errorf("encode %s request: %w", method, err)
		}
	}

	c.pendingMu.Lock()
	if c.Err() != nil {
		err := c.Err()
		c.pendingMu.Unlock()
		return err
	}
	c.nextID++
	id := c.nextID
	pc := &pendingCall{
		ch:   make(chan callResult, 1),
		onOK: onOK,
	}
	c.pending[id] = pc
	c.pendingMu.Unlock()

	line, err := EncodeFrame(Frame{
		Kind:    FrameKindRequest,
		ID:      id,
		Verb:    method,
		Payload: rawReq,
	}, c.gzipEnabled.Load(), MaxControlBytes)
	if err != nil {
		c.removePending(id)
		return err
	}

	if writeErr := c.writeLine(line); writeErr != nil {
		c.removePending(id)
		return writeErr
	}

	select {
	case res := <-pc.ch:
		if res.err != nil {
			return res.err
		}
		if respVal != nil && len(res.payload) > 0 {
			if err := json.Unmarshal(res.payload, respVal); err != nil {
				return fmt.Errorf("decode %s response: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		existed := c.removePending(id)
		if !existed {
			// deliverOK, deliverError, or failAll already popped id and will
			// send one result on pc.ch; await it so onOK cannot race or leak.
			res := <-pc.ch
			if res.err == nil && onOK != nil {
				return nil
			}
		}
		return ctx.Err()
	}
}

func (c *ClientSession) removePending(id uint64) bool {
	c.pendingMu.Lock()
	defer c.pendingMu.Unlock()
	_, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
	}
	return ok
}

func (c *ClientSession) writeLine(line []byte) error {
	buf := make([]byte, len(line)+1)
	copy(buf, line)
	buf[len(line)] = '\n'

	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err := c.rw.Write(buf)
	return err
}

func (c *ClientSession) readLoop() {
	defer close(c.done)
	for {
		frame, err := c.reader.ReadFrame()
		if err != nil {
			c.failAll(err)
			return
		}
		switch frame.Kind {
		case FrameKindOK:
			c.deliverOK(frame.ID, frame.Payload)
		case FrameKindError:
			c.deliverError(frame.ID, frame.Payload)
		case FrameKindPush:
			c.deliverPush(frame.ID, frame.Verb, frame.Payload)
		case FrameKindRequest, FrameKindUnspecified:
			c.failAll(fmt.Errorf("%w: unexpected frame kind %d on client stream", ErrMalformedFrame, frame.Kind))
			return
		}
	}
}

func (c *ClientSession) deliverOK(id uint64, payload json.RawMessage) {
	c.pendingMu.Lock()
	pc, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()
	if !ok {
		return
	}
	if pc.onOK != nil {
		if err := pc.onOK(payload); err != nil {
			pc.ch <- callResult{err: err}
			return
		}
	}
	pc.ch <- callResult{payload: payload}
}

func (c *ClientSession) deliverError(id uint64, payload json.RawMessage) {
	c.pendingMu.Lock()
	pc, ok := c.pending[id]
	if ok {
		delete(c.pending, id)
	}
	c.pendingMu.Unlock()
	if !ok {
		return
	}
	var errPayload OperErrPayload
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &errPayload); err != nil {
			pc.ch <- callResult{err: fmt.Errorf("decode error payload: %w", err)}
			return
		}
		pc.ch <- callResult{err: PayloadToOperErr(&errPayload)}
		return
	}
	pc.ch <- callResult{err: errors.New("ze-cli request failed with empty error payload")}
}

func (c *ClientSession) deliverPush(sid uint64, event string, payload json.RawMessage) {
	c.streamsMu.Lock()
	cs := c.streams[sid]
	if event == PushEventEnd {
		delete(c.streams, sid)
	}
	c.streamsMu.Unlock()

	if cs == nil {
		return
	}

	switch event {
	case PushEventData:
		var pd PushData
		if err := json.Unmarshal(payload, &pd); err != nil {
			cs.queue.failTransport(fmt.Errorf("decode stream data: %w", err))
			return
		}
		cs.queue.enqueue(pd)
	case PushEventEnd:
		var pe PushEnd
		if err := json.Unmarshal(payload, &pe); err != nil {
			cs.queue.failTransport(fmt.Errorf("decode stream end: %w", err))
			return
		}
		cs.setEndInfo(pe)
		cs.queue.finish(pe)
	}
}

func (c *ClientSession) failAll(err error) {
	if err == nil {
		err = io.EOF
	}
	c.errMu.Lock()
	if c.readErr == nil {
		c.readErr = err
	}
	termErr := c.readErr
	c.errMu.Unlock()

	c.pendingMu.Lock()
	pending := c.pending
	c.pending = make(map[uint64]*pendingCall)
	c.pendingMu.Unlock()

	for _, pc := range pending {
		pc.ch <- callResult{err: termErr}
	}

	c.streamsMu.Lock()
	streams := c.streams
	c.streams = make(map[uint64]*ClientStream)
	c.streamsMu.Unlock()

	for _, cs := range streams {
		if errors.Is(termErr, io.EOF) {
			cs.queue.finish(PushEnd{StreamID: cs.sid, Reason: "eof"})
			continue
		}
		cs.queue.failTransport(termErr)
	}
}
