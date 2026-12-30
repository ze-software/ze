// Design: docs/architecture/config/apply-ordering.md -- BGP peer operation handlers
// Related: reactor_peers.go -- peer add/remove primitives

package reactor

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var errPeerNotInReloadConfig = errors.New("peer not found in reload config")

// VerifyConfigOperation validates one BGP config operation of transaction txID
// without mutating state. The transaction's operations share one resolution
// of the candidate config (operationCandidateSlot) with its apply.
func (r *Reactor) VerifyConfigOperation(txID string, op *rpc.ConfigOperation) error {
	return (&reactorAPIAdapter{r: r}).verifyConfigOperation(txID, op)
}

// ApplyConfigOperation applies one BGP config operation and records its
// inverse. The journal names the operation's transaction when it carries one
// (sourcePolicyTransaction), and the transaction's operations then share one
// resolution of the candidate config with its verify.
func (r *Reactor) ApplyConfigOperation(op *rpc.ConfigOperation, j registry.ConfigJournal) (*rpc.ConfigOperationApplyOutput, error) {
	return (&reactorAPIAdapter{r: r}).applyConfigOperation(op, j)
}

func (a *reactorAPIAdapter) verifyConfigOperation(txID string, op *rpc.ConfigOperation) error {
	if op == nil {
		return errors.New("bgp operation verify requires an operation")
	}
	leave, err := a.r.operationCandidate.enterOperation(txID)
	if err != nil {
		return err
	}
	if leave != nil {
		defer leave()
	}
	switch op.Type {
	case configop.AddPeer:
		_, _, err := a.resolveOperationCandidate(txID, op)
		return err
	case configop.RemovePeer:
		_, err := a.runningPeerSettings(op)
		return err
	case configop.ModifyPeer:
		if _, err := a.runningPeerSettings(op); err != nil {
			return err
		}
		settings, policyResolved, err := a.resolveOperationCandidate(txID, op)
		if err != nil {
			return err
		}
		// RFC 8212 Section 3: D-1 refuses an import relaxation the session
		// cannot recover from, before any plugin applies the transaction.
		return a.verifyImportRelaxation(settings, policyResolved)
	case configop.ReconcilePeers:
		tree, err := operationBGPTree(op)
		if err != nil {
			return err
		}
		if inst := operationInstance(op); inst != "" {
			if len(tree) == 0 {
				return nil
			}
			loadedInst, err := a.r.loadInstanceConfig(inst, tree)
			if err != nil {
				return err
			}
			if err := a.r.validateCandidateOpenSizes(loadedInst.peers); err != nil {
				return err
			}
			if err := a.r.resolveDisseminationSettings(loadedInst.peers, loadedInst.groups); err != nil {
				return err
			}
			// RFC 8212 Section 3
			return a.verifyImportRelaxations(loadedConfig{peers: loadedInst.peers, globals: loadedInst.globals, groups: loadedInst.groups})
		}
		loaded, err := a.loadOperationPeers(txID, tree)
		if err != nil {
			return err
		}
		if err := a.r.resolveDisseminationSettings(loaded.peers, loaded.groups); err != nil {
			return err
		}
		if err := a.r.verifyRangesOverCreatedPeers(loaded.groups); err != nil {
			return err
		}
		// RFC 8212 Section 3
		return a.verifyImportRelaxations(loaded)
	case rpc.OperationSectionRetire:
		return fmt.Errorf("bgp operation %s not supported", op.Type)
	default:
		return fmt.Errorf("bgp operation %s not supported", op.Type)
	}
}

