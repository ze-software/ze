// Design: docs/architecture/bfd.md -- a loop follows the VRF device of its instance
// Related: ntp.go -- syncWorker, which wakes on VRF creation and drops sockets on disappearance
// Related: query.go -- queryWithinFromContext, which cancels in-flight sockets when VRF context ends

package ntp

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

type vrfFollowEntry struct {
	instance        string
	endpoint        vrfnet.Endpoint
	seen            bool
	index           int
	waitingReported bool
	ctx             context.Context
	cancel          context.CancelFunc
}

func (e *vrfFollowEntry) waitingReport(logger *slog.Logger) vrffollow.WaitingReport {
	return vrffollow.WaitingReport{
		Logger:   logger,
		Source:   doctorComponentNTP,
		Service:  "NTP",
		Subject:  "ntp " + e.instance,
		Endpoint: e.endpoint,
	}
}

func (c ntpConfig) watchedVRFEndpoints() map[string]vrfnet.Endpoint {
	out := make(map[string]vrfnet.Endpoint)
	for _, addr := range c.Servers {
		inst := c.serverInstance(addr)
		if inst == ni.DefaultName {
			continue
		}
		if _, exists := out[inst]; exists {
			continue
		}
		target := addr
		if _, port := splitServer(addr); port == "" {
			target = joinServer(addr, ntpPort)
		}
		scope, err := ni.NamedScope(inst)
		if err != nil {
			continue
		}
		ep, err := vrfnet.NewEndpoint(scope, target)
		if err != nil {
			continue
		}
		out[inst] = ep
	}
	return out
}

func (w *syncWorker) baseWorkerContext() context.Context {
	if w.workerCtx != nil {
		return w.workerCtx
	}
	return context.Background()
}

func (w *syncWorker) signalVRFWake() {
	if w.vrfWake == nil {
		return
	}
	select {
	case w.vrfWake <- struct{}{}:
	default:
	}
}

func (w *syncWorker) vrfQueryContext(instance string) context.Context {
	w.vrfMu.Lock()
	defer w.vrfMu.Unlock()
	if entry, ok := w.vrf[instance]; ok && entry.ctx != nil {
		return entry.ctx
	}
	return w.baseWorkerContext()
}

func newCanceledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// startVRFFollower watches the VRF device of every non-default network-instance
// configured in w.cfg. Returns a stop function that joins the follower and clears
// any standing waiting reports.
func (w *syncWorker) startVRFFollower(logger *slog.Logger) func() {
	endpoints := w.cfg.watchedVRFEndpoints()
	if len(endpoints) == 0 {
		return func() {}
	}

	instances := make([]string, 0, len(endpoints))
	for inst := range endpoints {
		instances = append(instances, inst)
	}
	slices.Sort(instances)

	w.vrfMu.Lock()
	w.vrf = make(map[string]*vrfFollowEntry, len(instances))
	for _, inst := range instances {
		ctx, cancel := context.WithCancel(w.baseWorkerContext())
		w.vrf[inst] = &vrfFollowEntry{
			instance: inst,
			endpoint: endpoints[inst],
			ctx:      ctx,
			cancel:   cancel,
		}
	}
	w.vrfMu.Unlock()

	linksFn := w.links
	if linksFn == nil {
		linksFn = vrffollow.LinkIndexes
	}

	var (
		firstLookOnce sync.Once
		firstLookDone = make(chan struct{})
		lookErrMu     sync.Mutex
		lastLookErr   string
	)
	follower := vrffollow.NewFollower(vrffollow.FollowerInputs{
		Bus:   w.eventBus,
		Clock: w.clock,
		Links: linksFn,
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
				logger.Warn("ntp: VRF device follower look failed",
					"code", diagnostic.CodeDoctorInternalDefect,
					"error", err,
					"fix", fixShowDoctor)
			}
		},
		Unread: func(err error) {
			logger.Warn("ntp: VRF device follower could not read link event",
				"code", diagnostic.CodeDoctorInternalDefect,
				"error", err,
				"fix", fixShowDoctor)
		},
	})

	withdraws := make([]func(), 0, len(instances))
	for _, inst := range instances {
		withdraws = append(withdraws, follower.Register(inst, func(index int) error {
			return w.onVRFDevice(inst, index, logger)
		}))
	}

	stopFollower := follower.Start()
	select {
	case <-firstLookDone:
	case <-w.stop:
	}

	return func() {
		stopFollower()
		for _, withdraw := range withdraws {
			withdraw()
		}
		w.clearVRFFollower(logger)
	}
}

func (w *syncWorker) onVRFDevice(instance string, index int, logger *slog.Logger) error {
	w.vrfTellMu.Lock()
	defer w.vrfTellMu.Unlock()

	var (
		reportEntry *vrfFollowEntry
		reportCause error
		needReport  bool
		wake        bool
	)

	w.vrfMu.Lock()
	entry, ok := w.vrf[instance]
	// refuse-by-default: guards startVRFFollower -- a look that started before stop can invoke a withdrawn registration once.
	if !ok {
		w.vrfMu.Unlock()
		return nil
	}
	wasSeen := entry.seen
	prevIndex := entry.index
	entry.seen = true
	entry.index = index

	if index == 0 {
		if entry.cancel != nil {
			entry.cancel()
			entry.cancel = nil
		}
		entry.ctx = newCanceledContext()
		if !entry.waitingReported {
			entry.waitingReported = true
			reportEntry = entry
			reportCause = vrffollow.ErrNoDevice
			needReport = true
		}
	} else {
		if !wasSeen || prevIndex == 0 || prevIndex != index {
			if entry.cancel != nil {
				entry.cancel()
			}
			entry.ctx, entry.cancel = context.WithCancel(w.baseWorkerContext())
		}
		if entry.waitingReported {
			entry.waitingReported = false
			reportEntry = entry
			reportCause = nil
			needReport = true
		}
		if wasSeen && prevIndex != index {
			wake = true
		}
	}
	w.vrfMu.Unlock()

	if needReport {
		vrffollow.ReportWaiting(reportEntry.waitingReport(logger), reportCause)
	}
	if wake {
		w.signalVRFWake()
	}
	return nil
}

func (w *syncWorker) clearVRFFollower(logger *slog.Logger) {
	w.vrfTellMu.Lock()
	defer w.vrfTellMu.Unlock()

	var toClear []vrffollow.WaitingReport
	w.vrfMu.Lock()
	for _, entry := range w.vrf {
		if entry.cancel != nil {
			entry.cancel()
			entry.cancel = nil
		}
		if entry.waitingReported {
			entry.waitingReported = false
			toClear = append(toClear, entry.waitingReport(logger))
		}
	}
	w.vrfMu.Unlock()

	for _, wr := range toClear {
		vrffollow.ReportWaiting(wr, nil)
	}
}
