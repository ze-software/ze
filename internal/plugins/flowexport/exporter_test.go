// Related: exporter.go -- exportEpoch, the epoch these tests read back off the wire
// Related: export_test.go -- NewWiredExporter and SetHostBootClockForTest
//
// The test package is external so it links the real NetFlow v9 and sFlow v5
// encoders, which import flowexport to register themselves.

package flowexport_test

import (
	"encoding/binary"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/flowexport"
	"github.com/ze-software/ze/internal/plugins/flowexport/netflow9"
	_ "github.com/ze-software/ze/internal/plugins/flowexport/sflow"
)

// threeDaysUp is the host boot clock reading the tests inject: a router up for
// three days, 259200000 ms, far from anything an exporter built a moment ago
// could count by itself.
const threeDaysUp = 72 * time.Hour

// uptimeSlackMs bounds how far an uptime read off the wire may run past the
// injected reading: the time between building the exporter and encoding.
const uptimeSlackMs = 5000

// sflowUptimeOffset is where an sFlow v5 datagram with an IPv4 agent address
// carries its uptime: version, address type, address, sub-agent id and
// sequence number come first, four octets each (sFlow v5 Section 5).
const sflowUptimeOffset = 20

// injectBootClock makes every exporter the test builds read clock as the host
// boot clock, and restores the real clock when the test ends.
func injectBootClock(t *testing.T, clock func() (time.Duration, error)) {
	t.Helper()
	t.Cleanup(flowexport.SetHostBootClockForTest(clock))
}

// collectorConfig is one collector of protocol on loopback port.
func collectorConfig(port int, protocol string) *flowexport.Config {
	return &flowexport.Config{Collectors: []flowexport.CollectorConfig{{
		Name: "c1", Address: "127.0.0.1", Port: port, Protocol: protocol,
		SourceAddress: "auto", AgentAddress: "127.0.0.1", PollingInterval: 1,
		TemplateRefresh: 600, MaxDatagramSize: flowexport.DatagramSizeDefault,
	}}}
}

// wiredExporter builds an exporter as configure does at daemon start or on a
// reload, and stops it when the test ends.
func wiredExporter(t *testing.T, cfg *flowexport.Config) *flowexport.Exporter {
	t.Helper()
	exp, err := flowexport.NewWiredExporter(cfg)
	if err != nil {
		t.Fatalf("NewWiredExporter: %v", err)
	}
	t.Cleanup(exp.Stop)
	return exp
}

// snapshotNow is one counter snapshot of one interface, taken now.
func snapshotNow() flowexport.CounterSnapshot {
	return flowexport.CounterSnapshot{
		Time:       time.Now(),
		Interfaces: []flowexport.InterfaceCounters{{IfIndex: 1}},
	}
}

// nextDatagram reads the next datagram the collector holds, failing the test
// when none arrives within two seconds.
func nextDatagram(t *testing.T, pc net.PacketConn) []byte {
	t.Helper()
	if err := pc.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 65535)
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatalf("the collector received no datagram: %v", err)
	}
	return buf[:n]
}

// netflow9SysUpTime reads the sysUpTime of a NetFlow v9 export packet header:
// version (2 octets), count (2), then sysUpTime (4) (RFC 3954 Section 5.1).
func netflow9SysUpTime(t *testing.T, datagram []byte) uint32 {
	t.Helper()
	if len(datagram) < netflow9.HeaderSize {
		t.Fatalf("NetFlow v9 datagram of %d octets is shorter than its header", len(datagram))
	}
	if version := binary.BigEndian.Uint16(datagram[0:2]); version != 9 {
		t.Fatalf("datagram version %d, want NetFlow v9", version)
	}
	return binary.BigEndian.Uint32(datagram[4:8])
}

// sflowUptime reads the uptime of an sFlow v5 datagram with an IPv4 agent.
func sflowUptime(t *testing.T, datagram []byte) uint32 {
	t.Helper()
	if len(datagram) < sflowUptimeOffset+4 {
		t.Fatalf("sFlow datagram of %d octets is shorter than its header", len(datagram))
	}
	if version := binary.BigEndian.Uint32(datagram[0:4]); version != 5 {
		t.Fatalf("datagram version %d, want sFlow v5", version)
	}
	return binary.BigEndian.Uint32(datagram[sflowUptimeOffset : sflowUptimeOffset+4])
}