func (a *reactorAPIAdapter) applyConfigOperation(op *rpc.ConfigOperation, j configJournal) (*rpc.ConfigOperationApplyOutput, error) {
	if op == nil {
		return nil, errors.New("bgp operation apply requires an operation")
	}
	if j == nil {
		return nil, errors.New("bgp operation apply requires a journal")
	}
	// The journal names the operation's transaction when it carries one, and
	// the transaction's operations then share one candidate resolution with
	// its verify (operationCandidateSlot).
	var txID string
	if tx, ok := j.(sourcePolicyTransaction); ok {
		txID, _ = tx.SourcePolicyTransaction()
	}
	leave, err := a.r.operationCandidate.enterOperation(txID)
	if err != nil {
		return nil, err
	}
	if leave != nil {
		defer leave()
	}
	// A config operation is a config APPLY, so it discards the operator's live
	// `subscribe` overrides, as the section apply does at the end of
	// reconcilePeersJournaled (R-10). It runs BEFORE the peer changes: a session
	// this operation restarts reaches Established inside the apply, and its
	// first events MUST already be delivered under the document's grant.
	if a.r.api != nil {
		a.r.api.DiscardRuntimeSubscriptions()
	}
	switch op.Type {
	case configop.AddPeer:
		settings, _, err := a.resolveOperationCandidate(txID, op)
		if err != nil {
			return nil, err
		}
		if err := a.ensureInstanceForOperation(op, settings, j); err != nil {
			return nil, err
		}
		return a.addPeerForOperation(settings, j)
	case configop.RemovePeer:
		settings, err := a.runningPeerSettings(op)
		if err != nil {
			return nil, err
		}
		if settings == nil {
			return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
		}
		subcode := message.NotifyCeasePeerDeconfigured
		if len(op.Params.Config) > 0 {
			// The remove half of a remove and add pair (bgpPeerOperation):
			// the peer stays configured, under the config it carries.
			subcode = message.NotifyCeaseOtherConfigChange
		} else if inst := canonicalInstance(settings.NetworkInstance); inst != "" && a.r.isInstanceDraining(inst) {
			subcode = message.NotifyCeaseAdminShutdown
		}
		if err := j.Record(
			func() error { return a.removePeerForOperation(settings, subcode) },
			func() error { return a.r.AddPeer(settings) },
		); err != nil {
			return nil, err
		}
		return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	case configop.ModifyPeer:
		oldSettings, err := a.runningPeerSettings(op)
		if err != nil {
			return nil, err
		}
		newSettings, policyResolved, err := a.resolveOperationCandidate(txID, op)
		if err != nil {
			return nil, err
		}
		if oldSettings == nil {
			return a.addPeerForOperation(newSettings, j)
		}
		swapped, err := a.swapPeerForOperation(newSettings, policyResolved, j)
		if err != nil {
			return nil, err
		}
		if swapped {
			a.emitOperationListenerReady(newSettings)
			return bgpOperationApplyOutput(newSettings), nil
		}
		return a.replacePeerForOperation(oldSettings, newSettings, j)
	case configop.ReconcilePeers:
		// The rest of the diff the peer operations before it did not carry
		// (bgpResidualOperation): the section apply's reconcile, under this
		// operation's journal, so its undo and its transaction are this one's.
		tree, err := operationBGPTree(op)
		if err != nil {
			return nil, err
		}
		if inst := operationInstance(op); inst != "" {
			if len(tree) == 0 {
				return a.removeInstanceForOperation(inst, j)
			}
			placement, hasPlacement, err := a.resolveOperationInstancePlacement(inst, op)
			if err != nil {
				return nil, err
			}
			a.r.mu.RLock()
			ic := a.r.instances[inst]
			var tableID uint32
			var vrfDevice string
			var members []string
			if ic != nil {
				tableID = ic.TableID
				vrfDevice = ic.VRFDevice
				members = slices.Clone(ic.MemberIfaces)
			}
			a.r.mu.RUnlock()
			if placement.Table != 0 {
				tableID = placement.Table
			}
			if hasPlacement && placement.Interfaces != nil {
				members = slices.Clone(placement.Interfaces)
			}
			if tableID == 0 {
				return nil, fmt.Errorf("bgp operation %s: network instance %q is not configured", op.Type, inst)
			}
			if ic == nil {
				a.r.clearInstanceDrainScope(inst)
			}
			if err := a.r.reconcileInstanceWithJournal(inst, tableID, vrfDevice, members, tree, false, j); err != nil {
				return nil, err
			}
			return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
		}
		loaded, err := a.loadOperationPeers(txID, tree)
		if err != nil {
			return nil, fmt.Errorf("bgp operation %s load peers: %w", op.Type, err)
		}
		if err := a.reconcilePeersJournaled(loaded.peers, loaded.globals, loaded.groups, "apply config operation", j); err != nil {
			return nil, err
		}
		return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	case rpc.OperationSectionRetire:
		return nil, fmt.Errorf("bgp operation %s not supported", op.Type)
	default:
		return nil, fmt.Errorf("bgp operation %s not supported", op.Type)
	}
}

// CommitConfigOperations is the operation commit of transaction txID, which
// the BGP plugin receives once, after the last operation of every owner
// applied. It refuses what CheckSourcePolicyTx refuses. A commit it lets
// through publishes the GTSM kernel state for the peers the operations left, so
// a commit that adds, removes or modifies many peers reconciles the kernel
// once: those operations publish nothing themselves, and a reconcile-peers
// operation publishes at its end like any other reconcile. A refused commit
// publishes nothing: its rollback follows, and then its receipt
// (CompleteSourcePolicyTx). The caller MUST NOT hold r.mu.
func (r *Reactor) CommitConfigOperations(txID string) error {
	if err := r.CheckSourcePolicyTx(txID); err != nil {
		return err
	}
	// RFC 5082 Section 3: a peer an operation added, replaced or gave a new TTL
	// gets its route and its filter rules, and a removed one leaves none.
	r.publishGTSMKernelState()
	return nil
}

