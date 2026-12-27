// VALIDATES: Prometheus dataplane gauges (`ze_ipsec_dataplane_sa_count` and
// `ze_ipsec_dataplane_drift`) consume VPP-shaped SAD readback (IfID 0,
// LimitsUnknown true, foreign SAs present, same SPI to two destinations) and
// delete every published series when a VPP read fails with ErrVPPRead.
// PREVENTS: same-SPI VPP SAs to another destination hiding peer drift, or
// stale clean metrics surviving a VPP binary-API or stats-segment failure.
//
// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- Prometheus dataplane gauges
// Related: metrics.go -- publishDataplaneGauges and clearDataplaneGauges

package engine

import (
	"fmt"
	"maps"
	"net"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/dataplane"
)

func establishedVPPPeer(t *testing.T, name string, local, remote net.IP, inSPI, outSPI uint32) {
	t.Helper()
	table := ActiveTable()
	if table == nil {
		table = NewSATable()
		activeTablePtr.Store(table)
		t.Cleanup(func() { activeTablePtr.Store(nil) })
	}
	sa := &SA{PeerName: name, State: StateEstablished}
	sa.InitiatorSPI = [8]byte{0x56, 0x50, 0x50, 0, 0, 0, 0, byte(inSPI)}
	table.Insert(sa)

	next := map[string]*PeerSession{}
	maps.Copy(next, ActivePeers())
	ps := &PeerSession{
		peerName: name,
		childSA: &ChildSA{
			InboundSPI:   inSPI,
			OutboundSPI:  outSPI,
			LocalAddr:    local,
			RemoteAddr:   remote,
			IfID:         0,
			ESPInstalled: true,
		},
	}
	next[name] = ps
	setActivePeers(next)
	t.Cleanup(func() { setActivePeers(nil) })
}

// TestMetricsVPPReadback validates AC-4 and AC-6 for IPsecMetrics.Update over
// VPP-shaped SAD readback, including destination-qualified same-SPI drift
// detection and full gauge deletion on ErrVPPRead.
func TestMetricsVPPReadback(t *testing.T) {
	local := net.ParseIP("192.0.2.1")
	peerA := net.ParseIP("192.0.2.2")
	peerB := net.ParseIP("192.0.2.3")
	foreignDst := net.ParseIP("198.51.100.9")

	establishedVPPPeer(t, "peer-a", local, peerA, 100, 200)
	establishedVPPPeer(t, "peer-b", local, peerB, 101, 200)

	reg := recordingRegistry{values: map[string]float64{}}
	m := RegisterMetrics(reg)

	// Pass 1: both peers' SAs plus a foreign VPP SA are present under IfID 0.
	calls := useCountingDriftSAD(t, []dataplane.SAInfo{
		{SPI: 100, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
		{SPI: 200, Dst: peerA, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
		{SPI: 101, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
		{SPI: 200, Dst: peerB, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
		{SPI: 999, Dst: foreignDst, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
	}, nil)
	m.Update()
	if *calls != 1 {
		t.Errorf("pass 1: driftSAD called %d times, want 1", *calls)
	}

	wantClean := map[string]float64{
		"ze_ipsec_dataplane_sa_count{0}":   5,
		"ze_ipsec_dataplane_drift{peer-a}": 0,
		"ze_ipsec_dataplane_drift{peer-b}": 0,
	}
	for name, want := range wantClean {
		got, ok := reg.values[name]
		if !ok {
			t.Fatalf("%s absent after readable VPP pass, want %v", name, want)
		}
		if got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}

	// Pass 2: drop peer-b's outbound SA (SPI 200 -> peerB); peer-a's SA with the
	// same SPI to peerA must NOT conceal peer-b's drift.
	calls = useCountingDriftSAD(t, []dataplane.SAInfo{
		{SPI: 100, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
		{SPI: 200, Dst: peerA, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
		{SPI: 101, Dst: local, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
		{SPI: 999, Dst: foreignDst, Proto: dataplane.ProtoESP, IfID: 0, LimitsUnknown: true},
	}, nil)
	m.Update()
	if *calls != 1 {
		t.Errorf("pass 2: driftSAD called %d times, want 1", *calls)
	}

	wantDrift := map[string]float64{
		"ze_ipsec_dataplane_sa_count{0}":   4,
		"ze_ipsec_dataplane_drift{peer-a}": 0,
		"ze_ipsec_dataplane_drift{peer-b}": 1,
	}
	for name, want := range wantDrift {
		got, ok := reg.values[name]
		if !ok {
			t.Fatalf("%s absent after drift VPP pass, want %v", name, want)
		}
		if got != want {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}

	// Pass 3: ErrVPPRead deletes BOTH gauge families completely (no stale clean metrics).
	calls = useCountingDriftSAD(t, nil, fmt.Errorf("%w: /net/ipsec/sa stats segment unavailable", dataplane.ErrVPPRead))
	m.Update()
	if *calls != 1 {
		t.Errorf("pass 3: driftSAD called %d times, want 1", *calls)
	}

	for name := range reg.values {
		if strings.HasPrefix(name, "ze_ipsec_dataplane_") {
			t.Errorf("%s still published after ErrVPPRead", name)
		}
	}
}
