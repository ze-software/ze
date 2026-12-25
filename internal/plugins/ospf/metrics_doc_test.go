// Design: docs/plugin-development/metrics.md -- OSPF metric inventory parity and network_instance label coverage.
// Related: metrics_test.go -- verifies ze_ospf_* namespacing and canonical series.
//
// VALIDATES: spec-vrf-4f AC-8 -- every ze_ospf_* series documented in
// docs/plugin-development/metrics.md matches the registered metric type and
// sorted label set of the OSPF engine, transports, redistribution consumer,
// and multi-AF manager, and every registered ze_ospf_* series carries the
// network_instance label.
// PREVENTS: documentation drift between docs/plugin-development/metrics.md and
// OSPF metric registrations, or any ze_ospf_* series missing network_instance.

package ospf

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/metrics"
	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	ospfv3transport "github.com/ze-software/ze/internal/plugins/ospf/v3/transport"
)

type ospfDocMetricRow struct {
	typ    string
	labels []string
}

var ospfDocInventoryRowRE = regexp.MustCompile(
	"^\\|\\s*`(ze_ospf_[a-z0-9_]+)`\\s*\\|\\s*([A-Za-z]+)\\s*\\|\\s*([^|]*)\\|",
)

type ospfTypeRegistry struct {
	metrics.NopRegistry
	rows map[string]ospfDocMetricRow
}

func newOSPFTypeRegistry() *ospfTypeRegistry {
	return &ospfTypeRegistry{rows: make(map[string]ospfDocMetricRow)}
}

func (r *ospfTypeRegistry) record(name, typ string, labelNames []string) {
	ls := append([]string(nil), labelNames...)
	slices.Sort(ls)
	r.rows[name] = ospfDocMetricRow{typ: typ, labels: ls}
}

func (r *ospfTypeRegistry) Counter(name, help string) metrics.Counter {
	r.record(name, "Counter", nil)
	return r.NopRegistry.Counter(name, help)
}

func (r *ospfTypeRegistry) Gauge(name, help string) metrics.Gauge {
	r.record(name, "Gauge", nil)
	return r.NopRegistry.Gauge(name, help)
}

func (r *ospfTypeRegistry) CounterVec(name, help string, labelNames []string) metrics.CounterVec {
	r.record(name, "CounterVec", labelNames)
	return r.NopRegistry.CounterVec(name, help, labelNames)
}

func (r *ospfTypeRegistry) GaugeVec(name, help string, labelNames []string) metrics.GaugeVec {
	r.record(name, "GaugeVec", labelNames)
	return r.NopRegistry.GaugeVec(name, help, labelNames)
}

func (r *ospfTypeRegistry) Histogram(name, help string, buckets []float64) metrics.Histogram {
	r.record(name, "Histogram", nil)
	return r.NopRegistry.Histogram(name, help, buckets)
}

func (r *ospfTypeRegistry) HistogramVec(name, help string, buckets []float64, labelNames []string) metrics.HistogramVec {
	r.record(name, "HistogramVec", labelNames)
	return r.NopRegistry.HistogramVec(name, help, buckets, labelNames)
}

func parseOSPFMetricDocRows(t *testing.T, path string) map[string]ospfDocMetricRow {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read metrics doc %s: %v", path, err)
	}
	rows := make(map[string]ospfDocMetricRow)
	for line := range strings.SplitSeq(string(data), "\n") {
		m := ospfDocInventoryRowRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name, typ, labelCell := m[1], m[2], strings.TrimSpace(m[3])
		var labels []string
		for l := range strings.SplitSeq(labelCell, ",") {
			if l = strings.TrimSpace(l); l != "" {
				labels = append(labels, l)
			}
		}
		slices.Sort(labels)
		rows[name] = ospfDocMetricRow{typ: typ, labels: labels}
	}
	return rows
}

func findOSPFRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find go.mod in any parent directory")
		}
		dir = parent
	}
}

func wireAllOSPFMetrics(t *testing.T, reg metrics.Registry) {
	t.Helper()
	tr4 := transport.New(&fakeBackend{})
	tr4.SetMetrics(reg)
	eng := newEngine(tr4)
	t.Cleanup(eng.shutdown)
	eng.setMetrics(reg)
	eng.setBFDMetrics(reg)

	tr6 := ospfv3transport.New(&fakeV6Backend{})
	tr6.SetMetrics(reg)
	eng6 := newEngineWithCodecAF(tr6, v6Codec{}, afIPv6Unicast)
	t.Cleanup(eng6.shutdown)
	eng6.setMetrics(reg)

	consumer := ospfredistribute.NewConsumer(eng)
	consumer.SetMetrics(reg)

	_ = newSRMetrics(reg)
	_ = newDebugMetrics(reg)
	prevReg := getMetricsRegistry()
	setMetricsRegistry(reg)
	t.Cleanup(func() {
		if prevReg != nil {
			setMetricsRegistry(prevReg)
		} else {
			metricsPtr.Store(nil)
		}
	})
	rt := newOSPFRuntimeWithOptions(nil, ospfRuntimeOptions{})
	vrf, err := rt.newVRF("default", 254)
	if err != nil {
		t.Fatalf("newVRF(default): %v", err)
	}
	t.Cleanup(vrf.shutdown)
}

func TestOSPFMetricsDocumentedAndInstanceLabeled(t *testing.T) {
	reg := newOSPFTypeRegistry()
	wireAllOSPFMetrics(t, reg)

	// Every registered ze_ospf_* (and non-IPsec ze_ospfv3_*) series must carry
	// the network_instance label.
	for name, got := range reg.rows {
		if strings.HasPrefix(name, "ze_ospfv3_ipsec_") {
			continue
		}
		if !strings.HasPrefix(name, "ze_ospf_") && !strings.HasPrefix(name, "ze_ospfv3_") {
			continue
		}
		if !slices.Contains(got.labels, labelNetworkInstance) {
			t.Errorf("registered series %q (type=%s labels=%v) is missing required %q label", name, got.typ, got.labels, labelNetworkInstance)
		}
	}

	root := findOSPFRepoRoot(t)
	docPath := filepath.Join(root, "docs", "plugin-development", "metrics.md")
	docRows := parseOSPFMetricDocRows(t, docPath)
	if len(docRows) == 0 {
		t.Fatalf("no ze_ospf_* rows parsed from %s", docPath)
	}

	for name, doc := range docRows {
		got, ok := reg.rows[name]
		if !ok {
			t.Errorf("metrics.md documents ze_ospf_* series %q that is not registered", name)
			continue
		}
		if doc.typ != got.typ {
			t.Errorf("series %q documented type = %q, registered type = %q", name, doc.typ, got.typ)
		}
		if !slices.Equal(doc.labels, got.labels) {
			t.Errorf("series %q documented labels = %v, registered labels = %v", name, doc.labels, got.labels)
		}
	}
}
