// Design: docs/architecture/traffic/cp-survival-2-copp-port179.md -- what a failed apply leaves active
// Related: register.go -- runCoppPlugin, which binds the handlers of coppEngine
// Related: translate.go -- translatePolicy

package copp

import (
	"errors"
	"fmt"
	"sync"

	"github.com/ze-software/ze/internal/component/firewall"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// coppOwner is the name copp's tables are registered under.
const coppOwner = "copp"

// coppEngine holds what the plugin's config handlers share. The SDK calls the
// handlers one at a time, and mu guards the fields for the readers beside them.
type coppEngine struct {
	mu      sync.Mutex
	current *coppPolicy // The policy of the running config. Nil means it has none.
	pending pendingPolicy
	undo    *sdk.Journal // The undo of the transaction in progress.
}

func (e *coppEngine) verify(sections []sdk.ConfigSection) error {
	return stageVerifiedPolicy(sections, &e.pending, &e.mu)
}

// configure installs the policy the plugin starts with.
func (e *coppEngine) configure(sections []sdk.ConfigSection) error {
	for _, section := range sections {
		if section.Root != configRoot {
			continue
		}
		parsed, found, err := parseCoppSections(sections, section.Data)
		if err != nil {
			return err
		}
		var policy *coppPolicy
		if found {
			policy = &parsed
		}
		if err := startPolicy(policy); err != nil {
			return err
		}
		e.setCurrent(policy)
		return nil
	}
	return nil
}

// apply installs the policy the last verify staged. After an error the router
// keeps the policy it ran before, or the error wraps sdk.ErrRunningConfigLost
// and the rollback installs that policy again.
func (e *coppEngine) apply() error {
	// The undo belongs to one transaction. A rollback that follows an apply which
	// failed MUST NOT replay the undo of an earlier, committed one.
	e.undo = nil

	e.mu.Lock()
	running := e.current
	e.mu.Unlock()

	undo, err := applyStagedPolicy(&e.pending, &e.mu, running, func(policy *coppPolicy) error {
		if err := replacePolicy(policy, running); err != nil {
			e.setCurrent(running)
			return err
		}
		e.setCurrent(policy)
		return nil
	})
	e.undo = undo
	return err
}

// rollback ends the transaction, so the candidate this plugin verified is
// unstaged (pendingPolicy.clear). The SDK calls it only after an apply this
// plugin accepted, or one that lost the running policy
// (pkg/plugin/sdk/config_tx_gate.go). A candidate verified in a transaction that
// failed before this plugin's apply stays staged, as after an abort, until the
// next verify replaces it.
func (e *coppEngine) rollback() error {
	e.mu.Lock()
	e.pending.clear()
	e.mu.Unlock()

	undo := e.undo
	e.undo = nil
	// refuse-by-default: guards runCoppPlugin -- no undo means that this transaction changed nothing here.
	if undo == nil {
		return nil
	}
	return errors.Join(undo.Rollback()...)
}

func (e *coppEngine) setCurrent(policy *coppPolicy) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.current = policy
}

func policyTables(policy *coppPolicy) []firewall.Table {
	if policy == nil {
		return nil
	}
	return []firewall.Table{translatePolicy(*policy)}
}

// startPolicy installs the policy of the config the plugin starts with. There is
// no earlier config to go back to, so what a failure leaves registered is what
// firewall.ApplyTables says.
//
// A dataplane that did not answer is not a refusal. The table stays registered
// for the next firewall reconcile, and the plugin starts: a plugin that stopped
// here would leave a table that no later commit could change or withdraw.
func startPolicy(policy *coppPolicy) error {
	result, err := firewall.ApplyTables(coppOwner, policyTables(policy))
	if err == nil {
		logPolicy(policy, result)
		return nil
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		// The dataplane holds neither set of tables, those of the other owners included.
		if repairErr := firewall.ApplyAll(); repairErr != nil {
			return fmt.Errorf("control-plane protection is not active, and applying the other firewall tables again failed (%w): %w", repairErr, err)
		}
		return fmt.Errorf("control-plane protection is not active: %w", err)
	}
	if unanswered(err) {
		logger().Error("control-plane protection may not be active: the firewall did not confirm it, and Ze applies it again with the next firewall change",
			"code", doctorCoppCode, "fix", "ze request plugin restart firewall", "error", err)
		return nil
	}
	return fmt.Errorf("the firewall did not take the control-plane protection of this configuration: %w", err)
}

