// Design: docs/architecture/isis/isis-3-l2-transport.md -- transport Prometheus metrics
// Related: transport.go -- send/receive/open paths increment these
//
// This spec OWNS and registers the transport rows of the umbrella Metrics
// (canonical) table -- and ONLY those rows. Other owners register their own
// series; isis-13 only scrapes them. Names are exactly ze_isis_*; every series
// carries `network_instance`, plus `interface` and (for drops) `reason`.

package transport

import (
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// labelInterface is the metric label every per-interface transport series carries.
const labelInterface = "interface"

// labelNetworkInstance is the Prometheus label carrying the network instance
// name ("default" or VRF name) for every IS-IS metric series.
const labelNetworkInstance = "network_instance"

// normalizeInstance returns ni.DefaultName when instance is empty, else instance.
func normalizeInstance(instance string) string {
	if instance == "" {
		return ni.DefaultName
	}
	return instance
}

// transportMetrics holds the four transport-owned series.
type transportMetrics struct {
	framesSent     metrics.CounterVec // ze_isis_frames_sent_total{interface,network_instance}
	framesReceived metrics.CounterVec // ze_isis_frames_received_total{interface,network_instance}
	framesDropped  metrics.CounterVec // ze_isis_frames_dropped_total{interface,reason,network_instance}
	socketsOpen    metrics.GaugeVec   // ze_isis_sockets_open{network_instance}
}

// newTransportMetrics registers the transport series on reg. Exact names and
// labels come from the umbrella Metrics-table rows owned by isis-3.
func newTransportMetrics(reg metrics.Registry) *transportMetrics {
	return &transportMetrics{
		framesSent: reg.CounterVec(
			"ze_isis_frames_sent_total",
			"Total IS-IS frames transmitted, by interface and network instance.",
			[]string{labelInterface, labelNetworkInstance},
		),
		framesReceived: reg.CounterVec(
			"ze_isis_frames_received_total",
			"Total IS-IS frames received, by interface and network instance.",
			[]string{labelInterface, labelNetworkInstance},
		),
		framesDropped: reg.CounterVec(
			"ze_isis_frames_dropped_total",
			"Total IS-IS frames dropped, by interface, reason, and network instance.",
			[]string{labelInterface, "reason", labelNetworkInstance},
		),
		socketsOpen: reg.GaugeVec(
			"ze_isis_sockets_open",
			"Current number of open IS-IS raw L2 sockets, by network instance.",
			[]string{labelNetworkInstance},
		),
	}
}

// nopTransportMetrics returns metrics backed by the no-op registry, used before
// SetMetrics wires a real Prometheus registry (and in unit tests).
func nopTransportMetrics() *transportMetrics {
	return newTransportMetrics(metrics.NopRegistry{})
}
