// Design: docs/architecture/testing/interop.md -- unit tests for vpp-lifecycle scenario selection, report formatting, ping timeline analysis, and API trace checks.

package vpplifecycle

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSelectScenarios(t *testing.T) {
	all, err := SelectScenarios(nil)
	if err != nil {
		t.Fatalf("SelectScenarios(nil): %v", err)
	}
	if len(all) != 16 {
		t.Fatalf("SelectScenarios(nil) len = %d, want 16", len(all))
	}
	if all[0].Name != ScenarioFreezeShort || all[2].Name != ScenarioPortAfterAPI || all[8].Name != ScenarioWithdrawFRR || all[9].Name != ScenarioFullTableDump || all[15].Name != ScenarioCapIPCLock {
		t.Fatalf("unexpected scenario order: %+v", all)
	}

	sub, err := SelectScenarios([]string{ScenarioPortAfterAPI, ScenarioFreezeShort})
	if err != nil {
		t.Fatalf("SelectScenarios(subset): %v", err)
	}
	if len(sub) != 2 {
		t.Fatalf("subset len = %d, want 2", len(sub))
	}
	if sub[0].Name != ScenarioFreezeShort || sub[1].Name != ScenarioPortAfterAPI {
		t.Fatalf("subset not in declaration order: %+v", sub)
	}

	if _, err := SelectScenarios([]string{"no-such-scenario"}); err == nil {
		t.Fatal("expected unknown scenario to return an error")
	} else if !strings.Contains(err.Error(), ScenarioFreezeShort) {
		t.Fatalf("unknown scenario error %q did not name valid scenarios", err.Error())
	}
}

func TestReportText(t *testing.T) {
	pass := Report{
		Image:   "ze-vpp-deployment:latest",
		Version: "v26.06",
		Passed:  true,
		Scenarios: []ScenarioReport{
			finishScenario(ScenarioFreezeShort, []CheckReport{
				passCheck("same-vpp-pid", "VPP PID stayed 42"),
			}, "kept pid"),
		},
	}
	if got := pass.Text(); !strings.Contains(got, "OK: "+ScenarioFreezeShort) {
		t.Fatalf("pass report text = %q, want OK line", got)
	}

	interrupted := Report{
		Image:       "ze-vpp-deployment:latest",
		Interrupted: true,
		Error:       "context canceled",
		Scenarios: []ScenarioReport{
			{
				Scenario:     ScenarioFreezeAdopt,
				CleanupError: "ze-vpplife: busy",
			},
		},
	}
	txt := interrupted.Text()
	for line := range strings.SplitSeq(txt, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "FAIL: cleanup failed:") {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "OK:") || strings.HasPrefix(strings.TrimSpace(line), "FAIL:") {
			t.Fatalf("interrupted report printed verdict line %q", line)
		}
	}
	if !strings.Contains(txt, "FAIL: cleanup failed:") {
		t.Fatalf("interrupted report omitted cleanup failure: %q", txt)
	}
}

func TestParsePingTimeline(t *testing.T) {
	const raw = "" +
		"[1000.000000] 64 bytes from 198.18.20.9: icmp_seq=1 ttl=63 time=0.40 ms\n" +
		"[1000.050000] 64 bytes from 198.18.20.9: icmp_seq=2 ttl=63 time=0.38 ms\n" +
		"[1006.100000] 64 bytes from 198.18.20.9: icmp_seq=120 ttl=63 time=0.45 ms\n" +
		"[1006.150000] 64 bytes from 198.18.20.9: icmp_seq=121 ttl=63 time=0.41 ms\n" +
		"[1006.200000] 64 bytes from 198.18.20.9: icmp_seq=122 ttl=63 time=0.39 ms\n"

	stats, err := analyzePingTimeline(raw, 1006.0)
	if err != nil {
		t.Fatalf("analyzePingTimeline: %v", err)
	}
	if stats.totalReplies != 5 {
		t.Fatalf("totalReplies = %d, want 5", stats.totalReplies)
	}
	if stats.postResumeReplies != 3 {
		t.Fatalf("postResumeReplies = %d, want 3", stats.postResumeReplies)
	}
	if stats.postResumeFirstSec < 0.09 || stats.postResumeFirstSec > 0.11 {
		t.Fatalf("postResumeFirstSec = %.3f, want ~0.100", stats.postResumeFirstSec)
	}
	if stats.postResumeMaxGapSec > 0.06 {
		t.Fatalf("postResumeMaxGapSec = %.3f, want <= 0.06", stats.postResumeMaxGapSec)
	}

	const stalledRaw = "" +
		"[1000.000000] 64 bytes from 198.18.20.9: icmp_seq=1 ttl=63 time=0.40 ms\n" +
		"[1006.100000] 64 bytes from 198.18.20.9: icmp_seq=2 ttl=63 time=0.40 ms\n" +
		"[1007.400000] 64 bytes from 198.18.20.9: icmp_seq=3 ttl=63 time=0.40 ms\n"
	stalled, err := analyzePingTimeline(stalledRaw, 1006.0)
	if err != nil {
		t.Fatalf("analyzePingTimeline(stalled): %v", err)
	}
	if stalled.postResumeMaxGapSec < 1.2 {
		t.Fatalf("stalled postResumeMaxGapSec = %.3f, want >= 1.2", stalled.postResumeMaxGapSec)
	}
}

