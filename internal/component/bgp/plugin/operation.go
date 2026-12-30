// Design: docs/architecture/config/apply-ordering.md -- BGP-owned operation decomposition
// Related: register.go -- SDK operation callback wiring

package plugin

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/capturediag"
	"github.com/ze-software/ze/internal/core/report"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/config"
	configtx "github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/capture"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const configRootBGP = "bgp"

const (
	bgpKeyPeer       = "peer"
	bgpKeyRouterID   = "router-id"
	bgpKeySession    = "session"
	bgpKeyASN        = "asn"
	bgpKeyConnection = "connection"
	bgpKeyRemote     = "remote"
	bgpKeyLocal      = "local"
)

var (
	errBGPOperationNoReactor          = errors.New("bgp operation: no reactor available")
	errBGPOperationUnsupportedReactor = errors.New("bgp operation: reactor does not support operation callbacks")
)

type bgpOperationReactor interface {
	// VerifyConfigOperation verifies one operation of the named transaction,
	// whose operations share one candidate resolution with its apply.
	VerifyConfigOperation(txID string, op *rpc.ConfigOperation) error
	ApplyConfigOperation(*rpc.ConfigOperation, registry.ConfigJournal) (*rpc.ConfigOperationApplyOutput, error)
	// CommitConfigOperations is the transaction's operation commit. It refuses
	// one whose in-place import invalidations ran out of admission budget, so
	// the transaction rolls back, and otherwise publishes the kernel state the
	// operations' peers need.
	CommitConfigOperations(txID string) error
	// CompleteSourcePolicyTx finalizes (accepted) or settles (rejected) the
	// transaction's import invalidations and resumes their sessions' input.
	CompleteSourcePolicyTx(ctx context.Context, txID string, accepted bool) error
}

// bgpOperationJournal is one config operation's journal. It carries the
// operation's transaction, so a swap that removes a peer's last accepting
// import policy can hold its undo until the whole reload is accepted or
// rejected (reactor.sourcePolicyTransaction). The section path's plain
// journal carries none, and the reactor refuses that change there.
type bgpOperationJournal struct {
	*sdk.Journal
	txID     string
	deadline time.Time
	// order is the journal's place in apply order, so a receipt that must
	// undo what is still recorded undoes the last operation first.
	order         uint64
	rollbackOwner registry.BGPReactorHandle
}

// bgpOperationJournalOrder issues bgpOperationJournal.order. Safe for
// concurrent use.
var bgpOperationJournalOrder atomic.Uint64

func newBGPOperationJournal(txID string, deadlineMS int64) *bgpOperationJournal {
	j := &bgpOperationJournal{Journal: sdk.NewJournal(), txID: txID, order: bgpOperationJournalOrder.Add(1)}
	if deadlineMS > 0 {
		j.deadline = time.UnixMilli(deadlineMS)
	}
	return j
}

// Rollback covers failures during apply, explicit rollback and the final
// rejection receipt, which can undo an operation the executor never reached.
func (j *bgpOperationJournal) Rollback() []error {
	errs := j.Journal.Rollback()
	if len(errs) != 0 {
		recordBGPRollbackFailure(j.rollbackOwner)
	}
	return errs
}

// SourcePolicyTransaction names the transaction and its apply deadline; a zero
// deadline means the operation carried none.
func (j *bgpOperationJournal) SourcePolicyTransaction() (string, time.Time) {
	return j.txID, j.deadline
}

func commitBGPOperations(txID string, handle registry.BGPReactorHandle) error {
	adapter, err := bgpOperationAdapter(handle)
	if err != nil {
		return err
	}
	return adapter.CommitConfigOperations(txID)
}

// handleBGPOperationCommit is the BGP plugin's operation commit callback for
// txID. It records the commit in the open captures, then hands it to the
// reactor. An import invalidation whose admission budget ran out refuses the
// commit there, and the transaction then rolls every operation back. A nil
// handle is a plugin with no reactor, which holds nothing to commit.
func handleBGPOperationCommit(txID string, handle registry.BGPReactorHandle) error {
	captureBGPConfigEvent(handle, capture.OpCommit, txID, nil)
	if handle == nil {
		return nil
	}
	if err := commitBGPOperations(txID, handle); err != nil {
		return fmt.Errorf("bgp operation commit: %w", err)
	}
	return nil
}

func completeBGPSourcePolicy(ctx context.Context, txID string, accepted bool, handle registry.BGPReactorHandle) error {
	adapter, err := bgpOperationAdapter(handle)
	if err != nil {
		return err
	}
	return adapter.CompleteSourcePolicyTx(ctx, txID, accepted)
}

// completeBGPExportReconcileSection finalizes pending export-policy
// reconciliations recorded during a section-level OnConfigApply.
func completeBGPExportReconcileSection(handle registry.BGPReactorHandle, accepted bool) {
	completer, ok := handle.(interface{ CompleteExportReconcileTx(string, bool) })
	if !ok {
		return
	}
	completer.CompleteExportReconcileTx("", accepted)
}

// completeBGPTransaction is the BGP plugin's config-complete receipt for
// txID. journals holds every operation journal still recorded, keyed by
// operationJournalKey; the caller holds the lock that guards it.
//
// On rejection the journals of txID still recorded are rolled back first, last
// operation first, so an import invalidation the executor's rollback never
// reached is undone with its settings restore (RFC 8212 Section 3: the
// candidate's rejecting policy is withdrawn before the owners restore the
// source's routes), and only then is the source-policy receipt delivered,
// which resumes the paused input under the restored policy. On acceptance the
// receipt finalizes first and the journals are discarded. Either way no
// journal of txID is left behind. complete is the reactor's source-policy
// receipt (completeBGPSourcePolicy), nil when no reactor runs.
func completeBGPTransaction(ctx context.Context, txID string, accepted bool, journals map[string]*bgpOperationJournal,
	complete func(context.Context, string, bool) error,
) error {
	var held []*bgpOperationJournal
	for key, j := range journals {
		if strings.HasPrefix(key, txID+"\x00") {
			held = append(held, j)
			delete(journals, key)
		}
	}
	slices.SortFunc(held, func(a, b *bgpOperationJournal) int { return cmp.Compare(b.order, a.order) })
	var result error
	if !accepted {
		for _, j := range held {
			if errs := j.Rollback(); len(errs) > 0 {
				result = errors.Join(result, fmt.Errorf("bgp transaction %s rejected: undo of an operation the rollback did not reach failed: %w", txID, errors.Join(errs...)))
			}
		}
	}
	if complete != nil {
		result = errors.Join(result, complete(ctx, txID, accepted))
	}
	if accepted {
		for _, j := range held {
			j.Discard()
		}
	}
	return errors.Join(result, ctx.Err())
}

