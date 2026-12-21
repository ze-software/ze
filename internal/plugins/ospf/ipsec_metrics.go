// Design: docs/architecture/ospf/ospf-ext-16-ipsec-auth.md -- RFC 4552 IPsec metrics (IPv6 family).
// Related: ipsec_install.go -- the installer that sets these series.
//
// These extend the OSPFv3 IPv6-family metric set with the ze_ospfv3_ipsec_* prefix
// (the IPv6 family's wire name). They are owned by this feature: removing the IPsec
// installer removes them.

package ospf

import "github.com/ze-software/ze/internal/core/metrics"

// The values of the reason label ze_ospfv3_ipsec_kernel_drops_total carries. Each one
// names what the kernel found wrong with the packet; xfrmDropReasons maps the kernel's
// counters to them.
const (
	reasonUnprotected = "unprotected" // the packet lacks the protection its policy requires
	reasonNoSA        = "no-sa"       // no usable SA for the packet's destination, SPI and protocol
	reasonAuthFailed  = "auth-failed" // the ICV check or the decryption failed
	reasonReplayed    = "replayed"    // the anti-replay window refused the sequence number
	reasonSAMismatch  = "sa-mismatch" // the SA was found and does not cover this packet
	reasonNoPolicy    = "no-policy"   // no policy matched and the node's default is to block
)

type ipsecMetrics struct {
	sas         metrics.GaugeVec
	policies    metrics.GaugeVec
	failures    metrics.CounterVec
	kernelDrops metrics.CounterVec
}

func newIPsecMetrics(reg metrics.Registry) *ipsecMetrics {
	if reg == nil {
		reg = metrics.NopRegistry{}
	}
	return &ipsecMetrics{
		sas: reg.GaugeVec(
			"ze_ospfv3_ipsec_sas",
			"Installed OSPFv3 IPsec Security Associations, by interface, protocol, and direction.",
			[]string{labelInterface, "protocol", labelDirection},
		),
		policies: reg.GaugeVec(
			"ze_ospfv3_ipsec_policies",
			"Installed OSPFv3 IPsec security policies, by interface and direction.",
			[]string{labelInterface, labelDirection},
		),
		failures: reg.CounterVec(
			"ze_ospfv3_ipsec_install_failures_total",
			"Total OSPFv3 IPsec install failures, by interface and reason.",
			[]string{labelInterface, labelReason},
		),
		kernelDrops: reg.CounterVec(
			"ze_ospfv3_ipsec_kernel_drops_total",
			"Total inbound packets the kernel's IPsec dropped on the whole node, OSPFv3 or not, by interface (always empty) and reason ("+
				reasonUnprotected+", "+reasonNoSA+", "+reasonAuthFailed+", "+reasonReplayed+", "+reasonSAMismatch+", "+reasonNoPolicy+").",
			[]string{labelInterface, labelReason},
		),
	}
}
