// Design: docs/architecture/bgp/filter-irr.md -- the configurations that judge a route while a commit applies
// Related: config_tx.go -- the transaction callbacks that open, name and decide an entry
// Related: state.go -- handleConfigure, which installs a configuration, and followLocked, which publishes the window
// Related: snapshot.go -- the kept configurations as the evaluator reads them
// Related: live_restore.go -- the restore entry, which judges alone

package filter_irr

import (
	"slices"

	"github.com/ze-software/ze/internal/core/opererr"
)

// keptConfigMax bounds the kept configurations. Each accepted transaction leaves
// one, so the window reaches the bound only when that many commits in a row ended
// without the engine's completion reaching this plugin. No entry can be dropped
// to make room, because a route the dropped one refuses could then pass, so the
// next commit is refused at verify.
const keptConfigMax = 16

// windowStep is what the config transaction is doing to the window now.
type windowStep uint8

const (
	// windowIdle: no apply or rollback is under way, so a configuration installed
	// now is the only one kept. It is the zero value on purpose: a plugin starts
	// with no transaction.
	windowIdle windowStep = iota
	// windowApplying: the newest entry was applied, and neither config-committed
	// nor config-rollback has named its transaction.
	windowApplying
	// windowUndoing: config-rollback is putting back the configuration under the
	// newest entry.
	windowUndoing
)

// keptConfig is one configuration that may still be running somewhere.
type keptConfig struct {
	cfg *irrConfig
	// transaction decides the entry. It is empty for a decided one, and for one
	// whose config-committed or config-rollback has not arrived.
	transaction string
	// undone: the transaction was rolled back. The entry still judges until the
	// completion says every participant runs the previous configuration again.
	undone bool
	// alone: a live restore. BGP holds its imports over the cutover, so the
	// configurations under this entry judge nothing unless the restore is refused.
	alone bool
}

// commitWindow holds every configuration that may still be running somewhere,
// oldest first: the last accepted one, and each one applied since whose
// transaction is undecided. With no commit under way it holds one. It is empty
// only before the first configure. NOT safe for concurrent use: irrPlugin.mu
// guards it.
type commitWindow struct {
	configs []keptConfig
	step    windowStep
}

// ground gives the window the entry every transaction stands on, when the plugin
// was never configured: a filter with no configuration knows no session.
func (w *commitWindow) ground(current *irrConfig) {
	if len(w.configs) > 0 {
		return
	}
	if current == nil {
		current = &irrConfig{}
	}
	w.configs = []keptConfig{{cfg: current}}
}

// begin opens the entry of the transaction about to apply. It holds the running
// configuration until install replaces it, so a transaction that changes nothing
// the filter reads is an entry like any other, and its completion decides it.
// The caller MUST call abandon when the apply fails, and name or undo once the
// transaction's id is known.
func (w *commitWindow) begin(current *irrConfig) {
	w.ground(current)
	w.configs = append(w.configs, keptConfig{cfg: w.running()})
	w.step = windowApplying
}

// abandon drops the entry begin opened. It MUST be called after begin, before any
// other transaction step.
func (w *commitWindow) abandon() {
	w.configs = slices.Delete(w.configs, len(w.configs)-1, len(w.configs))
	w.step = windowIdle
}

// install makes cfg the configuration of the step under way and answers the one
// that runs now. A rollback ignores cfg: the configuration it puts back is still
// kept, and undo already made it the running one.
func (w *commitWindow) install(cfg *irrConfig) *irrConfig {
	switch w.step {
	case windowIdle:
		w.configs = []keptConfig{{cfg: cfg}}
	case windowApplying:
		w.configs[len(w.configs)-1].cfg = cfg
	case windowUndoing:
	}
	return w.running()
}

// name records the transaction of the entry begin opened, on its commit. Without
// an open entry it names nothing.
func (w *commitWindow) name(transaction string) {
	if w.step != windowApplying {
		return
	}
	w.configs[len(w.configs)-1].transaction = transaction
	w.step = windowIdle
}

// undo records the transaction of the entry begin opened, on its rollback, and
// makes the configuration under it the running one. The caller MUST call undid
// once the rollback ran.
func (w *commitWindow) undo(transaction string) {
	if w.step != windowApplying {
		return
	}
	newest := &w.configs[len(w.configs)-1]
	newest.transaction, newest.undone = transaction, true
	w.step = windowUndoing
}

// undid ends the rollback. It MUST be called after undo.
func (w *commitWindow) undid() { w.step = windowIdle }

// enter opens the entry of a live restore, which judges alone from now on.
func (w *commitWindow) enter(transaction string, cfg, current *irrConfig) {
	w.ground(current)
	w.configs = append(w.configs, keptConfig{cfg: cfg, transaction: transaction, alone: true})
}

