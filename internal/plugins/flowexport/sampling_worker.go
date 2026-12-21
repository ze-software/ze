// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- packet sampling lifecycle
// Related: sampling_source.go -- the interface a sample is from, and the samples lost before it
// Related: sampling_host.go -- the interfaces other programs sample
// Related: sampling/tc_linux.go -- SetupSampling / RemoveSampleFilter (tc sample action)
// Related: sampling/psample_linux.go -- PsampleReader (generic netlink reception)

package flowexport

import (
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
)

type psampleReader interface {
	Read() (sampling.SampledPacket, error)
	Close() error
}

// Test seams for finding and following the interfaces, installing and removing
// the tc sample filter and reading psample netlink messages.
var (
	resolveLinkFn      = sampling.ResolveLink
	listLinksFn        = sampling.ListLinks
	subscribeLinkFn    = iface.Subscribe
	setupSamplingFn    = sampling.SetupSampling
	removeFilterFn     = sampling.RemoveSampleFilter
	newPsampleReaderFn = func() (psampleReader, error) {
		r, err := sampling.NewPsampleReader()
		if err != nil {
			return nil, err
		}
		return r, nil
	}
)

const (
	// maxConsecutiveReadErrors is how many back-to-back psample read errors
	// are tolerated before the reader backs off. A sustained stream of
	// unparseable kernel messages would otherwise spin the CPU at 100%.
	maxConsecutiveReadErrors = 10
	// psampleErrorBackoff is the pause inserted after the error threshold.
	psampleErrorBackoff = 100 * time.Millisecond
	// psampleWarnInterval is the least time between two warnings about failed
	// psample reads.
	psampleWarnInterval = time.Minute
)

// readFailures warns about psample reads that failed. It warns of the first
// one, then at most once per psampleWarnInterval with the number since the last
// warning and the last cause: a failure that lasts stays visible and does not
// flood the log. NOT safe for concurrent use: samplingWorker.run owns it.
type readFailures struct {
	issues   *issuequeue.Queue
	lastWarn time.Time
	lastErr  error
	count    int // failed reads no warning has told yet
}

func (f *readFailures) add(now time.Time, err error) {
	f.count++
	f.lastErr = err
	f.warnIfDue(now)
}

// warnIfDue tells the failures counted since the last warning, once that warning
// is psampleWarnInterval old. The worker calls it after a successful read too, so
// a burst that ends is told whole.
func (f *readFailures) warnIfDue(now time.Time) {
	if now.Sub(f.lastWarn) < psampleWarnInterval {
		return
	}
	f.warn(now)
}

// warn tells the failures no warning has told yet, if there are any.
func (f *readFailures) warn(now time.Time) {
	if f.count == 0 {
		return
	}
	failed := func(err error) {
		loggerPtr.Load().Warn("flow-export could not deliver the failed-sample report to the daemon; check daemon health",
			"code", codeDoctorFlowexportSampleReadFailed, "error", err, "fix", fixShowDoctor)
	}
	message := report.FitMessage("flow-export could not read packet samples from Linux; sFlow collectors do not receive them. Last cause: " +
		f.lastErr.Error())
	fix := fixPsampleRead
	if _, foreign := errors.AsType[foreignSampleError](f.lastErr); foreign {
		fix = fixForeignSample
	}
	queued := f.issues.RaiseError(codeDoctorFlowexportSampleReadFailed, subjectSamplingIfaceDefault, message, fix, failed)
	loggerPtr.Load().Warn("flow-export could not read a packet sample from Linux; sFlow collectors do not receive the samples it held",
		"code", codeDoctorFlowexportSampleReadFailed, "failed-reads", f.count, "error", f.lastErr, "fix", fix, issuequeue.Outcome(queued))
	f.lastWarn = now
	f.count = 0
}

const (
	fixPsampleRead = "if this repeats with \"no buffer space available\", raise the sampling rate value so Linux takes fewer samples; " +
		"if the error names an interface, do what it says or remove the interface from \"flow-export sampling\"; " +
		"for any other error, report it to the Ze project with the kernel version"
	fixForeignSample = "Ze did not take this sample, so no Ze setting stops it: do what the error says, " +
		"or stop the other program from sampling that traffic"
	fixSamplingSetup = "if the interface does not exist yet, do nothing: Ze samples it when it appears; " +
		"for any other error, do what it says, then run \"" + fixShowDoctor + "\""
)

