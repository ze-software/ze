package iface

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/metrics"
)

const instanceInterfacesSeries = "ze_network_instance_interfaces{"

// VALIDATES: the gauge follows the kernel at each tick of the rate tracker: it counts the
// interfaces in the device of an instance, and is 0 while that device is gone or does not
// carry the mark of Ze. The series of an instance that the config drops goes away.
// PREVENTS: a gauge that shows the config and not the kernel, and a series that stays at its
// last value for an instance that is no more.
//
// MUTATION: drop the call of updateInstanceMetrics in rateTracker.collect, and no series is
// there. Drop the isInstanceOfZe test of instanceInterfaceCounts, and the unmarked device has
// 1. Drop the delete loop of updateInstanceMetrics, and the series of red stays.
func TestInstanceMetricFollowsTheKernel(t *testing.T) {
	previous := ifaceMetricsPtr.Load()
	t.Cleanup(func() { ifaceMetricsPtr.Store(previous) })
	registry := metrics.NewPrometheusRegistry()
	bindMetricsRegistry(registry)

	k := newDoctorKernel(t, redAndBlue(t))
	tracker := newRateTracker()
	steps := []struct {
		name   string
		change func()
		want   []string // every series
	}{
		{"as configured", func() {}, []string{`{instance="blue"} 1`, `{instance="red"} 2`}},
		{"one member out", func() { k.move("dum0", "") }, []string{`{instance="blue"} 1`, `{instance="red"} 1`}},
		{"no mark", func() { k.edit("red", func(link *fakeIface) { link.alias = "" }) }, []string{`{instance="blue"} 1`, `{instance="red"} 0`}},
		{"device gone", func() { k.remove("blue") }, []string{`{instance="blue"} 0`, `{instance="red"} 0`}},
		{"instance removed", func() { runningConfig.Store(instancesConfig(t, instance("blue", 1002))) }, []string{`{instance="blue"} 0`}},
		{"last instance removed", func() { runningConfig.Store(instancesConfig(t)) }, nil},
	}
	for _, step := range steps {
		step.change()
		tracker.collect()
		body := scrapeMetrics(t, registry)
		if got := strings.Count(body, instanceInterfacesSeries); got != len(step.want) {
			t.Errorf("%s: %d series, want %d:\n%s", step.name, got, len(step.want), body)
		}
		for _, series := range step.want {
			if !strings.Contains(body, "ze_network_instance_interfaces"+series+"\n") {
				t.Errorf("%s: no series %s in:\n%s", step.name, series, body)
			}
		}
	}
}

// VALIDATES: a router with no named instance has no series, also with a VRF device that Ze
// did not make, and so has a process that applied no config.
//
// MUTATION: drop the test of a nil config in instanceInterfaceCounts, and the last part
// panics. No single line removed there gives a router without an instance a series: this
// test guards against a count that takes its names from the kernel.
func TestInstanceMetricWithNoInstance(t *testing.T) {
	previous := ifaceMetricsPtr.Load()
	t.Cleanup(func() { ifaceMetricsPtr.Store(previous) })
	registry := metrics.NewPrometheusRegistry()
	bindMetricsRegistry(registry)

	k := newDoctorKernel(t, instancesConfig(t))
	k.addVRF("cust", 1005, "", LinkStateUp)
	k.move("dum0", "cust")
	for _, running := range []*ifaceConfig{runningConfig.Load(), nil} {
		runningConfig.Store(running)
		newRateTracker().collect()
		if body := scrapeMetrics(t, registry); strings.Contains(body, instanceInterfacesSeries) {
			t.Errorf("a series is there:\n%s", body)
		}
	}
}
