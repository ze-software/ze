// Design: docs/architecture/ospf/ospf-12-auth.md -- durable runtime initialization.
// Related: gr_nvs.go -- restart facts use the same daemon state client.
// Related: boot_count.go -- the worker that gets the durable boot count.
package ospf

import (
	"fmt"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// initializeState reads the saved state an engine needs before it runs cfg, and asks
// for a boot count when an interface that sends packets signs them with a cryptographic
// key chain. The caller MUST call it before it subscribes to interface events, opens
// packet transports or reconciles to cfg, and MUST NOT go on after an error. Constructors
// and configure callbacks MUST only attach the client: the first call belongs to
// OnStarted. The restart state is read once, and a later call answers the same error, so a
// retry cannot bypass it.
//
// It waits for reads only. The boot count is a disk write, which bootCounter makes on
// its own worker, and no packet that needs the count is signed until it arrives.
func (e *engine) initializeState(cfg ospfConfig) error {
	if e.state == nil {
		return nil
	}
	if err := e.gr.resumeFromNVS(); err != nil {
		return fmt.Errorf("ospf: read graceful restart state: %w", err)
	}
	if !e.signsPackets() {
		return nil
	}
	e.auth.awaitBootCount()
	// A refused interface signs nothing (authStore.signKey), so it needs no boot count.
	chains, _ := interfaceChains(cfg)
	for _, ic := range cfg.activeInterfaces() {
		if signsCryptographically(chains[ic.Name]) {
			return e.bootCounter.start()
		}
	}
	return nil
}

// incrementBootCount saves a new boot count and answers it. It waits for as long as the
// disk write takes, so only bootCounter's worker calls it while OSPF runs. It sets no
// deadline: the daemon finishes the write anyway, and an answer dropped for coming late
// would only be asked for again.
func (e *engine) incrementBootCount() (uint32, error) {
	return loadOSPFBootCount(e.ctx, e.state)
}

// runningStateFix is the operator's first step when an apply could not put
// the engines back to the running config. The only error applyEngines answers
// is initializeState's, through instanceManager.reconcile and
// v6EngineSet.apply: an engine the undo recreates must read its boot count and
// restart state from the daemon's store again. The daemon's store refuses with
// statestore.ErrUnavailable, whose text names `ze init`, when it has none, and
// `ze doctor` reports a store it cannot read, a corrupt one, or a full disk.
const runningStateFix = "OSPF starts an engine only after it reads its boot count and graceful restart state " +
	"from ze's runtime state store: run `ze doctor` and fix the store problem it reports, " +
	"or run `ze init` if the error above says ze has no persistent store"

// runningEnginesLost is the error of an apply that failed with applyErr and
// whose undo, the apply of the running config, failed with undoErr. It wraps
// sdk.ErrRunningConfigLost, so the SDK opens the rollback gate and
// OnConfigRollback tries the repair again, and it carries the problem, the
// SDK's why and the fix, whose last step is the daemon restart.
func runningEnginesLost(applyErr, undoErr error) error {
	return sdk.RunningConfigLost(fmt.Errorf("%w; putting the running config back: %w", applyErr, undoErr),
		"OSPF could not apply the new config, and could not put its engines back to the running config either",
		runningStateFix)
}
