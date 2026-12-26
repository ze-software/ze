// Design: docs/architecture/exabgp-bridge.md — non-blocking applied-config snapshot and read-only delivery graph preview
// Related: delivery_graph.go — BuildDeliveryGraph and DeliveryGraph
// Related: reload.go, reload_tx.go, reload_compensation.go — txLock and reload acceptance lifecycle

package server

import (
	"errors"
	"maps"
	"slices"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/process"
)

// ErrAppliedConfigChanged reports that applied bus configuration, the active
// delivery graph, or the requesting process lifetime changed while a read-only
// delivery preview was being compiled. Callers discard the preview and retry
// once or return a scoped refusal.
var ErrAppliedConfigChanged = errors.New("applied bus configuration changed during read preview")

// AppliedBusSnapshot holds an immutable capture of settled applied bus inputs
// taken without acquiring Server.txLock. Passing it to
// CompileReadOnlyDeliveryPreview builds a request-local DeliveryGraph that
// never mutates Server.deliveryGraph, and VerifyAppliedBusSnapshot confirms
// that no reload, compensation, graph swap, or sender restart intervened before
// the response is serialized.
type AppliedBusSnapshot struct {
	server      *Server
	gen         uint64
	namespace   string
	activeGraph *busgraph.DeliveryGraph
	busCfg      plugin.BusConfig
	endpoints   []busgraph.BusParticipantInput
	sender      plugin.Sender
	senderProc  *process.Process
}

// ActiveGraph returns the active DeliveryGraph captured in snap.
func (snap *AppliedBusSnapshot) ActiveGraph() *busgraph.DeliveryGraph {
	if snap == nil {
		return busgraph.EmptyDeliveryGraph()
	}
	return snap.activeGraph
}

// Gen returns the applied-configuration generation captured in snap.
func (snap *AppliedBusSnapshot) Gen() uint64 {
	if snap == nil {
		return 0
	}
	return snap.gen
}

// AppliedGen returns the server's current applied-configuration generation.
// Safe for concurrent use; never acquires Server.txLock.
func (s *Server) AppliedGen() uint64 {
	if s == nil {
		return 0
	}
	return s.appliedGen.Load()
}

// ConfigUnsettled answers an *UnsettledConfigError while a config write
// transaction, plugin work that holds its lock, a deferred reload acceptance,
// a rollback compensation, or a filter restore is unsettled, and nil otherwise.
// The error names that work, so a plugin's restart is never reported as a
// reload. Safe for concurrent use; never acquires Server.txLock so read
// callers cannot block or fail concurrent operator commits.
func (s *Server) ConfigUnsettled() error {
	if s == nil {
		return nil
	}
	if s.filterRestore.Load() != nil {
		return &UnsettledConfigError{activity: activityFilterRestore}
	}
	s.txLock.mu.Lock()
	locked := s.txLock.locked
	holder := s.txLock.holder
	pendingComp := s.txLock.pendingCompensation != nil
	owner := s.txLock.configOwner
	s.txLock.mu.Unlock()
	if locked {
		return &UnsettledConfigError{activity: holder.activity()}
	}
	// Only a config change leaves a compensation or an acceptance behind it.
	configChange := txHolder{work: txWorkConfigChange}
	if pendingComp {
		return &UnsettledConfigError{activity: configChange.activity()}
	}
	if owner != nil {
		owner.mu.Lock()
		unsettled := !owner.settled
		owner.mu.Unlock()
		if unsettled {
			return &UnsettledConfigError{activity: configChange.activity()}
		}
	}
	return nil
}

// ReadPreviewCompileCount reports how many request-local read-only delivery
// previews this server has compiled. Used by tests proving ordinary live-only
// queries compile zero preview graphs (R-7).
func (s *Server) ReadPreviewCompileCount() uint64 {
	if s == nil {
		return 0
	}
	return s.readPreviewCompiles.Load()
}

