//go:build integration && linux

// Design: docs/architecture/firewall/README.md -- the device of an interface, asked of Ze's real VPP
// Related: vppifacestandalone.go -- standaloneLab, which starts Ze and asks VPP
// Related: vppevidencenat44.go -- the TCP servers and the client of the NAT44 proof
// Related: vppfirewall_mac_match_checksum_integration_linux_test.go -- turns off the checksum offload of a veth

package testdeployment

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	fwMACPortsFile  = "mac-match-ports.cli"
	fwMACConfigFile = "mac-match"

	fwMACUplinkIP    = "203.0.113.10"
	fwMACInternetIP  = "203.0.113.2"
	fwMACOfficeIP    = "192.168.20.5"
	fwMACGuestIP     = "10.0.2.5"
	fwMACPrinterIP   = "10.0.1.5"
	fwMACScannerIP   = "10.0.3.5"
	fwMACPortForward = fwMACUplinkIP + ":443"

	// The filter of the instance lobby drops ICMP from these two. The first is on the port of
	// printer, which is in lobby. The second is on the port of guest, which is not, and which
	// VPP calls printer.
	fwMACBlockedIP      = "10.0.1.66"
	fwMACBlockedGuestIP = "10.0.2.66"
)

// fwMACPort is one port of VPP, with the host at the other end of its cable.
type fwMACPort struct {
	cable   string // The veth that VPP takes, so VPP calls the port host-<cable>.
	rename  string // The name that the startup commands give the port in VPP. Empty keeps the first one.
	mac     string
	host    string // The network namespace of the host.
	gateway string // The address that Ze gives the port.
	hostIPs []string
	routed  bool // The host has a default route through the port.
}

func (p fwMACPort) vppName() string {
	if p.rename != "" {
		return p.rename
	}
	return "host-" + p.cable
}

// Each of these is found by its mac match. VPP calls the ports of office and guest uplink and
// printer, so a rule that is placed by name lands on them.
var (
	// The host behind uplink has no route back to the office. An answer comes through only when
	// the masquerade translated the request.
	fwMACUplink  = fwMACPort{cable: "wan", mac: "02:fe:00:00:00:01", host: "internet", gateway: fwMACUplinkIP, hostIPs: []string{fwMACInternetIP}}
	fwMACOffice  = fwMACPort{cable: "lan", rename: "uplink", mac: "02:fe:00:00:00:02", host: "office", gateway: "192.168.20.1", hostIPs: []string{fwMACOfficeIP}, routed: true}
	fwMACPrinter = fwMACPort{cable: "prn", mac: "02:fe:00:00:00:03", host: "printers", gateway: "10.0.1.1", hostIPs: []string{fwMACPrinterIP, fwMACBlockedIP}, routed: true}
	fwMACGuest   = fwMACPort{cable: "wifi", rename: "printer", mac: "02:fe:00:00:00:04", host: "guests", gateway: "10.0.2.1", hostIPs: []string{fwMACGuestIP, fwMACBlockedGuestIP}, routed: true}
	fwMACScanner = fwMACPort{cable: "scan", mac: "02:fe:00:00:00:05", host: "scanners", gateway: "10.0.3.1", hostIPs: []string{fwMACScannerIP}, routed: true}
)

func fwMACPorts() []fwMACPort {
	return []fwMACPort{fwMACUplink, fwMACOffice, fwMACPrinter, fwMACGuest, fwMACScanner}
}

func fwMACEthernet(name string, port fwMACPort) string {
	return joined("    ethernet ", name, " { mac { match ", port.mac, "; } unit 0 { ipv4 { address [ ", port.gateway, "/24 ]; } } }\n")
}