// operationInstancePlacement carries the kernel table and interface bindings
// passed via Params.Spec or resolved from the candidate transaction tree.
type operationInstancePlacement struct {
	Table      uint32   `json:"table,omitempty"`
	Interfaces []string `json:"interfaces,omitempty"`
}

func (a *reactorAPIAdapter) resolveOperationInstancePlacement(inst string, op *rpc.ConfigOperation) (operationInstancePlacement, bool, error) {
	var placement operationInstancePlacement
	hasSpec := false
	if op != nil && len(op.Params.Spec) > 0 {
		if err := json.Unmarshal(op.Params.Spec, &placement); err != nil {
			return operationInstancePlacement{}, false, fmt.Errorf("bgp operation %s instance placement: %w", op.Type, err)
		}
		hasSpec = placement.Table != 0 || len(placement.Interfaces) > 0
	}
	if placement.Table == 0 && a != nil && a.r != nil {
		a.r.operationCandidate.mu.Lock()
		tree := a.r.operationCandidate.treeMap
		a.r.operationCandidate.mu.Unlock()
		if fromTree, ok := treeInstancePlacement(tree, inst); ok {
			placement.Table = fromTree.Table
			if len(placement.Interfaces) == 0 {
				placement.Interfaces = fromTree.Interfaces
			}
			hasSpec = true
		}
	}
	return placement, hasSpec, nil
}

func treeInstancePlacement(tree map[string]any, inst string) (operationInstancePlacement, bool) {
	if len(tree) == 0 {
		return operationInstancePlacement{}, false
	}
	if inst == "" {
		return operationInstancePlacement{}, false
	}
	netMap := configvalue.Section(networkinstance.ConfigRoot, tree)
	if netMap == nil {
		return operationInstancePlacement{}, false
	}
	for _, entry := range configvalue.ListEntries(netMap[networkinstance.InstanceListKey]) {
		if entry.Key != inst {
			continue
		}
		var out operationInstancePlacement
		switch raw := entry.Fields[networkinstance.TableLeaf].(type) {
		case int:
			if raw > 0 && int64(raw) <= math.MaxUint32 {
				out.Table = uint32(raw)
			}
		case uint32:
			out.Table = raw
		default:
			if n, ok := configvalue.Int(raw); ok && n > 0 && n <= math.MaxUint32 {
				out.Table = uint32(n)
			}
		}
		out.Interfaces = configvalue.LeafList(entry.Fields[networkinstance.InterfaceLeaf])
		return out, out.Table != 0 || len(out.Interfaces) > 0
	}
	return operationInstancePlacement{}, false
}

