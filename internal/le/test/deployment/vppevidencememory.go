// Design: docs/architecture/testing/interop.md -- encrypted traffic through a VPP that ze starts from memory
// Overview: vppevidence.go -- the opt-in scenarios and their dispatch
// Detail: vppevidencememorybuild.go -- the ze that carries VPP, and the two containers
// Detail: vppevidencememoryjudge.go -- what each answer has to say
// Related: vppevidenceipsec_tunnel.go -- the IPsec tunnel and its checks, which this scenario reuses
//
// ipsec-wireguard-vpp-memory starts VPP from the memory of ze and sends packets
// through an IPsec and a WireGuard tunnel to a Linux peer, both ways:
//
//	ipsec-lan           [ ze and VPP ]            ipsec-wire           ipsec-peer
//	ipsec-lan0 -- tap51               tap52 -- ipsec-wan0 | ipsec-wire0 -- ipsec-wan0
//	                                              bridge, tcpdump       ze, wg-peer
//
// The bridge has a namespace of its own. On the peer's own device Linux shows each
// packet a second time after it is decrypted, and a capture there would take it for
// cleartext. In the namespace of ze, Linux would answer ARP for the address of VPP.
package testdeployment

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	memoryNSWire     = "ipsec-wire"
	memoryWireIf     = "ipsec-wire0"
	memoryWireBridge = "ipsec-br"
	// ipMaster is the word of ip(8) that names the bridge of a link.
	ipMaster = "master"
	// wireguardKind is an interface kind, for ip(8) and in the configuration of ze.
	wireguardKind = "wireguard"

	// memoryWGVPPIf is the name in the configuration of ze. VPP gives the interface a
	// name of its own, and ze writes this one into the interface's tag
	// (InterfaceTag, internal/component/vpp/interface_tag.go).
	memoryWGVPPIf      = "wg0"
	memoryWGVPPTag     = "ze:" + memoryWGVPPIf
	memoryWGPeerIf     = "wg-peer"
	memoryWGPort       = "51820"
	memoryWGLanVPPAddr = "10.152.1.1"
	memoryWGLanHostIP  = "10.152.1.2"
	memoryWGLanSubnet  = "10.152.1.0/24"
	memoryWGVPPAddr    = "10.152.2.1"
	memoryWGPeerIP     = "10.152.2.2"
	memoryWGPeerSubnet = "10.152.2.0/24"

	// The control address is outside the selectors of the IPsec tunnel, so packets to
	// it cross the cable in the clear.
	memoryControlIP     = "10.151.9.2"
	memoryControlSubnet = "10.151.9.0/24"

	memoryPortsFile      = "ports.cli"
	memoryWGKeyFile      = "wg.key"
	memoryReadlinkConfig = "vpp-memory-without-readlink.conf"

	// A ping of each burst comes from each side, so each direction of a tunnel gets
	// the requests of one and the answers of the other.
	memoryBurst          = 5
	memoryDirectionFloor = 2 * memoryBurst

	// The long pings run while ze is killed. None of their packets may be lost: a busy
	// host delays a packet, and VPP that stopped or started again loses each one sent
	// meanwhile. A packet every 0.1 s shows an interruption of that length.
	//
	// 90 s leaves time for the commands before the kill, which are slow in a guest. It
	// has to stay below 120 s: the ze of the peer declares the killed one dead 120 s
	// after a probe without an answer, and then it removes the tunnel itself.
	memoryLongPing       = 900
	memoryLongPingGap    = "0.1"
	memoryLongPingLength = 90 * time.Second
	// A VPP that ends with ze does so at once, and this is much longer.
	memoryAfterKillMin = 20 * time.Second
	// A ping ends one round trip after its last packet. The rest is for a slow host.
	memoryLongPingWait = memoryLongPingLength + 30*time.Second
	// pingLateLine is what ping -O prints when a packet has no answer as the next one
	// leaves. The answer may still come, so it is evidence and no verdict.
	pingLateLine = "no answer yet"

	memoryStateWait       = 30 * time.Second
	memoryRefusalWait     = 90 * time.Second
	memoryInnerPacketSize = 84 // an ICMP echo of ping, with its IPv4 header

	memoryCheckStart     = "vpp-from-memory"
	memoryCheckDisk      = "no-vpp-file-on-disk"
	memoryCheckEngines   = "crypto-engines"
	memoryCheckHandler   = "crypto-handler"
	memoryCheckTraffic   = "both-tunnels-both-ways"
	memoryCheckWire      = "no-cleartext"
	memoryCheckControl   = "capture-shows-cleartext"
	memoryCheckWithoutZe = "vpp-forwards-without-ze"
	memoryCheckReadlink  = "no-engine-without-readlink"

	vppShowEnginesCmd  = "show crypto engines"
	vppShowHandlersCmd = "show crypto handlers"
)

// memoryTunnels is one run of the scenario. NOT safe for concurrent use.
type memoryTunnels struct {
	*VPP
	container string
	work      string
	ends      *ipsecTunnelEnds
	router    bgpKeys
	far       bgpKeys

	// The VPP that runs: its process, when that started, and what ze stored about it.
	record    startRecordIdentity
	startTime string
	stored    storedStartCheck

	// wireGuard is the name that VPP gave to the WireGuard interface of ze.
	wireGuard string

	handlers string
	hasAES   bool
	capture  *wireCapture
	checks   []VPPCheck
}