func init() {
	if err := configtx.RegisterOperationDecomposer(configRootBGP, decomposeBGPOperations); err != nil {
		slog.Error("register bgp operation decomposer", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		panic("BUG: register bgp operation decomposer failed")
	}
	if err := configtx.RegisterOperationDecomposer(instanceRootBGP, decomposeBGPOperations); err != nil {
		slog.Error("register bgp instance operation decomposer", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
		panic("BUG: register bgp instance operation decomposer failed")
	}
	// This root registers no constraint rule. Its four rules each said one
	// thing, that a peer or a listener needs its local address to exist, and
	// each had to spell the `interface` root's operation labels to say it.
	// The peer operations declare that address in Consumes instead, and the
	// graph derives the same two edges from the address operation that
	// produces it (BuildOperationGraph in the transaction package).
	if err := configtx.RegisterSettlementRule(configtx.SettlementRule{
		ID:           "bgp-add-peer-settles-listener-ready",
		Operation:    configtx.OperationSelector{Type: configop.AddPeer, ResourceKind: configtx.ResourcePeer},
		Readiness:    configtx.ConfigOperationReadiness{Namespace: bgpevents.Namespace, EventType: "listener-ready"},
		ResourceFrom: configtx.SettlementResourceAddress,
		Timeout:      10 * time.Second,
	}); err != nil {
		slog.Error("register bgp settlement rule", "code", diagnostic.CodeDoctorInternalDefect, "error", err)
	}
}

// bgpInstancePlacementSpec carries the kernel routing table and interface
// bindings of a named network-instance BGP operation when it runs on the
// decomposed operation path without a full section-apply tree reload.
type bgpInstancePlacementSpec struct {
	Table      uint32   `json:"table,omitempty"`
	Interfaces []string `json:"interfaces,omitempty"`
}

func decomposeBGPOperations(_ context.Context, req configtx.DecomposeRequest) ([]configtx.ConfigOperation, error) {
	isInstanceRoot := false
	switch req.Root {
	case configRootBGP:
	case instanceRootBGP:
		isInstanceRoot = true
	default:
		return nil, nil
	}
	rawInstance := cmp.Or(req.NetworkInstance, req.Diff.NetworkInstance)
	var instance string
	if isInstanceRoot {
		if rawInstance == "" {
			return nil, fmt.Errorf("bgp operation decompose: %s requires a named network instance", instanceRootBGP)
		}
		if rawInstance == ni.DefaultName {
			return nil, fmt.Errorf("bgp operation decompose: %s requires a named network instance", instanceRootBGP)
		}
		instance = rawInstance
	} else if rawInstance != "" && rawInstance != ni.DefaultName {
		return nil, fmt.Errorf("bgp operation decompose: %s does not accept network instance %q", configRootBGP, rawInstance)
	}

	touchesPeer, err := bgpDiffTouchesPeer(req.Diff, instance)
	if err != nil {
		return nil, fmt.Errorf("bgp operation decompose diff: %w", err)
	}
	var activeRoot, candidateRoot map[string]any
	if isInstanceRoot {
		activeRoot, err = parseInstanceBGPOperationSection(instance, req.ActiveRoot)
		if err != nil {
			return nil, fmt.Errorf("bgp operation decompose active: %w", err)
		}
		candidateRoot, err = parseInstanceBGPOperationSection(instance, req.CandidateRoot)
		if err != nil {
			return nil, fmt.Errorf("bgp operation decompose candidate: %w", err)
		}
	} else {
		activeRoot, err = parseBGPSection(req.ActiveRoot)
		if err != nil {
			return nil, fmt.Errorf("bgp operation decompose active: %w", err)
		}
		candidateRoot, err = parseBGPSection(req.CandidateRoot)
		if err != nil {
			return nil, fmt.Errorf("bgp operation decompose candidate: %w", err)
		}
	}
	activePeers, err := collectBGPImportLayers(activeRoot)
	if err != nil {
		return nil, fmt.Errorf("bgp operation decompose active peers: %w", err)
	}
	candidatePeers, err := collectBGPImportLayers(candidateRoot)
	if err != nil {
		return nil, fmt.Errorf("bgp operation decompose candidate peers: %w", err)
	}
	if req.Origin.Cause != configtx.ReloadApplies {
		leaveOutPeersLeftDown(activePeers, candidatePeers)
	}
	// A commit that disturbs an address reaches this root with no diff at all.
	// Stop and start the sessions bound to it even if their settings stay equal.
	disturbed := req.DisturbedAddresses
	peersDiffer := bgpOperationPeersDiffer(activePeers, candidatePeers)
	blockAddedOrRemoved := isInstanceRoot && (len(activeRoot) == 0) != (len(candidateRoot) == 0)
	blockRemoved := isInstanceRoot && len(activeRoot) > 0 && len(candidateRoot) == 0
	placementGiven := isInstanceRoot && len(candidateRoot) > 0 && (req.Diff.Table != 0 || len(req.Diff.Interfaces) > 0)
	var placementSpec json.RawMessage
	if placementGiven {
		placementSpec, err = json.Marshal(bgpInstancePlacementSpec{
			Table:      req.Diff.Table,
			Interfaces: req.Diff.Interfaces,
		})
		if err != nil {
			return nil, fmt.Errorf("bgp operation decompose placement: %w", err)
		}
	}
	hasDiff := bgpDiffHasChanges(req.Diff)
	skeletonChanged, err := bgpPeerlessSkeletonChanged(req.Root, activeRoot, candidateRoot)
	if err != nil {
		return nil, fmt.Errorf("bgp operation decompose skeleton: %w", err)
	}
	if isInstanceRoot {
		if !touchesPeer && len(disturbed) == 0 && !bgpImportLayersChanged(activePeers, candidatePeers) && !peersDiffer && !blockAddedOrRemoved && !hasDiff && !skeletonChanged && !placementGiven {
			return nil, nil
		}
	} else {
		if !touchesPeer && len(disturbed) == 0 && !bgpImportLayersChanged(activePeers, candidatePeers) && !peersDiffer {
			return nil, nil
		}
	}
	// Find endpoints that change owners before moving any session.
	// The reactor refuses a peer for either reading of its endpoint: the address
	// as it is written, and the address with the interface the peer is on.
	oldOwners := make(map[netip.AddrPort]string, len(activePeers))
	for name, peer := range activePeers {
		if peer.remote.IsValid() {
			oldOwners[peer.remote] = name
			oldOwners[peer.neighbor] = name
		}
	}
	reassigned := make(map[string]bool)
	for name, peer := range candidatePeers {
		for _, endpoint := range []netip.AddrPort{peer.remote, peer.neighbor} {
			if owner := oldOwners[endpoint]; owner != "" && owner != name {
				reassigned[name] = true
				reassigned[owner] = true
			}
		}
	}

	var ops, replacements []configtx.ConfigOperation
	// replace stops a peer and starts it again. A peer that takes the endpoint of
	// another one starts after every stop, so the former owner has left.
	replace := func(name string, active, candidate *bgpOperationPeer) {
		if instance == "" && req.Root == configRootBGP {
			ops = append(ops, bgpPeerOperation(configop.RemovePeer, name, active.localAddress, candidate.raw, active.raw, disturbed))
			add := bgpPeerOperation(configop.AddPeer, name, candidate.localAddress, candidate.raw, nil, disturbed)
			if reassigned[name] {
				replacements = append(replacements, add)
				return
			}
			ops = append(ops, add)
			return
		}
		ops = append(ops, bgpPeerOperationInInstance(req.Root, instance, configop.RemovePeer, name, active.localAddress, candidate.raw, active.raw, disturbed))
		add := bgpPeerOperationInInstance(req.Root, instance, configop.AddPeer, name, candidate.localAddress, candidate.raw, nil, disturbed)
		if len(placementSpec) > 0 {
			add.Params.Spec = placementSpec
		}
		if reassigned[name] {
			replacements = append(replacements, add)
			return
		}
		ops = append(ops, add)
	}
	var sameAddressChanges []bgpPeerChange
	for _, name := range sortedBGPPeerNames(activePeers) {
		activePeer := activePeers[name]
		candidatePeer, exists := candidatePeers[name]
		if !exists {
			rem := bgpPeerOperationInInstance(req.Root, instance, configop.RemovePeer, name, activePeer.localAddress, nil, activePeer.raw, disturbed)
			if blockRemoved {
				rem.Consumes = append(rem.Consumes, configtx.ResourceRef{
					Kind:            configtx.ResourceNetworkInstance,
					Name:            instance,
					NetworkInstance: instance,
				})
			}
			ops = append(ops, rem)
			continue
		}
		// Phase 2 and phase 5 of the requirement: the session is stopped
		// before the address it binds leaves the host and started after the
		// address arrives again, even where the peer's own config is byte for
		// byte what it was. The graph derives both edges from the address
		// this pair declares in Consumes.
		if peerBindingDisturbed(disturbed, activePeer.localAddress) {
			replace(name, &activePeer, &candidatePeer)
			continue
		}
		if string(activePeer.raw) == string(candidatePeer.raw) && activePeer.layers == candidatePeer.layers &&
			activePeer.remote == candidatePeer.remote && activePeer.localAddress == candidatePeer.localAddress &&
			activePeer.routerID == candidatePeer.routerID {
			continue
		}
		if activePeer.localAddress != candidatePeer.localAddress {
			replace(name, &activePeer, &candidatePeer)
			continue
		}
		sameAddressChanges = append(sameAddressChanges, bgpPeerChange{name: name, active: activePeer, candidate: candidatePeer})
	}
	rotatingIDs := peerRouterIDRotation(sameAddressChanges)
	for i := range sameAddressChanges {
		change := &sameAddressChanges[i]
		movesEndpoint := reassigned[change.name] && change.active.remote != change.candidate.remote
		movesRouterID := rotatingIDs && change.active.routerID != change.candidate.routerID
		if movesEndpoint || movesRouterID {
			ops = append(ops, bgpPeerOperationInInstance(req.Root, instance, configop.RemovePeer, change.name, change.active.localAddress, change.candidate.raw, change.active.raw, disturbed))
			replacements = append(replacements, bgpPeerOperationInInstance(req.Root, instance, configop.AddPeer, change.name, change.candidate.localAddress, change.candidate.raw, nil, disturbed))
		} else {
			ops = append(ops, bgpModifyPeerOperationInInstance(req.Root, instance, change.name, change.candidate.localAddress, change.candidate.raw, change.active.raw, disturbed))
		}
	}
	ops = append(ops, replacements...)
	for _, name := range sortedBGPPeerNames(candidatePeers) {
		if _, exists := activePeers[name]; exists {
			continue
		}
		candidatePeer := candidatePeers[name]
		add := bgpPeerOperationInInstance(req.Root, instance, configop.AddPeer, name, candidatePeer.localAddress, candidatePeer.raw, nil, disturbed)
		if len(placementSpec) > 0 {
			add.Params.Spec = placementSpec
		}
		ops = append(ops, add)
	}
	forceCover := len(ops) == 0 && (blockAddedOrRemoved || (isInstanceRoot && (hasDiff || skeletonChanged || placementGiven)))
	residual, err := bgpResidualOperation(req.Root, instance, activeRoot, candidateRoot, ops, disturbed, forceCover, blockRemoved, placementSpec)
	if err != nil {
		return nil, fmt.Errorf("bgp operation decompose residual: %w", err)
	}
	return append(ops, residual...), nil
}

// bgpResidualOperation carries the part of the diff ops leave behind. A
// participant that owns operations gets no section apply on the operation
// path (operationNodes in the transaction package), so a change no operation
// carries would never be applied: a bgp-level leaf such as router-id, a group
// level such as another group's hold-time, a dynamic group (a group-level
// template with no static peer), beside an operation for a peer, or a changed
// named-instance BGP block whose section owes coverage under
// checkOperationRootCoverage (AC-53). It answers one reconcile-peers operation
// when the bgp root without its static peer bodies differs on the two sides
// (bgpPeerlessSkeleton), whether or not every peer is covered, when a peer that
// no operation in ops names resolves to other settings, or when forceCover is
// set for a changed section with zero peer operations. Its apply is the section
// apply's reconcile (globals, dynamic groups, peers) under the operation's
// journal. The operation carries the candidate root and consumes every peer ops
// produce, so the graph runs it after them and the peers they already moved are
// unchanged by it; it consumes the local address of each residual peer the
// candidate keeps, as a binder does.
func bgpResidualOperation(root, instance string, activeRoot, candidateRoot map[string]any, ops []configtx.ConfigOperation, disturbed []string, forceCover, blockRemoved bool, placementSpec json.RawMessage) ([]configtx.ConfigOperation, error) {
	if len(ops) == 0 && !forceCover && !blockRemoved {
		return nil, nil
	}
	active, err := collectBGPEffectivePeers(root, activeRoot)
	if err != nil {
		return nil, fmt.Errorf("active: %w", err)
	}
	candidate, err := collectBGPEffectivePeers(root, candidateRoot)
	if err != nil {
		return nil, fmt.Errorf("candidate: %w", err)
	}
	covered := make(map[string]bool, len(ops))
	for i := range ops {
		if ops[i].Params.Peer != "" {
			covered[ops[i].Params.Peer] = true
		}
	}
	var residual []string
	for _, name := range slices.Sorted(maps.Keys(active)) {
		after, kept := candidate[name]
		if covered[name] {
			continue
		}
		if kept && after.resolved == active[name].resolved {
			continue
		}
		residual = append(residual, name)
	}
	for _, name := range slices.Sorted(maps.Keys(candidate)) {
		if _, existed := active[name]; existed {
			continue
		}
		if covered[name] {
			continue
		}
		residual = append(residual, name)
	}
	skeletonChanged, err := bgpPeerlessSkeletonChanged(root, activeRoot, candidateRoot)
	if err != nil {
		return nil, err
	}
	if !blockRemoved && len(residual) == 0 && !skeletonChanged && !forceCover {
		return nil, nil
	}
	data, err := json.Marshal(candidateRoot)
	if err != nil {
		return nil, fmt.Errorf("marshal candidate root: %w", err)
	}
	if blockRemoved {
		// Wait for every RemovePeer in this removed VRF via ResourceNetworkInstance
		// without consuming ResourcePeer, which would create a cycle in the destroy
		// graph (depgraph addDerivedEdges).
		var removeConsumes []configtx.ResourceRef
		if len(ops) == 0 && len(disturbed) > 0 {
			removeConsumes = peerAddressConsumesInInstance("", instance, disturbed)
		}
		return []configtx.ConfigOperation{{
			ID:     bgpOperationID(instance, "bgp-reconcile-peers"),
			Root:   root,
			Owner:  pluginNameBGP,
			Type:   configop.ReconcilePeers,
			Verb:   configtx.VerbDestroy,
			Target: configtx.ResourceRef{Kind: configtx.ResourcePeer, NetworkInstance: instance},
			Produces: []configtx.ResourceRef{{
				Kind:            configtx.ResourceNetworkInstance,
				Name:            instance,
				NetworkInstance: instance,
			}},
			Consumes:        removeConsumes,
			Params:          configtx.ConfigOperationParams{Config: data},
			NetworkInstance: instance,
		}}, nil
	}
	var consumes []configtx.ResourceRef
	for _, name := range slices.Sorted(maps.Keys(covered)) {
		consumes = append(consumes, configtx.ResourceRef{Kind: configtx.ResourcePeer, Peer: name, NetworkInstance: instance})
	}
	for _, name := range residual {
		if peer, kept := candidate[name]; kept {
			consumes = append(consumes, peerAddressConsumesInInstance(peer.localAddress, instance, disturbed)...)
		}
	}
	return []configtx.ConfigOperation{{
		ID:              bgpOperationID(instance, "bgp-reconcile-peers"),
		Root:            root,
		Owner:           pluginNameBGP,
		Type:            configop.ReconcilePeers,
		Verb:            configtx.VerbModify,
		Target:          configtx.ResourceRef{Kind: configtx.ResourcePeer, NetworkInstance: instance},
		Consumes:        consumes,
		Params:          configtx.ConfigOperationParams{Config: data, Spec: placementSpec},
		NetworkInstance: instance,
	}}, nil
}

// stripBGPChildPluginRoots deletes top-level keys of a cloned bgp map that are
// owned by nested child plugins registered under "<root>/<child>" (for example
// bgp/epe, bgp/ls-export, bgp/pre-policy-rib, or
// network/instance/*/bgp/pre-policy-rib). Those plugins own their own config
// roots and transaction paths; keeping their containers in bgp's skeleton or
// effective-peer view would make a child-plugin edit look like a bgp global
// change affecting every peer.
func stripBGPChildPluginRoots(root string, m map[string]any) {
	for _, child := range registry.ChildConfigRoots(root) {
		delete(m, child)
	}
}

// bgpPeerlessSkeletonChanged reports whether the bgp root differs on the two
// sides once every static peer body and registered child-plugin sub-root is
// taken out: the bgp-level leaves, each group's own leaves (a dynamic group's
// template and ranges among them), and the set and order of the groups. A
// change there is applied by the reconcile (globals, dynamic groups), never by
// a peer operation.
func bgpPeerlessSkeletonChanged(root string, activeRoot, candidateRoot map[string]any) (bool, error) {
	active, err := bgpPeerlessSkeleton(root, activeRoot)
	if err != nil {
		return false, fmt.Errorf("active: %w", err)
	}
	candidate, err := bgpPeerlessSkeleton(root, candidateRoot)
	if err != nil {
		return false, fmt.Errorf("candidate: %w", err)
	}
	return active != candidate, nil
}

// bgpPeerlessSkeleton marshals root with the static peer lists (at the bgp
// level and in every group) and registered child-plugin sub-roots removed.
// encoding/json sorts map keys, so two equal skeletons marshal to the same
// string.
func bgpPeerlessSkeleton(configRoot string, root map[string]any) (string, error) {
	skeleton := maps.Clone(root)
	delete(skeleton, bgpKeyPeer)
	stripBGPChildPluginRoots(configRoot, skeleton)
	if groups, ok := root["group"].(map[string]any); ok {
		levels := make(map[string]any, len(groups))
		for name, body := range groups {
			group, ok := body.(map[string]any)
			if !ok {
				return "", fmt.Errorf("group %s has type %T", name, body)
			}
			level := maps.Clone(group)
			delete(level, bgpKeyPeer)
			levels[name] = level
		}
		skeleton["group"] = levels
	}
	data, err := json.Marshal(skeleton)
	if err != nil {
		return "", fmt.Errorf("marshal bgp skeleton: %w", err)
	}
	return string(data), nil
}

// bgpEffectivePeer is what one peer's settings resolve from.
type bgpEffectivePeer struct {
	resolved     string
	localAddress string
}

// collectBGPEffectivePeers maps every peer, top-level or grouped, to the
// config its settings resolve from: the bgp level's own leaves (excluding
// registered child-plugin sub-roots), its group's name and own leaves, and its
// body (config.PeersFromTree layers them in that order). Two sides that map a
// peer to the same string resolve it alike.
func collectBGPEffectivePeers(configRoot string, root map[string]any) (map[string]bgpEffectivePeer, error) {
	level := maps.Clone(root)
	delete(level, bgpKeyPeer)
	delete(level, "group")
	stripBGPChildPluginRoots(configRoot, level)
	peers := make(map[string]bgpEffectivePeer)
	add := func(layer map[string]any, group string, groupLevel map[string]any) error {
		peerMap, err := bgpSubtree(layer, bgpKeyPeer)
		if err != nil {
			return err
		}
		for name, body := range peerMap {
			peer, ok := body.(map[string]any)
			if !ok {
				return fmt.Errorf("peer %s has type %T", name, body)
			}
			resolved, err := json.Marshal([]any{level, group, groupLevel, peer})
			if err != nil {
				return fmt.Errorf("marshal peer %s: %w", name, err)
			}
			peers[name] = bgpEffectivePeer{resolved: string(resolved), localAddress: bgpPeerLocalAddress(root, groupLevel, peer)}
		}
		return nil
	}
	if err := add(root, "", nil); err != nil {
		return nil, err
	}
	groups, err := bgpSubtree(root, "group")
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		group, ok := groups[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("group %s has type %T", name, groups[name])
		}
		groupLevel := maps.Clone(group)
		delete(groupLevel, bgpKeyPeer)
		if err := add(group, name, groupLevel); err != nil {
			return nil, err
		}
	}
	return peers, nil
}

// RFC 8212 Section 3: a change to an inherited import policy needs a peer
// operation under the commit journal, even when no peer leaf changed.
func bgpImportLayersChanged(active, candidate map[string]bgpOperationPeer) bool {
	for name, before := range active {
		if after, ok := candidate[name]; ok && before.layers != after.layers {
			return true
		}
	}
	return false
}

// collectBGPImportLayers reads the named peers and their inherited import,
// transport and identifier settings for the operation graph.
func collectBGPImportLayers(root map[string]any) (map[string]bgpOperationPeer, error) {
	bgpLayer, err := bgpImportLayer(root)
	if err != nil {
		return nil, err
	}
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, err
	}
	required, found := config.BGPPeerRequired(schema)
	if !found {
		return nil, errors.New("the configuration schema holds no list of BGP peers")
	}
	peers := make(map[string]bgpOperationPeer)
	portOverride, overridden := bgptypes.PortOverrideFromEnv()
	add := func(layer, group map[string]any, groupLayer any) error {
		peerMap, err := bgpSubtree(layer, bgpKeyPeer)
		if err != nil {
			return err
		}
		for name, rawPeer := range peerMap {
			body, ok := rawPeer.(map[string]any)
			if !ok {
				return fmt.Errorf("peer %s has type %T", name, rawPeer)
			}
			merged, err := cloneStringAnyMap(body)
			if err != nil {
				return fmt.Errorf("clone peer %s: %w", name, err)
			}
			injectBGPGlobalPeerDefaults(root, merged)
			data, err := json.Marshal(merged)
			if err != nil {
				return fmt.Errorf("marshal peer %s: %w", name, err)
			}
			peerLayer, err := bgpImportLayer(body)
			if err != nil {
				return fmt.Errorf("peer %s: %w", name, err)
			}
			layers, err := json.Marshal([]any{bgpLayer, groupLayer, peerLayer})
			if err != nil {
				return fmt.Errorf("marshal peer %s import layers: %w", name, err)
			}
			portText := bgpPeerLayerString(root, group, body, bgpKeyConnection, bgpKeyRemote, "port")
			port := uint16(bgptypes.DefaultBGPPort)
			if portText != "" {
				n, err := strconv.ParseUint(portText, 10, 16)
				if err != nil {
					return fmt.Errorf("peer %s remote port: %w", name, err)
				}
				port = uint16(n) //nolint:gosec // ParseUint limited n to 16 bits.
			}
			if overridden {
				port = portOverride
			}
			localAddress := bgpPeerLocalAddress(root, group, body)
			var remote, neighbor netip.AddrPort
			if addr, err := netip.ParseAddr(bgpPeerLayerString(root, group, body, bgpKeyConnection, bgpKeyRemote, "ip")); err == nil {
				remote = netip.AddrPortFrom(addr.Unmap(), port)
				neighbor = remote
				if local, err := netip.ParseAddr(localAddress); err == nil {
					neighbor = netip.AddrPortFrom(bgptypes.NeighborAddress(remote.Addr(), local), port)
				}
			}
			peers[name] = bgpOperationPeer{
				localAddress: localAddress,
				remote:       remote,
				neighbor:     neighbor,
				raw:          data,
				layers:       string(layers),
				routerID:     cmp.Or(bgpPeerLayerString(root, group, body, bgpKeySession, bgpKeyRouterID), nestedString(root, bgpKeyRouterID)),
				incomplete: slices.ContainsFunc(required, func(path []string) bool {
					return bgpPeerLayerString(root, group, body, path...) == ""
				}),
			}
		}
		return nil
	}
	if err := add(root, nil, nil); err != nil {
		return nil, err
	}
	groups, err := bgpSubtree(root, "group")
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		group, ok := groups[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("group %s has type %T", name, groups[name])
		}
		groupLayer, err := bgpImportLayer(group)
		if err != nil {
			return nil, fmt.Errorf("group %s: %w", name, err)
		}
		if err := add(group, group, groupLayer); err != nil {
			return nil, err
		}
	}
	return peers, nil
}