// samplingWorker installs tc sample actions on the configured interfaces and
// runs a single long-lived goroutine that reads sampled packets from the
// kernel psample group and dispatches them to the exporter's sFlow
// collectors as flow samples. One more goroutine for each configured interface
// installs the action again when the interface is created again. The owner MUST
// call Stop after Start.
//
// Platform specifics live in the sampling package: on non-Linux hosts
// SetupSampling and NewPsampleReader return errors and the worker degrades
// to a no-op (logged once).
type samplingWorker struct {
	exp     *exporter
	cfgs    []SamplingConfig
	issues  *issuequeue.Queue
	reader  psampleReader
	stopped atomic.Bool
	doneCh  chan struct{}

	unfollow  []func()       // each ends the link events of one interface
	followers sync.WaitGroup // the goroutines that read them

	// filters is held while a filter is installed or removed, and taken before mu.
	// Two interfaces that swap names would otherwise remove each other's new filter.
	filters sync.Mutex

	mu       sync.Mutex                // guards the fields below
	links    []sampledLink             // the interfaces Ze samples
	groups   map[uint32]*groupSequence // the psample groups they sample into
	host     hostLinks                 // the interfaces other programs sample
	failures map[string]string         // the last setup failure told, by interface
}

func newSamplingWorker(exp *exporter, cfgs []SamplingConfig) *samplingWorker {
	return &samplingWorker{
		exp:      exp,
		cfgs:     cfgs,
		groups:   make(map[uint32]*groupSequence),
		failures: make(map[string]string),
		doneCh:   make(chan struct{}),
	}
}

// setIssueQueue attaches the plugin's report-bus queue to the worker.
func (w *samplingWorker) setIssueQueue(q *issuequeue.Queue) {
	w.issues = q
}

// Start installs sampling on each configured interface and launches the
// reader goroutine. Failures are logged; a failed setup leaves the worker
// idle rather than aborting the whole exporter.
func (w *samplingWorker) Start() {
	log := loggerPtr.Load()

	for i := range w.cfgs {
		c := &w.cfgs[i]
		// Subscribe before the setup, so no change after it is missed.
		events, unfollow := subscribeLinkFn(c.Interface)
		w.unfollow = append(w.unfollow, unfollow)
		w.filters.Lock()
		w.install(c)
		w.filters.Unlock()
		w.followers.Go(func() { w.follow(c, events) })
	}

	reader, err := newPsampleReaderFn()
	if err != nil {
		log.Warn("flow-export: psample reader unavailable; sampling idle", "error", err)
		close(w.doneCh)
		return
	}
	w.reader = reader

	go w.run()
}

// install samples the interface c names, as it is now. The caller holds w.filters.
func (w *samplingWorker) install(c *SamplingConfig) {
	link, err := resolveLinkFn(c.Interface)
	if err == nil {
		if w.filterIndex(c.Interface) != link.Index {
			w.removeFilter(c.Interface) // the name belonged to another device
		}
		// Before the setup, so the first sample finds its interface.
		w.addLink(link, c.Group)
		err = setupSamplingFn(c.Interface, c.Rate, c.Group, c.TruncSize)
	}
	if err != nil {
		w.forget(c.Interface)
		w.tellSetupFailure(c.Interface, err)
		return
	}
	w.setFilter(c.Interface, link.Index)
	w.mu.Lock()
	delete(w.failures, c.Interface)
	w.mu.Unlock()
	loggerPtr.Load().Info("flow-export: packet sampling enabled",
		"interface", c.Interface, "rate", c.Rate, "group", c.Group)
}

// tellSetupFailure warns that Ze does not sample an interface. Linux can send many
// link events for one interface, so a failure that stays the same is told once.
func (w *samplingWorker) tellSetupFailure(ifName string, err error) {
	w.mu.Lock()
	told := w.failures[ifName] == err.Error()
	w.failures[ifName] = err.Error()
	w.mu.Unlock()
	if told {
		return
	}
	failed := func(rErr error) {
		loggerPtr.Load().Warn("flow-export could not deliver the sampling-setup failure report to the daemon; check daemon health",
			"code", codeDoctorFlowexportSamplingSetupFailed, "interface", ifName, "error", rErr, "fix", fixShowDoctor)
	}
	message := report.FitMessage("flow-export does not sample interface " + ifName +
		"; sFlow collectors receive no packet samples from it. Cause: " + err.Error())
	queued := w.issues.RaiseError(codeDoctorFlowexportSamplingSetupFailed, fitSubject(ifName, subjectSamplingIfaceDefault), message, fixSamplingSetup, failed)
	loggerPtr.Load().Warn("flow-export: tc sample setup failed; sFlow collectors receive no packet samples from the interface",
		"code", codeDoctorFlowexportSamplingSetupFailed, "interface", ifName, "error", err, "fix", fixSamplingSetup, issuequeue.Outcome(queued))
}

