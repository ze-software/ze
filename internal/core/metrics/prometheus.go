// Design: docs/architecture/core-design.md — Prometheus metrics backend
// Overview: metrics.go — metric collection interfaces
// Related: exporter_hook.go — StartExporter seam that serves Handler() over HTTP
// Related: subject_scrape.go — RegisterSubjects, and the refusal of a name that belongs to a subject

package metrics

import (
	"errors"
	"net/http"
	"slices"
	"sync"
	"unicode/utf8"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// PrometheusRegistry implements Registry backed by a per-instance
// prometheus.Registry. Uses a private registry (not the global default)
// so tests don't interfere and the HTTP handler serves only ze metrics.
//
// All methods are idempotent: calling Counter/Gauge/CounterVec/GaugeVec/Histogram/HistogramVec
// with the same name returns the existing metric. This allows multiple
// components and plugins to register metrics dynamically by name.
type PrometheusRegistry struct {
	registry      *prometheus.Registry
	counters      map[string]Counter
	gauges        map[string]Gauge
	counterVecs   map[string]CounterVec
	gaugeVecs     map[string]GaugeVec
	histograms    map[string]Histogram
	histogramVecs map[string]HistogramVec
	shapes        map[string]Shape // every name above, with what it was created with
	subjects      *subjectSet      // nil until RegisterSubjects
	mu            sync.RWMutex
	runtimeOnce   sync.Once
}

// NewPrometheusRegistry creates a PrometheusRegistry with a fresh
// per-instance prometheus.Registry.
func NewPrometheusRegistry() *PrometheusRegistry {
	return &PrometheusRegistry{
		registry:      prometheus.NewRegistry(),
		counters:      make(map[string]Counter),
		gauges:        make(map[string]Gauge),
		counterVecs:   make(map[string]CounterVec),
		gaugeVecs:     make(map[string]GaugeVec),
		histograms:    make(map[string]Histogram),
		histogramVecs: make(map[string]HistogramVec),
		shapes:        make(map[string]Shape),
	}
}

// Counter returns a prometheus Counter, creating and registering it on first call.
// Subsequent calls with the same name return the existing counter.
// prometheus.Counter already satisfies the metrics.Counter interface
// (Inc() and Add(float64)), so no wrapping is needed.
func (r *PrometheusRegistry) Counter(name, help string) Counter {
	r.mu.RLock()
	if c, ok := r.counters[name]; ok {
		r.mu.RUnlock()
		return c
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	if c, ok := r.counters[name]; ok {
		return c
	}

	c := prometheus.NewCounter(prometheus.CounterOpts{
		Name: name,
		Help: help,
	})
	r.takeRawName(name)
	r.registry.MustRegister(c)
	r.counters[name] = c
	r.shapes[name] = Shape{Kind: KindCounter}

	return c
}

// Gauge returns a prometheus Gauge, creating and registering it on first call.
// Subsequent calls with the same name return the existing gauge.
// prometheus.Gauge already satisfies the metrics.Gauge interface
// (Set(float64), Inc(), Dec(), Add(float64)), so no wrapping is needed.
func (r *PrometheusRegistry) Gauge(name, help string) Gauge {
	r.mu.RLock()
	if g, ok := r.gauges[name]; ok {
		r.mu.RUnlock()
		return g
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	if g, ok := r.gauges[name]; ok {
		return g
	}

	g := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: name,
		Help: help,
	})
	r.takeRawName(name)
	r.registry.MustRegister(g)
	r.gauges[name] = g
	r.shapes[name] = Shape{Kind: KindGauge}

	return g
}

// CounterVec returns a prometheus CounterVec, creating and registering it on first call.
// Subsequent calls with the same name return the existing vector.
// Wrapped to return our Counter interface from With().
func (r *PrometheusRegistry) CounterVec(name, help string, labelNames []string) CounterVec {
	r.mu.RLock()
	if cv, ok := r.counterVecs[name]; ok {
		r.mu.RUnlock()
		return cv
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	if cv, ok := r.counterVecs[name]; ok {
		return cv
	}

	cv := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: name,
		Help: help,
	}, labelNames)
	r.takeRawName(name)
	r.registry.MustRegister(cv)
	wrapped := &promCounterVec{cv: cv}
	r.counterVecs[name] = wrapped
	r.shapes[name] = Shape{Kind: KindCounterVec, LabelNames: slices.Clone(labelNames)}

	return wrapped
}