// bgpImportLayer is one layer's `filter import` subtree, nil when the layer
// configures no filter or no import. A filter that is not a container is an
// error: skipping it would read a policy the config does hold as absent.
func bgpImportLayer(layer map[string]any) (any, error) {
	filter, err := bgpSubtree(layer, "filter")
	if err != nil {
		return nil, err
	}
	imported := filter["import"]
	return imported, nil
}

// bgpSubtree answers layer's container key: nil when the layer does not set
// it, which ranges and indexes as empty, and an error when it holds anything
// but a container, so a malformed tree is refused rather than read as empty.
func bgpSubtree(layer map[string]any, key string) (map[string]any, error) {
	var subtree map[string]any
	if section := layer[key]; section != nil {
		typed, ok := section.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s has type %T", key, section)
		}
		subtree = typed
	}
	return subtree, nil
}

func decomposeBGPOperationInput(ctx context.Context, input *sdk.ConfigOperationDecomposeInput) (*sdk.ConfigOperationDecomposeOutput, error) {
	instance := cmp.Or(input.Active.NetworkInstance, input.Candidate.NetworkInstance, input.Diff.NetworkInstance)
	diffTable := input.Candidate.Table
	if diffTable == 0 {
		diffTable = input.Diff.Table
	}
	diffInterfaces := input.Candidate.Interfaces
	if len(diffInterfaces) == 0 {
		diffInterfaces = input.Diff.Interfaces
	}
	ops, err := decomposeBGPOperations(ctx, configtx.DecomposeRequest{
		TransactionID:   input.TransactionID,
		Root:            input.Root,
		NetworkInstance: instance,
		ActiveRoot:      input.Active.Data,
		CandidateRoot:   input.Candidate.Data,
		Diff: configtx.DiffSection{
			Root:            input.Diff.Root,
			Added:           input.Diff.Added,
			Removed:         input.Diff.Removed,
			Changed:         input.Diff.Changed,
			NetworkInstance: instance,
			Table:           diffTable,
			Interfaces:      slices.Clone(diffInterfaces),
		},
		DisturbedAddresses: input.DisturbedAddresses,
	})
	if err != nil {
		return nil, err
	}
	return &sdk.ConfigOperationDecomposeOutput{Status: rpc.StatusOK, Operations: ops}, nil
}