func (a *reactorAPIAdapter) ensureInstanceForOperation(op *rpc.ConfigOperation, settings *PeerSettings, j configJournal) error {
	inst := canonicalInstance(settings.NetworkInstance)
	if inst == "" {
		return nil
	}
	placement, hasPlacement, err := a.resolveOperationInstancePlacement(inst, op)
	if err != nil {
		return err
	}

	a.r.mu.RLock()
	prevIC := a.r.instances[inst]
	hadPrev := prevIC != nil
	var prevTableID uint32
	var prevVRFDevice string
	var prevMembers []string
	var prevCfg *Config
	if hadPrev {
		prevTableID = prevIC.TableID
		prevVRFDevice = prevIC.VRFDevice
		prevMembers = slices.Clone(prevIC.MemberIfaces)
		prevCfg = &Config{
			Port:                prevIC.Port,
			RouterID:            prevIC.RouterID,
			LocalAS:             prevIC.LocalAS,
			SharedRouterID:      prevIC.SharedRouterID,
			UpdateDelay:         prevIC.UpdateDelay,
			DrainOnShutdownSec:  prevIC.DrainOnShutdownSec,
			RestartUntil:        prevIC.RestartUntil,
			ForwardingPreserved: prevIC.ForwardingPreserved,
		}
	}
	defaultPort := a.r.config.Port
	defaultDrainSec := a.r.config.DrainOnShutdownSec
	a.r.mu.RUnlock()

	if !hadPrev {
		if placement.Table == 0 {
			return fmt.Errorf("%w: %s", ErrInstanceNotFound, inst)
		}
		cfg := &Config{
			Port:               defaultPort,
			RouterID:           settings.RouterID,
			LocalAS:            settings.LocalAS,
			DrainOnShutdownSec: defaultDrainSec,
		}
		members := slices.Clone(placement.Interfaces)
		return j.Record(
			func() error {
				a.r.clearInstanceDrainScope(inst)
				return a.r.ConfigureInstance(inst, placement.Table, "", members, cfg)
			},
			func() error { return a.r.RemoveInstance(inst) },
		)
	}

	nextTableID := prevTableID
	if placement.Table != 0 {
		nextTableID = placement.Table
	}
	nextMembers := prevMembers
	if hasPlacement && placement.Interfaces != nil {
		nextMembers = slices.Clone(placement.Interfaces)
	}
	placementChanged := nextTableID != prevTableID || !slices.Equal(nextMembers, prevMembers)
	if !placementChanged {
		a.r.clearInstanceDrainScope(inst)
		return nil
	}
	nextCfg := prevCfg
	if nextTableID != prevTableID {
		// The restart grant is about the routes of one table. Nothing of the last
		// run is in the table the instance moves to. The undo keeps the grant.
		moved := *prevCfg
		moved.RestartUntil = time.Time{}
		moved.ForwardingPreserved = false
		nextCfg = &moved
	}
	return j.Record(
		func() error {
			a.r.clearInstanceDrainScope(inst)
			return a.r.ConfigureInstance(inst, nextTableID, prevVRFDevice, nextMembers, nextCfg)
		},
		func() error {
			return a.r.ConfigureInstance(inst, prevTableID, prevVRFDevice, prevMembers, prevCfg)
		},
	)
}

type removedInstanceSnapshot struct {
	tableID   uint32
	vrfDevice string
	members   []string
	cfg       *Config
	groups    []*DynamicGroupConfig
	peers     []*PeerSettings
}

func (a *reactorAPIAdapter) snapshotInstanceForRemoval(inst string) (removedInstanceSnapshot, bool) {
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()
	ic := a.r.instances[inst]
	if ic == nil {
		return removedInstanceSnapshot{}, false
	}
	snap := removedInstanceSnapshot{
		tableID:   ic.TableID,
		vrfDevice: ic.VRFDevice,
		members:   slices.Clone(ic.MemberIfaces),
		cfg: &Config{
			Port:                ic.Port,
			RouterID:            ic.RouterID,
			LocalAS:             ic.LocalAS,
			SharedRouterID:      ic.SharedRouterID,
			UpdateDelay:         ic.UpdateDelay,
			DrainOnShutdownSec:  ic.DrainOnShutdownSec,
			RestartUntil:        ic.RestartUntil,
			ForwardingPreserved: ic.ForwardingPreserved,
		},
		groups: slices.Clone(ic.dynamicGroups),
	}
	for _, peer := range ic.peers {
		ps := peer.reloadSettingsSnapshot()
		if !ps.IsDynamic {
			snap.peers = append(snap.peers, ps)
		}
	}
	return snap, true
}

func (a *reactorAPIAdapter) removeInstanceForOperation(inst string, j configJournal) (*rpc.ConfigOperationApplyOutput, error) {
	snap, exists := a.snapshotInstanceForRemoval(inst)
	if !exists {
		return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
	}
	if err := j.Record(
		func() error { return a.r.RemoveInstance(inst) },
		func() error {
			if err := a.r.ConfigureInstance(inst, snap.tableID, snap.vrfDevice, snap.members, snap.cfg); err != nil {
				return err
			}
			if len(snap.groups) > 0 {
				a.r.SetDynamicGroupsInInstance(inst, snap.groups)
			}
			for _, ps := range snap.peers {
				if err := a.r.AddPeerInInstance(inst, ps); err != nil {
					return err
				}
			}
			return nil
		},
	); err != nil {
		return nil, err
	}
	return &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
}

// operationBGPTree reads the candidate bgp root a reconcile-peers operation
// carries.
func operationBGPTree(op *rpc.ConfigOperation) (map[string]any, error) {
	if len(op.Params.Config) == 0 {
		return nil, fmt.Errorf("bgp operation %s carries no candidate bgp root", op.Type)
	}
	var tree map[string]any
	if err := json.Unmarshal(op.Params.Config, &tree); err != nil {
		return nil, fmt.Errorf("bgp operation %s candidate bgp root: %w", op.Type, err)
	}
	return tree, nil
}

