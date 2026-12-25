// Design: docs/architecture/ospf/ospf-3-ip-transport.md -- OSPF transport metrics

package transport

import "github.com/ze-software/ze/internal/core/metrics"

// Metric label names carried by every OSPFv2 transport series.
const (
	labelInterface       = "interface"
	labelNetworkInstance = "network_instance"
)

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