// parseInstanceBGPOperationSection extracts the BGP subtree from one side of a
// network/instance/*/bgp decomposition request. It accepts the wrapped
// {"network":{"instance":{"<name>":{"bgp":{...}}}}} form produced by
// marshalOperationRoot, "{}" for an absent/removed block, or a direct
// {"bgp":{...}} object, and fails closed on null, malformed JSON, wrong
// instance name, or unexpected keys.
func parseInstanceBGPOperationSection(instance, data string) (map[string]any, error) {
	if data == "" {
		return map[string]any{}, nil
	}
	var section map[string]any
	if err := json.Unmarshal([]byte(data), &section); err != nil {
		return nil, fmt.Errorf("network instance %s bgp section: unmarshal: %w", instance, err)
	}
	if section == nil {
		return nil, fmt.Errorf("network instance %s bgp section: null is not an object", instance)
	}
	if len(section) == 0 {
		return map[string]any{}, nil
	}
	if networkMap := configvalue.Section(ni.ConfigRoot, section); networkMap != nil {
		entries := configvalue.ListEntries(networkMap[ni.InstanceListKey])
		if len(entries) == 0 {
			return map[string]any{}, nil
		}
		if len(entries) > 1 {
			return nil, fmt.Errorf("network instance %s bgp section: holds %d instances, want 1", instance, len(entries))
		}
		entry := entries[0]
		if entry.Key != instance {
			return nil, fmt.Errorf("network instance %s bgp section: holds instance %q", instance, entry.Key)
		}
		rawBGP, present := entry.Fields[configRootBGP]
		if !present {
			return nil, fmt.Errorf("network instance %s bgp section: missing %s container", instance, configRootBGP)
		}
		bgpTree, ok := rawBGP.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("network instance %s bgp section: bgp value holds %T, not an object", instance, rawBGP)
		}
		return bgpTree, nil
	}
	if inner, present := section[configRootBGP]; present && len(section) == 1 {
		bgpTree, ok := inner.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("network instance %s bgp section: bgp value holds %T, not an object", instance, inner)
		}
		return bgpTree, nil
	}
	return nil, fmt.Errorf("network instance %s bgp section: missing %s container", instance, ni.ConfigRoot)
}

