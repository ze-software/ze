// Design: docs/architecture/config/transaction-protocol.md -- live verify-only server entry point
// Related: reload.go -- full reloadConfig path sharing txLock and preflight validation
// Related: reload_tx.go -- runTxCoordinatorWithDeferred and buildTxInputsWithDeferred
// Related: verify_origin.go -- WithVerifyOrigin / verifyOriginFrom

package server

import (
	"context"
	"fmt"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/config/yang"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// VerifyConfig runs the live verify-only pipeline against newTree without
// applying changes or mutating daemon state.
func (s *Server) VerifyConfig(ctx context.Context, newTree map[string]any) ([]rpc.VerifyWarning, error) {
	return s.verifyConfig(ctx, newTree, nil, false)
}

// VerifyConfigWithSelection runs the live verify-only pipeline against newTree
// using the caller's judged candidate plugin selection, returning all
// structured warnings collected from running plugins and any verification error.
// It acquires txLock so verify-only never interleaves with an active reload,
// emits EventVerifyAbort directly via TxCoordinator.VerifyOnly, and never
// applies changes, installs staged OPEN capabilities, or mutates running state.
func (s *Server) VerifyConfigWithSelection(ctx context.Context, newTree map[string]any, selection []plugin.PluginConfig) ([]rpc.VerifyWarning, error) {
	return s.verifyConfig(ctx, newTree, selection, true)
}

func (s *Server) verifyConfig(ctx context.Context, newTree map[string]any, _ []plugin.PluginConfig, _ bool) ([]rpc.VerifyWarning, error) {
	if s.drainBegan.Load() {
		return nil, transaction.ErrShutdown
	}
	if !s.txLock.tryAcquire() {
		return nil, s.txLock.admissionError()
	}
	defer s.txLock.release()

	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	if s.reactor == nil {
		return nil, errNoReactorConfigured
	}

	schema, schemaErr := yang.DefaultLoader()
	if schemaErr != nil {
		return nil, schemaErr
	}

	running := s.reactor.ReloadRunning(newTree)
	diff, pluginDiff := config.DiffConfigViews(running, newTree)
	hasDiff := len(diff.Added)+len(diff.Removed)+len(diff.Changed) > 0
	if !hasDiff {
		return nil, nil
	}

	if errs := config.RunCandidateVerifiers(running, newTree); len(errs) > 0 {
		return nil, config.JoinPluginConfigVerifyErrors(errs)
	}

	busCfg, busCfgErr := plugin.ExtractBusConfigFromMap(newTree)
	if busCfgErr != nil {
		return nil, fmt.Errorf("bus config verify: %w", busCfgErr)
	}
	if err := s.RefuseChangedEndpointRIBTo(busCfg); err != nil {
		return nil, err
	}

	prevVerifyBusCfg := s.BusConfig()
	prevVerifyBusTree := s.currentBusConfigTree()
	s.SetBusConfig(busCfg)
	s.SetBusConfigTree(newTree)
	verifyErr := s.reactor.VerifyConfig(newTree)
	s.SetBusConfig(prevVerifyBusCfg)
	s.SetBusConfigTree(prevVerifyBusTree)
	if verifyErr != nil {
		return nil, verifyErr
	}

	var affected []affectedPlugin
	pm := s.procManager.Load()
	if pm != nil {
		for _, proc := range pm.AllProcesses() {
			reg := proc.Registration()
			if reg == nil {
				continue
			}
			if len(reg.WantsConfigRoots) == 0 {
				continue
			}
			sections, projected, err := reloadConfigSections(schema.Projection(proc.Name()), running, newTree, pluginDiff, reg)
			if err != nil {
				return nil, err
			}
			if len(sections) > 0 {
				affected = append(affected, affectedPlugin{proc: proc, sections: sections, projected: projected})
			}
		}
	}

	joinDecomposers := hasDiff && len(affected) > 0
	if hasDiff && !joinDecomposers {
		further, err := readFurtherRoots(running, newTree)
		if err != nil {
			return nil, err
		}
		joinDecomposers = len(readersOfChangedRoots(further)) > 0
	}
	if joinDecomposers {
		affected = appendDecomposingPlugins(pm, affected, nil)
	}
	if len(affected) == 0 {
		return nil, nil
	}

	participants, diffs, verifySections, err := buildTxInputsWithDeferred(affected, nil, pluginDiff, running, newTree)
	if err != nil {
		return nil, fmt.Errorf("build verify transaction inputs: %w", err)
	}

	gateway := newConfigEventGatewayWithContext(s, ctx)
	bridgeNames := make([]string, 0, len(affected))
	for _, ap := range affected {
		bridgeNames = append(bridgeNames, ap.proc.Name())
	}
	bridge := newConfigTxBridge(s, gateway, bridgeNames, verifySections)
	bridge.capabilities.verifiers = make(map[string]bool, len(affected))
	for _, participant := range participants {
		if len(participant.FilterDiffs(diffs)) > 0 {
			bridge.capabilities.verifiers[participant.Name] = false
		}
	}
	for _, participant := range affected {
		bridge.participants[participant.proc.Name()] = reloadParticipant{
			proc: participant.proc, conn: participant.proc.Conn(),
		}
	}
	if err := bridge.Subscribe(ctx); err != nil {
		return nil, fmt.Errorf("config verify bridge subscribe: %w", err)
	}
	defer bridge.Close()

	coordinator, err := transaction.NewTxCoordinator(gateway, participants, nil)
	if err != nil {
		return nil, fmt.Errorf("create verify coordinator: %w", err)
	}
	coordinator.SetClock(s.clock())
	if origin := verifyOriginFrom(ctx); origin != nil {
		coordinator.SetVerifyOrigin(origin)
	}
	coordinator.SetOperationPlanner(operationPlannerFromTrees(gateway, running, newTree, participants))

	if owner, ok := s.Reactor().(interface {
		BindConfigTransaction(string, map[string]any) func()
	}); ok {
		if release := owner.BindConfigTransaction(coordinator.TransactionID(), newTree); release != nil {
			defer release()
		}
	}

	// Ensure candidate bus config is visible to plugins only for the verify window.
	prevBusCfg := s.BusConfig()
	prevBusTree := s.currentBusConfigTree()
	s.SetBusConfig(busCfg)
	s.SetBusConfigTree(newTree)
	result := coordinator.VerifyOnly(ctx, diffs)
	s.SetBusConfig(prevBusCfg)
	s.SetBusConfigTree(prevBusTree)

	// Defensive cleanup alongside EventVerifyAbort so staged capabilities never leak.
	if restoreErr := bridge.restoreCapabilities(); restoreErr != nil {
		return result.Warnings, restoreErr
	}
	if result.Err != nil {
		return result.Warnings, fmt.Errorf("config verify failed: %w", result.Err)
	}
	return result.Warnings, nil
}
