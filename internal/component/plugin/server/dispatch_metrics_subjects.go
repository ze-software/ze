// Design: docs/architecture/api/process-protocol.md -- metrics a plugin publishes
// Overview: dispatch_metrics.go -- the publish whose items with an about are applied here
// Related: ../../../core/metrics/subject_sent.go -- the shared code that judges and keeps them
// Related: ../../../../pkg/plugin/sdk/metrics_subjects.go -- the plugin side that sends them

package server

import (
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// processSender is the one process of a plugin that may send subjects.
type processSender struct {
	proc   *process.Process
	sender *metrics.SubjectSender
}

// refuseMetricsOf answers why proc may not publish metrics, or nil. A process
// that is no longer the one of its plugin can still have a message on its way.
func (s *Server) refuseMetricsOf(proc *process.Process) error {
	pm := s.procManager.Load()
	if pm == nil {
		return nil // No manager started it, so none can have replaced it.
	}
	live := pm.Get(proc.Name())
	if live == proc {
		return nil
	}
	if live != nil {
		return fmt.Errorf("plugin %s runs in another process now", proc.Name())
	}
	if slices.Contains(pm.ConfiguredNames(), proc.Name()) {
		return fmt.Errorf("this process of the plugin %s is stopped", proc.Name())
	}
	return fmt.Errorf("plugin %s is no longer configured", proc.Name())
}

// carriesSubjects reports whether a publish has an item that belongs to a
// subject.
func carriesSubjects(in *rpc.MetricsPublishInput) bool {
	if len(in.Complete) > 0 {
		return true
	}
	if slices.ContainsFunc(in.Declare, func(d rpc.MetricDeclaration) bool { return d.About != "" }) {
		return true
	}
	if slices.ContainsFunc(in.Delete, func(d rpc.MetricSeries) bool { return d.About != "" }) {
		return true
	}
	return slices.ContainsFunc(in.Update, func(u rpc.MetricUpdate) bool { return u.About != "" })
}

// senderOf answers the sender of proc, creating it under set.mu.
func (set *pluginMetricSet) senderOf(proc *process.Process) *metrics.SubjectSender {
	set.mu.Lock()
	defer set.mu.Unlock()
	return set.senderOfLocked(proc)
}

// senderOfLocked answers the sender of proc with set.mu held, creating it with
// the first message that carries a subject. Every later process of the same
// plugin gets its own.
func (set *pluginMetricSet) senderOfLocked(proc *process.Process) *metrics.SubjectSender {
	held := set.senders[proc.Name()]
	if held.proc == proc {
		return held.sender
	}
	if set.senders == nil {
		set.senders = make(map[string]processSender)
	}
	sender := metrics.NewSubjectSender(proc.Name(), proc.RegistrationName())
	set.senders[proc.Name()] = processSender{proc: proc, sender: sender}
	return sender
}

// dropPlugin discards per-plugin tracking and any sent subject series for an
// unconfigured plugin.
func (set *pluginMetricSet) dropPlugin(name string) {
	set.mu.Lock()
	hadSender := set.senders[name].sender != nil
	delete(set.senders, name)
	delete(set.names, name)
	delete(set.series, name)
	delete(set.octets, name)
	set.mu.Unlock()
	if hadSender {
		metrics.RemoveSentObjects(name)
	}
}

// subjectUse MUST be called with set.mu held. It answers what the subjects of a
// plugin count for in its limits.
func (set *pluginMetricSet) subjectUse(owner string) metrics.SeriesUse {
	if sender := set.senders[owner].sender; sender != nil {
		return sender.Use()
	}
	return metrics.SeriesUse{}
}

// publishSubjects MUST be called with set.mu held. It applies every item of in
// that belongs to a subject, in one step for a scrape, and hands each one that
// the shared code refuses to refuse. sender is nil for a process that nobody
// supervises.
func (set *pluginMetricSet) publishSubjects(
	owner string, sender *metrics.SubjectSender, in *rpc.MetricsPublishInput, refuse func(rpc.MetricRefusal),
) error {
	if !carriesSubjects(in) {
		return nil
	}
	if sender == nil {
		return fmt.Errorf("plugin %s is not in the configuration, so nobody can say when it ends, and ze takes no subject from it", owner)
	}
	batch, err := sender.Begin(metrics.SeriesRoom{
		Names:  rpc.MetricsDeclaredMax - len(set.names[owner]),
		Series: rpc.MetricsSeriesMax - len(set.series[owner]),
		Octets: rpc.MetricsOctetsMax - set.octets[owner],
	})
	if err != nil {
		return fmt.Errorf("plugin %s: %w", owner, err)
	}
	defer batch.End()

	for i := range in.Declare {
		d := &in.Declare[i]
		if d.About == "" {
			continue
		}
		if err := declareSubjectMetric(batch, d); err != nil {
			refuse(rpc.MetricRefusal{Item: metricItemDeclare, Name: d.Name, About: d.About, Reason: err.Error()})
		}
	}
	for i := range in.Delete {
		d := &in.Delete[i]
		if d.About == "" {
			continue
		}
		if err := batch.Remove(d.Name, d.About, d.Values); err != nil {
			refuse(rpc.MetricRefusal{Item: metricItemDelete, Name: d.Name, About: d.About, Values: d.Values, Reason: err.Error()})
		}
	}
	for i := range in.Update {
		u := &in.Update[i]
		if u.About == "" {
			continue
		}
		if err := batch.Update(u.Name, u.About, u.Values, u.Value); err != nil {
			refuse(rpc.MetricRefusal{Item: metricItemUpdate, Name: u.Name, About: u.About, Values: u.Values, Reason: err.Error()})
		}
	}
	for _, subject := range in.Complete {
		if err := batch.Complete(subject.Target, subject.About); err != nil {
			refuse(rpc.MetricRefusal{Item: metricItemComplete, Name: subject.Target, About: subject.About, Reason: err.Error()})
		}
	}
	return nil
}

func declareSubjectMetric(batch *metrics.SubjectBatch, d *rpc.MetricDeclaration) error {
	switch d.Kind {
	case rpc.MetricStateVec:
		return batch.DeclareStates(d.Name, d.About, d.Labels, d.States)
	case rpc.MetricCounter, rpc.MetricCounterVec:
		return batch.DeclareNumber(d.Name, d.About, metrics.NumberCounter, d.Labels)
	case rpc.MetricGauge, rpc.MetricGaugeVec:
		return batch.DeclareNumber(d.Name, d.About, metrics.NumberGauge, d.Labels)
	case rpc.MetricHistogram, rpc.MetricHistogramVec:
		return fmt.Errorf("a subject has no %s", d.Kind)
	default: // open set: the kind arrived over the wire
		return fmt.Errorf("unknown kind %s", d.Kind)
	}
}