func bgpOperationPeersDiffer(active, candidate map[string]bgpOperationPeer) bool {
	if len(active) != len(candidate) {
		return true
	}
	for name, a := range active {
		c, ok := candidate[name]
		if !ok {
			return true
		}
		if string(a.raw) != string(c.raw) {
			return true
		}
		if a.layers != c.layers {
			return true
		}
		if a.remote != c.remote {
			return true
		}
		if a.localAddress != c.localAddress {
			return true
		}
		if a.routerID != c.routerID {
			return true
		}
	}
	return false
}

func bgpDiffHasChanges(diff configtx.DiffSection) bool {
	if diff.Resolved != "" {
		return true
	}
	for _, raw := range []string{diff.Added, diff.Removed, diff.Changed} {
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" && trimmed != "{}" {
			return true
		}
	}
	return false
}

func bgpOperationID(instance, baseID string) string {
	if instance == "" {
		return baseID
	}
	return instance + ":" + baseID
}

type bgpOperationPeer struct {
	localAddress string
	remote       netip.AddrPort // the address as it is written
	neighbor     netip.AddrPort // the address on its interface (bgptypes.NeighborAddress)
	layers       string
	routerID     string
	raw          json.RawMessage
	incomplete   bool // no level gives a setting the peer needs (config.BGPPeerRequired)
}