// requireThreeDaysUp fails unless the uptime a datagram carries counts from the
// boot clock reading every test injects, threeDaysUp: at least that many
// milliseconds, and at most uptimeSlackMs more.
func requireThreeDaysUp(t *testing.T, what string, uptimeMs uint32) {
	t.Helper()
	wantMs := threeDaysUp.Milliseconds()
	if int64(uptimeMs) < wantMs || int64(uptimeMs) > wantMs+uptimeSlackMs {
		t.Errorf("%s = %d ms, want the host boot clock's %d ms (up to %d ms more): it must count from the host's boot",
			what, uptimeMs, wantMs, uptimeSlackMs)
	}
}

// VALIDATES: AC-10, RFC 3954 Section 5.1. With the host boot clock reading three
// days, the NetFlow v9 header an exporter writes carries sysUpTime of three days
// in milliseconds, not the milliseconds since the exporter was built.
// PREVENTS: newExporter stamping time.Now() as the epoch, which made every
// sysUpTime count from the daemon's start or its last reload.
// RFC requirement: RFC3954-5.1-1 positive -- with the host boot clock reading
// three days, the NetFlow v9 header an exporter writes carries a sysUpTime of
// three days in milliseconds (at most 5000 ms more): the time since the device
// booted, not since the exporter was built.
func TestFlowExportSysUpTimeCountsFromHostBoot(t *testing.T) {
	injectBootClock(t, func() (time.Duration, error) { return threeDaysUp, nil })
	pc, port := udpCollector(t)
	exp := wiredExporter(t, collectorConfig(port, "netflow9"))

	exp.NotifySnapshot(snapshotNow())

	requireThreeDaysUp(t, "NetFlow v9 sysUpTime", netflow9SysUpTime(t, nextDatagram(t, pc)))
}

// VALIDATES: AC-10. Two exporters built at different times, as at daemon start
// and on a reload or a restart, take one epoch, the host's boot: the second's
// sysUpTime continues the first's, and its FIRST_SWITCHED and LAST_SWITCHED sit
// on the same epoch (RFC 3954 Section 5.1).
// PREVENTS: a reload restarting sysUpTime from zero, which made a collector see
// the router reboot and moved every relative flow timestamp backwards.
// RFC requirement: RFC3954-5.1-1 negative -- an exporter built 200 ms after a
// first one, as on a reload or a daemon restart, does not restart sysUpTime:
// its epoch is within 5 ms of the first's, its header sysUpTime exceeds the
// first's by at least those 200 ms and still counts from the boot clock's three
// days, and a flow record's FIRST_SWITCHED and LAST_SWITCHED sit within 100 ms
// of the header's sysUpTime less the flow's age.
func TestFlowExportReloadPreservesSysUpTime(t *testing.T) {
	booted := time.Now()
	injectBootClock(t, func() (time.Duration, error) { return threeDaysUp + time.Since(booted), nil })

	firstPC, firstPort := udpCollector(t)
	first := wiredExporter(t, collectorConfig(firstPort, "netflow9"))
	first.NotifySnapshot(snapshotNow())
	before := netflow9SysUpTime(t, nextDatagram(t, firstPC))

	// The reload comes later than the first export, by more than any rounding.
	const reloadAfter = 200 * time.Millisecond
	time.Sleep(reloadAfter)

	secondPC, secondPort := udpCollector(t)
	second := wiredExporter(t, collectorConfig(secondPort, "netflow9"))
	if drift := second.Epoch().Sub(first.Epoch()).Abs(); drift > 5*time.Millisecond {
		t.Errorf("the rebuilt exporter's epoch moved by %v, want the host's boot both times", drift)
	}
	second.NotifySnapshot(snapshotNow())
	after := netflow9SysUpTime(t, nextDatagram(t, secondPC))
	if int64(after)-int64(before) < reloadAfter.Milliseconds() {
		t.Errorf("sysUpTime went from %d ms to %d ms across the reload, want it to keep counting for at least %d ms",
			before, after, reloadAfter.Milliseconds())
	}
	requireThreeDaysUp(t, "sysUpTime after the reload", after)

	// The flow record of a flow that started one second ago and was last seen now.
	flowPC, flowPort := udpCollector(t)
	flows := wiredExporter(t, collectorConfig(flowPort, "netflow9"))
	now := time.Now()
	flow := ipv4Flow()
	flow[0].FirstMs = uint64(now.Add(-time.Second).UnixMilli())
	flow[0].LastMs = uint64(now.UnixMilli())
	flows.ExportFlows(flow)
	for range 4 {
		datagram := nextDatagram(t, flowPC)
		sysUpTime := netflow9SysUpTime(t, datagram)
		recordStart := netflow9.HeaderSize + netflow9.FlowSetHeaderSize
		if len(datagram) < recordStart+netflow9.FlowRecordSize() ||
			binary.BigEndian.Uint16(datagram[netflow9.HeaderSize:]) != netflow9.FlowTemplateID {
			continue
		}
		recordEnd := recordStart + netflow9.FlowRecordSize()
		firstSwitched := binary.BigEndian.Uint32(datagram[recordEnd-8:])
		lastSwitched := binary.BigEndian.Uint32(datagram[recordEnd-4:])
		requireNear(t, "FIRST_SWITCHED", firstSwitched, int64(sysUpTime)-1000)
		requireNear(t, "LAST_SWITCHED", lastSwitched, int64(sysUpTime))
		return
	}
	t.Fatal("the collector received no IPv4 NetFlow v9 flow record")
}

