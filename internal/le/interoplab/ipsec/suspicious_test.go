// Design: docs/architecture/testing/interop.md -- IPsec injected datagrams and rawprobe XFRM bypass selection.
// Related: suspicious.go -- injectOutOfSA and injectOutOfSAReport.
// Related: helpers.go -- craftedProbe, which omits -B so inner-checksum probes traverse ESP.
package ipsec

import "testing"

// VALIDATES: injectOutOfSA and injectOutOfSAReport pass -B to rawprobe so injected
// out-of-SA UDP 4500 IKE datagrams install a per-socket outbound IP_XFRM_POLICY bypass
// and leave strongSwan in the clear outside a 0.0.0.0/0 Child SA, while craftedProbe
// omits -B so NAT-T inner-checksum probes still traverse ESP.
// PREVENTS: out-of-SA IKE datagrams being encapsulated in tunnel-mode ESP and dropped
// by Ze's per-socket XFRM_POLICY_IN bypass (XfrmInPolError), or inner-checksum probes
// bypassing ESP.
func TestRawProbeXFRMBypassSelection(t *testing.T) {
	fake := scriptedLab()
	const report = "SENT udp 172.28.0.3:4500 > 172.28.0.2:4500 len=40 csum=0x1234 (xfrm-bypass)"
	fake.answer(swanPeer, []string{
		rawProbe, "-p", "udp", "-s", outOfSAPort, "-d", outOfSAPort,
		"-x", outOfSARequestHex, "-B", zeIP,
	}, report)
	fake.answer(swanPeer, []string{
		rawProbe, "-p", "udp", "-s", outOfSAPort, "-d", outOfSAPort,
		"-x", outOfSAResponseHex, "-B", zeIP,
	}, report)
	fake.answer(swanPeer, []string{rawProbe, "-p", "udp", "-d", "5555", zeIP}, "SENT udp")
	fake.answer(swanPeer, []string{rawProbe, "-p", "tcp", "-d", "5556", "-b", zeIP}, "SENT tcp")

	lab := checkerFixture(fake)
	if err := lab.injectOutOfSA(t.Context(), outOfSARequestHex); err != nil {
		t.Fatalf("injectOutOfSA: %v", err)
	}
	got, err := lab.injectOutOfSAReport(t.Context(), outOfSAResponseHex)
	if err != nil {
		t.Fatalf("injectOutOfSAReport: %v", err)
	}
	if got != report {
		t.Fatalf("injectOutOfSAReport = %q, want %q", got, report)
	}
	if _, err := lab.craftedProbe(t.Context(), "udp", 5555, zeIP, false); err != nil {
		t.Fatalf("craftedProbe valid udp: %v", err)
	}
	if _, err := lab.craftedProbe(t.Context(), "tcp", 5556, zeIP, true); err != nil {
		t.Fatalf("craftedProbe corrupt tcp: %v", err)
	}
}
