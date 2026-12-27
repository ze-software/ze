// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: rtr_session.go -- RTRSession and cacheGroup, which tear down on VRF loss and wake on arrival
// Related: rpki.go -- startSessions and stopSessions, which own the follower lifecycle

package rpki

import (
	"context"
	"net"
	"slices"
	"strconv"
	"sync"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	ifaceevents "github.com/ze-software/ze/internal/core/iface/events"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	eventBusMu  sync.Mutex
	eventBusRef ze.EventBus
)

func setEventBus(eb ze.EventBus) {
	eventBusMu.Lock()
	eventBusRef = eb
	eventBusMu.Unlock()
}

func getEventBus() ze.EventBus {
	eventBusMu.Lock()
	eb := eventBusRef
	eventBusMu.Unlock()
	return eb
}

type vrfSessionState struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
}

func newVRFSessionState() *vrfSessionState {
	ctx, cancel := context.WithCancel(context.Background())
	return &vrfSessionState{ctx: ctx, cancel: cancel}
}

func (v *vrfSessionState) context() (context.Context, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.ctx, v.ctx.Err() != nil
}

func (v *vrfSessionState) markAbsent() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.cancel != nil {
		v.cancel()
		v.cancel = nil
	}
}

func (v *vrfSessionState) markPresent(reset bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !reset && v.ctx.Err() == nil {
		return
	}
	if v.cancel != nil {
		v.cancel()
	}
	v.ctx, v.cancel = context.WithCancel(context.Background())
}

type rpkiVRFFollowEntry struct {
	instance        string
	endpoint        vrfnet.Endpoint
	state           *vrfSessionState
	sessions        []*RTRSession
	seen            bool
	index           int
	waitingReported bool
}

func (e *rpkiVRFFollowEntry) waitingReport() vrffollow.WaitingReport {
	return vrffollow.WaitingReport{
		Logger:   logger(),
		Source:   rpkiPluginName,
		Service:  "RPKI",
		Subject:  rpkiPluginName + " " + e.instance,
		Endpoint: e.endpoint,
	}
}

func (rp *rPKIPlugin) clockOrReal() clock.Clock {
	if rp.clock != nil {
		return rp.clock
	}
	return clock.RealClock{}
}

func (rp *rPKIPlugin) linksOrReal() func() (map[string]int, error) {
	if rp.links != nil {
		return rp.links
	}
	return vrffollow.LinkIndexes
}