func (a *reactorAPIAdapter) emitOperationListenerReady(settings *PeerSettings) {
	if settings == nil || !settings.LocalAddress.IsValid() || a.r.eventBus == nil {
		return
	}
	readyPayload, err := json.Marshal(bgpListenerReadyPayload{
		Address:         settings.LocalAddress.String(),
		NetworkInstance: canonicalInstance(settings.NetworkInstance),
	})
	if err != nil {
		return
	}
	if _, emitErr := a.r.eventBus.Emit(bgpevents.Namespace, bgpevents.EventListenerReady, string(readyPayload)); emitErr != nil {
		addr := settings.LocalAddress.String()
		reactorLogger().Warn("bgp operation: listener-ready event not delivered",
			"code", bgpserver.CodeDoctorBGPPluginEventsUndelivered,
			"address", addr,
			"event", bgpevents.EventListenerReady,
			"why", "plugins or interface migration waiters watching listener readiness may miss this local address",
			"fix", bgpserver.PluginEventsUndeliveredFix,
			"error", emitErr)
		report.RaiseErrorFixOnce(reportSourceBGP, bgpserver.CodeDoctorBGPPluginEventsUndelivered, addr,
			report.FitMessage("BGP listener-ready event was not delivered for "+addr+": "+emitErr.Error()),
			bgpserver.PluginEventsUndeliveredFix, wellKnownScanLogInterval)
	}
}

// runningPeerSettings answers the settings the reactor is RUNNING for the peer
// this operation names. That state is what a remove-peer destroys, so it is
// also what the inverse recorded beside it restores.
//
// The reactor's own peer is the only complete source for it. The operation
// carries the peer's active config subtree in Params.OldConfig, but that
// subtree is the config FILE's, and this package's parser reads config leaves
// alone: the routes a peer originates, its filter chains, its loop-detection
// policy and its redistribution bindings are added afterwards by the full
// loader (peersAndDynamicGroups, ../config/peers.go), which lives in a package
// this one cannot import. Rebuilding the peer from the subtree here restored a
// session that announced nothing, and every field the loader adds was lost the
// same way (plan/journal/announced-state-never-replayed.md, 2026-09-08).
//
// The installed tree can name a peer boot skipped as incomplete. Its correction
// creates its first peer and its removal releases nothing, so that case returns
// nil settings. An otherwise missing running peer is an error.
func (a *reactorAPIAdapter) runningPeerSettings(op *rpc.ConfigOperation) (*PeerSettings, error) {
	peerName := firstOperationString(op.Params.Peer, op.Target.Peer, op.Params.Name, op.Target.Name)
	if peerName == "" {
		return nil, fmt.Errorf("bgp operation %s requires peer name", op.Type)
	}
	inst := operationInstance(op)

	a.r.mu.RLock()
	var found *Peer
	for _, peer := range a.r.peerMapLocked(inst) {
		settings := peer.Settings()
		if settings.Name != peerName {
			continue
		}
		// A dynamic member is named after the address it connected from
		// (buildDynamicPeerSettings, reactor_dynamic.go), never after a config
		// entry, so it is never what a config operation names -- not even when
		// an operator gives a configured peer that same name.
		if settings.IsDynamic {
			continue
		}
		found = peer
		break
	}
	a.r.mu.RUnlock()

	if found != nil {
		return found.settingsSnapshot(), nil
	}
	tree, err := config.TreeFromPluginMap(a.GetConfigTree())
	if err != nil {
		return nil, err
	}
	summary, err := infra.SummarizeBGPPeers(tree)
	if err != nil {
		return nil, err
	}
	for i := range summary.Incomplete {
		if summary.Incomplete[i].Instance == inst && summary.Incomplete[i].Name == peerName {
			return nil, nil //nolint:nilnil // Boot skipped this configured peer. Its first successful repair has no running settings to restore.
		}
	}
	return nil, fmt.Errorf("bgp operation %s peer %q is not running", op.Type, peerName)
}

// candidatePeerSettingsFromOperationConfig resolves op's candidate peer outside
// any transaction, so nothing is shared: resolveOperationCandidate with no
// transaction ID, without the import-policy report.
func (a *reactorAPIAdapter) candidatePeerSettingsFromOperationConfig(op *rpc.ConfigOperation) (*PeerSettings, error) {
	settings, _, err := a.resolveOperationCandidate("", op)
	return settings, err
}

// resolveOperationCandidate answers op's candidate peer, resolved once per
// transaction txID (operationCandidateSlot; empty resolves alone), and
// reports whether the settings carry the peer's effective import policy:
// false when they were built from the operation's config leaves alone, which
// carry no filter chain (peerSettingsFromOperationConfig).
func (a *reactorAPIAdapter) resolveOperationCandidate(txID string, op *rpc.ConfigOperation) (*PeerSettings, bool, error) {
	settings, err := a.reloadCandidatePeer(txID, op)
	if err == nil {
		return settings, true, nil
	}
	if !errors.Is(err, errPeerNotInReloadConfig) {
		return nil, false, err
	}
	settings, err = a.peerSettingsFromOperationConfig(op)
	return settings, false, err
}

