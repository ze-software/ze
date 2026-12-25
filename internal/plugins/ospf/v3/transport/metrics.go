// Design: docs/architecture/ospf/ospfv3-3-ipv6-transport.md -- OSPFv3 transport metrics

package transport

import "github.com/ze-software/ze/internal/core/metrics"

// Metric label names carried by every OSPFv3 transport series.
const (
	labelInterface       = "interface"
	labelNetworkInstance = "network_instance"
)

// transportMetrics holds the OSPF transport Prometheus series. OSPFv3 is "our
// OSPF" for the operator, so it REUSES the OSPFv2 ze_ospf_ series rather than a
// distinct ze_ospfv3_ namespace: the metrics registry is get-or-create by name,
// so when both transports run on a node they share the same series (the per-
// series help/labels match the OSPFv2 transport's exactly so the shared
// registration is consistent regardless of which plugin starts first). The
// interface and network_instance labels distinguish v2/v3 and per-VRF traffic.
type transportMetrics struct {
	packetsSent     metrics.CounterVec
	packetsReceived metrics.CounterVec
	packetsDropped  metrics.CounterVec
	socketsOpen     metrics.GaugeVec
}

func newTransportMetrics(reg metrics.Registry) *transportMetrics {
	return &transportMetrics{
		packetsSent: reg.CounterVec(
			"ze_ospf_packets_sent_total",
			"Total OSPF packets transmitted, by interface, packet type, and network instance.",
			[]string{labelInterface, "type", labelNetworkInstance},
		),
		packetsReceived: reg.CounterVec(
			"ze_ospf_packets_received_total",
			"Total OSPF packets received, by interface, packet type, and network instance.",
			[]string{labelInterface, "type", labelNetworkInstance},
		),
		packetsDropped: reg.CounterVec(
			"ze_ospf_packets_dropped_total",
			"Total OSPF packets dropped, by interface, reason, and network instance.",
			[]string{labelInterface, "reason", labelNetworkInstance},
		),
		socketsOpen: reg.GaugeVec(
			"ze_ospf_sockets_open",
			"Current number of open OSPF raw sockets, by network instance.",
			[]string{labelNetworkInstance},
		),
	}
}

func nopTransportMetrics() *transportMetrics {
	return newTransportMetrics(metrics.NopRegistry{})
}
