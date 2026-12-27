// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: sender.go -- senderSession, which tears down on VRF loss and wakes immediately on arrival
// Related: sender_config.go -- syncSenders and stopSenders, which reconcile watched VRF devices

package bmp

import (
	"net"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

func normalizeNetworkInstance(instance string) string {
	if instance == ni.DefaultName {
		return ""
	}
	return instance
}

func metricInstanceLabel(instance string) string {
	inst := normalizeNetworkInstance(instance)
	if inst == "" {
		return ni.DefaultName
	}
	return inst
}

type bmpVRFFollowEntry struct {
	instance        string
	endpoint        vrfnet.Endpoint
	withdraw        func()
	seen            bool
	index           int
	absent          bool
	waitingReported bool
}

func (e *bmpVRFFollowEntry) waitingReport() vrffollow.WaitingReport {
	return vrffollow.WaitingReport{
		Logger:   logger(),
		Source:   bmpPluginName,
		Service:  "BMP",
		Subject:  bmpPluginName + " " + e.instance,
		Endpoint: e.endpoint,
	}
}

func (c *senderConfig) watchedVRFEndpoints() map[string]vrfnet.Endpoint {
	out := make(map[string]vrfnet.Endpoint)
	if c == nil {
		return out
	}
	for _, col := range c.Collectors {
		inst := normalizeNetworkInstance(col.NetworkInstance)
		if inst == "" {
			continue
		}
		if _, exists := out[inst]; exists {
			continue
		}
		scope, err := ni.NamedScope(inst)
		if err != nil {
			continue
		}
		port := col.Port
		if port == "" {
			port = collectorDefaultPort
		}
		ep, err := vrfnet.NewEndpoint(scope, net.JoinHostPort(col.Address, port))
		if err != nil {
			continue
		}
		out[inst] = ep
	}
	return out
}

func (bp *bmpPlugin) clockOrReal() clock.Clock {
	if bp.clock != nil {
		return bp.clock
	}
	return clock.RealClock{}
}

func (bp *bmpPlugin) linksOrReal() func() (map[string]int, error) {
	if bp.links != nil {
		return bp.links
	}
	return vrffollow.LinkIndexes
}

func (bp *bmpPlugin) isVRFAbsent(instance string) bool {
	inst := normalizeNetworkInstance(instance)
	if inst == "" {
		return false
	}
	bp.vrfMu.Lock()
	defer bp.vrfMu.Unlock()
	if entry := bp.vrfEntries[inst]; entry != nil && entry.seen {
		return entry.absent
	}
	return false
}

// reconcileVRFFollower ensures a vrffollow.Follower is watching the VRF device
// of every non-default collector in cfg, withdrawing removed instances and
// registering newly added ones.
func (bp *bmpPlugin) reconcileVRFFollower(cfg *senderConfig) {
	endpoints := cfg.watchedVRFEndpoints()
	if len(endpoints) == 0 {
		bp.stopVRFFollower()
		return
	}

	bp.vrfMu.Lock()
	if bp.vrfEntries == nil {
		bp.vrfEntries = make(map[string]*bmpVRFFollowEntry)
	}

	var toWithdraw []func()
	var toClear []vrffollow.WaitingReport
	for inst, entry := range bp.vrfEntries {
		if _, keep := endpoints[inst]; keep {
			continue
		}
		if entry.withdraw != nil {
			toWithdraw = append(toWithdraw, entry.withdraw)
		}
		if entry.waitingReported {
			entry.waitingReported = false
			toClear = append(toClear, entry.waitingReport())
		}
		delete(bp.vrfEntries, inst)
	}

	var newInstances []string
	for inst, ep := range endpoints {
		if entry, exists := bp.vrfEntries[inst]; exists {
			entry.endpoint = ep
			continue
		}
		bp.vrfEntries[inst] = &bmpVRFFollowEntry{
			instance: inst,
			endpoint: ep,
		}
		newInstances = append(newInstances, inst)
	}
	slices.Sort(newInstances)

	needStart := bp.vrfFollower == nil
	var (
		firstLookOnce sync.Once
		firstLookDone = make(chan struct{})
		lookErrMu     sync.Mutex
		lastLookErr   string
	)
	if needStart {
		eb := getEventBus()
		bp.vrfFollower = vrffollow.NewFollower(vrffollow.FollowerInputs{
			Bus:   eb,
			Clock: bp.clockOrReal(),
			Links: bp.linksOrReal(),
			Looked: func(err error) {
				firstLookOnce.Do(func() { close(firstLookDone) })
				lookErrMu.Lock()
				if err == nil {
					lastLookErr = ""
					lookErrMu.Unlock()
					return
				}
				msg := err.Error()
				changed := msg != lastLookErr
				lastLookErr = msg
				lookErrMu.Unlock()
				if changed {
					logger().Warn("bmp: VRF device follower look failed",
						"code", diagnostic.CodeDoctorInternalDefect,
						"error", err,
						"fix", fixShowBMPCollectors)
				}
			},
			Unread: func(err error) {
				logger().Warn("bmp: VRF device follower could not read link event",
					"code", diagnostic.CodeDoctorInternalDefect,
					"error", err,
					"fix", fixShowBMPCollectors)
			},
		})
	}
	follower := bp.vrfFollower
	bp.vrfMu.Unlock()

	for _, withdraw := range toWithdraw {
		withdraw()
	}
	for _, wr := range toClear {
		vrffollow.ReportWaiting(wr, nil)
	}

	for _, inst := range newInstances {
		withdraw := follower.Register(inst, func(index int) error {
			return bp.onVRFDevice(inst, index)
		})
		bp.vrfMu.Lock()
		if entry := bp.vrfEntries[inst]; entry != nil {
			entry.withdraw = withdraw
		} else {
			withdraw()
		}
		bp.vrfMu.Unlock()
	}

	if needStart {
		stopFn := follower.Start()
		var unsubAddr func()
		if eb := getEventBus(); eb != nil {
			unsubAddr = eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventInstanceAddrAdded, events.AsString(func(_ string) {
				bp.onVRFAddrAdded()
			}))
		}
		bp.vrfMu.Lock()
		bp.vrfStopFollower = func() {
			if unsubAddr != nil {
				unsubAddr()
			}
			stopFn()
		}
		bp.vrfMu.Unlock()

		if bp.stopCh != nil {
			select {
			case <-firstLookDone:
			case <-bp.stopCh:
			}
		} else {
			<-firstLookDone
		}
	} else if len(newInstances) > 0 {
		follower.Look()
	}
}

