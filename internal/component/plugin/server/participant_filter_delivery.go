// Design: docs/architecture/api/process-protocol.md -- participant scope at startup
// Related: delivery_graph.go -- atomic graph publication and Stage2FilterFor
// Related: poststartup.go -- per-process post-startup admission

package server

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errFilterProcessChanged = errors.New("the participant filter process or connection is no longer current")
	errFilterRequired       = errors.New("the participant must acknowledge a changed filter")
	errFilterScopeMissing   = errors.New("the delivery graph has no projection for the scoped participant")
)

// A participant with no bus declarations and the default all-target scope
// has no grants to resolve. Explicit denies and target selections count even
// if no rule currently resolves to a peer.
func hasParticipantScope(f *rpc.BusParticipantFilter) bool {
	return f != nil && (len(f.SendRules) != 0 || len(f.ReceiveRules) != 0 ||
		!f.SendAll || !f.ReceiveAll || !f.SendToAll || !f.ReceiveFromAll)
}

func (s *Server) currentFilterConnection(ctx context.Context, proc *process.Process, conn *plugipc.PluginConn) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if proc.Conn() != conn {
		return errFilterProcessChanged
	}
	if pm := s.procManager.Load(); pm != nil {
		if managed := pm.Get(proc.Name()); managed != proc {
			// Ad-hoc SSH sessions reserve their owner separately from the
			// managed process table while driving the same Stage 2 handshake.
			if managed != nil {
				return errFilterProcessChanged
			}
			if owner, _ := s.adHocOwners.Load(proc.Name()); owner != proc {
				return errFilterProcessChanged
			}
		}
	}
	select {
	case <-proc.Done():
		return errFilterProcessChanged
	case <-proc.EngineDone():
		return errFilterProcessChanged
	default:
	}
	return conn.Err()
}

// Private SSH sessions register their CLI operations outside the managed
// endpoint graph. Project the same session-owned filter used by dispatch.
func (s *Server) participantScope(g *busgraph.DeliveryGraph, proc *process.Process) (*rpc.BusParticipantFilter, error) {
	if owner, _ := s.adHocOwners.Load(proc.Name()); owner == proc {
		if s.hasManagedProfileOwner(proc.Name()) {
			return nil, errFilterProcessChanged
		}
		f, err := compileSingleProcessFilter(s, proc)
		if err != nil {
			return nil, err
		}
		return g.ProjectParticipantFilter(f), nil
	}
	return g.Stage2FilterFor(proc.Name()), nil
}

// A failed graph rebuild leaves the previous graph installed. Use the same
// registered endpoints, aliases, singleton paths and configured overrides as
// the graph compiler to distinguish a missing first projection from no scope.
func (s *Server) missingParticipantScope(g *busgraph.DeliveryGraph, name string) bool {
	cfg := s.BusConfig()
	if !cfg.Endpoints[name].IsEmpty() {
		return true
	}
	if !cfg.Participants[plugin.EndpointPath(name)].Block.IsEmpty() {
		return true
	}
	endpoints := s.collectBusEndpointInputs(g.Namespace(), cfg)
	for i := range endpoints {
		ep := &endpoints[i]
		if ep.EndpointName == name {
			return len(ep.Sends) != 0 || len(ep.Receives) != 0 || !ep.OwnBlock.IsEmpty() ||
				!cfg.Participants[ep.Path].Block.IsEmpty()
		}
	}
	return false
}

// configureParticipantFilter owns the scope write in both the startup
// handshake and recovery of an already-running plugin after a refused Bye.
func (s *Server) configureParticipantFilter(admission, ctx context.Context, proc *process.Process, conn *plugipc.PluginConn, send func(*rpc.BusParticipantFilter) error) error {
	return proc.WithParticipantFilter(admission, conn, func(receipt *process.ParticipantFilterReceipt) error {
		if err := s.currentFilterConnection(ctx, proc, conn); err != nil {
			return err
		}
		g := s.DeliveryGraph()
		filter, err := s.participantScope(g, proc)
		if err != nil {
			return err
		}
		if filter == nil && (receipt.Scoped || s.missingParticipantScope(g, proc.Name())) {
			return errFilterScopeMissing
		}
		if err := admission.Err(); err != nil {
			return err
		}
		receipt.Scoped = receipt.Scoped || hasParticipantScope(filter)
		if err := send(filter); err != nil {
			receipt.Applied = nil
			return err
		}
		if err := s.currentFilterConnection(ctx, proc, conn); err != nil {
			return err
		}
		receipt.Applied = filter
		receipt.Scoped = hasParticipantScope(filter)
		return nil
	})
}

