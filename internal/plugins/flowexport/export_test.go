// Design: docs/architecture/flowexport/flow-export-0-umbrella.md -- exporter lifecycle
// Related: rfc7011_withdrawal_test.go -- the external test that drives these
// Related: sflow_v5_agent_advice_test.go -- the external test that runs the engine
//
// The external test package links the encoder subpackages, which an internal
// test cannot import because each one imports flowexport to register itself.
// These wrappers hand that package the unexported exporter and the engine
// entry, compiled into the test binary only.

package flowexport

import (
	"log/slog"
	"net"
	"time"
)

// RunEngine runs the plugin's engine over conn, the entry the registry
// starts the internal plugin through.
func RunEngine(conn net.Conn) int { return runEngine(conn) }

// SwapLogger installs the plugin logger and answers the one it replaced, so
// a test reads what runEngine logs and restores the logger after it.
func SwapLogger(l *slog.Logger) *slog.Logger { return loggerPtr.Swap(l) }

// Exporter is the unexported exporter, named for the external test package.
type Exporter = exporter

// NewWiredExporter builds an exporter and assigns it the registered encoders,
// the two steps configure performs before it swaps the exporter in.
func NewWiredExporter(cfg *Config) (*Exporter, error) {
	exp, err := newExporter(cfg)
	if err != nil {
		return nil, err
	}
	wireEncoders(exp, cfg)
	return exp, nil
}

// NotifySnapshot feeds one counter snapshot, as the rate tracker does.
func (e *exporter) NotifySnapshot(snap CounterSnapshot) { e.notifySnapshot(snap) }

// ExportFlows feeds one batch of flow records, as the conntrack worker does.
func (e *exporter) ExportFlows(flows []ConntrackFlow) { e.exportFlows(flows) }

// Stop tears the exporter down, as configure does for the exporter it replaces.
func (e *exporter) Stop() { e.stop() }

// ExportFlowSample feeds one sampled packet, as the sampling worker does.
func (e *exporter) ExportFlowSample(sample FlowSample) { e.exportFlowSample(sample) }

// StartSampling runs the sampling worker over cfgs, as startFlowSubsystems does.
// exp.Stop stops it.
func (e *exporter) StartSampling(cfgs []SamplingConfig) {
	worker := newSamplingWorker(e, cfgs)
	worker.Start()
	e.addStopper(worker.Stop)
}

// Run is the unexported exporterRun, named for the external test package.
type Run = exporterRun

// Apply replaces the running exporter by exp, as a configuration applied to the
// running plugin does. The caller MUST call Close.
func (r *exporterRun) Apply(exp *Exporter, cfg *Config) {
	r.stage(exp, cfg)
	r.activate(nil)
}

// Close stops the running exporter, as the end of the plugin does.
func (r *exporterRun) Close() { r.stop() }

// Epoch is the instant the exporter's sysUpTime and sFlow uptime count from.
func (e *exporter) Epoch() time.Time { return e.startTime }

// SetHostBootClockForTest makes exportEpoch read clock instead of the host's
// boot clock (Related: exporter_test.go). The caller MUST call the returned
// restore, and MUST NOT build exporters in a parallel test meanwhile.
func SetHostBootClockForTest(clock func() (time.Duration, error)) (restore func()) {
	previous := readHostBootClock
	readHostBootClock = clock
	return func() { readHostBootClock = previous }
}