func (bp *bmpPlugin) onVRFDevice(instance string, index int) error {
	bp.vrfTellMu.Lock()
	defer bp.vrfTellMu.Unlock()

	var (
		reportEntry *bmpVRFFollowEntry
		reportCause error
		needReport  bool
		down        bool
		up          bool
		recreated   bool
	)

	bp.vrfMu.Lock()
	entry, ok := bp.vrfEntries[instance]
	// refuse-by-default: guards reconcileVRFFollower -- a look that started before stop can invoke a withdrawn registration once.
	if !ok {
		bp.vrfMu.Unlock()
		return nil
	}
	wasSeen := entry.seen
	prevIndex := entry.index
	entry.seen = true
	entry.index = index

	if index == 0 {
		entry.absent = true
		down = true
		if !entry.waitingReported {
			entry.waitingReported = true
			reportEntry = entry
			reportCause = vrffollow.ErrNoDevice
			needReport = true
		}
	} else {
		entry.absent = false
		if entry.waitingReported {
			entry.waitingReported = false
			reportEntry = entry
			reportCause = nil
			needReport = true
		}
		if wasSeen && prevIndex != index {
			up = true
			recreated = prevIndex != 0
		}
	}
	bp.vrfMu.Unlock()

	bp.mu.RLock()
	senders := bp.senders
	bp.mu.RUnlock()

	if down {
		for _, ss := range senders {
			if normalizeNetworkInstance(ss.networkInstance) == instance {
				ss.onVRFDown(instance)
			}
		}
	} else if up {
		for _, ss := range senders {
			if normalizeNetworkInstance(ss.networkInstance) == instance {
				ss.onVRFUp(recreated)
			}
		}
	}

	if needReport {
		vrffollow.ReportWaiting(reportEntry.waitingReport(), reportCause)
	}
	return nil
}

func (bp *bmpPlugin) onVRFAddrAdded() {
	bp.vrfMu.Lock()
	if len(bp.vrfEntries) == 0 {
		bp.vrfMu.Unlock()
		return
	}
	ready := make(map[string]struct{}, len(bp.vrfEntries))
	for inst, entry := range bp.vrfEntries {
		if !entry.seen {
			continue
		}
		if entry.absent {
			continue
		}
		ready[inst] = struct{}{}
	}
	bp.vrfMu.Unlock()
	if len(ready) == 0 {
		return
	}

	bp.mu.RLock()
	senders := bp.senders
	bp.mu.RUnlock()

	for _, ss := range senders {
		if _, match := ready[normalizeNetworkInstance(ss.networkInstance)]; match {
			ss.onVRFAddrReady()
		}
	}
}

func (bp *bmpPlugin) stopVRFFollower() {
	bp.vrfMu.Lock()
	stopFn := bp.vrfStopFollower
	bp.vrfStopFollower = nil
	bp.vrfFollower = nil
	var withdraws []func()
	for _, entry := range bp.vrfEntries {
		if entry.withdraw != nil {
			withdraws = append(withdraws, entry.withdraw)
		}
	}
	bp.vrfMu.Unlock()

	if stopFn != nil {
		stopFn()
	}
	for _, withdraw := range withdraws {
		withdraw()
	}

	bp.vrfTellMu.Lock()
	defer bp.vrfTellMu.Unlock()

	var toClear []vrffollow.WaitingReport
	bp.vrfMu.Lock()
	for _, entry := range bp.vrfEntries {
		if entry.waitingReported {
			entry.waitingReported = false
			toClear = append(toClear, entry.waitingReport())
		}
	}
	clear(bp.vrfEntries)
	bp.vrfMu.Unlock()

	for _, wr := range toClear {
		vrffollow.ReportWaiting(wr, nil)
	}
}