// startVRFFollower watches the VRF device of every non-default RTR cache server
// in sessions, tearing down connections when a device disappears, reporting
// CodeListenerInstanceDevice while absent, and waking group immediately when the
// device arrives or is recreated.
func (rp *rPKIPlugin) startVRFFollower(sessions []*RTRSession, group *cacheGroup, stopCh <-chan struct{}) func() {
	byInstance := make(map[string]*rpkiVRFFollowEntry)
	for _, s := range sessions {
		inst := normalizeNetworkInstance(s.networkInstance)
		if inst == "" {
			continue
		}
		entry, exists := byInstance[inst]
		if !exists {
			scope, err := ni.NamedScope(inst)
			if err != nil {
				continue
			}
			target := net.JoinHostPort(s.address, strconv.Itoa(int(s.port)))
			ep, err := vrfnet.NewEndpoint(scope, target)
			if err != nil {
				continue
			}
			entry = &rpkiVRFFollowEntry{
				instance: inst,
				endpoint: ep,
				state:    newVRFSessionState(),
			}
			byInstance[inst] = entry
		}
		s.vrf = entry.state
		entry.sessions = append(entry.sessions, s)
	}
	if len(byInstance) == 0 {
		return nil
	}

	instances := make([]string, 0, len(byInstance))
	for inst := range byInstance {
		instances = append(instances, inst)
	}
	slices.Sort(instances)

	var (
		mu            sync.Mutex
		tellMu        sync.Mutex
		firstLookOnce sync.Once
		firstLookDone = make(chan struct{})
		lookErrMu     sync.Mutex
		lastLookErr   string
	)

	onDevice := func(inst string, index int) error {
		tellMu.Lock()
		defer tellMu.Unlock()

		var (
			reportEntry *rpkiVRFFollowEntry
			reportCause error
			needReport  bool
			closeSesses []*RTRSession
			wake        bool
		)

		mu.Lock()
		entry, ok := byInstance[inst]
		// refuse-by-default: guards startVRFFollower -- a look that started before stop can invoke a withdrawn registration once.
		if !ok {
			mu.Unlock()
			return nil
		}
		wasSeen := entry.seen
		prevIndex := entry.index
		entry.seen = true
		entry.index = index

		if index == 0 {
			entry.state.markAbsent()
			closeSesses = append(closeSesses, entry.sessions...)
			if !entry.waitingReported {
				entry.waitingReported = true
				reportEntry = entry
				reportCause = vrffollow.ErrNoDevice
				needReport = true
			}
		} else {
			changedIndex := wasSeen && prevIndex != 0 && prevIndex != index
			entry.state.markPresent(changedIndex)
			if entry.waitingReported {
				entry.waitingReported = false
				reportEntry = entry
				reportCause = nil
				needReport = true
			}
			if wasSeen && prevIndex != index {
				if prevIndex != 0 {
					closeSesses = append(closeSesses, entry.sessions...)
				}
				wake = true
			}
		}
		mu.Unlock()

		for _, s := range closeSesses {
			s.close()
		}
		if needReport {
			vrffollow.ReportWaiting(reportEntry.waitingReport(), reportCause)
		}
		if wake && group != nil {
			group.wakeVRF(inst)
		}
		return nil
	}

	eb := getEventBus()
	var unsubAddr func()
	if eb != nil {
		unsubAddr = eb.Subscribe(ifaceevents.Namespace, ifaceevents.EventInstanceAddrAdded, events.AsString(func(_ string) {
			if group == nil {
				return
			}
			mu.Lock()
			readyInstances := make([]string, 0, len(byInstance))
			for inst, entry := range byInstance {
				if !entry.seen {
					continue
				}
				if entry.index == 0 {
					continue
				}
				readyInstances = append(readyInstances, inst)
			}
			mu.Unlock()
			for _, inst := range readyInstances {
				group.wakeVRFIfRetrying(inst)
			}
		}))
	}

	follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
		Bus:   eb,
		Clock: rp.clockOrReal(),
		Links: rp.linksOrReal(),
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
				logger().Warn("rpki: VRF device follower look failed",
					"code", diagnostic.CodeDoctorInternalDefect,
					"error", err,
					"fix", fixShowRPKI)
			}
		},
		Unread: func(err error) {
			logger().Warn("rpki: VRF device follower could not read link event",
				"code", diagnostic.CodeDoctorInternalDefect,
				"error", err,
				"fix", fixShowRPKI)
		},
	})

	withdraws := make([]func(), 0, len(instances))
	for _, inst := range instances {
		withdraws = append(withdraws, follower.Register(inst, func(index int) error {
			return onDevice(inst, index)
		}))
	}

	stopFollower := follower.Start()
	select {
	case <-firstLookDone:
	case <-stopCh:
	}

	return func() {
		if unsubAddr != nil {
			unsubAddr()
		}
		stopFollower()
		for _, withdraw := range withdraws {
			withdraw()
		}
		tellMu.Lock()
		defer tellMu.Unlock()

		var toClear []vrffollow.WaitingReport
		mu.Lock()
		for _, entry := range byInstance {
			entry.state.markAbsent()
			if entry.waitingReported {
				entry.waitingReported = false
				toClear = append(toClear, entry.waitingReport())
			}
		}
		clear(byInstance)
		mu.Unlock()

		for _, wr := range toClear {
			vrffollow.ReportWaiting(wr, nil)
		}
	}
}
