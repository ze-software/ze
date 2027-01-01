// Design: docs/research/vpp-deployment-reference.md -- immutable API connections
// Related: conn.go -- publication; process_exit.go -- confirmed process death
package vpp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"go.fd.io/govpp/adapter/socketclient"
	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/memclnt"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/core/textbuf"
	vppevents "github.com/ze-software/ze/internal/core/vpp/events"
)

const connectionProbeInterval = time.Second
const connectionProbeTimeout = 5 * time.Second

// connectAttemptTimeout bounds one try of Connector.Connect, the answer of VPP to the
// handshake included.
const connectAttemptTimeout = time.Second

type longReadEntry struct {
	id           uint64
	name         string
	lastActivity time.Time
}

type connectionLossError struct {
	cause string
	err   error
}

func (e *connectionLossError) Error() string {
	if e == nil {
		return ""
	}
	if e.err == nil {
		return e.cause
	}
	var tb textbuf.Buffer
	return tb.Str(e.cause).Str(": ").Err(e.err).String()
}

func (e *connectionLossError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

func lossCauseFromError(err error) string {
	if lossErr, ok := errors.AsType[*connectionLossError](err); ok && lossErr.cause != "" {
		return lossErr.cause
	}
	return vppevents.LossCauseTransport
}

func isProbeTimeoutError(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, core.ErrReplyTimeout)
}

// connectorConnection is one initialized, immutable native transport. Its
// private constructor admits pointer owners and never a reconnecting client.
type connectorConnection interface {
	NewAPIChannel() (api.Channel, error)
	NewStream(context.Context, ...api.StreamOption) (api.Stream, error)
	Disconnect()
}

// connectorHealth owns one worker for one immutable GoVPP connection. Its
// connector MUST cancel and join it before forgetting the connection. The
// worker never reconnects; failed probes retire the publication before sending
// the one bounded loss notification the manager consumes.
type connectorHealth struct {
	cancel context.CancelFunc
	done   chan struct{}
	lost   chan error
}

// connectVPPOnce makes one try. It lasts until the deadline of ctx, and
// connectAttemptTimeout without one.
func connectVPPOnce(ctx context.Context, socket string) (connectorConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	timeout := connectAttemptTimeout
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
	}
	if timeout <= 0 {
		return nil, context.DeadlineExceeded
	}
	// GoVPP answers an absent socket with a text alone. The caller has to tell it apart.
	if _, err := os.Stat(socket); err != nil {
		return nil, err
	}
	client := socketclient.NewVppClient(socket)
	client.SetConnectTimeout(timeout)
	var peer *processWitness
	client.SetConnectionHook(func(connection *net.UnixConn) error {
		var err error
		peer, err = captureProcessWitness(connection)
		return err
	})
	// GoVPP AsyncConnect can replace its internal transport without this
	// connector's mutex or epoch. core.Connect starts no reconnect loop, so an
	// old stream can only ever reach its original Unix connection.
	connection, err := core.Connect(client)
	if err != nil {
		if peer != nil {
			err = errors.Join(err, peer.release())
		}
		return nil, err
	}
	if peer == nil {
		connection.Disconnect()
		return nil, errors.New("vpp: API handshake completed without its physical process witness")
	}
	return &processAPIConnection{Connection: connection, peer: peer}, nil
}

func (c *Connector) nowLocked() time.Time {
	if c.healthClock != nil {
		return c.healthClock()
	}
	return time.Now()
}

func (c *Connector) now() time.Time {
	c.mu.Lock()
	clockFn := c.healthClock
	c.mu.Unlock()
	if clockFn != nil {
		return clockFn()
	}
	return time.Now()
}

func (c *Connector) healthBoundsLocked() (aliveTime, longReadTime, interval time.Duration) {
	defaults := DefaultRecoverySettings()
	aliveSec := c.recovery.AliveTime
	if aliveSec == 0 {
		aliveSec = defaults.AliveTime
	}
	longSec := c.recovery.LongReadTime
	if longSec == 0 {
		longSec = defaults.LongReadTime
	}
	interval = c.probeInterval
	if interval <= 0 {
		interval = connectionProbeInterval
	}
	return time.Duration(aliveSec) * time.Second, time.Duration(longSec) * time.Second, interval
}