// peerSettingsFromReloadConfig answers op's peer from the loaded candidate
// outside any transaction: reloadCandidatePeer with no transaction ID.
func (a *reactorAPIAdapter) peerSettingsFromReloadConfig(op *rpc.ConfigOperation) (*PeerSettings, error) {
	return a.reloadCandidatePeer("", op)
}

// reloadCandidatePeer answers a copy of op's peer from the candidate the
// reload function loads, loaded once per transaction txID
// (operationCandidateSlot), and errPeerNotInReloadConfig when the reactor has
// no reload function or the candidate does not name the peer.
func (a *reactorAPIAdapter) reloadCandidatePeer(txID string, op *rpc.ConfigOperation) (*PeerSettings, error) {
	if a == nil || a.r == nil || op == nil {
		return nil, errPeerNotInReloadConfig
	}
	a.r.mu.RLock()
	reloadFn := a.r.reloadFunc
	instTreeFn := a.r.instanceTreeReloadFunc
	instFileFn := a.r.instanceFileReloadFunc
	configPath := a.r.config.ConfigPath
	a.r.mu.RUnlock()
	peerName := firstOperationString(op.Params.Peer, op.Target.Peer, op.Params.Name, op.Target.Name)
	if peerName == "" {
		return nil, fmt.Errorf("bgp operation %s requires peer name", op.Type)
	}
	inst := operationInstance(op)
	var loaded loadedConfig
	var held bool
	var err error
	if inst == "" {
		if txID != "" {
			loaded, held, err = a.r.operationCandidate.fromTree(txID)
		}
		if !held {
			if reloadFn == nil || configPath == "" {
				return nil, errPeerNotInReloadConfig
			}
			loaded, err = a.r.operationCandidate.load(txID, configPath, reloadFn)
		}
	} else {
		if txID != "" {
			loaded, held, err = a.r.operationCandidate.fromTreeInstance(txID, inst, instTreeFn)
		}
		if !held {
			if instFileFn == nil {
				return nil, errPeerNotInReloadConfig
			}
			if configPath == "" {
				return nil, errPeerNotInReloadConfig
			}
			loaded, err = a.r.operationCandidate.loadInstance(txID, configPath, inst, instFileFn)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("bgp operation %s load candidate peer config: %w", op.Type, err)
	}
	candidate := copyOperationCandidate(loaded)
	if err := a.r.resolveDisseminationSettings(candidate.peers, candidate.groups); err != nil {
		return nil, fmt.Errorf("bgp operation %s resolve candidate output ownership: %w", op.Type, err)
	}
	peer, err := operationCandidatePeer(candidate.peers, peerName)
	if held && err != nil {
		// The coordinator supplied the complete tree. A name it omits
		// cannot be reconstructed from a partial operation body.
		return nil, fmt.Errorf("bgp operation %s: transaction %s candidate has no peer %q", op.Type, txID, peerName)
	}
	if peer != nil {
		peer.NetworkInstance = inst
	}
	return peer, err
}

// peerSettingsFromOperationConfig builds a peer from the candidate config the
// operation embeds. It is the second half of candidatePeerSettingsFromOperationConfig
// and has one caller, because it reads the config LEAVES alone: a peer this
// parser builds carries no route, no filter chain and no redistribution
// binding, which the full loader adds and the reload route above therefore
// answers with. It stands for the peer that the loaded candidate does not name,
// and resolves runtime output ownership against the running peer set and
// dynamic groups just as reloadCandidatePeer does.
func (a *reactorAPIAdapter) peerSettingsFromOperationConfig(op *rpc.ConfigOperation) (*PeerSettings, error) {
	raw := op.Params.Config
	if len(raw) == 0 {
		return nil, fmt.Errorf("bgp operation %s requires peer config", op.Type)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("bgp operation %s unmarshal peer config: %w", op.Type, err)
	}

	peerName := firstOperationString(op.Params.Peer, op.Target.Peer, op.Params.Name, op.Target.Name)
	if peerName == "" {
		return nil, fmt.Errorf("bgp operation %s requires peer name", op.Type)
	}

	bgpRoot := root
	if wrapped, ok := root["bgp"].(map[string]any); ok {
		bgpRoot = wrapped
	}
	localAS := operationRootLocalAS(bgpRoot)
	routerID := operationRootRouterID(bgpRoot)

	peerTree := root
	if peerSection, ok := bgpRoot[configListNamePeer].(map[string]any); ok {
		rawPeer, exists := peerSection[peerName]
		if !exists {
			return nil, fmt.Errorf("bgp operation %s peer %q not found in config", op.Type, peerName)
		}
		m, ok := rawPeer.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("bgp operation %s peer %q has type %T", op.Type, peerName, rawPeer)
		}
		peerTree = m
	}
	explicitPort := operationPeerRemotePortExplicit(peerTree)

	settings, err := parsePeerFromTree(peerName, peerTree, localAS, routerID)
	if err != nil {
		return nil, err
	}
	settings.Name = peerName
	settings.NetworkInstance = operationInstance(op)
	if a == nil {
		return settings, nil
	}
	if a.r == nil {
		return settings, nil
	}
	if !explicitPort && a.r.config != nil {
		if port := a.r.config.Port; port > 0 && port <= 65535 {
			settings.Port = uint16(port)
		}
	}
	peers := a.operationConfigDisseminationPeers(peerName, settings)
	if err := a.r.resolveDisseminationSettings(peers, dynamicGroupsNotRead); err != nil {
		return nil, fmt.Errorf("bgp operation %s resolve candidate output ownership: %w", op.Type, err)
	}
	return settings, nil
}