// leaveOutPeersLeftDown takes the incomplete peers out of a configuration that comes
// back. The start left them down, so a session that a later commit gave one is stopped,
// and none is started. In a commit such a peer is refused before the plan.
func leaveOutPeersLeftDown(active, candidate map[string]bgpOperationPeer) {
	for name := range candidate {
		if !candidate[name].incomplete {
			continue
		}
		delete(candidate, name)
		if active[name].incomplete {
			delete(active, name)
		}
	}
}

type bgpPeerChange struct {
	name      string
	active    bgpOperationPeer
	candidate bgpOperationPeer
}

// A scalar affecting the operation graph follows the same peer, group and
// global precedence as the parser that establishes the session.
func bgpPeerLayerString(root, group, peer map[string]any, path ...string) string {
	return cmp.Or(nestedString(peer, path...), nestedString(group, path...), nestedString(root, path...))
}

func injectBGPGlobalPeerDefaults(root, peer map[string]any) {
	if localAS := nestedString(root, bgpKeySession, bgpKeyASN, bgpKeyLocal); localAS != "" && nestedString(peer, bgpKeySession, bgpKeyASN, bgpKeyLocal) == "" {
		ensureNestedMap(peer, bgpKeySession, bgpKeyASN)[bgpKeyLocal] = localAS
	}
	if routerID, ok := root[bgpKeyRouterID].(string); ok && routerID != "" && nestedString(peer, bgpKeySession, bgpKeyRouterID) == "" {
		ensureNestedMap(peer, bgpKeySession)[bgpKeyRouterID] = routerID
	}
}

// bgpPeerOperation builds an add-peer or a remove-peer for the default
// instance.
func bgpPeerOperation(opType configtx.ConfigOperationType, name, localAddress string, config, oldConfig json.RawMessage, disturbed []string) configtx.ConfigOperation {
	return bgpPeerOperationInInstance(configRootBGP, "", opType, name, localAddress, config, oldConfig, disturbed)
}