// BeginLongRead declares a barrier-holding or slow VPP API read (such as a full
// route dump) for the current connector. While any non-expired declared read is
// open, the alive-test bound widens from alive-time to long-read-time. Calling
// the returned cleanup ends this declaration; forgotten reads automatically
// expire after long-read-time without activity.
func (c *Connector) BeginLongRead(name string) func() {
	c.mu.Lock()
	now := c.nowLocked()
	c.nextLongRead++
	id := c.nextLongRead
	if c.longReads == nil {
		c.longReads = make(map[uint64]*longReadEntry)
	}
	c.longReads[id] = &longReadEntry{id: id, name: name, lastActivity: now}
	c.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			delete(c.longReads, id)
			c.mu.Unlock()
		})
	}
}

// RecordReply records API reply progress on the connection, restarting both
// the general silence clock and the expiry clock of any open declared long read.
func (c *Connector) RecordReply() {
	c.mu.Lock()
	now := c.nowLocked()
	c.lastReply = now
	_, longReadTime, _ := c.healthBoundsLocked()
	for id, entry := range c.longReads {
		if now.Sub(entry.lastActivity) >= longReadTime {
			delete(c.longReads, id)
			continue
		}
		entry.lastActivity = now
	}
	c.mu.Unlock()
}

func (c *Connector) effectiveSilenceLimit(now time.Time) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	aliveTime, longReadTime, _ := c.healthBoundsLocked()
	for id, entry := range c.longReads {
		if now.Sub(entry.lastActivity) >= longReadTime {
			delete(c.longReads, id)
		}
	}
	if len(c.longReads) > 0 {
		return longReadTime
	}
	return aliveTime
}

func (c *Connector) resetHealthClock(now time.Time) {
	c.mu.Lock()
	c.lastReply = now
	c.mu.Unlock()
}

func (c *Connector) markReplyReceived(now time.Time) {
	c.mu.Lock()
	c.lastReply = now
	c.mu.Unlock()
}

func (c *Connector) lastReplyTime() time.Time {
	c.mu.Lock()
	t := c.lastReply
	c.mu.Unlock()
	return t
}

func (c *Connector) startHealthLocked(conn connectorConnection, generation uint64) *connectorHealth {
	_, _, interval := c.healthBoundsLocked()
	ticker := time.NewTicker(interval)
	c.lastReply = c.nowLocked()
	return c.startHealthWithPolicyLocked(conn, generation, ticker.C, ticker.Stop, c.probeWithinSilenceLimit)
}

func (c *Connector) startHealthWithPolicyLocked(conn connectorConnection, generation uint64, ticks <-chan time.Time,
	stopTicks func(), probe func(context.Context, connectorConnection) error) *connectorHealth {
	ctx, cancel := context.WithCancel(context.Background())
	owner := &connectorHealth{cancel: cancel, done: make(chan struct{}), lost: make(chan error, 1)}
	go c.runPolicyHealthWorker(ctx, conn, generation, owner, ticks, stopTicks, probe)
	return owner
}

func (c *Connector) startHealth(conn connectorConnection, generation uint64, ticks <-chan time.Time,
	stopTicks func(), probe func(context.Context, connectorConnection) error) *connectorHealth {
	ctx, cancel := context.WithCancel(context.Background())
	owner := &connectorHealth{cancel: cancel, done: make(chan struct{}), lost: make(chan error, 1)}
	go func() {
		defer close(owner.done)
		defer stopTicks()
		// One worker lives until its connection closes or its first failed
		// probe. No per-probe goroutine or unbounded retry exists.
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticks:
				if err := probe(ctx, conn); err != nil {
					if ctx.Err() != nil {
						return
					}
					c.connectionLost(conn, generation, owner, err)
					return
				}
			}
		}
	}()
	return owner
}