// runMemoryTunnels proves encrypted traffic through a VPP that ze starts from memory.
func (v *VPP) runMemoryTunnels(container, work string) (VPPScenarioReport, error) {
	m := &memoryTunnels{VPP: v, container: container, work: work, ends: &ipsecTunnelEnds{}}
	defer v.stopIPsecTunnelEnds(m.ends)
	if err := m.start(); err != nil {
		return VPPScenarioReport{}, err
	}
	err := m.prove()
	return finishVPPScenario(VPPScenarioMemoryTunnels, m.checks), err
}

// prove runs the checks in order and stops after the first that fails. The engine in
// use is judged last, so that a failure there hides nothing about the traffic.
func (m *memoryTunnels) prove() error {
	passed, err := m.runChecks(m.startedFromMemory, m.noFileOnDisk, m.listsEngines)
	if err != nil {
		return err
	}
	if !passed {
		return nil
	}
	if err := m.startCapture("tunnels"); err != nil {
		return err
	}
	defer func() { m.capture.stop() }()
	tunnel, err := m.proveIPsecTunnel(m.container, m.ends)
	if err != nil {
		return err
	}
	m.checks = append(m.checks, tunnel...)
	if !vppChecksPass(tunnel) {
		return nil
	}
	passed, err = m.runChecks(m.carriesBothTunnels, m.cableIsEncrypted, m.captureShowsCleartext, m.forwardsWithoutZe)
	if err != nil {
		return err
	}
	if !passed {
		return nil
	}
	m.zeComesBack()
	_, err = m.runChecks(m.usesFastHandler)
	return err
}

func (m *memoryTunnels) runChecks(steps ...func() (VPPCheck, error)) (bool, error) {
	for _, step := range steps {
		check, err := step()
		if err != nil {
			return false, err
		}
		m.checks = append(m.checks, check)
		if check.Verdict != VPPProofPass {
			return false, nil
		}
	}
	return true, nil
}

func (m *memoryTunnels) fail(check, detail, evidence string) VPPCheck {
	return failVPPCheck(check, detail, evidence, m.ends.gwSeen)
}

// start makes the peer first, because it needs nothing of VPP. Then it starts ze,
// which starts VPP, and plugs in the cables that VPP made.
func (m *memoryTunnels) start() error {
	var err error
	if m.router, err = newBGPKeys(); err != nil {
		return err
	}
	if m.far, err = newBGPKeys(); err != nil {
		return err
	}
	for name, content := range map[string]string{memoryWGKeyFile: m.far.private + "\n", memoryPortsFile: memoryPortsCLI()} {
		if err := os.WriteFile(filepath.Join(m.work, name), []byte(content), 0o600); err != nil {
			return err
		}
	}
	if err := m.runLinkCommands(m.container, memoryPeerLinks(m.router.public)); err != nil {
		return err
	}
	if err := m.startIPsecTunnelPeer(m.container, m.work, m.ends); err != nil {
		return err
	}
	if err := m.startIPsecTunnelGateway(m.container, m.work, m.ends, m.gatewayConfig); err != nil {
		return errors.Join(err, errors.New(m.vppLogTail()))
	}
	if err := m.awaitCommand("VPP makes its ports", "ip", ipLink, ipShow, ipDev, ipsecTunnelWanHostIf); err != nil {
		return err
	}
	if err := m.runLinkCommands(m.container, memoryCableLinks()); err != nil {
		return err
	}
	interfaces, err := m.query(m.container, "show interface")
	if err != nil {
		return err
	}
	m.ends.wanIndex, err = parseVPPInterfaceIndex(interfaces, ipsecTunnelWanVPPIf)
	return err
}

func (m *memoryTunnels) vppLogTail() string {
	text, _ := m.containerText(m.container, "tail", "-n", "60", vppManagedLogDir+"/vpp.log")
	return "the log of VPP:\n" + text
}

// awaitCommand runs argv until it succeeds or memoryStateWait ends.
func (m *memoryTunnels) awaitCommand(what string, argv ...string) error {
	deadline := time.Now().Add(memoryStateWait)
	for {
		text, ok := m.containerText(m.container, argv...)
		if ok {
			return nil
		}
		if err := m.ctx.Err(); err != nil {
			return err
		}
		if !time.Now().Before(deadline) {
			return errors.New(tbDetail(what, ": not after ", memoryStateWait.String(), ": ", strings.TrimSpace(text)))
		}
		time.Sleep(vppQueryPoll)
	}
}

// memoryPortsCLI is what VPP runs as it starts. Its ports are TAP devices.
func memoryPortsCLI() string {
	return joined("create tap id 51 host-if-name ", ipsecTunnelLanHostIf, "\n",
		"create tap id 52 host-if-name ", ipsecTunnelWanHostIf, "\n")
}