// requireNear fails unless a relative timestamp is within 100 ms of want, the
// sysUpTime the same datagram's header carries, shifted by the flow's age.
func requireNear(t *testing.T, what string, gotMs uint32, wantMs int64) {
	t.Helper()
	if diff := int64(gotMs) - wantMs; diff < -100 || diff > 100 {
		t.Errorf("%s = %d ms, want %d ms on the header's sysUpTime epoch", what, gotMs, wantMs)
	}
}

// VALIDATES: AC-10, SFLOW-V5-5-1. The counter and the flow datagrams the
// registered sFlow v5 encoders write carry the uptime "since device last
// booted": the host boot clock reading, here three days, also in an exporter
// rebuilt as on a reload.
// PREVENTS: the sFlow uptime counting from the exporter's creation, as NetFlow
// v9 sysUpTime did, so a reload made the agent look rebooted.
// RFC requirement: SFLOW-V5-5-1 positive -- with the host boot clock reading
// three days, the counter datagram and the flow datagram the registered sFlow
// v5 encoders write each carry an uptime of three days in milliseconds (at most
// 5000 ms more), in a first exporter and in one built after it.
func TestSFlowUptimeCountsFromHostBoot(t *testing.T) {
	booted := time.Now()
	injectBootClock(t, func() (time.Duration, error) { return threeDaysUp + time.Since(booted), nil })

	for _, build := range []string{"daemon start", "reload"} {
		pc, port := udpCollector(t)
		exp := wiredExporter(t, collectorConfig(port, "sflow"))

		exp.NotifySnapshot(snapshotNow())
		requireThreeDaysUp(t, build+": sFlow counter datagram uptime", sflowUptime(t, nextDatagram(t, pc)))

		exp.ExportFlowSample(flowexport.FlowSample{
			IfIndex: 1, Rate: 1, OrigSize: 64,
			Header: netip.MustParseAddr("192.0.2.1").AsSlice(),
		})
		requireThreeDaysUp(t, build+": sFlow flow datagram uptime", sflowUptime(t, nextDatagram(t, pc)))
	}
}

// VALIDATES: AC-10, SFLOW-V5-5-1. An sFlow exporter built after a first one,
// as on a reload or a daemon restart, continues the first's datagram uptime on
// the host's boot epoch rather than starting its own count.
// PREVENTS: a reload restarting the sFlow uptime from zero, so a collector saw
// the agent reboot each time the configuration changed.
// RFC requirement: SFLOW-V5-5-1 negative -- an sFlow exporter built 200 ms
// after a first one, as on a reload or a daemon restart, does not restart the
// uptime: its counter datagram's uptime exceeds the first's by at least those
// 200 ms.
func TestSFlowReloadPreservesUptime(t *testing.T) {
	booted := time.Now()
	injectBootClock(t, func() (time.Duration, error) { return threeDaysUp + time.Since(booted), nil })

	firstPC, firstPort := udpCollector(t)
	first := wiredExporter(t, collectorConfig(firstPort, "sflow"))
	first.NotifySnapshot(snapshotNow())
	before := sflowUptime(t, nextDatagram(t, firstPC))

	// The reload comes later than the first export, by more than any rounding.
	const reloadAfter = 200 * time.Millisecond
	time.Sleep(reloadAfter)

	secondPC, secondPort := udpCollector(t)
	second := wiredExporter(t, collectorConfig(secondPort, "sflow"))
	second.NotifySnapshot(snapshotNow())
	after := sflowUptime(t, nextDatagram(t, secondPC))
	if int64(after)-int64(before) < reloadAfter.Milliseconds() {
		t.Errorf("sFlow uptime went from %d ms to %d ms across the reload, want it to keep counting for at least %d ms",
			before, after, reloadAfter.Milliseconds())
	}
}