func (c *Connector) runPolicyHealthWorker(
	ctx context.Context,
	conn connectorConnection,
	generation uint64,
	owner *connectorHealth,
	ticks <-chan time.Time,
	stopTicks func(),
	probe func(context.Context, connectorConnection) error,
) {
	defer close(owner.done)
	defer stopTicks()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			now := c.now()
			lastReply := c.lastReplyTime()
			limit := c.effectiveSilenceLimit(now)
			if now.Sub(lastReply) >= limit {
				c.connectionLost(conn, generation, owner, &connectionLossError{
					cause: vppevents.LossCauseAliveTest,
					err:   context.DeadlineExceeded,
				})
				return
			}
			err := probe(ctx, conn)
			if ctx.Err() != nil {
				return
			}
			if err == nil {
				c.markReplyReceived(c.now())
				if c.afterAnswer != nil {
					c.afterAnswer()
				}
				continue
			}
			if !isProbeTimeoutError(err) {
				c.connectionLost(conn, generation, owner, &connectionLossError{
					cause: vppevents.LossCauseTransport,
					err:   err,
				})
				return
			}
			now = c.now()
			lastReply = c.lastReplyTime()
			limit = c.effectiveSilenceLimit(now)
			if now.Sub(lastReply) >= limit {
				c.connectionLost(conn, generation, owner, &connectionLossError{
					cause: vppevents.LossCauseAliveTest,
					err:   err,
				})
				return
			}
		}
	}
}

func (c *Connector) probeWithinSilenceLimit(ctx context.Context, conn connectorConnection) error {
	now := c.now()
	limit := c.effectiveSilenceLimit(now)
	remaining := limit - now.Sub(c.lastReplyTime())
	if remaining <= 0 {
		return context.DeadlineExceeded
	}
	timeout := min(connectionProbeTimeout, remaining)
	return probeVPPConnectionWithTimeout(ctx, conn, timeout)
}

// Ping verifies control-plane liveness on the currently active connection.
func (c *Connector) Ping(ctx context.Context) error {
	c.mu.Lock()
	conn := c.conn
	connected := c.connected
	c.mu.Unlock()
	if !connected {
		return errVppNotConnected
	}
	if conn == nil {
		return errVppNotConnected
	}
	return probeVPPConnection(ctx, conn)
}

func (c *Connector) connectionLost(conn connectorConnection, generation uint64,
	owner *connectorHealth, failure error) {
	c.mu.Lock()
	current := c.conn == conn && c.health == owner && c.generation == generation
	if current {
		c.connected = false
		c.generation++
		owner.lost <- failure
	}
	c.mu.Unlock()
	// This connection cannot redial. Its owner closes the native socket only
	// after joining statistics; invalidation already refuses every new stream.
}

func stopConnectorHealth(conn connectorConnection, health *connectorHealth) {
	if health != nil {
		health.cancel()
	}
	if conn != nil {
		conn.Disconnect()
	}
	if health != nil {
		<-health.done
	}
}

// ConnectionLoss returns the current connection worker's single loss signal.
// The manager MUST select it until shutdown or loss, then Close the connector.
// It never identifies process death; an API failure can leave VPP alive.
func (c *Connector) ConnectionLoss() (<-chan error, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.health == nil {
		return nil, errVppNotConnected
	}
	return c.health.lost, nil
}

func probeVPPConnection(ctx context.Context, conn connectorConnection) error {
	return probeVPPConnectionWithTimeout(ctx, conn, connectionProbeTimeout)
}

func probeVPPConnectionWithTimeout(ctx context.Context, conn connectorConnection, timeout time.Duration) (failure error) {
	if timeout <= 0 {
		timeout = connectionProbeTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stream, err := conn.NewStream(ctx)
	if err != nil {
		return err
	}
	defer func() { failure = errors.Join(failure, stream.Close()) }()
	if err := stream.SendMsg(&memclnt.ControlPing{}); err != nil {
		return err
	}
	message, err := stream.RecvMsg()
	if err != nil {
		return err
	}
	reply, ok := message.(*memclnt.ControlPingReply)
	if !ok {
		return fmt.Errorf("vpp: connection probe returned %T", message)
	}
	if reply == nil {
		return errors.New("vpp: connection probe returned no reply")
	}
	if reply.Retval != 0 {
		return fmt.Errorf("vpp: connection probe refused with result %d", reply.Retval)
	}
	return ctx.Err()
}