// memoryPeerLinks makes the three namespaces, the cable from the bridge to the peer,
// and the peer's end of both tunnels.
func memoryPeerLinks(routerKey string) [][]string {
	commands := [][]string{
		{"ip", ipNetns, ipAdd, ipsecTunnelNSLan},
		{"ip", ipNetns, ipAdd, ipsecTunnelNSPeer},
		{"ip", ipNetns, ipAdd, memoryNSWire},
		{"ip", ipLink, ipAdd, memoryWireIf, ipNetns, memoryNSWire, ipType, fwWaitIPVeth,
			ipPeer, ipName, ipsecTunnelWanHostIf, ipNetns, ipsecTunnelNSPeer},
		{"ip", "-n", memoryNSWire, ipLink, ipAdd, memoryWireBridge, ipType, "bridge"},
		{"ip", "-n", memoryNSWire, ipLink, ipSet, memoryWireIf, ipMaster, memoryWireBridge},
		{"ip", "-n", memoryNSWire, ipLink, ipSet, memoryWireIf, "up"},
		{"ip", "-n", memoryNSWire, ipLink, ipSet, memoryWireBridge, "up"},
	}
	commands = append(commands, ipsecTunnelPeerLinks()...)
	return append(commands,
		[]string{"ip", "-n", ipsecTunnelNSPeer, ipAddr, ipAdd, memoryControlIP + "/32", ipDev, ipsecTunnelDstHostIf},
		[]string{"ip", "-n", ipsecTunnelNSPeer, ipLink, ipAdd, memoryWGPeerIf, ipType, wireguardKind},
		[]string{"ip", ipNetns, fwWaitIPExec, ipsecTunnelNSPeer, "wg", ipSet, memoryWGPeerIf,
			"listen-port", memoryWGPort, "private-key", vppMount + "/" + memoryWGKeyFile, ipPeer, routerKey,
			"allowed-ips", memoryWGLanSubnet, "endpoint", ipsecTunnelGWAddr + ":" + memoryWGPort},
		[]string{"ip", "-n", ipsecTunnelNSPeer, ipAddr, ipAdd, memoryWGPeerIP + "/24", ipDev, memoryWGPeerIf},
		[]string{"ip", "-n", ipsecTunnelNSPeer, ipLink, ipSet, memoryWGPeerIf, "up"},
		[]string{"ip", "-n", ipsecTunnelNSPeer, fwWaitIPRoute, fwWaitIPReplace, memoryWGLanSubnet, ipDev, memoryWGPeerIf},
	)
}

// memoryCableLinks plugs VPP's WAN cable into the bridge and its LAN cable into the
// namespace of the LAN host, which has an address for each tunnel.
func memoryCableLinks() [][]string {
	commands := [][]string{
		{"ip", ipLink, ipSet, ipsecTunnelWanHostIf, ipNetns, memoryNSWire},
		{"ip", "-n", memoryNSWire, ipLink, ipSet, ipsecTunnelWanHostIf, ipMaster, memoryWireBridge},
		{"ip", "-n", memoryNSWire, ipLink, ipSet, ipsecTunnelWanHostIf, "up"},
	}
	commands = append(commands, ipsecTunnelLanLinks()...)
	return append(commands,
		[]string{"ip", "-n", ipsecTunnelNSLan, ipAddr, ipAdd, memoryWGLanHostIP + "/24", ipDev, ipsecTunnelLanHostIf})
}

// gatewayConfig is the configuration of the ze that starts VPP. DPDK is off, because
// its plugin probes the cards of the host, and VPP takes pages of the usual size.
func (m *memoryTunnels) gatewayConfig(login string) string {
	var tb textbuf.Buffer
	tb.Str(bgpManagedVPPBlockWithPorts(vppMount+"/"+memoryPortsFile, "", "vpp { }"))
	tb.Str(bgpInterfaces(
		bgpEntry("ethernet", ipsecTunnelLanVPPIf, bgpUnit("", ipsecTunnelLanVPPAddr+"/24 "+memoryWGLanVPPAddr+"/24")),
		bgpEntry("ethernet", ipsecTunnelWanVPPIf, bgpUnit("", ipsecTunnelGWAddr+"/24")),
		bgpEntry(wireguardKind, memoryWGVPPIf,
			"        listen-port ", memoryWGPort, ";\n        source-address ", ipsecTunnelGWAddr,
			";\n        private-key \"", m.router.private, "\";\n        peer neighbor {\n            public-key \"", m.far.public,
			"\";\n            endpoint { ip ", ipsecTunnelPeerAddr, "; port ", memoryWGPort,
			"; }\n            allowed-ips [ ", memoryWGPeerSubnet, " ];\n        }\n",
			bgpUnit("", memoryWGVPPAddr+"/24")),
	))
	renderStaticFIBRoutes(&tb, []vppStaticRoute{
		{prefix: ipsecTunnelPeerSubnet, nextHops: []string{ipsecTunnelPeerAddr}},
		{prefix: memoryControlSubnet, nextHops: []string{ipsecTunnelPeerAddr}},
	})
	return tb.Byte('\n').Str(vppIPsecTunnelGWVPN()).Str(login).String()
}