// fwMACConfig has a masquerade and a port forward on uplink, and a filter on the members of the
// instance lobby. Ze refuses a filter rule on an interface of VPP, and one on a destination
// beside NAT, so the filter names the instance and a source.
func fwMACConfig() string {
	return joined(`vpp {
    enabled true;
    api-socket `, vppManagedAPISock, `;
    stats { segment-size 16M; socket-path `, vppManagedStatsSock, `; }
    lcp { enabled false; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 384M; buffers 8192; hugepage-size default; }
    recovery { alive-time 20; deadline 45; long-read-time 30; }
    plugins { dpdk false; af-packet true; }
    startup-cli-file `, vppMount, "/", fwMACPortsFile, `;
}
interface {
    backend vpp;
`,
		fwMACEthernet("uplink", fwMACUplink), fwMACEthernet("office", fwMACOffice), fwMACEthernet("printer", fwMACPrinter),
		fwMACEthernet("guest", fwMACGuest), fwMACEthernet("scanner", fwMACScanner),
		"}\nnetwork {\n", vrfNetworkInstanceBlock("lobby", 1001, []string{"printer", "scanner"}, ""), `}
firewall {
    backend vpp;
    table wan {
        family ip;
        chain out {
            type nat; hook postrouting; priority 100; policy accept;
            term hide { when { output-interface uplink; } then { masquerade; } }
        }
        chain in {
            type nat; hook prerouting; priority -100; policy accept;
            term web {
                when { input-interface uplink; destination-address `, fwMACUplinkIP, `/32; protocol tcp; destination-port 443; }
                then { dnat { to "`, fwMACOfficeIP, `:8443"; } }
            }
        }
    }
    table lobby {
        family inet;
        chain in {
            type filter; hook input; priority 0; policy accept;
            term printers { when { input-network-instance lobby; source-address `, fwMACBlockedIP, `/32; protocol icmp; } then { drop; } }
            term guests { when { input-network-instance lobby; source-address `, fwMACBlockedGuestIP, `/32; protocol icmp; } then { drop; } }
        }
    }
}
`)
}

// fwMACLab is one container with the cables of fwMACPorts, in which Ze starts its own VPP.
type fwMACLab struct {
	*standaloneLab
	t *testing.T
}