// follow keeps sampling the interface c names when its device changes. Linux
// deletes the filter with the device, and the device that comes back has another
// index: a PPP interface at each reconnect. It returns when Stop has ended events
// and it has read the ones still queued.
func (w *samplingWorker) follow(c *SamplingConfig, events <-chan iface.LinkEvent) {
	for event := range events {
		w.filters.Lock()
		w.linkChanged(c, event)
		w.filters.Unlock()
	}
}

// linkChanged samples the device that c names after event, or forgets the one it
// named. The caller holds w.filters.
func (w *samplingWorker) linkChanged(c *SamplingConfig, event iface.LinkEvent) {
	link, err := resolveLinkFn(c.Interface)
	if err != nil {
		w.forget(c.Interface)
		if event.Kind == iface.LinkDown {
			return // the monitor tells a deleted device as down
		}
	} else if link.Index == w.linkIndex(c.Interface) {
		return // the same device went up or down, and Linux kept its filter
	}
	w.install(c)
}

// forget stops sampling the interface called name, which Ze no longer finds. Its
// index can go to another interface, and its filter MUST go too: the device can
// still be there, under another name or behind a lookup that failed. The caller
// holds w.filters.
func (w *samplingWorker) forget(name string) {
	w.forgetLink(name)
	w.removeFilter(name)
}

// removeFilter removes the filter installed for name from the interface it was
// installed on, whatever that interface is called now. A filter that Linux did not
// remove stays recorded, so the next call tries again. The caller holds w.filters.
func (w *samplingWorker) removeFilter(name string) {
	index := w.filterIndex(name)
	if index == 0 {
		return
	}
	err := removeFilterFn(index)
	if err == nil {
		w.setFilter(name, 0)
		return
	}
	msg := report.FitMessage("flow-export could not remove the tc packet-sampling filter it installed for interface " + name +
		"; a stale tc sample filter may remain on the interface until removed or replaced. Cause: " + err.Error())
	failed := func(rErr error) {
		loggerPtr.Load().Warn("flow-export could not deliver the sampling-teardown failure report to the daemon; check daemon health",
			"code", codeDoctorFlowexportSamplingTeardownFailed, "interface", name, "error", rErr, "fix", fixShowDoctor)
	}
	queued := w.issues.RaiseError(codeDoctorFlowexportSamplingTeardownFailed, fitSubject(name, subjectSamplingIfaceDefault), msg, fixShowDoctor, failed)
	loggerPtr.Load().Warn("flow-export could not remove the tc packet-sampling filter; a stale tc sample filter may remain on the interface",
		"code", codeDoctorFlowexportSamplingTeardownFailed, "interface", name, "index", index, "error", err, "fix", fixShowDoctor, issuequeue.Outcome(queued))
}

func (w *samplingWorker) run() {
	defer close(w.doneCh)
	consecutiveErrs := 0
	failures := readFailures{issues: w.issues}
	for {
		pkt, err := w.reader.Read()
		if err != nil {
			// A closed socket (Stop) and transient parse errors both surface
			// here. On stop, tell the failures no warning has told, without
			// this read, and exit. Otherwise keep reading, but back off if the
			// errors are sustained so a stream of unparseable kernel messages
			// cannot spin the CPU.
			if w.stopped.Load() {
				failures.warn(time.Now())
				return
			}
			failures.add(time.Now(), err)
			consecutiveErrs++
			if consecutiveErrs >= maxConsecutiveReadErrors {
				time.Sleep(psampleErrorBackoff)
			}
			continue
		}
		consecutiveErrs = 0

		// No back-off here: Read blocks until Linux sends a sample, and a pause
		// would lose the good samples behind a refused one.
		sample, name, err := w.flowSample(pkt)
		if err != nil {
			failures.add(time.Now(), err)
			continue
		}
		failures.warnIfDue(time.Now())
		incSamples(name)
		w.exp.exportFlowSample(sample)
	}
}

// Stop ends the link events, removes the tc sample actions that are installed,
// closes the reader (unblocking the goroutine), and waits for it to exit. The
// followers MUST exit first: one that still runs can install an action again.
func (w *samplingWorker) Stop() {
	w.stopped.Store(true)
	for _, unfollow := range w.unfollow {
		unfollow()
	}
	w.followers.Wait()
	if w.reader != nil {
		_ = w.reader.Close()
	}
	w.filters.Lock()
	for i := range w.cfgs {
		w.removeFilter(w.cfgs[i].Interface)
	}
	w.filters.Unlock()
	<-w.doneCh
}