// replacePolicy changes the installed policy to policy. running is the policy of
// the config that stays in force when the transaction fails, and it is policy
// itself when a rollback goes back to it.
//
// After an error the registry holds running, so the next reconcile of any
// firewall owner protects the router as the running config says. The dataplane
// holds it too, or the error wraps sdk.ErrRunningConfigLost, or this was the
// rollback, whose error makes the engine restart the plugin.
func replacePolicy(policy, running *coppPolicy) error {
	result, err := firewall.ReplaceTables(coppOwner, policyTables(policy))
	if err == nil {
		logPolicy(policy, result)
		return nil
	}
	if policy == running {
		// The registry still holds the policy rolled back.
		if registerErr := firewall.RegisterTables(coppOwner, policyTables(running)); registerErr != nil {
			return fmt.Errorf("%w: %w", registerErr, err)
		}
		return fmt.Errorf("the control-plane protection from before the commit is not confirmed active: %w", err)
	}
	if errors.Is(err, sdk.ErrRunningConfigLost) {
		return err // The rollback applies the running policy, and with it every owner's tables.
	}
	// A timeout alone does not say that the change was sent (firewall.Backend).
	if !errors.Is(err, firewall.ErrApplyUnconfirmed) {
		return fmt.Errorf("the firewall did not take the new control-plane protection, and the running one stays active: %w", err)
	}
	// ApplyTables, not Reconcile: the answer is then the verdict on the running policy.
	putBack, putBackErr := firewall.ApplyTables(coppOwner, policyTables(running))
	if putBackErr != nil {
		return sdk.RunningConfigLost(firewall.JoinPutBackFailure(err, putBackErr),
			"the firewall could not apply the new control-plane protection, and could not put the running one back",
			"correct what the error above names")
	}
	return firewall.AnswerPutBack("control-plane protection rules", err, putBack)
}

// unanswered reports a dataplane that did not say whether it took the tables.
func unanswered(err error) bool {
	return errors.Is(err, firewall.ErrKernelTimeout) || errors.Is(err, firewall.ErrApplyUnconfirmed)
}

func queuedPolicyLog(reason firewall.QueuedReason) string {
	switch reason {
	case firewall.QueuedNotConnected:
		return "copp table is queued because VPP is not connected, and applies when VPP connects"
	case firewall.QueuedRestore, firewall.QueuedNone:
		return "copp table is queued because a filter restore is in progress, and applies when it ends"
	}
	return "copp table is queued because a filter restore is in progress, and applies when it ends"
}

func totalNeighbors(policy *coppPolicy) int {
	n := len(policy.Neighbors)
	for _, inst := range policy.InstanceNeighbors {
		n += len(inst.Neighbors)
	}
	return n
}

func logPolicy(policy *coppPolicy, result firewall.ReconcileResult) {
	if result == firewall.ReconcileQueued {
		logger().Info(queuedPolicyLog(firewall.LastQueuedReason()))
		return
	}
	if policy == nil {
		logger().Info("copp table withdrawn")
		return
	}
	if policy.RateLimit == nil {
		logger().Info("copp table applied",
			"neighbors", totalNeighbors(policy),
			"ports", policy.ProtectedPorts,
			"rate", "none",
		)
		return
	}
	logger().Info("copp table applied",
		"neighbors", totalNeighbors(policy),
		"ports", policy.ProtectedPorts,
		"rate", policy.RateLimit.Rate,
		"unit", policy.RateLimit.RateUnit,
	)
}