// newFWMACLab starts the container and lays the cables. VPP gets the ports in present when Ze
// starts it, and the others when the test calls arrive. The caller MUST defer stop.
func newFWMACLab(t *testing.T, name string, present ...fwMACPort) *fwMACLab {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("real VPP proof requires Docker: ", err)
	}
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	v := newVPP(root)
	v.ctx = t.Context()
	if err := v.prepareDaemon(); err != nil {
		t.Fatal(err)
	}
	if err := v.runBuild([]string{
		leTestArea, "-c", goBuildTagsArg, integrationTag,
		"-o", filepath.Join(v.Tree, vppNAT44ProbeRel(v.Goarch)), deploymentPackage,
	}, errors.New("go test -c "+deploymentPackage+" failed")); err != nil {
		t.Fatal(err)
	}
	work, err := scratchDir(root, "vpp-"+name+"-")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.prepareManagedVPPBundle(work); err != nil {
		t.Fatal(err)
	}

	container := joined(vppEvidenceContainerName(), "-", name)
	spec := v.evidenceContainerSpec(container, work, true)
	spec.LockedMemoryBytes = vppFirewallWaitMemlockBytes
	remove, err := startProofContainer(v.ctx, v.Docker, spec)
	if remove != nil {
		t.Cleanup(func() {
			if removal := remove(); removal != "" {
				t.Error("remove the container:", removal)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	v.cleanManagedVPPSockets(container)

	lab := &fwMACLab{t: t, standaloneLab: &standaloneLab{
		VPP: v, one: &standaloneScenario{feature: name}, work: work, vpp: container,
	}}
	for _, port := range fwMACPorts() {
		lab.layCable(port)
	}
	commands := make([]string, 0, 2*len(present))
	for _, port := range present {
		commands = append(commands, joined("create host-interface name ", port.cable, " hw-addr ", port.mac))
		if port.rename != "" {
			commands = append(commands, joined("set interface name host-", port.cable, " ", port.rename))
		}
	}
	if err := os.WriteFile(filepath.Join(work, fwMACPortsFile), []byte(strings.Join(commands, "\n")+"\n"), 0o644); err != nil { //nolint:gosec // scratch commands VPP reads inside the container
		t.Fatal(err)
	}
	return lab
}

func (l *fwMACLab) layCable(port fwMACPort) {
	l.t.Helper()
	hostEnd := port.cable + "-host"
	commands := [][]string{
		{"ip", "netns", "add", port.host},
		{"ip", "link", "add", port.cable, "type", "veth", "peer", "name", hostEnd, "netns", port.host},
		{"ip", "link", "set", port.cable, "up"},
		{"ip", "-n", port.host, "link", "set", "lo", "up"},
	}
	for _, address := range port.hostIPs {
		commands = append(commands, []string{"ip", "-n", port.host, "addr", "add", address + "/24", "dev", hostEnd})
	}
	commands = append(commands, []string{"ip", "-n", port.host, "link", "set", hostEnd, "up"})
	if port.routed {
		commands = append(commands, []string{"ip", "-n", port.host, "route", "add", "default", "via", port.gateway})
	}
	for _, command := range commands {
		if err := l.run(l.vpp, command...); err != nil {
			l.t.Fatal(err)
		}
	}
	l.writeChecksumsInSoftware(port.host, hostEnd)
}

func (l *fwMACLab) start() {
	l.t.Helper()
	if err := l.startZe(fwMACConfigFile, fwMACConfig()); err != nil {
		l.t.Fatalf("%v\n%s", err, strings.Join(l.logTail, "\n"))
	}
}

func (l *fwMACLab) stop() {
	l.stopZe()
	if err := l.checkDaemonsStopped(); err != nil {
		l.t.Error(err)
	}
}

// arrive gives the running VPP the port.
func (l *fwMACLab) arrive(port fwMACPort) {
	l.t.Helper()
	if _, err := l.createHostInterface(port.cable, port.mac); err != nil {
		l.t.Fatal(err)
	}
}

func (l *fwMACLab) awaitState(step string, check func() (string, error)) {
	l.t.Helper()
	if err := l.awaitCondition(step, check); err != nil {
		l.t.Fatalf("%v\nlast lines of ze:\n%s", err, strings.Join(l.seen.tailLines(), "\n"))
	}
}

// askNAT answers what VPP says to a command about NAT44, and nothing while NAT44 is off. Ze turns
// it on with the first interface that has a port, and VPP says "disabled" until then.
func (l *fwMACLab) askNAT(command string) (string, error) {
	text, ok := l.vppctl(l.vpp, command)
	if strings.Contains(text, "disabled") {
		return "", nil
	}
	return requireVPPQuery(text, ok, command)
}

// natPorts answers the name of every port on which VPP says that it translates, sorted.
func (l *fwMACLab) natPorts() ([]string, error) {
	text, err := l.askNAT(nat44ShowInterfacesCmd)
	if err != nil {
		return nil, err
	}
	var ports []string
	for line := range strings.Lines(text) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[0] == "NAT44" {
			continue // The heading.
		}
		ports = append(ports, fields[0])
	}
	slices.Sort(ports)
	return slices.Compact(ports), nil
}

// filteredPorts answers the name of every port to which VPP says that an ACL is bound, sorted.
func (l *fwMACLab) filteredPorts() ([]string, error) {
	interfaces, err := l.query(l.vpp, "show interface")
	if err != nil {
		return nil, err
	}
	names := make(map[string]string)
	for name, index := range vppInterfaceIndexes(interfaces) {
		names[u64Text(uint64(index))] = name
	}
	text, err := l.query(l.vpp, "show acl-plugin interface")
	if err != nil {
		return nil, err
	}
	var ports []string
	current := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if index, found := strings.CutPrefix(line, "sw_if_index "); found {
			current = strings.TrimSuffix(index, ":")
			continue
		}
		_, acls, found := strings.Cut(line, "acl(s):")
		if !found {
			continue
		}
		if strings.TrimSpace(acls) == "" {
			continue
		}
		name, known := names[current]
		if !known {
			return nil, errors.New(joined("VPP binds an ACL to the index ", current, ", which `show interface` does not list:\n", text, "\n", interfaces))
		}
		ports = append(ports, name)
	}
	slices.Sort(ports)
	return slices.Compact(ports), nil
}

// awaitPorts waits until read answers the ports in want and no other.
func (l *fwMACLab) awaitPorts(step string, read func() ([]string, error), want ...fwMACPort) {
	l.t.Helper()
	names := make([]string, 0, len(want))
	for _, port := range want {
		names = append(names, port.vppName())
	}
	slices.Sort(names)
	l.awaitState(step, func() (string, error) {
		got, err := read()
		if err != nil {
			return "", err
		}
		if slices.Equal(got, names) {
			return "", nil
		}
		return joined("VPP names [", strings.Join(got, " "), "], want [", strings.Join(names, " "), "]"), nil
	})
}

// serve starts a TCP server on the host of port. It answers with label and the source address.
// The caller MUST call stop.
func (l *fwMACLab) serve(port fwMACPort, label, address string) (stop func()) {
	l.t.Helper()
	server, err := l.startNAT44ProbeServer(l.vpp, port.host, label, address, "")
	if err != nil {
		l.t.Fatal(err)
	}
	return func() { l.stopVPPProcess(server.proc, server.seen) }
}

// awaitTCP waits until the host of from gets an answer from address, and requires that the
// server label gave it and saw the connection come from source.
func (l *fwMACLab) awaitTCP(step string, from fwMACPort, address, label, source string) {
	l.t.Helper()
	var answer string
	l.awaitState(step, func() (string, error) {
		text, answered := l.nat44TCPClient(l.vpp, from.host, address, "", 0, "hello")
		if !answered {
			return joined("no answer from ", address, ": ", strings.TrimSpace(text)), nil
		}
		answer = text
		return "", nil
	})
	if !strings.Contains(answer, joined(vppNAT44ReplyPrefix, label, " ")) {
		l.t.Fatalf("%s: the server %s did not answer: %s", step, label, answer)
	}
	if got, _ := nat44ParsePeer(answer); got != source {
		l.t.Fatalf("%s: the server %s saw the source %q, want %s", step, label, got, source)
	}
}

// ping sends three requests from source on the host of port. It answers whether one came back,
// and an error when ping says neither that nor that all were lost.
func (l *fwMACLab) ping(port fwMACPort, source, target string) (bool, error) {
	text, answered := l.containerText(l.vpp, "ip", "netns", "exec", port.host, "ping", "-c", "3", "-i", "0.2", "-W", "1", "-I", source, target)
	if answered {
		return true, nil
	}
	if strings.Contains(text, " 100% packet loss") {
		return false, nil
	}
	return false, errors.New(joined("ping from ", source, " to ", target, ": ", text))
}

func (l *fwMACLab) awaitPing(port fwMACPort, source, target string) {
	l.t.Helper()
	l.awaitState(joined("ping from ", source, " to ", target), func() (string, error) {
		answered, err := l.ping(port, source, target)
		if err != nil {
			return "", err
		}
		if answered {
			return "", nil
		}
		return "no answer", nil
	})
}

// requireMAC requires that the host of port has the MAC address of the port for its gateway. The
// address of the interface is then on that port, and the traffic of the test went through it.
func (l *fwMACLab) requireMAC(port fwMACPort) {
	l.t.Helper()
	text, ok := l.containerText(l.vpp, "ip", "-n", port.host, "neigh", "show", port.gateway)
	if !ok {
		l.t.Fatalf("read the neighbors of %s: %s", port.host, text)
	}
	if !strings.Contains(text, port.mac) {
		l.t.Fatalf("%s has %q for %s, want the MAC address %s", port.host, strings.TrimSpace(text), port.gateway, port.mac)
	}
}

// TestVPPFirewallFollowsMACMatchDeployment asks Ze's own VPP v26.06 where the rules are. The
// operator writes them on uplink and, through the instance lobby, on printer and scanner. Each
// interface finds its port by mac match. VPP calls two other ports uplink and printer.
//
// VALIDATES: spec-firewall-follows-the-interface-name AC-2 on VPP, with packets: a masquerade, a
// port forward, and a filter on the members of a network instance.
// PREVENTS: NAT or a filter on the port that VPP calls by the name of the interface.
//
// MUTATION: in applyMerged (internal/component/firewall/registry.go), give bindTables nil in
// place of `all`. NAT is then on the port of office, and the filter on the port of guest.
func TestVPPFirewallFollowsMACMatchDeployment(t *testing.T) {
	lab := newFWMACLab(t, "fw-mac-match", fwMACPorts()...)
	defer lab.stop()
	lab.start()

	lab.awaitPorts("NAT is on the port of uplink alone", lab.natPorts, fwMACUplink)
	lab.awaitPorts("the filter of lobby is on the ports of printer and scanner alone", lab.filteredPorts, fwMACPrinter, fwMACScanner)

	defer lab.serve(fwMACUplink, "internet", fwMACInternetIP+":9000")()
	defer lab.serve(fwMACOffice, "office", fwMACOfficeIP+":8443")()

	lab.awaitTCP("the masquerade hides the office", fwMACOffice, fwMACInternetIP+":9000", "internet", fwMACUplinkIP)
	lab.awaitTCP("the port forward leads to the office", fwMACUplink, fwMACPortForward, "office", fwMACInternetIP)
	// A new connection that leaves by a port with NAT is translated. This one leaves by the
	// port that VPP calls uplink.
	lab.awaitTCP("the port of office translates nothing", fwMACGuest, fwMACOfficeIP+":8443", "office", fwMACGuestIP)

	// The same two hosts reach each other from the address that no rule names, so the filter
	// alone explains the loss.
	lab.awaitPing(fwMACPrinter, fwMACPrinterIP, fwMACScannerIP)
	answered, err := lab.ping(fwMACPrinter, fwMACBlockedIP, fwMACScannerIP)
	if err != nil {
		t.Fatal(err)
	}
	if answered {
		t.Fatalf("a ping from %s, which the filter of lobby drops, came back", fwMACBlockedIP)
	}
	// The second rule names this address, and guest is not in lobby.
	lab.awaitPing(fwMACGuest, fwMACBlockedGuestIP, fwMACOfficeIP)

	for _, port := range fwMACPorts() {
		lab.requireMAC(port)
	}
}

// TestVPPFirewallCardArrivesDeployment starts Ze while no port of VPP has the MAC address of
// uplink or of printer, and VPP calls two other ports so. VPP then gets the two ports. Nothing is
// committed or reloaded.
//
// VALIDATES: spec-firewall-follows-the-interface-name AC-7 on VPP, for a card that is missing at
// the start.
// PREVENTS: rules that wait for a commit, and rules on the port of another card meanwhile.
//
// The interface component does not configure a late port that a mac match selects:
// matchAbsentPortDetail (internal/plugins/iface/vpp/ifacevpp.go) compares a permanent MAC address
// that the VPP backend never fills in. plan/release/fixes/spec-iface-apply-on-device-appear.md
// owns that. The rules need no address, so VPP is asked where they are. The test then gives the
// port its address by hand, to send packets through them. When Ze gives it the address too, VPP
// refuses the second one, and the packets decide.
//
// MUTATION: return at the top of deviceWorker.look (internal/component/firewall/device_worker.go).
// The rules then never come. The mutation of TestVPPFirewallFollowsMACMatchDeployment is red here
// before the ports arrive.
func TestVPPFirewallCardArrivesDeployment(t *testing.T) {
	lab := newFWMACLab(t, "fw-card-arrives", fwMACOffice, fwMACGuest, fwMACScanner)
	defer lab.stop()
	lab.start()

	// The filter on scanner shows that VPP took the first load.
	lab.awaitPorts("the filter of lobby is on the port of scanner alone", lab.filteredPorts, fwMACScanner)
	lab.awaitPorts("no port has NAT while none has the MAC address of uplink", lab.natPorts)
	mappings, err := lab.askNAT(nat44ShowStaticMappingsCmd)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(mappings, fwMACPortForward) {
		t.Fatalf("VPP has the port forward while no port has the MAC address of uplink:\n%s", mappings)
	}

	lab.arrive(fwMACUplink)
	lab.arrive(fwMACPrinter)
	lab.awaitPorts("NAT is on the port that arrived for uplink, and on no other", lab.natPorts, fwMACUplink)
	lab.awaitPorts("the filter of lobby is on the port that arrived for printer too", lab.filteredPorts, fwMACPrinter, fwMACScanner)

	address, _ := lab.vppctl(lab.vpp, joined("set interface ip address ", fwMACUplink.vppName(), " ", fwMACUplinkIP, "/24"))
	t.Logf("VPP answers the address by hand with %q", strings.TrimSpace(address))
	defer lab.serve(fwMACUplink, "internet", fwMACInternetIP+":9000")()
	defer lab.serve(fwMACOffice, "office", fwMACOfficeIP+":8443")()
	lab.awaitTCP("the masquerade hides the office", fwMACOffice, fwMACInternetIP+":9000", "internet", fwMACUplinkIP)
	lab.awaitTCP("the port forward leads to the office", fwMACUplink, fwMACPortForward, "office", fwMACInternetIP)
	lab.requireMAC(fwMACUplink)
}
