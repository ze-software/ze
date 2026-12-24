// Design: docs/architecture/wire/nlri-bgpls.md -- native snapshot replacement

package ls_export

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/linkstateevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type exportDomainKey struct {
	source string
	domain linkstateevents.Domain
}

type exportDomain struct {
	generation uint64
	routes     map[string]exportedRoute
}

// The worker mutates sent until shutdown joins it; cleanup then owns that state.
// A peer-up event replaces the session pointer, never a map being reconciled.
type exportPeer struct {
	sent     map[string]exportedRoute
	refresh  uint64 // Protected by topologyExporter.mu.
	replayed uint64 // Written only by the worker after a successful replay.
}

type exportDispatcher interface {
	UpdateRouteWithMetaResult(context.Context, string, string, map[string]any) (*rpc.UpdateRouteOutput, error)
}

// topologyExporter stores one encoded replacement per domain and one successful
// advertisement set per attached peer. The wake channel coalesces changes; it
// never drops the latest desired database. Worker and cleanup sends are serialized.
type topologyExporter struct {
	mu                 sync.Mutex
	domains            map[exportDomainKey]exportDomain
	peers              map[string]*exportPeer
	sourceErrors       map[exportDomainKey]string // Last snapshot refusal per native domain; a zero domain means the snapshot named none.
	peerErrors         map[string]string          // Last advertisement error per active peer.
	snapshotRequestErr string                     // Last topology snapshot request failure.
	config             exportConfig
	ready              bool
	request            bool
	wake               chan struct{}
	dispatch           exportDispatcher
	workerMu           sync.Mutex
	workerStop         context.CancelFunc
	workerDone         <-chan struct{}
}

func newTopologyExporter(dispatch exportDispatcher) *topologyExporter {
	return &topologyExporter{
		domains:      make(map[exportDomainKey]exportDomain),
		peers:        make(map[string]*exportPeer),
		sourceErrors: make(map[exportDomainKey]string),
		peerErrors:   make(map[string]string),
		wake:         make(chan struct{}, 1),
		dispatch:     dispatch,
	}
}