func TestAPITraceContainsRouteDump(t *testing.T) {
	cleanTrace := "control_ping\nip_route_add_del_v2\nsw_interface_dump\n"
	if bad, ok := traceContainsRouteDump(cleanTrace); ok {
		t.Fatalf("cleanTrace unexpectedly flagged %q", bad)
	}
	badIP := "control_ping\nip_route_v2_dump\nip_route_add_del_v2\n"
	if bad, ok := traceContainsRouteDump(badIP); !ok || bad != "ip_route_v2_dump" {
		t.Fatalf("badIP got (%q, %v), want (ip_route_v2_dump, true)", bad, ok)
	}
	badMPLS := "control_ping\nmpls_route_dump\n"
	if bad, ok := traceContainsRouteDump(badMPLS); !ok || bad != "mpls_route_dump" {
		t.Fatalf("badMPLS got (%q, %v), want (mpls_route_dump, true)", bad, ok)
	}
}

func TestFRRParsers(t *testing.T) {
	ospfOut := "Neighbor ID     Pri State           Up Time         Dead Time Address         Interface                        RXmtL RqstL DBsmL\n" +
		"10.255.0.1        1 Full/ -         00:00:12          35.123s 10.100.1.10     eth1:10.100.1.3                      0     0     0\n"
	if full, err := frrOSPFNeighborFull(ospfOut); err != nil || !full {
		t.Fatalf("frrOSPFNeighborFull got (%v, %v), want (true, nil)", full, err)
	}
	if _, err := frrOSPFNeighborFull("10.255.0.1 1 Init/ - 00:00:01 39s 10.100.1.10 eth1 0 0 0\n"); err == nil {
		t.Fatal("expected Init state to return error")
	}

	ospf6Out := "Neighbor ID     Pri    DeadTime    State/IfState         Duration I/F[State]\n" +
		"10.255.0.1        1    00:00:38     Full/PointToPoint    00:00:10 eth1[PointToPoint]\n"
	if full, err := frrOSPF6NeighborFull(ospf6Out); err != nil || !full {
		t.Fatalf("frrOSPF6NeighborFull got (%v, %v), want (true, nil)", full, err)
	}

	isisOut := "Area ZE:\n" +
		"  ze-vpp\n" +
		"    Interface: eth1, Level: 2, State: Up, Expires in 26s\n"
	if up, err := frrISISNeighborUp(isisOut); err != nil || !up {
		t.Fatalf("frrISISNeighborUp got (%v, %v), want (true, nil)", up, err)
	}

	ldpOut := `{"neighbors":[{"state":"OPERATIONAL","transportAddress":"10.100.1.10"}]}`
	if state, err := frrLDPNeighborState(ldpOut, "10.100.1.10"); err != nil || state != "OPERATIONAL" {
		t.Fatalf("frrLDPNeighborState got (%q, %v), want (OPERATIONAL, nil)", state, err)
	}

	bfdOut := `[{"peer":"10.100.1.10","status":"up"}]`
	if status, err := frrBFDPeerStatus(bfdOut); err != nil || status != "up" {
		t.Fatalf("frrBFDPeerStatus got (%q, %v), want (up, nil)", status, err)
	}

	rtOut := `{"10.255.1.1/32":[{"prefix":"10.255.1.1/32","protocol":"ospf","selected":true,"installed":true}]}`
	if ok, err := frrRouteInstalledByProtocol(rtOut, "10.255.1.1/32", "ospf"); err != nil || !ok {
		t.Fatalf("frrRouteInstalledByProtocol got (%v, %v), want (true, nil)", ok, err)
	}

	ldpInfoOut := `{"neighbors":[{"state":"OPERATIONAL","transportAddress":"10.100.1.10","upTime":"00:01:23"}]}`
	info, err := frrLDPNeighborInfo(ldpInfoOut)
	if err != nil || info.State != "OPERATIONAL" || info.UpTime != 83*1e9 {
		t.Fatalf("frrLDPNeighborInfo got (%+v, %v)", info, err)
	}

	if !frrLDPBindingHasFEC("AF Destination Nexthop Local Remote\nipv4 10.255.0.1/32 10.100.1.10 16 17 yes\n", "10.255.0.1/32") {
		t.Fatal("frrLDPBindingHasFEC missed valid remote binding")
	}
	if frrLDPBindingHasFEC("AF Destination Nexthop Local Remote\nipv4 10.255.0.1/32 10.100.1.10 16 -\n", "10.255.0.1/32") {
		t.Fatal("frrLDPBindingHasFEC matched empty remote binding")
	}

	o6Detail := "Neighbor 10.255.0.1%eth1\n    His IfIndex: 15 Link-local address: fe80::1\n    State Full for a duration of 00:00:20\n"
	d6, err := frrOSPF6NeighborDetail(o6Detail, "10.255.0.1")
	if err != nil || d6.HisIfIndex != 15 || d6.State != "Full" {
		t.Fatalf("frrOSPF6NeighborDetail got (%+v, %v)", d6, err)
	}

	isisDetail := "Area ZE:\n ze-vpp\n    Interface: eth1, Level: 3, State: Up, Expires in 29s\n    Adjacency flaps: 2, Last: 21s ago\n"
	di, err := frrISISNeighborDetailInfo(isisDetail)
	if err != nil || di.State != "Up" || di.Flaps != 2 || di.ExpiresSec != 29 {
		t.Fatalf("frrISISNeighborDetailInfo got (%+v, %v)", di, err)
	}

	bgpOut := `{"10.100.1.10":{"bgpState":"Established","connectionsEstablished":2,"connectionsDropped":1}}`
	bi, err := frrBGPNeighborState(bgpOut, "10.100.1.10")
	if err != nil || bi.State != "Established" || bi.ConnectionsEstablished != 2 {
		t.Fatalf("frrBGPNeighborState got (%+v, %v)", bi, err)
	}

	if ok, err := frrBGPOpenFBitClear("BGP: 10.100.1.10(ze) F-bit NOT-SET for IPv4 Unicast\n", "10.100.1.10"); err != nil || !ok {
		t.Fatalf("frrBGPOpenFBitClear got (%v, %v)", ok, err)
	}
	if _, err := frrBGPOpenFBitClear("BGP: 10.100.1.10(ze) F-bit SET for IPv4 Unicast\n", "10.100.1.10"); err == nil {
		t.Fatal("frrBGPOpenFBitClear accepted F-bit SET")
	}

	if has, err := frrBGPPrefixExists(`{"prefix":"192.0.2.0/24","paths":[{"valid":true}]}`); err != nil || !has {
		t.Fatalf("frrBGPPrefixExists got (%v, %v)", has, err)
	}
	if has, err := frrBGPPrefixExists(`{}`); err != nil || has {
		t.Fatalf("frrBGPPrefixExists({}) got (%v, %v)", has, err)
	}

	pcapSample := "07:45:01 OSI (len 1497): L1L2 P2P IIH, src-id 0000.0000.0001\n  Source ID: 0000.0000.0001, Extended Local Circuit ID: 0x0000000f, Holding time: 30s\n"
	circ, err := parseISISLocalCircuitID(pcapSample)
	if err != nil || circ != "0x0000000f" {
		t.Fatalf("parseISISLocalCircuitID got (%q, %v)", circ, err)
	}

	ubuntuSample := "" +
		"09:28:00.976676 IS-IS, length 1497\n" +
		"\tp2p IIH, hlen: 20, v: 1, pdu-v: 1, sys-id-len: 6 (0), max-area: 3 (0)\n" +
		"\t  source-id: 0000.0000.0003, holding time: 30s, Flags: [Level 1, Level 2]\n" +
		"\t  circuit-id: 0x00, PDU length: 1497\n" +
		"09:28:01.000000 IS-IS, length 1497\n" +
		"\tp2p IIH, hlen: 20, v: 1, pdu-v: 1, sys-id-len: 6 (0), max-area: 3 (0)\n" +
		"\t  source-id: 0000.0000.0001, holding time: 30s, Flags: [Level 1, Level 2]\n" +
		"\t  circuit-id: 0x0f, PDU length: 1497\n"
	circ2, err := parseISISLocalCircuitID(ubuntuSample)
	if err != nil || circ2 != "0x0f" {
		t.Fatalf("parseISISLocalCircuitID(ubuntu) got (%q, %v), want 0x0f", circ2, err)
	}

	postFreeze := []vppEventEntry{
		{Namespace: "interface", Event: "down", Payload: []byte(`{"name":"sw_if_index_6","unit":0,"index":6}`)},
		{Namespace: "interface", Event: "addr-removed", Payload: []byte(`{"name":"lo0","unit":0,"index":2,"family":"ipv6"}`)},
		{Namespace: "interface", Event: "up", Payload: []byte(`{"name":"port0","unit":0,"index":15}`)},
	}
	downs, rems := countPostFreezeIfaceViolations(postFreeze)
	if downs != 0 || rems != 0 {
		t.Fatalf("countPostFreezeIfaceViolations(benign) got (%d, %d), want (0, 0)", downs, rems)
	}
	badFreeze := append(slices.Clone(postFreeze), vppEventEntry{Namespace: "interface", Event: "down", Payload: []byte(`{"name":"port0","unit":0,"index":15}`)})
	downs, rems = countPostFreezeIfaceViolations(badFreeze)
	if downs != 1 || rems != 0 {
		t.Fatalf("countPostFreezeIfaceViolations(port0 down) got (%d, %d), want (1, 0)", downs, rems)
	}

	if !isSystemdScenario(ScenarioFullTableDump) || !isSystemdScenario(ScenarioSystemdBoot) || !isSystemdScenario(ScenarioCapIPCLock) {
		t.Fatal("expected full-table-dump, systemd, and A-19 scenarios to report isSystemdScenario=true")
	}
	if isSystemdScenario(ScenarioFreezeShort) || isSystemdScenario(ScenarioFreezeAdopt) {
		t.Fatal("expected Docker exec scenarios to report isSystemdScenario=false")
	}

	hasKill, hexKill, err := parseCapEffBit("Name:\tze\nCapEff:\t0000000000003000\n", capBitKill)
	if err != nil || hasKill || hexKill != "0000000000003000" {
		t.Fatalf("parseCapEffBit(CAP_KILL) got (%v, %q, %v)", hasKill, hexKill, err)
	}
	hasIPC, _, err := parseCapEffBit("CapEff:\t0000000000007000\n", capBitIPCLock)
	if err != nil || !hasIPC {
		t.Fatalf("parseCapEffBit(CAP_IPC_LOCK=0x7000) got (%v, %v), want true", hasIPC, err)
	}
	hasIPC2, _, err := parseCapEffBit("CapEff:\t0000000000003000\n", capBitIPCLock)
	if err != nil || hasIPC2 {
		t.Fatalf("parseCapEffBit(CAP_IPC_LOCK=0x3000) got (%v, %v), want false", hasIPC2, err)
	}

	const sampleLog = "" +
		"time=2026-12-31T10:00:00.000Z level=INFO msg=\"vpp: GoVPP connected\"\n" +
		"time=2026-12-31T10:00:02.600Z level=INFO msg=\"fib-vpp: IP routes left in VPP by a previous run\" count=200\n"
	dur, cnt, err := parseFullTableDumpDuration(sampleLog)
	if err != nil || cnt != 200 || dur != 2600*1e6 {
		t.Fatalf("parseFullTableDumpDuration got (%v, %d, %v)", dur, cnt, err)
	}

	isoPath := filepath.Join(t.TempDir(), "cidata.iso")
	if err := writeSystemdCidataISO(isoPath, "iid-1", "ssh-ed25519 AAAAtest user@host"); err != nil {
		t.Fatalf("writeSystemdCidataISO: %v", err)
	}
	isoRaw, err := os.ReadFile(isoPath)
	if err != nil {
		t.Fatalf("read cidata.iso: %v", err)
	}
	if len(isoRaw) < (isoFirstDataSec+2)*isoSectorSize || string(isoRaw[isoPVDSector*isoSectorSize+1:isoPVDSector*isoSectorSize+6]) != "CD001" {
		t.Fatalf("unexpected cidata.iso header len=%d", len(isoRaw))
	}
}
