// Design: docs/architecture/l2tp/bng-5-pppoe.md -- VPP PPPoE session link hold and wake
// Related: register.go -- init registration of the pppoe-vpp link raiser
// Related: session.go -- Connect, SetAdminUp, and Close hold hooks
// Related: factory.go -- OnCreatedOutsideCommit and active session registration

package vpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/core"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// pppoeLinkOwnerName identifies the PPPoE VPP dataplane in vpp.LinkHold.
const pppoeLinkOwnerName = "pppoe-vpp"

var (
	pppoeLinkOwner            vppcomp.LinkOwner
	errPPPoERaiseNotConnected = errors.New("pppoe-vpp: no VPP connection available to raise waiting session")
)

// raiseTimeout bounds opening receive gates and raising one waiting PPPoE
// session. Unit tests may shorten it to test real deadline expiry without
// waiting five seconds.
var raiseTimeout = apiTimeout

// newRaiseAPI constructs a fresh *binaryAPI over conn (the VPP connection of
// the moment, never the creation connection). Unit tests override this seam to
// verify which connector raised the session and inject stream faults.
var newRaiseAPI = defaultRaiseAPI

// pppoeSessions tracks active VPP PPPoE sessions by VPP sw_if_index so
// raisePPPoESession can look up the live session without holding LinkHold.mu.
// Safe for concurrent use through mu.
var pppoeSessions = struct {
	mu      sync.Mutex
	byIndex map[uint32]*session
}{byIndex: make(map[uint32]*session)}

func defaultRaiseAPI(conn *vppcomp.Connector) (*binaryAPI, error) {
	if conn == nil {
		return nil, errPPPoERaiseNotConnected
	}
	gen, err := conn.ConnectionGeneration()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errPPPoERaiseNotConnected, err)
	}
	return &binaryAPI{
		connector:  conn,
		generation: gen,
		open: func(ctx context.Context) (api.Stream, error) {
			return conn.NewStreamForGeneration(ctx, gen)
		},
	}, nil
}

func registerPPPoESession(s *session) {
	if s == nil {
		return
	}
	pppoeSessions.mu.Lock()
	pppoeSessions.byIndex[s.identity.NativeIndex] = s
	pppoeSessions.mu.Unlock()
}

func unregisterPPPoESession(s *session) {
	if s == nil {
		return
	}
	pppoeSessions.mu.Lock()
	if pppoeSessions.byIndex[s.identity.NativeIndex] == s {
		delete(pppoeSessions.byIndex, s.identity.NativeIndex)
	}
	pppoeSessions.mu.Unlock()
}

func lookupPPPoESession(swIfIndex uint32) *session {
	pppoeSessions.mu.Lock()
	defer pppoeSessions.mu.Unlock()
	return pppoeSessions.byIndex[swIfIndex]
}

func (s *session) linkHold() *vppcomp.LinkHold {
	if s.hold != nil {
		return s.hold
	}
	return vppcomp.ActiveLinkHold()
}

func (s *session) linkOwnerID() vppcomp.LinkOwner {
	if s.linkOwner != vppcomp.LinkOwnerUnspecified {
		return s.linkOwner
	}
	return pppoeLinkOwner
}

// raisePPPoESession is the vpp.RaiseFunc registered for pppoe-vpp. It opens
// confirmed receive gates and brings the session interface admin up using
// conn (the VPP connection of the moment, never the creation connection).
// Runs outside LinkHold.mu and takes s.mu itself.
func raisePPPoESession(conn *vppcomp.Connector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
	s := lookupPPPoESession(link.SwIfIndex)
	if s == nil {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
	}
	if conn == nil {
		return vppcomp.RaiseResult{
			Outcome: vppcomp.RaiseNotConnected,
			Err:     errPPPoERaiseNotConnected,
		}
	}
	raiseAPI, err := newRaiseAPI(conn)
	if err != nil {
		return classifyPPPoERaiseError(context.Background(), err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), raiseTimeout)
	defer cancel()
	if s.ready {
		for family := range 2 {
			ipv6 := family == 1
			if s.hasWithdrawalFamily(ipv6) {
				continue
			}
			if s.addressFamilyCount(ipv6) == 0 {
				continue
			}
			if err := raiseAPI.setIP(ctx, s.identity.NativeIndex, ipv6, true); err != nil {
				return classifyPPPoERaiseError(ctx, err)
			}
		}
	}
	if err := raiseAPI.setAdmin(ctx, s.identity.NativeIndex, true); err != nil {
		return classifyPPPoERaiseError(ctx, err)
	}
	return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
}

func classifyPPPoERaiseError(ctx context.Context, err error) vppcomp.RaiseResult {
	if err == nil {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNoAnswer, Err: err}
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNoAnswer, Err: err}
	}
	if ctx != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNoAnswer, Err: err}
		}
	}
	if errors.Is(err, errPPPoERaiseNotConnected) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	if errors.Is(err, core.ErrNotConnected) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	if requestWasNotSent(err) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	if errors.Is(err, io.EOF) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	if errors.Is(err, net.ErrClosed) {
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNotConnected, Err: err}
	}
	return vppcomp.RaiseResult{Outcome: vppcomp.RaiseRefused, Err: err}
}