func (e *topologyExporter) signal() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *topologyExporter) replace(source string, snapshot *linkstateevents.Snapshot) error {
	if snapshot == nil {
		err := errors.New("nil native topology snapshot")
		// A nil snapshot names no domain, so its refusal belongs to the source.
		e.recordSourceErrorIfEnabled(exportDomainKey{source: source}, err)
		return err
	}
	key := exportDomainKey{source: source, domain: snapshot.Domain}
	if len(snapshot.Nodes)+len(snapshot.Links)+len(snapshot.Prefixes)+len(snapshot.SIDs) > linkstateevents.RouteMax {
		err := errors.New("native topology snapshot exceeds route limit")
		e.recordSourceErrorIfEnabled(key, err)
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.config.enabled {
		return nil
	}
	if previous, exists := e.domains[key]; exists && snapshot.Generation < previous.generation {
		return nil
	}
	view := *snapshot
	mapping := key
	mapping.domain.Identifier = 0
	if identifier, configured := e.config.domains[mapping]; configured {
		view.Domain.Identifier = identifier
	}
	routes, err := encodeTopology(&view)
	if err != nil {
		e.sourceErrors[key] = err.Error()
		return err
	}
	total := len(routes)
	for domain, state := range e.domains {
		if domain == key {
			continue
		}
		total += len(state.routes)
		for identity, route := range routes {
			if previous, exists := state.routes[identity]; exists {
				if !bytes.Equal(previous.attributes, route.attributes) {
					conflictErr := fmt.Errorf("native domains disagree on BGP-LS NLRI %x", route.nlri)
					e.sourceErrors[key] = conflictErr.Error()
					return conflictErr
				}
			}
		}
	}
	if total > linkstateevents.RouteMax {
		limitErr := errors.New("native topology export exceeds route limit")
		e.sourceErrors[key] = limitErr.Error()
		return limitErr
	}
	// Keep an empty generation tombstone until disable so a late snapshot cannot
	// resurrect a removed domain. Producers serialize generation across teardown.
	e.domains[key] = exportDomain{generation: snapshot.Generation, routes: routes}
	// One source publishes one snapshot per domain (a level, an area), so an
	// accepted domain says nothing about a refused one. It does show that the
	// source sends real snapshots again, which ends a nil snapshot's refusal.
	delete(e.sourceErrors, key)
	delete(e.sourceErrors, exportDomainKey{source: source})
	e.signal()
	return nil
}

func (e *topologyExporter) recordSourceErrorIfEnabled(key exportDomainKey, err error) {
	e.mu.Lock()
	if e.config.enabled {
		e.sourceErrors[key] = err.Error()
	}
	e.mu.Unlock()
}

func (e *topologyExporter) setSnapshotRequestErr(err error) {
	e.mu.Lock()
	if err != nil {
		e.snapshotRequestErr = err.Error()
	} else {
		e.snapshotRequestErr = ""
	}
	e.mu.Unlock()
}

func (e *topologyExporter) setPeerError(peer string, session *exportPeer, err error) {
	e.mu.Lock()
	if e.peers[peer] == session {
		e.peerErrors[peer] = err.Error()
	}
	e.mu.Unlock()
}

func (e *topologyExporter) clearPeerError(peer string, session *exportPeer) {
	e.mu.Lock()
	if e.peers[peer] == session {
		delete(e.peerErrors, peer)
	}
	e.mu.Unlock()
}

func (e *topologyExporter) configure(config exportConfig) {
	e.mu.Lock()
	e.config = config
	clear(e.domains)
	clear(e.sourceErrors)
	clear(e.peerErrors)
	e.snapshotRequestErr = ""
	e.request = config.enabled
	e.mu.Unlock()
	e.signal()
}

func (e *topologyExporter) peerState(peer string, up bool) {
	e.mu.Lock()
	delete(e.peerErrors, peer)
	if up {
		// Each up event starts a new session, which has no advertisements yet.
		e.peers[peer] = &exportPeer{sent: make(map[string]exportedRoute)}
	} else {
		delete(e.peers, peer)
	}
	e.mu.Unlock()
	e.signal()
}

func (e *topologyExporter) peerRefresh(peer string) {
	e.mu.Lock()
	if session := e.peers[peer]; session != nil {
		session.refresh++
	}
	e.mu.Unlock()
	e.signal()
}

func (e *topologyExporter) start(request func() error) error {
	e.mu.Lock()
	e.ready = true
	e.request = false
	e.mu.Unlock()
	if err := request(); err != nil {
		e.setSnapshotRequestErr(err)
		return err
	}
	e.setSnapshotRequestErr(nil)
	e.signal()
	return nil
}

// resume starts at most one worker, including after a refused removal rolls
// back or the retained process receives a replacement configuration.
func (e *topologyExporter) resume(ctx context.Context, config exportConfig, request func() error) {
	e.workerMu.Lock()
	defer e.workerMu.Unlock()
	e.configure(config)
	if e.workerStop != nil {
		return
	}
	worker, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	e.workerStop, e.workerDone = stop, done
	// stopWorker MUST join this goroutine before the owning plugin returns.
	go func() {
		defer close(done)
		e.run(worker, request)
	}()
}

func (e *topologyExporter) stopWorker() {
	e.workerMu.Lock()
	defer e.workerMu.Unlock()
	e.stopWorkerLocked()
}

func (e *topologyExporter) stopWorkerLocked() {
	if e.workerStop == nil {
		return
	}
	e.workerStop()
	<-e.workerDone
	e.workerStop, e.workerDone = nil, nil
}

// shutdown retains failed withdrawals for another bye attempt. It leaves
// intake disabled until configuration rollback/re-enable explicitly resumes.
func (e *topologyExporter) shutdown(ctx context.Context) error {
	e.workerMu.Lock()
	defer e.workerMu.Unlock()
	e.stopWorkerLocked()
	e.configure(exportConfig{})
	return e.reconcile(ctx)
}

func (e *topologyExporter) run(ctx context.Context, request func() error) {
	// The exporter worker runs until its owning plugin cancels ctx.
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.wake:
			e.mu.Lock()
			ready, replay := e.ready, e.request
			if ready {
				e.request = false
			}
			e.mu.Unlock()
			if !ready {
				continue
			}
			if replay {
				if err := request(); err != nil {
					e.setSnapshotRequestErr(err)
					exportLogger.Error("native topology snapshot request failed",
						"code", codeDoctorBGPLSExportStale, "error", err)
				} else {
					e.setSnapshotRequestErr(nil)
				}
			}
			if err := e.reconcile(ctx); err != nil {
				exportLogger.Error("native topology advertisement failed",
					"code", codeDoctorBGPLSExportStale, "error", err)
			}
		}
	}
}