// CaptureAppliedBusSnapshot captures the current settled applied bus config,
// endpoint declarations, active delivery graph, sender process identity, and
// applied-config generation without ever acquiring Server.txLock.
//
// Returns an *UnsettledConfigError, which is ErrReloadInProgress to errors.Is,
// when ConfigUnsettled names work in progress or appliedGen advances during
// capture.
func (s *Server) CaptureAppliedBusSnapshot(ctx *dispatch.CommandContext, namespace string) (*AppliedBusSnapshot, error) {
	if s == nil {
		return nil, ErrReloadInProgress
	}
	if err := s.ConfigUnsettled(); err != nil {
		return nil, err
	}

	genBefore := s.appliedGen.Load()
	activeGraph := s.DeliveryGraph()
	if namespace == "" {
		namespace = activeGraph.Namespace()
	}
	busCfg := s.BusConfig()
	busTree := s.currentBusConfigTree()
	endpoints := s.busEndpointInputsWithTree(namespace, busCfg, busTree, nil)

	var sender plugin.Sender
	var senderProc *process.Process
	if ctx != nil {
		sender = ctx.Sender
		if name, isProcess := sender.Issuer(); isProcess {
			if pm := s.procManager.Load(); pm != nil {
				senderProc = pm.Get(name)
			}
			if senderProc == nil {
				senderProc = ctx.Process
			}
		}
	}

	genAfter := s.appliedGen.Load()
	if genBefore != genAfter {
		return nil, &UnsettledConfigError{activity: activityAppliedChange}
	}
	if err := s.ConfigUnsettled(); err != nil {
		return nil, err
	}

	return &AppliedBusSnapshot{
		server:      s,
		gen:         genBefore,
		namespace:   namespace,
		activeGraph: activeGraph,
		busCfg:      busCfg,
		endpoints:   endpoints,
		sender:      sender,
		senderProc:  senderProc,
	}, nil
}

// CompileReadOnlyDeliveryPreview compiles one request-local DeliveryGraph over
// the live participants captured in snap plus missingParticipants, using the
// captured applied bus config and endpoint inputs.
//
// Secondary paths shared across the combined live+missing participant set are
// stripped from all colliding entries (matching reactor's dedupSecondaryPaths),
// while canonical paths are preserved. The active DeliveryGraph on Server is
// never mutated.
func CompileReadOnlyDeliveryPreview(
	snap *AppliedBusSnapshot,
	missingParticipants []busgraph.DeliveryPeer,
) (*busgraph.DeliveryGraph, error) {
	if snap == nil {
		return nil, ErrAppliedConfigChanged
	}
	if snap.server == nil {
		return nil, ErrAppliedConfigChanged
	}

	live := snap.activeGraph.DisseminationPeers()
	combined := make([]busgraph.DeliveryPeer, 0, len(live)+len(missingParticipants))
	for i := range live {
		combined = append(combined, cloneDeliveryPeer(&live[i]))
	}
	for i := range missingParticipants {
		combined = append(combined, cloneDeliveryPeer(&missingParticipants[i]))
	}
	dedupDeliveryPeerSecondaryPaths(combined)

	snap.server.readPreviewCompiles.Add(1)
	return busgraph.BuildDeliveryGraph(snap.namespace, combined, snap.busCfg, snap.endpoints)
}

// VerifyAppliedBusSnapshot re-checks that no reload, compensation, deferred
// acceptance, appliedGen advance, active graph swap, or sender process change
// occurred after snap was captured.
func VerifyAppliedBusSnapshot(snap *AppliedBusSnapshot) error {
	if snap == nil {
		return ErrAppliedConfigChanged
	}
	if snap.server == nil {
		return ErrAppliedConfigChanged
	}
	if err := snap.server.ConfigUnsettled(); err != nil {
		return err
	}
	if snap.server.appliedGen.Load() != snap.gen {
		return ErrAppliedConfigChanged
	}
	if snap.server.DeliveryGraph() != snap.activeGraph {
		return ErrAppliedConfigChanged
	}
	if name, isProcess := snap.sender.Issuer(); isProcess {
		if pm := snap.server.procManager.Load(); pm != nil {
			if pm.Get(name) != snap.senderProc {
				return ErrAppliedConfigChanged
			}
		}
	}
	return nil
}

func cloneDeliveryPeer(p *busgraph.DeliveryPeer) busgraph.DeliveryPeer {
	cp := *p
	cp.SecondaryPaths = slices.Clone(p.SecondaryPaths)
	cp.Bus = p.Bus.Clone()
	cp.OwnBus = p.OwnBus.Clone()
	cp.ParentBus = p.ParentBus.Clone()
	cp.SessionFacts = maps.Clone(p.SessionFacts)
	return cp
}

// dedupDeliveryPeerSecondaryPaths strips any secondary lookup path shared by
// more than one participant across the combined preview set (matching
// reactor.dedupSecondaryPaths) so an ambiguous IP alias grants no read to
// either peer while canonical paths remain intact.
func dedupDeliveryPeerSecondaryPaths(peers []busgraph.DeliveryPeer) {
	if len(peers) < 2 {
		return
	}
	counts := make(map[string]int, len(peers))
	for i := range peers {
		for _, sp := range peers[i].SecondaryPaths {
			counts[sp]++
		}
	}
	for i := range peers {
		if len(peers[i].SecondaryPaths) == 0 {
			continue
		}
		kept := peers[i].SecondaryPaths[:0]
		for _, sp := range peers[i].SecondaryPaths {
			if counts[sp] == 1 {
				kept = append(kept, sp)
			}
		}
		if len(kept) == 0 {
			peers[i].SecondaryPaths = nil
		} else {
			peers[i].SecondaryPaths = kept
		}
	}
}
