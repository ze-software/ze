// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- packet sampling lifecycle
// Related: sampling/tc_linux.go -- SetupSampling / RemoveSampling (tc sample action)
// Related: sampling/psample_linux.go -- PsampleReader (generic netlink reception)

package flowexport

import (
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

// Test seams for installing and removing the tc sample filter and reading psample netlink messages.
var (
	setupSamplingFn    = sampling.SetupSampling
	removeSamplingFn   = sampling.RemoveSampling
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
	queued := f.issues.RaiseError(codeDoctorFlowexportSampleReadFailed, subjectSamplingIfaceDefault, message, fixPsampleRead, failed)
	loggerPtr.Load().Warn("flow-export could not read a packet sample from Linux; sFlow collectors do not receive the samples it held",
		"code", codeDoctorFlowexportSampleReadFailed, "failed-reads", f.count, "error", f.lastErr, "fix", fixPsampleRead, issuequeue.Outcome(queued))
	f.lastWarn = now
	f.count = 0
}

const fixPsampleRead = "if this repeats with \"no buffer space available\", raise the sampling rate value so Linux takes fewer samples; " +
	"for any other error, report it to the Ze project with the kernel version"

// samplingWorker installs tc sample actions on the configured interfaces and
// runs a single long-lived goroutine that reads sampled packets from the
// kernel psample group and dispatches them to the exporter's sFlow
// collectors as flow samples.
//
// Platform specifics live in the sampling package: on non-Linux hosts
// SetupSampling and NewPsampleReader return errors and the worker degrades
// to a no-op (logged once).
type samplingWorker struct {
	exp       *exporter
	cfgs      []SamplingConfig
	installed []string
	issues    *issuequeue.Queue
	reader    psampleReader

	idxToName map[uint32]string
	stopped   atomic.Bool
	doneCh    chan struct{}
}

func newSamplingWorker(exp *exporter, cfgs []SamplingConfig) *samplingWorker {
	return &samplingWorker{
		exp:       exp,
		cfgs:      cfgs,
		idxToName: make(map[uint32]string),
		doneCh:    make(chan struct{}),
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
		if err := setupSamplingFn(c.Interface, c.Rate, c.Group, c.TruncSize); err != nil {
			log.Warn("flow-export: tc sample setup failed",
				"interface", c.Interface, "error", err)
			continue
		}
		w.installed = append(w.installed, c.Interface)
		if b, err := iface.Resolve(c.Interface); err == nil {
			w.idxToName[uint32(b.Ifindex)] = c.Interface //nolint:gosec // ifindex is a small positive kernel value
		}
		log.Info("flow-export: packet sampling enabled",
			"interface", c.Interface, "rate", c.Rate, "group", c.Group)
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
		failures.warnIfDue(time.Now())

		// Samples do NOT arrive only for the interfaces ze set up. The reader
		// joins the psample multicast group, which carries every producer on
		// this host, and parsePsampleMessage (sampling/psample.go) does not read
		// the sample-group attribute, so the group ze configures is write-only:
		// it reaches the kernel through the tc action and is never compared on
		// the way back.
		//
		// A sample from another producer is exported anyway, and that is a
		// decision rather than an oversight (owner, 2026-08-18): filtering on
		// the group would make ze export nothing, and say nothing, if the
		// configured group and the installed tc action ever drifted apart. The
		// metric carries a generic label when the index is not one ze set up.
		name := w.idxToName[pkt.IfIndex]
		if name == "" {
			name = "unknown"
		}
		incSamples(name)

		w.exp.exportFlowSample(FlowSample{
			IfIndex:  pkt.IfIndex,
			Rate:     pkt.Rate,
			OrigSize: pkt.OrigSize,
			Header:   pkt.Header,
		})
	}
}

// Stop removes the tc sample actions installed during Start, closes the reader
// (unblocking the goroutine), and waits for it to exit.
func (w *samplingWorker) Stop() {
	w.stopped.Store(true)
	if w.reader != nil {
		_ = w.reader.Close()
	}
	for _, ifName := range w.installed {
		err := removeSamplingFn(ifName)
		if err == nil {
			continue
		}
		subject := fitSubject(ifName, subjectSamplingIfaceDefault)
		msg := report.FitMessage("flow-export could not remove the tc packet-sampling filter on interface " + ifName +
			"; a stale tc sample filter may remain on the interface until removed or replaced. Cause: " + err.Error())
		failed := func(rErr error) {
			loggerPtr.Load().Warn("flow-export could not deliver the sampling-teardown failure report to the daemon; check daemon health",
				"code", codeDoctorFlowexportSamplingTeardownFailed, "interface", ifName, "error", rErr, "fix", fixShowDoctor)
		}
		qErr := w.issues.RaiseError(codeDoctorFlowexportSamplingTeardownFailed, subject, msg, fixShowDoctor, failed)
		loggerPtr.Load().Warn("flow-export could not remove the tc packet-sampling filter; a stale tc sample filter may remain on the interface",
			"code", codeDoctorFlowexportSamplingTeardownFailed, "interface", ifName, "error", err, "fix", fixShowDoctor, issuequeue.Outcome(qErr))
	}
	<-w.doneCh
}