// bgpPeerOperationInInstance builds an add-peer or a remove-peer for root and
// instance ("" for default, or a named VRF). A remove-peer that carries config
// is the remove half of a remove and add pair: the peer stays configured under
// that config, so the reactor ends its session with the Cease for a
// configuration change rather than for a removal (RFC 4486 Section 4).
func bgpPeerOperationInInstance(root, instance string, opType configtx.ConfigOperationType, name, localAddress string, config, oldConfig json.RawMessage, disturbed []string) configtx.ConfigOperation {
	verb := configtx.VerbCreate
	word := "add"
	if opType == configop.RemovePeer {
		verb = configtx.VerbDestroy
		word = "remove"
	}
	params := configtx.ConfigOperationParams{Peer: name, Address: localAddress}
	if len(config) > 0 {
		params.Config = config
	}
	if len(oldConfig) > 0 {
		params.OldConfig = oldConfig
	}
	return configtx.ConfigOperation{
		ID:     bgpOperationID(instance, "bgp-"+word+"-peer-"+sanitizeBGPOperationID(name)),
		Root:   root,
		Owner:  pluginNameBGP,
		Type:   opType,
		Verb:   verb,
		Target: peerResourceInInstance(instance, name, localAddress),
		// The session is what this operation owns, and the local address it
		// binds is what it needs the `interface` root to have put on a device
		// in the same instance. The create then runs after that address exists
		// and the destroy runs before it goes, strictly within that VRF.
		Produces:        []configtx.ResourceRef{{Kind: configtx.ResourcePeer, Peer: name, NetworkInstance: instance}},
		Consumes:        peerAddressConsumesInInstance(localAddress, instance, disturbed),
		Params:          params,
		NetworkInstance: instance,
	}
}

// peerResourceInInstance is the peer a peer operation targets. The address
// rides along because the settlement rule reads it (SettlementResourceAddress),
// and it is no part of the peer's identity.
func peerResourceInInstance(instance, name, localAddress string) configtx.ResourceRef {
	return configtx.ResourceRef{
		Kind:            configtx.ResourcePeer,
		Peer:            name,
		Address:         localAddress,
		NetworkInstance: instance,
	}
}

// peerAddressConsumesInInstance declares the addresses a peer operation waits
// for within instance ("" for default, or a named VRF).
//
// A peer with a configured local address declares that address in its instance,
// and the graph puts its create after the address arrives and its destroy
// before the address goes.
//
// A peer whose `connection.local.ip` is absent or `auto` lets the KERNEL pick
// the source address, so Ze cannot say which address the session holds. Where
// this commit disturbs none in this instance, there is nothing to wait for and
// the operation declares nothing, as it always has. Where it disturbs some in
// this instance, the peer declares every one of them, because its source could
// be any of them: that is the fail-safe default, and it is what orders the stop
// ahead of the removals and the start behind the additions.
//
// The addresses arrive sorted from the core, and the order is kept, because it
// decides the order of the edges the graph derives from them.
//
// An entry naming no address would be refused by ValidateOperations, and it is
// the operation that must not carry one rather than the check that must
// tolerate it.
func peerAddressConsumesInInstance(localAddress, instance string, disturbed []string) []configtx.ResourceRef {
	if localAddress == "" {
		if len(disturbed) == 0 {
			return nil
		}
		refs := make([]configtx.ResourceRef, 0, len(disturbed))
		for _, address := range disturbed {
			refs = append(refs, configtx.ResourceRef{Kind: configtx.ResourceAddress, Address: address, NetworkInstance: instance})
		}
		return refs
	}
	return []configtx.ResourceRef{{Kind: configtx.ResourceAddress, Address: localAddress, NetworkInstance: instance}}
}

// peerBindingDisturbed reports whether this commit takes away the address the
// named peer binds, so that the session has to stop before it goes and start
// after it comes back (docs/architecture/config/apply-ordering.md, phase 2).
//
// A peer with a configured local address is disturbed when THAT address is.
// A peer with none lets the kernel choose its source, so Ze cannot establish
// which address it holds, and the requirement's fail-safe default treats it as
// disturbed the moment any address moves: "If it is not easy to establish what
// action will lead to what, be safe and deconf/reconf". The cost of the wrong
// guess is not symmetric. Stopping a session that would have survived costs
// one restart; leaving one up costs a session bound to an address the kernel
// no longer has.
//
// Ze binds specific addresses, never the wildcard: CreateReactorFromTree sets
// no listen address and startListenerForAddressPort opens one listener per
// local address, so the page's wildcard carve-out frees no BGP session.
func peerBindingDisturbed(disturbed []string, localAddress string) bool {
	if len(disturbed) == 0 {
		return false
	}
	if localAddress == "" {
		return true
	}
	// The core names an address by its IP alone (resourceIdentity in
	// internal/component/config/transaction/depgraph.go), so a value carrying
	// a prefix length is cut to the same name before the comparison.
	address, _, _ := strings.Cut(localAddress, "/")
	return slices.Contains(disturbed, address)
}

func bgpModifyPeerOperation(name, localAddress string, config, oldConfig json.RawMessage, disturbed []string) configtx.ConfigOperation {
	return bgpModifyPeerOperationInInstance(configRootBGP, "", name, localAddress, config, oldConfig, disturbed)
}

func bgpModifyPeerOperationInInstance(root, instance, name, localAddress string, config, oldConfig json.RawMessage, disturbed []string) configtx.ConfigOperation {
	return configtx.ConfigOperation{
		ID:     bgpOperationID(instance, "bgp-modify-peer-"+sanitizeBGPOperationID(name)),
		Root:   root,
		Owner:  pluginNameBGP,
		Type:   configop.ModifyPeer,
		Verb:   configtx.VerbModify,
		Target: peerResourceInInstance(instance, name, localAddress),
		// A modify keeps the session it changes, so it produces the peer as
		// the create does. It still binds the local address, which is what
		// puts it after that address where one transaction moves the address
		// and changes the peer within the same instance.
		Produces: []configtx.ResourceRef{{Kind: configtx.ResourcePeer, Peer: name, NetworkInstance: instance}},
		Consumes: peerAddressConsumesInInstance(localAddress, instance, disturbed),
		Params: configtx.ConfigOperationParams{
			Peer:      name,
			Address:   localAddress,
			Config:    config,
			OldConfig: oldConfig,
		},
		NetworkInstance: instance,
	}
}

// bgpDiffTouchesPeer reports whether this diff names a peer key, and answers
// the parse error rather than a verdict when a section will not unmarshal.
//
// "No peer key" is what stops this root from emitting any operation, so a
// section read that way would leave every peer change of the commit unapplied,
// spelled exactly as a commit that changes no peer (ai/rules/principles.md).
// The first-party producer marshals a map and cannot emit one
// (buildDiffSections, internal/component/plugin/server/reload_tx.go), so this
// aborts the transaction rather than guessing on behalf of a plugin that sent
// something else.
func bgpDiffTouchesPeer(diff configtx.DiffSection, instance string) (bool, error) {
	instancePrefix := ""
	if instance != "" {
		instancePrefix = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + instance + "/"
	}
	for _, raw := range []string{diff.Added, diff.Removed, diff.Changed} {
		if raw == "" {
			continue
		}
		var entries map[string]any
		if err := json.Unmarshal([]byte(raw), &entries); err != nil {
			return false, err
		}
		for key := range entries {
			if instancePrefix != "" {
				key = strings.TrimPrefix(key, instancePrefix)
			}
			if key == "bgp/peer" {
				return true, nil
			}
			if strings.HasPrefix(key, "bgp/peer/") {
				return true, nil
			}
			if key == bgpKeyPeer {
				return true, nil
			}
			if strings.HasPrefix(key, "peer/") {
				return true, nil
			}
		}
	}
	return false, nil
}

