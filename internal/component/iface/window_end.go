// Design: docs/architecture/config/apply-ordering.md -- the record of a confirmed-commit window ends with the window
// Related: adoption_store.go -- the stored record that is deleted here
// Related: register.go -- the hook that starts the watch, and the worker that calls dropEndedWindow

package iface

import (
	"encoding/json"
	"math"
	"sync"
	"sync/atomic"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
	txevents "github.com/ze-software/ze/internal/component/config/transaction/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/ze"
	"github.com/ze-software/ze/pkg/zefs"
)

// endedTrial is the number of the last confirmed-commit window that ended, or 0. The numbers of
// one process go up.
var endedTrial atomic.Uint64

// windowEnds wakes the worker that deletes the stored record.
var windowEnds = make(chan struct{}, 1)

// windowWatch has what ends the subscription of watchWindowEnd.
var windowWatch struct {
	mu   sync.Mutex
	stop func()
}

// watchWindowEnd learns from eb that a window ended. It is above one run of the plugin, so a
// window that ends while the plugin restarts is not missed. A second call replaces the first.
func watchWindowEnd(eb ze.EventBus) {
	windowWatch.mu.Lock()
	defer windowWatch.mu.Unlock()
	if windowWatch.stop != nil {
		windowWatch.stop()
		windowWatch.stop = nil
	}
	if eb == nil {
		return
	}
	windowWatch.stop = eb.Subscribe(txevents.Namespace, txevents.EventTrialEnded, events.AsString(func(data string) {
		var ended tx.TrialEndedEvent
		if err := json.Unmarshal([]byte(data), &ended); err != nil {
			loggerPtr.Load().Warn("iface config: could not read which confirmed-commit window ended", "err", err,
				"code", codeDoctorIfaceStateUnread, "fix", "ze data rm "+zefs.KeyIfaceOpenWindow.Pattern)
			return
		}
		windowEnded(ended.Trial)
	}))
}

// windowEnded says that the window trial is over. It does no I/O, because an event handler MUST NOT.
func windowEnded(trial uint64) {
	for {
		last := endedTrial.Load()
		if trial <= last {
			break
		}
		if endedTrial.CompareAndSwap(last, trial) {
			break
		}
	}
	nonBlockingNotify(windowEnds)
}

// keepWindow keeps the stored record of a commit that was cut off for the next start of Ze, though
// the window ends with that commit. The next commit deletes it, or stores its own.
func keepWindow() {
	windowStore.Lock()
	defer windowStore.Unlock()
	storedTrial = math.MaxUint64
}

// dropEndedWindow deletes the stored record of a window that is over. The record of a window that
// opened since stays, and so does one that keepWindow keeps.
func dropEndedWindow() {
	windowStore.Lock()
	defer windowStore.Unlock()
	if !windowStored.Load() {
		return
	}
	if storedTrial > endedTrial.Load() {
		return
	}
	if err := removeWindow(); err != nil && !isDeviceStateUnavailable(err) {
		loggerPtr.Load().Warn("iface config: could not delete the stored record of a confirmed-commit window that is over",
			"err", err, "code", codeDoctorIfaceStateUnread, "fix", "ze data rm "+zefs.KeyIfaceOpenWindow.Pattern)
	}
}