// startedFromMemory judges the VPP that runs, once ze has stored its check of it.
func (m *memoryTunnels) startedFromMemory() (VPPCheck, error) {
	if err := m.awaitCommand("ze checks VPP", "test", "-s", vppManagedRunDir+"/start-check"); err != nil {
		return m.fail(memoryCheckStart, err.Error(), m.vppLogTail()), nil
	}
	files, err := m.readStartFiles()
	if err != nil {
		return VPPCheck{}, err
	}
	if fault := memoryStartFault(files, m.carried.PluginDir); fault != "" {
		return m.fail(memoryCheckStart, fault, tbDetail(files.Record, "\n", files.Check, "\n", files.Program)), nil
	}
	if m.stored, err = parseStoredStartCheck(files.Check); err != nil {
		return VPPCheck{}, err
	}
	if m.startTime, err = m.vppStartTime(); err != nil {
		return VPPCheck{}, err
	}
	return passVPPCheck(memoryCheckStart,
		tbDetail("VPP runs as ", vppDirectStartExe, ", maps no file of a drive, had no ZE_FOLDER, and ze's start-check says usable"),
		strings.TrimSpace(files.Record), strings.TrimSpace(files.Check)), nil
}

func (m *memoryTunnels) readStartFiles() (*memoryStartFiles, error) {
	files := &memoryStartFiles{}
	var err error
	if files.Record, err = m.read(catProgram, vppManagedStartRecord); err != nil {
		return nil, err
	}
	if m.record, err = parseStartRecordIdentity(files.Record); err != nil {
		return nil, err
	}
	process := "/proc/" + strconv.Itoa(m.record.PID)
	for _, one := range []struct {
		into *string
		argv []string
	}{
		{&files.Check, []string{catProgram, vppManagedRunDir + "/start-check"}},
		{&files.StartupConf, []string{catProgram, vppManagedRunDir + "/startup.conf"}},
		{&files.Program, []string{"readlink", process + "/exe"}},
		{&files.Maps, []string{catProgram, process + "/maps"}},
		{&files.Environment, []string{"sh", "-c", `tr '\0' '\n' < "$1"`, "sh", process + "/environ"}},
	} {
		if *one.into, err = m.read(one.argv...); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// read runs a command of the lab whose failure gives no verdict.
func (m *memoryTunnels) read(argv ...string) (string, error) {
	text, ok := m.containerText(m.container, argv...)
	if !ok {
		return "", errors.New(tbDetail("the lab: ", strings.Join(argv, " "), ": ", strings.TrimSpace(text)))
	}
	return text, nil
}

func (m *memoryTunnels) vppStartTime() (string, error) {
	stat, err := m.read(catProgram, "/proc/"+strconv.Itoa(m.record.PID)+"/stat")
	if err != nil {
		return "", err
	}
	return processStartTime(stat)
}

// noFileOnDisk hashes every file of the container, so a file of VPP is found under
// any name. A file that ze renames while it is read fails one pass, not three.
func (m *memoryTunnels) noFileOnDisk() (VPPCheck, error) {
	listing, err := m.read("sh", "-c", `for pass in 1 2 3; do
find / \( -path /proc -o -path /sys -o -path /dev -o -path /run/netns \) -prune -o -type f -exec sha256sum {} + && exit 0
done; exit 1`)
	if err != nil {
		return VPPCheck{}, err
	}
	found, err := vppFilesOnDisk(listing, m.carried)
	if err != nil {
		return VPPCheck{}, err
	}
	if len(found) > 0 {
		return m.fail(memoryCheckDisk, "the container holds files of the VPP bundle on its disk", strings.Join(found, "\n")), nil
	}
	return passVPPCheck(memoryCheckDisk, "no file of the container has the content of a program or library of the VPP bundle"), nil
}

// listsEngines keeps the whole answers of VPP in the report.
func (m *memoryTunnels) listsEngines() (VPPCheck, error) {
	engines, err := m.query(m.container, vppShowEnginesCmd)
	if err != nil {
		return VPPCheck{}, err
	}
	if m.handlers, err = m.query(m.container, vppShowHandlersCmd); err != nil {
		return VPPCheck{}, err
	}
	cpuinfo, err := m.read(catProgram, "/proc/cpuinfo")
	if err != nil {
		return VPPCheck{}, err
	}
	if m.hasAES, err = cpuHasAES(cpuinfo); err != nil {
		return VPPCheck{}, err
	}
	answers := wholeLines(vppShowEnginesCmd, engines)
	check := VPPCheck{Check: memoryCheckEngines, Verdict: VPPProofPass,
		Detail: "VPP lists each crypto engine of the bundle that this CPU can run", Evidence: append(answers, wholeLines(vppShowHandlersCmd, m.handlers)...)}
	if fault := cryptoEngineFault(engines, bundledEngines(m.carried), m.stored.refusedEngines()); fault != "" {
		check.Verdict, check.Detail = VPPProofFail, fault
	}
	return check, nil
}

// wholeLines answers every line of text under the command that gave it. Other
// evidence is cut to its tail, and a recorded answer must not be.
func wholeLines(command, text string) []string {
	return append([]string{"== " + command + " =="}, strings.Split(strings.TrimRight(text, "\n"), "\n")...)
}

func (m *memoryTunnels) usesFastHandler() (VPPCheck, error) {
	check := VPPCheck{Check: memoryCheckHandler, Verdict: VPPProofPass,
		Detail: "this CPU has no AES instructions, so VPP may use OpenSSL", Evidence: wholeLines(vppShowHandlersCmd, m.handlers)}
	if fault := cryptoHandlerFault(m.handlers, m.hasAES); fault != "" {
		check.Verdict, check.Detail = VPPProofFail, fault
	}
	return check, nil
}

// tunnelCounters reads the four directions at the Linux peer and the same four at
// VPP. In is from VPP to the peer, as the peer sees it.
func (m *memoryTunnels) tunnelCounters() ([]tunnelCounter, error) {
	toPeer, toVPP := m.ends.established.OutboundSPI, m.ends.established.InboundSPI
	states, err := m.read("ip", ipNetns, fwWaitIPExec, ipsecTunnelNSPeer, "ip", "-s", ipsecTunnelXFRMWord, ipsecTunnelStateWord)
	if err != nil {
		return nil, err
	}
	peer, err := parsePeerXFRMStateCounters(states)
	if err != nil {
		return nil, err
	}
	in, hasIn := peer[peerXFRMSAKey{src: ipsecTunnelGWAddr, dst: ipsecTunnelPeerAddr, spi: toPeer}]
	out, hasOut := peer[peerXFRMSAKey{src: ipsecTunnelPeerAddr, dst: ipsecTunnelGWAddr, spi: toVPP}]
	if !hasIn {
		return nil, errors.New("the peer has no inbound XFRM SA of the tunnel")
	}
	if !hasOut {
		return nil, errors.New("the peer has no outbound XFRM SA of the tunnel")
	}
	transfer, err := m.read("ip", ipNetns, fwWaitIPExec, ipsecTunnelNSPeer, "wg", ipShow, memoryWGPeerIf, "transfer")
	if err != nil {
		return nil, err
	}
	received, sent, err := wireGuardTransfer(m.router.public, transfer)
	if err != nil {
		return nil, err
	}

	summary, err := m.query(m.container, vppShowIPsecSACmd)
	if err != nil {
		return nil, err
	}
	outIndex, err := findVPPSAIndexBySPI(summary, toPeer)
	if err != nil {
		return nil, err
	}
	inIndex, err := findVPPSAIndexBySPI(summary, toVPP)
	if err != nil {
		return nil, err
	}
	vppOut, _, err := m.readVPPOutboundSACounters(m.container, outIndex)
	if err != nil {
		return nil, err
	}
	vppIn, _, err := m.readVPPSACounters(m.container, inIndex)
	if err != nil {
		return nil, err
	}
	device, err := m.query(m.container, "show interface "+m.wireGuard)
	if err != nil {
		return nil, err
	}
	wgRx, err := parseVPPInterfacePackets(device, m.wireGuard, vppDirectionRx)
	if err != nil {
		return nil, err
	}
	wgTx, err := parseVPPInterfacePackets(device, m.wireGuard, vppDirectionTx)
	if err != nil {
		return nil, err
	}
	return []tunnelCounter{
		{"peer XFRM in packets", in.packets, 1}, {"peer XFRM in bytes", in.bytes, 1},
		{"peer XFRM out packets", out.packets, 1}, {"peer XFRM out bytes", out.bytes, 1},
		{"peer WireGuard received bytes", received, memoryInnerPacketSize},
		{"peer WireGuard sent bytes", sent, memoryInnerPacketSize},
		{"VPP ESP out packets", vppOut.Packets, 1}, {"VPP ESP in packets", vppIn.Packets, 1},
		{"VPP WireGuard tx packets", wgTx, 1}, {"VPP WireGuard rx packets", wgRx, 1},
	}, nil
}

// memoryPing is the two ends of a ping through one tunnel.
type memoryPing struct{ name, netns, source, destination string }

// memoryPings holds each tunnel from each side.
var memoryPings = []memoryPing{
	{"IPsec from the LAN", ipsecTunnelNSLan, ipsecTunnelLanHostIP, ipsecTunnelPeerDstIP},
	{"IPsec from the peer", ipsecTunnelNSPeer, ipsecTunnelPeerDstIP, ipsecTunnelLanHostIP},
	{"WireGuard from the LAN", ipsecTunnelNSLan, memoryWGLanHostIP, memoryWGPeerIP},
	{"WireGuard from the peer", ipsecTunnelNSPeer, memoryWGPeerIP, memoryWGLanHostIP},
}

func (p memoryPing) argv(count int, gap string, options ...string) []string {
	argv := append([]string{"ip", ipNetns, fwWaitIPExec, p.netns, pingProgram, "-n"}, options...)
	return append(argv, "-c", strconv.Itoa(count), "-i", gap,
		"-W", ipsecTunnelPingWaitSeconds, "-I", p.source, p.destination)
}

// burst sends memoryBurst packets each way through each tunnel, and judges the
// answers and the advance of every counter.
func (m *memoryTunnels) burst(check, detail string) (VPPCheck, error) {
	before, err := m.tunnelCounters()
	if err != nil {
		return m.fail(check, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}
	for _, one := range memoryPings {
		text, _ := m.containerText(m.container, one.argv(memoryBurst, "0.2")...)
		received, err := parsePingReceivedCount(text)
		if err != nil {
			return m.fail(check, tbDetail(one.name, ": ", err.Error()), text), nil
		}
		if received != memoryBurst {
			return m.fail(check, tbDetail(one.name, ": ", strconv.Itoa(received), " of ", strconv.Itoa(memoryBurst), " packets were answered"),
				tbDetail(text, "\n", m.ipsecTunnelTrafficDiagnostics(m.container))), nil
		}
	}
	after, err := m.tunnelCounters()
	if err != nil {
		return m.fail(check, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}
	if fault := tunnelCounterFault(before, after, memoryDirectionFloor); fault != "" {
		return m.fail(check, fault, m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}
	return passVPPCheck(check, detail, renderTunnelCounters(before, after)...), nil
}

// findWireGuard learns the name that VPP gave to the WireGuard interface of ze, from
// the tag that ze wrote.
func (m *memoryTunnels) findWireGuard() error {
	interfaces, err := m.query(m.container, "show interface")
	if err != nil {
		return err
	}
	names := vppWireGuardNames(interfaces)
	tags := make([]string, 0, len(names))
	for _, name := range names {
		tag, err := m.query(m.container, "show interface tag "+name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(strings.TrimSpace(tag), memoryWGVPPTag) {
			m.wireGuard = name
			return nil
		}
		tags = append(tags, strings.TrimSpace(tag))
	}
	return errors.New(tbDetail("no WireGuard interface of VPP has the tag ", memoryWGVPPTag, ". Those of VPP are [",
		strings.Join(names, ", "), "], with the tags [", strings.Join(tags, ", "), "]"))
}

func (m *memoryTunnels) carriesBothTunnels() (VPPCheck, error) {
	if err := m.findWireGuard(); err != nil {
		return m.fail(memoryCheckTraffic, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}
	// The first packet of a WireGuard tunnel waits for its handshake.
	for _, one := range memoryPings[2:] {
		if err := m.awaitCommand(one.name, one.argv(1, "1")...); err != nil {
			return m.fail(memoryCheckTraffic, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
		}
	}
	return m.burst(memoryCheckTraffic, "IPsec and WireGuard packets crossed VPP both ways: each ping was answered, and the counters of the peer and of VPP advanced")
}

func (m *memoryTunnels) cableIsEncrypted() (VPPCheck, error) {
	wire, err := m.capture.read()
	if err != nil {
		return VPPCheck{}, err
	}
	if fault := wireEncryptedFault(&wire, memoryDirectionFloor); fault != "" {
		return m.fail(memoryCheckWire, fault, wire.evidence()), nil
	}
	return passVPPCheck(memoryCheckWire, "the cable carried ESP and WireGuard both ways, and no packet with an address of a protected network",
		tailLines(wire.evidence())...), nil
}

// captureShowsCleartext is the control of the check before it, in the same state of
// VPP and of the cable.
func (m *memoryTunnels) captureShowsCleartext() (VPPCheck, error) {
	if err := m.startCapture("control"); err != nil {
		return VPPCheck{}, err
	}
	control := memoryPing{"the control", ipsecTunnelNSLan, ipsecTunnelLanHostIP, memoryControlIP}
	text, answered := m.containerText(m.container, control.argv(1, "1")...)
	wire, err := m.capture.read()
	if err != nil {
		return VPPCheck{}, err
	}
	// refuse-by-default: guards memoryTunnels.runChecks -- a control that got no answer is a failed check, not an error of the lab
	if !answered {
		return m.fail(memoryCheckControl, "the ping outside both tunnels got no answer", text), nil
	}
	if fault := wireControlFault(&wire); fault != "" {
		return m.fail(memoryCheckControl, fault, tbDetail(text, "\n", wire.evidence())), nil
	}
	return passVPPCheck(memoryCheckControl, "the same capture shows a packet outside both tunnels in the clear, both ways", wire.ClearLines...), nil
}

// forwardsWithoutZe kills ze with SIGKILL while a ping runs through each tunnel. VPP
// MUST answer each packet of both, stay the same process, and carry new packets.
func (m *memoryTunnels) forwardsWithoutZe() (VPPCheck, error) {
	if err := m.startCapture("without-ze"); err != nil {
		return VPPCheck{}, err
	}
	before, err := m.tunnelCounters()
	if err != nil {
		return m.fail(memoryCheckWithoutZe, err.Error(), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}
	running := []memoryPing{memoryPings[0], memoryPings[2]}
	pings := make([]*watchedCommand, 0, len(running))
	began := time.Now()
	for _, one := range running {
		ping, err := m.watch("ping> ", pingLateLine, one.argv(memoryLongPing, memoryLongPingGap, "-O"))
		if err != nil {
			return VPPCheck{}, err
		}
		defer ping.stop() //nolint:gocritic // deferInLoop: two pings, which end with the check
		pings = append(pings, ping)
	}
	if fault := m.awaitTraffic(before); fault != "" {
		return m.fail(memoryCheckWithoutZe, tbDetail("no traffic before the kill: ", fault), m.ipsecTunnelTrafficDiagnostics(m.container)), nil
	}
	if err := m.killZe(); err != nil {
		return VPPCheck{}, err
	}
	sincePings := time.Since(began)
	for i, ping := range pings {
		if ping.proc.exited() {
			return VPPCheck{}, errors.New(tbDetail("the lab: ", running[i].name, " ended before ze was killed, so the kill proves nothing:\n",
				strings.Join(ping.seen.tailLines(), "\n")))
		}
	}
	if fault := killTimeFault(sincePings); fault != "" {
		return VPPCheck{}, errors.New("the lab is too slow for this check: " + fault)
	}

	check, err := m.burst(memoryCheckWithoutZe,
		"ze was killed with SIGKILL under traffic: VPP is the same process, answered every packet of both pings, and carried new ones both ways")
	if err != nil {
		return VPPCheck{}, err
	}
	// A VPP that ended explains every other failure, so it is named first.
	if fault := m.vppProcessFault(); fault != "" {
		return m.fail(memoryCheckWithoutZe, fault, tbDetail(check.Detail, "\n", m.vppLogTail())), nil
	}
	if check.Verdict != VPPProofPass {
		return check, nil
	}
	for i, ping := range pings {
		if !ping.proc.awaitExit(memoryLongPingWait) {
			return VPPCheck{}, errors.New(tbDetail("the lab: ", running[i].name, " did not end within ", memoryLongPingWait.String(), ":\n",
				strings.Join(ping.seen.tailLines(), "\n")))
		}
		ping.seen.wait()
		output := strings.Join(ping.seen.tailLines(), "\n")
		if fault := uninterruptedPingFault(running[i].name, output); fault != "" {
			// The report keeps the end of its evidence, so the log of VPP comes first.
			lines := ping.seen.tailLines()
			return m.fail(memoryCheckWithoutZe, fault, tbDetail(m.vppLogTail(), "\nthe first packets with a late answer or none:\n",
				strings.Join(ping.seen.carrying(pingLateLine), "\n"), "\nthe end of the ping:\n", strings.Join(lines[max(0, len(lines)-5):], "\n"))), nil
		}
	}
	if fault := m.vppProcessFault(); fault != "" {
		return m.fail(memoryCheckWithoutZe, fault, m.vppLogTail()), nil
	}
	wire, err := m.capture.read()
	if err != nil {
		return VPPCheck{}, err
	}
	if fault := wireEncryptedFault(&wire, memoryLongPing); fault != "" {
		return m.fail(memoryCheckWithoutZe, fault, wire.evidence()), nil
	}
	return check, nil
}

// vppProcessFault judges that the process that ze started from memory still runs.
func (m *memoryTunnels) vppProcessFault() string {
	startTime, err := m.vppStartTime()
	if err != nil {
		return tbDetail("VPP ended after ze was killed: ", err.Error())
	}
	if startTime != m.startTime {
		return tbDetail("the process of VPP is another one after ze was killed: it started at ", startTime, " clock ticks, and the first one at ", m.startTime)
	}
	return ""
}

// awaitTraffic waits until packets cross each tunnel both ways, and answers what
// still stands still when they do not.
func (m *memoryTunnels) awaitTraffic(before []tunnelCounter) string {
	deadline := time.Now().Add(memoryStateWait)
	for {
		now, err := m.tunnelCounters()
		if err != nil {
			return err.Error()
		}
		fault := tunnelCounterFault(before, now, memoryBurst)
		if fault == "" {
			return ""
		}
		if !time.Now().Before(deadline) {
			return fault
		}
		time.Sleep(vppQueryPoll)
	}
}

// killZe sends SIGKILL to the gateway and answers once its process is gone.
func (m *memoryTunnels) killZe() error {
	gateway := m.ends.gw
	if err := gateway.signal(syscall.SIGKILL); err != nil {
		return err
	}
	command := strings.Join([]string{m.daemonBinary(), zeStartSubcmd, filepath.Join(zeRunDir, ipsecTunnelGWConfigFile, "ze.conf")}, " ")
	// pgrep answers 1 when no process matches. Any other failure is one of the lab.
	err := m.awaitCommand("ze ends after SIGKILL", "sh", "-c", `pgrep -f "$1" > /dev/null; test $? -eq 1`, "sh",
		"^"+regexp.QuoteMeta(command)+"$")
	if err != nil {
		return err
	}
	m.ends.gw = nil
	// VPP holds the output that it got from ze, so the docker client can outlive ze.
	// That is no failed stop, and closing the pipe frees the collector.
	return gateway.read.Close()
}

// zeComesBack is the place for what a ze does that starts beside the VPP of the ze
// that was killed (AC-26 of spec-vpp-runs-from-the-ze-binary): it adopts that VPP, with
// the same PID and with no lost ping. Nothing is asserted here yet, and the report
// has no check for it.
func (m *memoryTunnels) zeComesBack() {
	m.note("not judged yet: what a ze that comes back does with this VPP (AC-26)")
}

// watchedCommand is a command in the container that runs beside the proof.
type watchedCommand struct {
	proc *running
	seen *collector
}

// stop ends the command when it still runs. It is safe to call twice.
func (w *watchedCommand) stop() {
	w.proc.stop()
	w.seen.wait()
}

// watch starts argv in the container. needle is a line that the caller waits for.
func (m *memoryTunnels) watch(prefix, needle string, argv []string) (*watchedCommand, error) {
	seen := newCollector(needle)
	proc, err := startWatchedExec(m.ctx, m.Docker, interoplab.ContainerExec{Container: m.container, Command: argv}, prefix, seen, nil)
	if err != nil {
		return nil, err
	}
	// `ip netns exec` becomes the command it is given.
	command := argv
	if len(argv) > 4 && argv[1] == ipNetns {
		command = argv[4:]
	}
	pattern := "^" + regexp.QuoteMeta(strings.Join(command, " ")) + "$"
	proc.signal = func(signal syscall.Signal) error {
		_, err := m.Docker.ExecAttached(context.WithoutCancel(m.ctx), interoplab.ContainerExec{
			Container: m.container, Command: []string{pkillProgram, "-" + strconv.Itoa(int(signal)), "-f", pattern}, Timeout: stopGrace,
		})
		return err
	}
	return &watchedCommand{proc: proc, seen: seen}, nil
}

// wireCapture is tcpdump on the cable between VPP and the peer.
type wireCapture struct {
	*watchedCommand
	lab  *memoryTunnels
	file string
}

// startCapture replaces the capture that runs. Each phase has a file of its own,
// which stays in the scratch folder of the run.
func (m *memoryTunnels) startCapture(phase string) error {
	if m.capture != nil {
		m.capture.stop()
	}
	file := vppMount + "/wire-" + phase + ".pcap"
	command, err := m.watch("tcpdump> ", vppPeerReadyLine, []string{"ip", ipNetns, fwWaitIPExec, memoryNSWire,
		"tcpdump", "-i", ipsecTunnelWanHostIf, "-n", "-U", "-Z", "root", "-w", file})
	if err != nil {
		return err
	}
	m.capture = &wireCapture{watchedCommand: command, lab: m, file: file}
	if !await(command.seen, vppPeerReadyLine, command.proc, vppPeerWait) {
		return errors.New("the lab: tcpdump does not listen on the cable: " + strings.Join(command.seen.tailLines(), "\n"))
	}
	return nil
}

// read ends the capture, which writes out its last packets, and reads it.
func (c *wireCapture) read() (wireTraffic, error) {
	c.stop()
	text, err := c.lab.read("tcpdump", "-n", "-t", "-r", c.file)
	if err != nil {
		return wireTraffic{}, err
	}
	return parseWireTraffic(text), nil
}

// runMemoryWithoutReadlink starts a ze whose library leaves readlink unanswered. It
// shows that an empty engine list is found, and that the other scenario would fail.
func (v *VPP) runMemoryWithoutReadlink(container, work string) (VPPScenarioReport, error) {
	if err := v.writeConfig(work, memoryReadlinkConfig, vppManagedBlock("", false, false, false)); err != nil {
		return VPPScenarioReport{}, err
	}
	if err := v.stageConfig(container, memoryReadlinkConfig); err != nil {
		return VPPScenarioReport{}, err
	}
	seen := newCollector(vppDaemonReadyLine)
	daemon, err := startWatchedExec(v.ctx, v.Docker, v.evidenceDaemonExec(container, memoryReadlinkConfig, 0), "ze> ", seen, v.Progress)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	// The container ends with this check, and ze with it.
	defer seen.wait()
	defer daemon.stop()

	engines := bundledEngines(v.carried)
	deadline := time.Now().Add(memoryRefusalWait)
	for {
		stored, _ := v.containerText(container, catProgram, vppManagedRunDir+"/start-check")
		refusal, _ := v.containerText(container, catProgram, vppManagedRunDir+"/start-refusal")
		fault := withoutReadlinkFault(stored, refusal, engines)
		if fault == "" {
			check := passVPPCheck(memoryCheckReadlink, "without an answer to readlink VPP lists no crypto engine, and ze refuses it",
				strings.TrimSpace(stored), strings.TrimSpace(refusal))
			if daemon.exited() {
				check = failVPPCheck(memoryCheckReadlink, "ze ended when it refused VPP", refusal, seen)
			}
			return finishVPPScenario(VPPScenarioMemoryNoReadlink, []VPPCheck{check}), nil
		}
		if err := v.ctx.Err(); err != nil {
			return VPPScenarioReport{}, err
		}
		ended := daemon.exited()
		if !ended {
			ended = !time.Now().Before(deadline)
		}
		if ended {
			check := failVPPCheck(memoryCheckReadlink, fault, tbDetail(stored, "\n", refusal), seen)
			return finishVPPScenario(VPPScenarioMemoryNoReadlink, []VPPCheck{check}), nil
		}
		time.Sleep(vppQueryPoll)
	}
}
