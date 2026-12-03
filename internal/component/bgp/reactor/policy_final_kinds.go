// Design: docs/architecture/core-design.md -- route-kind final reconciliation.
// Related: policy_reload.go -- local restoration and ordinary selected reoffer.
package reactor

import (
	"context"
	"errors"
	"fmt"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/opererr"
)

var errOrdinaryOwnerLost = errors.New("destination lost its ordinary selecting owner")

const (
	errOrdinaryOwnerWhy = "Selected output requires its exact current selecting process"
	fixOrdinaryReload   = "ze request reload"
)

// exportFinalKinds records dispositions, or changed kinds, using the same
// route authority and absent-policy decision as the final output writer.
type exportFinalKinds struct {
	local   bool
	learned bool
}

func exportFinalDisposition(policy filterapi.Policy, external, ordinary bool) exportFinalKinds {
	kind := filterapi.ExportExplicit
	if ordinary {
		kind = filterapi.ExportOrdinaryLearned
	}
	return exportFinalKinds{local: policy.AcceptsExportAtEnd(external, filterapi.ExportExplicit),
		learned: policy.AcceptsExportAtEnd(external, kind)}
}

func (before exportFinalKinds) restores(after exportFinalKinds) bool {
	return !before.local && after.local || !before.learned && after.learned
}

func (before exportFinalKinds) changed(after exportFinalKinds) exportFinalKinds {
	return exportFinalKinds{local: before.local != after.local, learned: before.learned != after.learned}
}

// ordinarySelectedExport reads the already authenticated, exact destination
// authority. Plugin implementation names and optional replay stores decide none.
func (p *Peer) ordinarySelectedExport() bool {
	snapshot := p.selectedOwnerSnapshot()
	return snapshot != nil && snapshot.err == nil && snapshot.owner.IsSet() && !snapshot.owner.Explicit()
}

type peerExportPolicyEvents interface {
	OnPeerExportPolicy(context.Context, *plugin.PeerInfo, plugin.SelectedOwner, bool) error
}

// authenticatedOrdinaryOwner resolves and authenticates this destination's
// current ordinary selecting owner for session. Returns
// errRecoveryDestinationClosed when session or its dissemination snapshot is
// no longer current.
func (p *Peer) authenticatedOrdinaryOwner(session *Session) (*process.Process, plugin.SelectedOwner, *disseminationSnapshot, error) {
	snapshot := p.selectedOwnerSnapshot()
	if snapshot == nil {
		return nil, plugin.SelectedOwner{}, nil, errOrdinaryOwnerLost
	}
	if snapshot.err != nil {
		return nil, plugin.SelectedOwner{}, nil, errOrdinaryOwnerLost
	}
	if !snapshot.owner.IsSet() {
		return nil, plugin.SelectedOwner{}, nil, errOrdinaryOwnerLost
	}
	if snapshot.owner.Explicit() {
		return nil, plugin.SelectedOwner{}, nil, errOrdinaryOwnerLost
	}
	if snapshot.session != session {
		return nil, plugin.SelectedOwner{}, nil, errRecoveryDestinationClosed
	}
	if p.currentSession() != session {
		return nil, plugin.SelectedOwner{}, nil, errRecoveryDestinationClosed
	}
	if p.reactor == nil {
		return nil, plugin.SelectedOwner{}, nil, opererr.New("destination has no reactor for selecting owner lookup", errOrdinaryOwnerWhy, fixOrdinaryReload)
	}
	if p.reactor.api == nil {
		return nil, plugin.SelectedOwner{}, nil, opererr.New("destination has no plugin server for selecting owner lookup", errOrdinaryOwnerWhy, fixOrdinaryReload)
	}
	manager := p.reactor.api.ProcessManager()
	if manager == nil {
		return nil, plugin.SelectedOwner{}, nil, opererr.New("destination has no selecting process manager", errOrdinaryOwnerWhy, fixOrdinaryReload)
	}
	proc := manager.GetProcess(snapshot.owner.Name())
	if proc == nil {
		return nil, plugin.SelectedOwner{}, nil, opererr.New("destination selecting process has ended", errOrdinaryOwnerWhy, fixOrdinaryReload)
	}
	owner, err := proc.SelectedOwner()
	if err != nil {
		return nil, plugin.SelectedOwner{}, nil, err
	}
	kind, err := snapshot.ExportKind(owner, true)
	if err != nil {
		return nil, plugin.SelectedOwner{}, nil, err
	}
	if kind != filterapi.ExportOrdinaryLearned {
		return nil, plugin.SelectedOwner{}, nil, opererr.New("destination lost its ordinary learned output authority", errOrdinaryOwnerWhy, fixOrdinaryReload)
	}
	if p.currentSession() != session {
		return nil, plugin.SelectedOwner{}, nil, errRecoveryDestinationClosed
	}
	if p.selectedOwnerSnapshot() != snapshot {
		return nil, plugin.SelectedOwner{}, nil, errRecoveryDestinationClosed
	}
	return proc, owner, snapshot, nil
}

// reconcileSelectedExport asks the existing owner to reoffer its current selections.
// An absent-policy change that keeps local output eligible MUST reoffer learned
// routes only. Settlement joins final output and earlier admitted work.
func (p *Peer) reconcileSelectedExport(ctx context.Context, session *Session, includeLocal bool) error {
	_, owner, snapshot, err := p.authenticatedOrdinaryOwner(session)
	if err != nil {
		return err
	}
	dispatcher, ok := p.reactor.bindEvents.(peerExportPolicyEvents)
	if !ok {
		return errors.New("export final reconciliation needs the selecting owner's policy event dispatcher")
	}
	peer := establishedPeerInfo(p)
	if peer.DestinationSession == 0 {
		return errors.New("export final reconciliation lost its captured destination authority")
	}
	if peer.SelectedOwner != snapshot.owner.Name() {
		return errors.New("export final reconciliation lost its captured destination authority")
	}
	if p.currentSession() != session {
		return errRecoveryDestinationClosed
	}
	if p.selectedOwnerSnapshot() != snapshot {
		return errRecoveryDestinationClosed
	}
	if err := dispatcher.OnPeerExportPolicy(ctx, &peer, owner, includeLocal); err != nil {
		return fmt.Errorf("export final selected reconciliation: %w", err)
	}
	if p.currentSession() != session {
		return errRecoveryDestinationClosed
	}
	if p.selectedOwnerSnapshot() != snapshot {
		return errRecoveryDestinationClosed
	}
	return nil
}