func peerRouterIDRotation(changes []bgpPeerChange) bool {
	if len(changes) < 2 {
		return false
	}
	activeOwner := make(map[string]string, len(changes))
	for i := range changes {
		change := &changes[i]
		if change.active.routerID != "" {
			activeOwner[change.active.routerID] = change.name
		}
	}
	for i := range changes {
		change := &changes[i]
		if change.candidate.routerID == "" || change.candidate.routerID == change.active.routerID {
			continue
		}
		if owner := activeOwner[change.candidate.routerID]; owner != "" && owner != change.name {
			return true
		}
	}
	return false
}

func bgpPeerLocalAddress(root, group, peer map[string]any) string {
	addr := bgpPeerLayerString(root, group, peer, bgpKeyConnection, bgpKeyLocal, "ip")
	if addr == "auto" {
		return ""
	}
	if ip, err := netip.ParseAddr(addr); err == nil {
		return ip.Unmap().String()
	}
	return addr
}

func sortedBGPPeerNames(peers map[string]bgpOperationPeer) []string {
	names := make([]string, 0, len(peers))
	for name := range peers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func cloneStringAnyMap(in map[string]any) (map[string]any, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func nestedString(root map[string]any, path ...string) string {
	var current any = root
	for _, part := range path {
		m, ok := current.(map[string]any)
		if !ok {
			return ""
		}
		current = m[part]
	}
	value, _ := current.(string)
	return value
}

func ensureNestedMap(root map[string]any, path ...string) map[string]any {
	current := root
	for _, part := range path {
		next, ok := current[part].(map[string]any)
		if !ok {
			next = make(map[string]any)
			current[part] = next
		}
		current = next
	}
	return current
}

func sanitizeBGPOperationID(value string) string {
	replacer := strings.NewReplacer("/", "_", ":", "_", " ", "_")
	return replacer.Replace(value)
}

func operationJournalKey(txID, opID string) string {
	return txID + "\x00" + opID
}

func bgpOperationAdapter(handle registry.BGPReactorHandle) (bgpOperationReactor, error) {
	if handle == nil {
		return nil, errBGPOperationNoReactor
	}
	adapter, ok := handle.(bgpOperationReactor)
	if !ok {
		return nil, errBGPOperationUnsupportedReactor
	}
	return adapter, nil
}

func verifyBGPOperation(txID string, op *sdk.ConfigOperation, handle registry.BGPReactorHandle) error {
	adapter, err := bgpOperationAdapter(handle)
	if err != nil {
		return err
	}
	return adapter.VerifyConfigOperation(txID, op)
}

func applyBGPOperation(op *sdk.ConfigOperation, handle registry.BGPReactorHandle, journal registry.ConfigJournal) (*sdk.ConfigOperationApplyOutput, error) {
	adapter, err := bgpOperationAdapter(handle)
	if err != nil {
		return nil, err
	}
	return adapter.ApplyConfigOperation(op, journal)
}

// bgpCaptureReactor is the narrow view of the reactor a config event needs. It
// is a separate interface from bgpOperationReactor so a reactor implementation
// without capture support still satisfies the operation callbacks.
type bgpCaptureReactor interface {
	CapturesOpen() bool
	CaptureConfigEvent(op, txID string, payload []byte)
}

// captureHandleWarnOnce keeps the unreachable-branch warning below to one line
// per process: it fires per config operation, and a repeating warning would bury
// the transaction log it sits in.
var captureHandleWarnOnce sync.Once

// captureBGPConfigEvent records one config-transaction phase into every open
// protocol event capture, so a replayed session carries the config the reactor
// was applying at the time (spec improve-3 AC-6).
//
// The transaction id lives only here, at the plugin callback boundary: the
// reactor's own ApplyConfigOperation is handed the operation without it.
//
// It is best-effort by design. A capture is a diagnostic aid, so a handle that
// does not support capture, or a payload that will not marshal, must never fail
// a config transaction.
func captureBGPConfigEvent(handle registry.BGPReactorHandle, phase, txID string, detail any) {
	rec, ok := handle.(bgpCaptureReactor)
	if !ok {
		// Say it once. This branch is not supposed to be reachable: the factory
		// returns *reactor.Reactor and bgpconfig asserts the method set at
		// compile time (bgp/config/register.go, bgpCaptureHandle). If it ever
		// IS reached, config event capture is dead and silence would be the
		// whole defect, so the log line is the only signal an operator gets.
		captureHandleWarnOnce.Do(func() {
			report.RaiseErrorFixOnce("bgp", diagnostic.CodeDoctorInternalDefect, "capture config events", "The BGP reactor has no config capture interface. Captures will lack config operations.", "ze show errors", time.Minute)
			slogutil.LazyLogger("bgp.capture")().Warn("the BGP reactor handle records no config events; captures will show no config operations", "code", diagnostic.CodeDoctorInternalDefect, "fix", "ze show errors")
		})
		return
	}
	if !rec.CapturesOpen() {
		return
	}
	payload, err := json.Marshal(detail)
	if err != nil {
		// Say it, then record the operation without its detail. A config event
		// with no payload also means "this phase carries no detail", so silence
		// here would leave a lost payload and an empty one spelled the same way
		// in the capture, and nothing in the file could tell them apart.
		capturediag.Report("config detail", "Capture recorded "+phase+" for transaction "+txID+" without its configuration detail.")
		slogutil.LazyLogger("bgp.capture")().Warn("config detail could not be marshaled; the capture records the operation without it", "code", capturediag.CodeIncomplete, "fix", capturediag.Fix,
			"op", phase, "tx-id", txID, "error", err)
		payload = nil
	}
	rec.CaptureConfigEvent(phase, txID, payload)
}

// captureOperationPhase maps a BGP config operation type onto the capture
// format's operation name, so a capture spells the same operations the reactor
// dispatched.
func captureOperationPhase(opType sdk.ConfigOperationType) string {
	switch opType {
	case configop.AddPeer:
		return capture.OpAddPeer
	case configop.ModifyPeer:
		return capture.OpModifyPeer
	case configop.RemovePeer:
		return capture.OpRemovePeer
	case configop.ReconcilePeers, rpc.OperationSectionRetire:
		return string(opType)
	default:
		return string(opType)
	}
}