func (e *topologyExporter) reconcile(ctx context.Context) error {
	// Copy immutable desired routes under the source lock, then release it
	// before any engine call. Producers can publish while a peer is slow.
	e.mu.Lock()
	desired := make(map[string]exportedRoute)
	for _, domain := range e.domains {
		maps.Copy(desired, domain.routes)
	}
	peers := make([]string, 0, len(e.peers))
	sessions := make(map[string]*exportPeer, len(e.peers))
	refreshes := make(map[string]uint64, len(e.peers))
	for peer, session := range e.peers {
		peers = append(peers, peer)
		sessions[peer] = session
		refreshes[peer] = session.refresh
	}
	e.mu.Unlock()
	slices.Sort(peers)
	var failures []error
	deadline, bounded := ctx.Deadline()
	for i, peer := range peers {
		session := sessions[peer]
		replay := refreshes[peer] != session.replayed
		peerContext := ctx
		var cancel context.CancelFunc
		if bounded {
			// Reserve time for later collectors during bounded cleanup instead
			// of spending the entire shutdown grace on the first stalled peer.
			peerContext, cancel = context.WithTimeout(ctx, time.Until(deadline)/time.Duration(len(peers)-i))
		}
		err := e.reconcilePeer(peerContext, peer, session, desired, replay)
		if cancel != nil {
			cancel()
		}
		if err != nil {
			e.setPeerError(peer, session, err)
			failures = append(failures, fmt.Errorf("BGP-LS peer %s: %w", peer, err))
			continue
		}
		e.clearPeerError(peer, session)
		session.replayed = refreshes[peer]
	}
	return errors.Join(failures...)
}

func (e *topologyExporter) reconcilePeer(ctx context.Context, peer string, session *exportPeer, desired map[string]exportedRoute, replay bool) error {
	sent := session.sent
	keys := make([]string, 0, len(sent))
	for key := range sent {
		if _, exists := desired[key]; !exists {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	slices.Reverse(keys)
	// Keep the old advertisement set across refresh so source removals still
	// withdraw Links before Nodes, before any replacement is announced.
	for _, key := range keys {
		if !e.currentSession(peer, session) {
			return nil
		}
		if err := e.send(ctx, peer, sent[key], true, false); err != nil {
			return err
		}
		delete(sent, key)
	}
	keys = keys[:0]
	for key, route := range desired {
		if previous, exists := sent[key]; exists {
			if !replay {
				if bytes.Equal(previous.attributes, route.attributes) {
					continue
				}
			}
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if !e.currentSession(peer, session) {
			return nil
		}
		if err := e.send(ctx, peer, desired[key], false, replay); err != nil {
			return err
		}
		sent[key] = desired[key]
	}
	return nil
}

func (e *topologyExporter) currentSession(peer string, session *exportPeer) bool {
	e.mu.Lock()
	current := e.peers[peer] == session
	e.mu.Unlock()
	return current
}

func (e *topologyExporter) send(ctx context.Context, peer string, route exportedRoute, withdraw, replay bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	command := "update hex "
	if !withdraw {
		// ORIGIN IGP and empty AS_PATH are locally originated. The ordinary
		// reactor send path applies per-session AS handling and MP_REACH framing.
		attrs := make([]byte, 11+len(route.attributes))
		copy(attrs, []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x90, 29, 0, 0})
		binary.BigEndian.PutUint16(attrs[9:11], uint16(len(route.attributes)))
		copy(attrs[11:], route.attributes)
		command += "attr set " + hex.EncodeToString(attrs) + " nhop set self "
	}
	command += "nlri " + family.Family{AFI: family.AFIBGPLS, SAFI: family.SAFIBGPLinkState}.String()
	if withdraw {
		command += " del "
	} else {
		command += " add "
	}
	command += hex.EncodeToString(route.nlri)
	call, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var meta map[string]any
	if replay {
		// A collector refresh must bypass the engine's Adj-RIB-Out deduplication.
		meta = map[string]any{"replay": true}
	}
	result, err := e.dispatch.UpdateRouteWithMetaResult(call, peer, command, meta)
	if err != nil {
		return err
	}
	if err := result.Err(); err != nil {
		return err
	}
	if withdraw {
		if result.Withdrawn != 1 {
			return errors.New("BGP-LS withdrawal was not accepted")
		}
		return nil
	}
	if result.Announced != 1 {
		if !result.Retained() {
			return errors.New("BGP-LS announcement was not accepted")
		}
	}
	return nil
}