// operationConfigDisseminationPeers assembles the static peer population with
// candidate replacing any running static peer of the same name or endpoint, so
// resolveDisseminationSettings evaluates the candidate beside the surviving
// peers when no full reload config was read.
func (a *reactorAPIAdapter) operationConfigDisseminationPeers(peerName string, candidate *PeerSettings) []*PeerSettings {
	inst := canonicalInstance(candidate.NetworkInstance)
	a.r.mu.RLock()
	peerMap := a.r.peerMapLocked(inst)
	running := make([]*Peer, 0, len(peerMap))
	for _, peer := range peerMap {
		running = append(running, peer)
	}
	a.r.mu.RUnlock()

	candidateKey := candidate.PeerKey()
	peers := make([]*PeerSettings, 0, len(running)+1)
	for _, peer := range running {
		snapshot := peer.settingsSnapshot()
		if snapshot.IsDynamic {
			continue
		}
		if snapshot.Name == peerName {
			continue
		}
		if snapshot.PeerKey() == candidateKey {
			continue
		}
		peers = append(peers, snapshot)
	}
	return append(peers, candidate)
}

// operationPeerRemotePortExplicit reports whether the operation's peer config
// names the port Ze dials, which is the one value the daemon's port would
// otherwise supply.
//
// connection > local > port is not that value. It names the port a listener of
// this peer's own answers on (PeerSettings.LocalPort), so a config carrying it
// alone has said nothing about the dial target. It was read here until
// 2026-09-06, when one field carried both endpoints (peer_settings.go).
func operationPeerRemotePortExplicit(peer map[string]any) bool {
	conn, ok := peer["connection"].(map[string]any)
	if !ok {
		return false
	}
	remote, ok := conn["remote"].(map[string]any)
	if !ok {
		return false
	}
	_, exists := remote["port"]
	return exists
}

func (a *reactorAPIAdapter) addPeerForOperation(settings *PeerSettings, j configJournal) (*rpc.ConfigOperationApplyOutput, error) {
	if err := j.Record(
		func() error { return a.r.AddPeer(settings) },
		func() error { return a.removePeerForOperation(settings, message.NotifyCeasePeerDeconfigured) },
	); err != nil {
		return nil, err
	}
	a.emitOperationListenerReady(settings)
	return bgpOperationApplyOutput(settings), nil
}

// replacePeerForOperation removes the peer running under old and adds it again
// under next. The neighbor stays configured between the two halves, so a
// connection it opens meanwhile waits for the new peer, and no dynamic group
// takes its address (peer_replacement.go). The undo steps mark the same gap in
// the other direction, so after a failed add the mark stays until the rollback
// has put the old peer back.
func (a *reactorAPIAdapter) replacePeerForOperation(old, next *PeerSettings, j configJournal) (*rpc.ConfigOperationApplyOutput, error) {
	inst := canonicalInstance(next.NetworkInstance)
	key := next.PeerKey()
	begin := func() error {
		a.r.beginPeerReplacementInInstance(inst, key)
		return nil
	}
	end := func() error {
		a.r.endPeerReplacementInInstance(inst, key)
		return nil
	}
	if err := j.Record(begin, end); err != nil {
		return nil, err
	}
	if err := j.Record(
		func() error { return a.removePeerForOperation(old, message.NotifyCeaseOtherConfigChange) },
		func() error { return a.r.AddPeer(old) },
	); err != nil {
		return nil, err
	}
	out, err := a.addPeerForOperation(next, j)
	if err != nil {
		return nil, err
	}
	if err := j.Record(end, begin); err != nil {
		return nil, err
	}
	return out, nil
}