// participantFilterSettled reports whether this receipt requires any further
// delivery for the projection. Admission still checks that its graph is current.
func participantFilterSettled(receipt *process.ParticipantFilterReceipt, filter *rpc.BusParticipantFilter) bool {
	if receipt.Unsupported {
		return true
	}
	if reflect.DeepEqual(receipt.Applied, filter) {
		return true
	}
	return !receipt.Scoped && !hasParticipantScope(filter)
}

// settleParticipantFilter reads the installed graph under this connection's
// delivery admission. The final graph load is the admission point. A later
// graph change schedules normal live delivery on the same gate.
func (s *Server) settleParticipantFilter(ctx context.Context, proc *process.Process, conn *plugipc.PluginConn, deliver bool) error {
	return proc.WithParticipantFilter(ctx, conn, func(receipt *process.ParticipantFilterReceipt) error {
		for {
			if err := s.currentFilterConnection(ctx, proc, conn); err != nil {
				return err
			}
			if !proc.Running() {
				return errFilterProcessChanged
			}
			g := s.DeliveryGraph()
			filter, err := s.participantScope(g, proc)
			if err != nil {
				return err
			}
			if filter == nil && (receipt.Scoped || s.missingParticipantScope(g, proc.Name())) {
				return errFilterScopeMissing
			}
			if participantFilterSettled(receipt, filter) {
				if g == s.DeliveryGraph() {
					return nil
				}
				continue
			}
			if !deliver {
				return errFilterRequired
			}
			// A failed handler may already have stored its input in the SDK.
			// Retain evidence of scope, but only a new OK confirms its value.
			receipt.Applied = nil
			receipt.Scoped = receipt.Scoped || hasParticipantScope(filter)
			err = sendParticipantFilter(ctx, proc.Name(), conn, filter)
			if err != nil {
				if !conn.HasBridge() && optionalParticipantFilter(err) {
					receipt.Unsupported = true
					continue
				}
				return err
			}
			if err := s.currentFilterConnection(ctx, proc, conn); err != nil {
				return err
			}
			receipt.Applied = filter
			receipt.Scoped = hasParticipantScope(filter)
		}
	})
}

// Keep the correlated RPC open while a slow plugin is running. The warning
// timer reports the usual live budget; the startup waiter has its own deadline.
// A late answer still belongs to this exact send, and no other filter can
// overtake it. Join a fired timer before the worker leaves.
func sendParticipantFilter(ctx context.Context, name string, conn *plugipc.PluginConn, filter *rpc.BusParticipantFilter) error {
	reported := make(chan struct{})
	timer := time.AfterFunc(participantFilterPushTimeout, func() {
		defer close(reported)
		if ctx.Err() == nil {
			logger().Warn("participant filter update is still awaiting the plugin response",
				"plugin", name, "code", CodeDoctorPluginDeliveryDisagreement)
		}
	})
	err := conn.SendParticipantFilter(ctx, filter)
	if !timer.Stop() {
		<-reported
	}
	return err
}

// Minimal socket plugins can decline the optional callback. Recognize the
// method response itself, never a refusal merely mentioning an unknown method.
func optionalParticipantFilter(err error) bool {
	var response *rpc.RPCCallError
	if !errors.As(err, &response) {
		return false
	}
	return response.Code == "not-understood" || response.Message == "not-understood" ||
		response.Message == "unknown method" ||
		response.Message == "unknown method: "+rpc.MethodParticipantFilter
}

type participantFilterWorker struct {
	proc   *process.Process
	conn   *plugipc.PluginConn
	ctx    context.Context
	cancel context.CancelFunc
	notify chan struct{}
	admit  chan chan error
}