// GaugeVec returns a prometheus GaugeVec, creating and registering it on first call.
// Subsequent calls with the same name return the existing vector.
// Wrapped to return our Gauge interface from With().
func (r *PrometheusRegistry) GaugeVec(name, help string, labelNames []string) GaugeVec {
	r.mu.RLock()
	if gv, ok := r.gaugeVecs[name]; ok {
		r.mu.RUnlock()
		return gv
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	if gv, ok := r.gaugeVecs[name]; ok {
		return gv
	}

	gv := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: name,
		Help: help,
	}, labelNames)
	wrapped := &promGaugeVec{gv: gv, labelCount: len(labelNames)}
	r.takeRawName(name)
	r.registry.MustRegister(wrapped)
	r.gaugeVecs[name] = wrapped
	r.shapes[name] = Shape{Kind: KindGaugeVec, LabelNames: slices.Clone(labelNames)}

	return wrapped
}

// Histogram returns a prometheus Histogram, creating and registering it on first call.
// Subsequent calls with the same name return the existing histogram.
// prometheus.Histogram already satisfies the metrics.Histogram interface
// (Observe(float64)), so no wrapping is needed.
func (r *PrometheusRegistry) Histogram(name, help string, buckets []float64) Histogram {
	r.mu.RLock()
	if h, ok := r.histograms[name]; ok {
		r.mu.RUnlock()
		return h
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	if h, ok := r.histograms[name]; ok {
		return h
	}

	h := prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    name,
		Help:    help,
		Buckets: buckets,
	})
	r.takeRawName(name)
	r.registry.MustRegister(h)
	r.histograms[name] = h
	r.shapes[name] = Shape{Kind: KindHistogram, Buckets: ResolveBuckets(buckets)}

	return h
}

// HistogramVec returns a prometheus HistogramVec, creating and registering it on first call.
// Subsequent calls with the same name return the existing vector.
// Wrapped to return our Histogram interface from With().
func (r *PrometheusRegistry) HistogramVec(name, help string, buckets []float64, labelNames []string) HistogramVec {
	r.mu.RLock()
	if hv, ok := r.histogramVecs[name]; ok {
		r.mu.RUnlock()
		return hv
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()

	if hv, ok := r.histogramVecs[name]; ok {
		return hv
	}

	hv := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    name,
		Help:    help,
		Buckets: buckets,
	}, labelNames)
	r.takeRawName(name)
	r.registry.MustRegister(hv)
	wrapped := &promHistogramVec{hv: hv, labelCount: len(labelNames)}
	r.histogramVecs[name] = wrapped
	r.shapes[name] = Shape{Kind: KindHistogramVec, LabelNames: slices.Clone(labelNames), Buckets: ResolveBuckets(buckets)}

	return wrapped
}

// RegisterRuntimeCollectors registers the standard Go runtime (go_*) and process
// (process_*) collectors: goroutine count, GC pauses, heap/allocation stats, and
// process CPU/memory/FD usage. Call once at startup after creating the registry.
// Guarded so repeat calls are a safe no-op (the underlying MustRegister would
// otherwise panic on a duplicate collector).
func (r *PrometheusRegistry) RegisterRuntimeCollectors() {
	r.runtimeOnce.Do(func() {
		r.registry.MustRegister(
			collectors.NewGoCollector(),
			collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		)
	})
}

// Handler returns an HTTP handler that serves the /metrics endpoint.
func (r *PrometheusRegistry) Handler() http.Handler {
	return promhttp.HandlerFor(r.registry, promhttp.HandlerOpts{})
}