// removePeerForOperation removes the connection named by the operation, even
// when another peer uses the same remote address on a different port.
func (a *reactorAPIAdapter) removePeerForOperation(settings *PeerSettings, subcode uint8) error {
	inst := canonicalInstance(settings.NetworkInstance)
	key := settings.PeerKey()
	r := a.r
	r.mu.Lock()
	peer := r.peerMapLocked(inst)[key]
	if peer != nil {
		current := peer.Settings()
		if current.Name == settings.Name && !current.IsDynamic {
			removal := r.removePeerInInstanceLocked(inst, key, peer, subcode)
			r.mu.Unlock()
			r.completeRemovals(removal)
			return nil
		}
	}
	r.mu.Unlock()
	return fmt.Errorf("%w: %s at %s", ErrPeerNotFound, settings.Name, key)
}

// swapPeerForOperation applies a modify-peer to the RUNNING session where the
// change is one a running session can take, and reports whether it did.
//
// The decision is peerSettingsSwapPlan's, which is the decision
// reconcilePeersJournaled takes for the same peer on the section apply path
// (reactor_api.go). Both paths MUST reach it: a modify-peer that always removed
// and re-added bounced the session for a change the reload was able to swap in
// place, so the operator lost the session, the peer re-learned every route, and
// which path the reload took decided whether that happened.
//
// A dynamic peer is never swapped. Its running settings were resolved at
// establishment rather than read from the configuration
// (resolveDynamicPeerSettings, reactor_dynamic.go), so they are not a candidate
// the config entry can be diffed against, and its establishment goroutine
// writes fields applyHotSwappableSettings would write here.
func (a *reactorAPIAdapter) swapPeerForOperation(next *PeerSettings, policyResolved bool, j configJournal) (bool, error) {
	if next == nil {
		return false, nil
	}
	inst := canonicalInstance(next.NetworkInstance)
	key := next.PeerKey()

	a.r.mu.RLock()
	peer := a.r.peerMapLocked(inst)[key]
	a.r.mu.RUnlock()
	if peer == nil {
		return false, nil
	}

	current := peer.reloadSettingsSnapshot()
	if current == nil || current.IsDynamic {
		return false, nil
	}

	apply, reason := peerSettingsSwapPlan(current, next, peer.currentSession())
	if reason != "" {
		reactorLogger().Info("peer restart required", "phase", "operation", "peer", key, "changed", reason)
		return false, nil
	}
	if err := a.swapPeerSettingsJournaled([]peerSettingsSwap{{key: key, next: next, apply: apply, policyUnresolved: !policyResolved}}, j); err != nil {
		return false, err
	}
	reactorLogger().Debug("peer settings swapped in place", "phase", "operation", "peer", key)
	return true, nil
}

func bgpOperationApplyOutput(settings *PeerSettings) *rpc.ConfigOperationApplyOutput {
	out := &rpc.ConfigOperationApplyOutput{Status: rpc.StatusOK}
	if settings.LocalAddress.IsValid() {
		out.Readiness = []rpc.ConfigOperationReadiness{{
			Namespace: bgpevents.Namespace,
			EventType: bgpevents.EventListenerReady,
			Resource:  settings.LocalAddress.String(),
		}}
	}
	return out
}

func operationRootLocalAS(root map[string]any) uint32 {
	asn, ok := operationNestedString(root, "session", "asn", "local")
	if !ok {
		return 0
	}
	var out uint32
	parseUint32FromString(asn, &out)
	return out
}

func operationRootRouterID(root map[string]any) uint32 {
	raw, ok := root["router-id"].(string)
	if !ok || raw == "" {
		return 0
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return 0
	}
	return ipToUint32(addr)
}

func operationNestedString(root map[string]any, path ...string) (string, bool) {
	var current any = root
	for _, part := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return "", false
		}
		current = m[part]
	}
	value, ok := current.(string)
	return value, ok
}

func firstOperationString(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func operationInstance(op *rpc.ConfigOperation) string {
	if op == nil {
		return ""
	}
	if op.NetworkInstance != "" {
		return canonicalInstance(op.NetworkInstance)
	}
	return canonicalInstance(op.Target.NetworkInstance)
}