// The worker owns the physical RPC. A post-startup caller owns only its wait.
// Its deadline may therefore expire without losing the real response or
// blocking a later publication from using this connection.
func (s *Server) admitParticipantFilter(ctx context.Context, proc *process.Process, conn *plugipc.PluginConn) error {
	for {
		err := s.settleParticipantFilter(ctx, proc, conn, false)
		if !errors.Is(err, errFilterRequired) {
			return err
		}
		w := s.participantFilterWorker(proc, conn)
		if w == nil {
			return errFilterProcessChanged
		}
		reply := make(chan error, 1)
		select {
		case w.admit <- reply:
		case <-w.ctx.Done():
			return errFilterProcessChanged
		case <-ctx.Done():
			return ctx.Err()
		}
		select {
		case err := <-reply:
			if err != nil {
				return err
			}
		case <-w.ctx.Done():
			return errFilterProcessChanged
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// Start at most one long-lived worker for this process and connection.
// Its queue contains wakeups, so a delayed publisher can only request the
// projection from the actual installed graph.
func (s *Server) participantFilterWorker(proc *process.Process, conn *plugipc.PluginConn) *participantFilterWorker {
	s.filterPushMu.Lock()
	defer s.filterPushMu.Unlock()
	if s.filterPushStopped {
		return nil
	}
	if s.stopping.Load() {
		return nil
	}
	lifetime, err := proc.ParticipantFilterContext(conn)
	// refuse-by-default: guards admitParticipantFilter -- a connection without its process lifetime cannot own the callback worker.
	if err != nil {
		return nil
	}
	// refuse-by-default: guards admitParticipantFilter -- a replaced or closed endpoint has no worker to admit startup.
	if s.currentFilterConnection(lifetime, proc, conn) != nil {
		return nil
	}
	name := proc.Name()
	if prev := s.filterPushWorkers[name]; prev != nil {
		if prev.proc == proc && prev.conn == conn {
			return prev
		}
		prev.cancel()
	}
	ctx, cancel := context.WithCancel(lifetime)
	w := &participantFilterWorker{proc: proc, conn: conn, ctx: ctx, cancel: cancel,
		notify: make(chan struct{}, 1), admit: make(chan chan error)}
	if s.filterPushWorkers == nil {
		s.filterPushWorkers = make(map[string]*participantFilterWorker)
	}
	s.filterPushWorkers[name] = w
	s.filterPushWG.Go(func() { s.runParticipantFilterWorker(w) })
	return w
}

func (s *Server) enqueueParticipantFilterPush() {
	pm := s.procManager.Load()
	if pm == nil {
		return
	}
	if s.stopping.Load() {
		return
	}
	for _, proc := range pm.RunningProcesses() {
		if !proc.Running() {
			continue
		}
		conn := proc.Conn()
		if conn == nil {
			continue
		}
		if !s.DeliveryGraph().HasEndpoint(proc.Name()) {
			continue
		}
		if w := s.participantFilterWorker(proc, conn); w != nil {
			select {
			case w.notify <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Server) runParticipantFilterWorker(w *participantFilterWorker) {
	defer func() {
		s.filterPushMu.Lock()
		defer s.filterPushMu.Unlock()
		if s.filterPushWorkers[w.proc.Name()] == w {
			delete(s.filterPushWorkers, w.proc.Name())
		}
		w.cancel()
	}()
	if s.ctx != nil {
		stop := context.AfterFunc(s.ctx, w.cancel)
		defer stop()
	}
	for {
		var reply chan error
		select {
		case <-w.ctx.Done():
			return
		case <-w.notify:
		case reply = <-w.admit:
		}
		err := s.settleParticipantFilter(w.ctx, w.proc, w.conn, true)
		if reply != nil {
			reply <- err
		} else if err != nil && w.ctx.Err() == nil && !isIgnorableParticipantFilterError(err) {
			logger().Warn("participant filter update delivery failed",
				"plugin", w.proc.Name(), "error", err, "code", CodeDoctorPluginDeliveryDisagreement)
		}
	}
}

func (s *Server) stopParticipantFilterPushWorker() {
	s.filterPushMu.Lock()
	s.filterPushStopped = true
	for _, w := range s.filterPushWorkers {
		w.cancel()
	}
	s.filterPushMu.Unlock()
	s.filterPushWG.Wait()
}