// Names returns every metric registered with this registry, including vectors
// that do not have a labeled series yet, and every name of a subject. A
// Prometheus scrape omits both while they have no series, but `show metrics
// list` reports the command surface, not only the samples created by traffic so
// far.
func (r *PrometheusRegistry) Names() ([]string, error) {
	r.mu.RLock()
	seen := make(map[string]bool, len(r.counters)+len(r.gauges)+len(r.counterVecs)+len(r.gaugeVecs)+len(r.histograms)+len(r.histogramVecs))
	for name := range r.counters {
		seen[name] = true
	}
	for name := range r.gauges {
		seen[name] = true
	}
	for name := range r.counterVecs {
		seen[name] = true
	}
	for name := range r.gaugeVecs {
		seen[name] = true
	}
	for name := range r.histograms {
		seen[name] = true
	}
	for name := range r.histogramVecs {
		seen[name] = true
	}
	if r.subjects != nil {
		for _, name := range r.subjects.scrapeNames() {
			seen[name] = true
		}
	}
	r.mu.RUnlock()

	families, err := r.registry.Gather()
	if err != nil {
		return nil, err
	}
	for _, family := range families {
		seen[family.GetName()] = true
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// promCounterVec wraps prometheus.CounterVec to return metrics.Counter.
type promCounterVec struct {
	cv *prometheus.CounterVec
}

func (v *promCounterVec) With(labelValues ...string) Counter {
	return v.cv.WithLabelValues(labelValues...)
}

func (v *promCounterVec) Delete(labelValues ...string) bool {
	return v.cv.DeleteLabelValues(labelValues...)
}

// promGaugeVec wraps prometheus.GaugeVec to return metrics.Gauge.
type promGaugeVec struct {
	gv         *prometheus.GaugeVec
	custody    SeriesCustody
	labelCount int
	seedMu     sync.RWMutex
}

// SeedGaugeSeries sets a gauge series to value and returns its handle. A
// Prometheus scrape cannot observe the default zero while this call creates
// and seeds a series. Other backends keep their existing With and Set behavior.
func SeedGaugeSeries(vec GaugeVec, value float64, labelValues ...string) Gauge {
	if native, ok := vec.(*promGaugeVec); ok {
		native.seedMu.Lock()
		defer native.seedMu.Unlock()
	}
	gauge := vec.With(labelValues...)
	gauge.Set(value)
	return gauge
}

func (v *promGaugeVec) Describe(ch chan<- *prometheus.Desc) {
	v.gv.Describe(ch)
}

func (v *promGaugeVec) Collect(ch chan<- prometheus.Metric) {
	v.seedMu.RLock()
	defer v.seedMu.RUnlock()
	v.gv.Collect(ch)
}

func (v *promGaugeVec) With(labelValues ...string) Gauge {
	return v.gv.WithLabelValues(labelValues...)
}

func (v *promGaugeVec) Delete(labelValues ...string) bool {
	return v.custody.Delete(labelValues, v.gv.DeleteLabelValues)
}

// RetainSeries owns one interest in this exact registered gauge vector.
// Callers MUST Release after their final update; Delete respects every holder.
func (v *promGaugeVec) RetainSeries(labelValues ...string) (SeriesLease, error) {
	if len(labelValues) != v.labelCount {
		return SeriesLease{}, errors.New("metric gauge series lease requires the declared label count")
	}
	if err := validatePrometheusSeriesLabels(labelValues); err != nil {
		return SeriesLease{}, err
	}
	return v.custody.Retain(labelValues, nil, v.gv.DeleteLabelValues)
}

// promHistogramVec wraps prometheus.HistogramVec to return metrics.Histogram.
type promHistogramVec struct {
	hv         *prometheus.HistogramVec
	custody    SeriesCustody
	labelCount int
}

func (v *promHistogramVec) With(labelValues ...string) Histogram {
	return v.hv.WithLabelValues(labelValues...)
}

func (v *promHistogramVec) Delete(labelValues ...string) bool {
	return v.custody.Delete(labelValues, v.hv.DeleteLabelValues)
}

// RetainSeries owns one interest in this exact registered histogram vector.
// Callers MUST Release after their final update; Delete respects every holder.
func (v *promHistogramVec) RetainSeries(labelValues ...string) (SeriesLease, error) {
	if len(labelValues) != v.labelCount {
		return SeriesLease{}, errors.New("metric histogram series lease requires the declared label count")
	}
	if err := validatePrometheusSeriesLabels(labelValues); err != nil {
		return SeriesLease{}, err
	}
	return v.custody.Retain(labelValues, nil, v.hv.DeleteLabelValues)
}

// Validate without creating a native sample: GetMetricWithLabelValues would
// publish a guessed zero value before the holder's first measurement.
func validatePrometheusSeriesLabels(labelValues []string) error {
	for _, value := range labelValues {
		if !utf8.ValidString(value) {
			return errors.New("metric series lease requires valid UTF-8 label values")
		}
	}
	return nil
}