// complete decides one transaction and reports whether the window held it.
// Accepted: every participant runs its configuration, so the older ones go.
// Refused: every participant runs the previous one again, so its own goes.
// Another transaction's entry is never touched, and an id the window does not
// hold, a repeated one included, changes nothing.
func (w *commitWindow) complete(transaction string, accepted bool) bool {
	if transaction == "" {
		return false // the decided entry has no id, and nothing completes it again
	}
	at := slices.IndexFunc(w.configs, func(kept keptConfig) bool { return kept.transaction == transaction })
	if at < 0 {
		return false
	}
	if !accepted {
		w.configs = slices.Delete(w.configs, at, at+1)
		return true
	}
	w.configs = slices.Delete(w.configs, 0, at)
	w.configs[0].transaction, w.configs[0].undone = "", false
	return true
}

// running is the newest applied configuration: what show, check and doctor read.
// It is nil only before the first configure.
func (w *commitWindow) running() *irrConfig {
	for _, kept := range slices.Backward(w.configs) {
		if !kept.undone {
			return kept.cfg
		}
	}
	return nil
}

// judging answers the distinct configurations that judge a route now, the running
// one first.
func (w *commitWindow) judging() []*irrConfig {
	first := 0
	for i := range w.configs {
		if w.configs[i].alone {
			first = i
		}
	}
	configs := []*irrConfig{w.running()}
	for i := first; i < len(w.configs); i++ {
		if !slices.Contains(configs, w.configs[i].cfg) {
			configs = append(configs, w.configs[i].cfg)
		}
	}
	return configs
}

// judgingLocked is the configurations a verdict answers to, the running one first,
// none before the first configure. The caller MUST hold plug.mu.
func (plug *irrPlugin) judgingLocked() []*irrConfig {
	return plug.irrInstanceState.judgingLocked()
}

// refuseFullWindow refuses a commit the window has no room for.
func (plug *irrPlugin) refuseFullWindow() error {
	plug.mu.RLock()
	defer plug.mu.RUnlock()
	for _, st := range plug.allInstancesLocked() {
		if len(st.window.configs) >= keptConfigMax {
			return opererr.New("bgp-filter-irr cannot take this commit: ze never told it how its last commits ended",
				"until it knows, a route must be accepted by each of those configurations, and it keeps no more of them",
				"ze request plugin restart "+pluginName)
		}
	}
	return nil
}

type completedInstance struct {
	st      *irrInstanceState
	judging []*irrConfig
	changed bool
}

// completeTransaction is config-complete for the filter: it drops the
// configurations the transaction decided, follows what is left, and wakes the two
// workers. The interest key then loses the sets only a dropped configuration
// named, and the re-admission worker asks again for what the stricter rule of the
// window refused. An id the window does not hold changes nothing.
func (plug *irrPlugin) completeTransaction(transaction string, accepted bool) {
	plug.mu.Lock()
	var completed []completedInstance
	anyChanged := false
	for _, st := range plug.allInstancesLocked() {
		before := st.judgingLocked()
		if !st.window.complete(transaction, accepted) {
			continue
		}
		st.config = st.window.running()
		if st.name != "" && st.pendingRemoval && len(st.window.configs) <= 1 && isEmptyIRRConfig(st.config) {
			plug.removeInstanceStateLocked(st.name)
			anyChanged = true
			continue
		}
		judging := st.judgingLocked()
		changed := !slices.Equal(before, judging)
		if changed {
			anyChanged = true
		}
		completed = append(completed, completedInstance{st: st, judging: judging, changed: changed})
	}
	if len(completed) == 0 && !anyChanged {
		plug.mu.Unlock()
		return
	}
	if anyChanged {
		plug.followLocked()
	}
	plug.mu.Unlock()

	for _, item := range completed {
		if item.changed {
			plug.retainHeldInInstance(item.st, item.judging)
		}
		plug.readmitAfterCommitInInstance(item.st)
	}
	if anyChanged {
		plug.readAgain()
	}
}

func isEmptyIRRConfig(cfg *irrConfig) bool {
	if cfg == nil {
		return true
	}
	if len(cfg.Peers) > 0 {
		return false
	}
	if len(cfg.Groups) > 0 {
		return false
	}
	return len(cfg.PeerNames) == 0
}

// narrow refuses each announced prefix a further list does not hold: every
// configuration that judges the route must accept it.
func (n *routeNLRI) narrow(list *irrPrefixList) {
	for i := range n.families {
		block := &n.families[i]
		for j, admitted := range block.admitted {
			if !admitted {
				continue
			}
			if evaluatePrefix(list.entries, block.prefixes[j]) {
				continue
			}
			block.admitted[j] = false
			n.accepted--
			n.rejected++
		}
	}
}
