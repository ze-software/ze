// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the scenarios that run in this lab
// Related: vppifacebgpcheck.go -- the states a scenario waits for
// Related: vppevidence.go -- the daemon and reload helpers this lab reuses

package testdeployment

import (
	"errors"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// bgpZeDirectory names the one configuration directory of a scenario. A second
// Ze starts on the store the first one left, as on a router.
const bgpZeDirectory = "bgp.conf"

// bgpVPPProcess matches the command line of VPP in its container.
const bgpVPPProcess = "^vpp -c"

// bgpCapabilitySysAdmin is the Docker capability a process needs to enter
// another network namespace.
const bgpCapabilitySysAdmin = "SYS_ADMIN"

// bgpContainerNetwork joins the network namespace, or with --pid the processes,
// of the container whose name follows.
const bgpContainerNetwork = "container:"

// bgpLab is one scenario: its containers and the Ze that runs. NOT safe for
// concurrent use.
type bgpLab struct {
	*VPP
	one  *bgpScenario
	work string
	// The containers. ze is vpp unless the scenario keeps the two apart.
	vpp      string
	ze       string
	neighbor string
	host     string

	// netns names the namespace of the Linux devices VPP makes. It is empty for
	// the one Ze runs in.
	netns string

	login   string
	daemon  *running
	seen    *collector
	done    []string
	logTail []string
	// committed is how many lines Ze had written at the last commit.
	committed int

	// sender is the second Ze, in the container of the host, when one runs.
	sender     *running
	senderSeen *collector
}

// count answers how many lines the collector was given.
func (c *collector) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kept
}

func newBGPLab(v *vppIface, one *bgpScenario, work string) *bgpLab {
	lab := &bgpLab{VPP: &VPP{vppIface: v}, one: one, work: work}
	lab.vpp = lab.object("vpp")
	lab.ze = lab.vpp
	lab.neighbor = lab.object("frr")
	lab.host = lab.object("host")
	if one.zeApart {
		lab.ze = lab.object("ze")
	}
	return lab
}

// object names one Docker object of the scenario after this process.
func (l *bgpLab) object(role string) string {
	return joined("ze-", l.one.feature, "-", role, "-", strconv.Itoa(os.Getpid()))
}

// plan is the containers of the scenario. The network between them only starts
// them: the traffic of the proof goes by the cables.
func (l *bgpLab) plan(check interoplab.Checker) interoplab.ScenarioPlan {
	peers := []interoplab.PeerConfig{
		l.router("vpp", l.vpp, 2),
		{
			Name: "frr", Container: l.neighbor, Image: interoplab.FRRImage, Host: 3,
			// The daemons of FRR do not start without SYS_ADMIN.
			Capabilities: []string{capabilityNetAdmin, bgpCapabilitySysAdmin},
			Arguments:    bgpNetworkArguments(),
			Mounts: []interoplab.Mount{
				{Source: filepath.Join(l.work, "frr.conf"), Target: "/etc/frr/frr.conf", ReadOnly: true},
				{Source: filepath.Join(l.Tree, "test", "interop", "daemons"), Target: "/etc/frr/daemons", ReadOnly: true},
				{Source: filepath.Join(l.Tree, "test", "interop-ipsec", "vtysh.conf"), Target: "/etc/frr/vtysh.conf", ReadOnly: true},
			},
		},
		l.traffic(),
	}
	if l.ze != l.vpp {
		// Ze sees the processes of VPP, so it can tell where VPP runs.
		peers = append(peers, l.router("ze", l.ze, 5, "--pid", joined(bgpContainerNetwork, l.vpp)))
	}
	return interoplab.ScenarioPlan{
		Source: interoplab.ScenarioSource{Name: l.one.feature, Directory: l.work, Checker: check},
		Network: interoplab.NetworkSpec{Name: l.object("net"), Candidates: []interoplab.Subnet{
			{IPv4: netip.MustParsePrefix("10.213.77.0/24"), IPv6: netip.MustParsePrefix("fd00:213:77::/64")},
			{IPv4: netip.MustParsePrefix("10.214.77.0/24"), IPv6: netip.MustParsePrefix("fd00:214:77::/64")},
		}},
		Peers: peers,
	}
}

// bgpNetworkArguments let a device that appears later have IPv6, which Docker
// turns off in some networks. They also turn off the reverse path filter, which
// a container takes from the host: the traffic of the VLAN is answered over the
// port, and a strict filter would drop it.
func bgpNetworkArguments() []string {
	const sysctl = "--sysctl"
	return []string{
		sysctl, "net.ipv6.conf.all.disable_ipv6=0", sysctl, "net.ipv6.conf.default.disable_ipv6=0",
		sysctl, "net.ipv4.conf.all.rp_filter=0", sysctl, "net.ipv4.conf.default.rp_filter=0",
	}
}

// sleepingPeer is a container that only holds a network namespace.
func sleepingPeer(name, container, image string, host uint8, arguments ...string) interoplab.PeerConfig {
	return interoplab.PeerConfig{
		Name: name, Container: container, Image: image, Host: host,
		Capabilities: []string{capabilityNetAdmin},
		Arguments:    append(append(bgpNetworkArguments(), arguments...), entrypointFlag, "sleep"),
		Command:      []string{sleepForever},
	}
}

// inImage is a sleeping container of the VPP image that sees the checkout and
// the scratch directory, so Ze can run in it.
func (l *bgpLab) inImage(name, container string, host uint8, arguments ...string) interoplab.PeerConfig {
	peer := sleepingPeer(name, container, l.Image, host,
		append(arguments, dockerPlatformFlag, l.Platform, "--workdir", srcMount)...)
	peer.Mounts = []interoplab.Mount{{Source: l.Tree, Target: srcMount}, {Source: l.work, Target: vppMount}}
	return peer
}

// traffic is the container that sends packets through VPP. The ping of the VPP
// image can send one every 2 ms, and a scenario can run a second Ze there.
func (l *bgpLab) traffic() interoplab.PeerConfig { return l.inImage("host", l.host, 4) }

// router is a container that runs VPP, Ze or both. Ze writes two kernel
// settings of each Linux device VPP makes for it, so /proc/sys/net is writable,
// under the profile the labs share. A scenario about a setting that cannot be
// written leaves Docker's read-only /proc/sys in place.
func (l *bgpLab) router(name, container string, host uint8, arguments ...string) interoplab.PeerConfig {
	arguments = append(arguments, "--device", "/dev/net/tun", "--device", "/dev/vhost-net")
	if !l.one.readOnlySettings {
		arguments = append(arguments, interoplab.NetSysctlWriteArguments()...)
	}
	peer := l.inImage(name, container, host, arguments...)
	if !l.one.readOnlySettings {
		peer.AppArmorProfile = interoplab.NetSysctlAppArmorProfileName
	}
	if l.one.namedNetns {
		// VPP and Ze enter the namespace, and the kernel wants this for it.
		peer.Capabilities = append(peer.Capabilities, bgpCapabilitySysAdmin)
	}
	return peer
}

// run performs one command of the lab itself. A failure gives no verdict.
func (l *bgpLab) run(container string, argv ...string) error {
	if output, ok := l.containerText(container, argv...); !ok {
		return errors.New(joined(strings.Join(argv, " "), " in ", container, ": ", strings.TrimSpace(output)))
	}
	return nil
}

// ip runs several ip commands in one container.
func (l *bgpLab) ip(container string, commands ...string) error {
	for _, command := range commands {
		if err := l.run(container, append([]string{"ip"}, strings.Fields(command)...)...); err != nil {
			return err
		}
	}
	return nil
}

// configure runs VPP commands that answer nothing when they work.
func (l *bgpLab) configure(commands ...string) error {
	for _, command := range commands {
		output, ok := l.vppctl(l.vpp, command)
		if !ok {
			return errors.New(joined("VPP did not run ", command, ": ", strings.TrimSpace(output)))
		}
		// VPP answers a refused command with text and exit code 0.
		if output = strings.TrimSpace(output); output != "" {
			return errors.New(joined("VPP answered ", strconv.Quote(output), " to ", command))
		}
	}
	return nil
}

// output answers what one command wrote to its standard output.
func (l *bgpLab) output(container string, environ []interoplab.EnvironmentVariable, argv ...string) (string, error) {
	var stdout, stderr textbuf.Buffer
	_, err := l.Docker.ExecAttached(l.ctx, interoplab.ContainerExec{
		Container: container, Command: argv, Environment: environ,
		Stdout: &stdout, Stderr: &stderr, Timeout: vppctlTimeout,
	})
	if err != nil {
		return "", errors.New(joined(argv[0], ": ", err.Error(), " ", strings.TrimSpace(stderr.String())))
	}
	return stdout.String(), nil
}

// startManagedLab starts Ze supervising its bundled VPP (which runs
// ports.cli via startup-cli-file) and moves VPP's cables to FRR and host.
func (l *bgpLab) startManagedLab(config string) error {
	l.cleanManagedVPPSockets(l.vpp)
	if err := l.startZe(config); err != nil {
		return err
	}
	return l.connect()
}

// startLab starts VPP and connects its cables.
func (l *bgpLab) startLab() error {
	if err := l.openSocketLate(); err != nil {
		return err
	}
	if err := l.startVPPWithLog(); err != nil {
		return err
	}
	return l.connect()
}

func (l *bgpLab) startVPPWithLog() error {
	l.cliSock = vppLegacyCLISock
	cmd := []string{"sh", "-c", "exec vpp -c /run/vpp/startup.conf > /run/vpp/vpp.stderr 2>&1"}
	if err := l.Docker.ExecDetached(l.ctx, l.vpp, cmd, nil); err != nil {
		return errors.New("failed to start VPP inside the evidence container: " + err.Error())
	}
	if !waitForPath(filepath.Join(l.work, "api.sock"), l.SocketWait) {
		var tb textbuf.Buffer
		return errors.New(tb.Str("the VPP API socket did not appear: ").
			Str(strings.TrimSpace(l.containerLog(l.vpp))).String())
	}
	if !waitForPath(filepath.Join(l.work, "cli.sock"), l.SocketWait) {
		return errors.New("the VPP CLI socket did not appear")
	}
	return nil
}

func (l *bgpLab) appendVPPFailureLogs(msg string) string {
	var tb textbuf.Buffer
	tb.Str(msg)
	for _, p := range []string{vppManagedLogDir + "/vpp.log", "/run/vpp/vpp.stderr", "/run/vpp/vpp.log"} {
		if out, ok := l.containerText(l.vpp, "tail", "-n", "80", p); ok && strings.TrimSpace(out) != "" {
			tb.Str("\n--- ").Str(p).Str(" ---\n").Str(strings.TrimSpace(out))
		}
	}
	return tb.String()
}

// openSocketLate gives the API socket of the VPP that starts next its usual name
// once VPP has made its last port, so Ze never meets a VPP without its ports. The
// wait ends after a minute, and startVPP then reports the socket as missing.
func (l *bgpLab) openSocketLate() error {
	script := joined("n=0; until ip link show dev ", bgpSpareCable, " > /dev/null 2>&1; do n=$((n+1)); [ $n -lt 600 ] || exit 1; sleep 0.1; done; ",
		"ln -sf ", path.Base(bgpSocketEarly), " ", bgpSocket)
	if err := l.Docker.ExecDetached(l.ctx, l.vpp, []string{"sh", "-c", script}, nil); err != nil {
		return errors.New("the lab: wait for the ports of VPP: " + err.Error())
	}
	return nil
}

// connect moves the Linux end of each cable to the other end and gives both
// their addresses. It runs after each start of VPP, which makes new TAPs.
func (l *bgpLab) connect() error {
	if err := l.await("VPP makes its ports", func() string {
		if err := l.ip(l.vpp, "link show dev "+bgpSideCable); err != nil {
			return err.Error()
		}
		return ""
	}); err != nil {
		return labFault(err)
	}
	if err := l.moveCable(bgpPortCable, l.neighbor); err != nil {
		return err
	}
	if err := l.moveCable(bgpSideCable, l.host); err != nil {
		return err
	}
	if err := l.ip(l.neighbor,
		"addr replace "+bgpNeighbor4+"/24 dev "+bgpPortCable,
		"addr replace "+bgpNeighbor6+"/64 dev "+bgpPortCable+" nodad",
		"link set "+bgpPortCable+" up",
		"link add link "+bgpPortCable+" name "+bgpVLANCable+" type vlan id 100",
		"addr replace "+bgpNeighV4+"/24 dev "+bgpVLANCable,
		"addr replace "+bgpNeighV6+"/64 dev "+bgpVLANCable+" nodad",
		"link set "+bgpVLANCable+" up",
		"addr replace "+bgpLearnedPortIP+"/32 dev lo",
		"addr replace "+bgpLearnedVLANIP+"/32 dev lo",
		"addr replace "+bgpStaticIP+"/32 dev lo",
		"route replace "+bgpSideNet+" via "+bgpPort4,
		"route replace "+bgpSideNet6+" via "+bgpPort6,
	); err != nil {
		return err
	}
	return l.ip(l.host,
		"addr replace "+bgpHost4+"/24 dev "+bgpSideCable,
		"addr replace "+bgpHost6+"/64 dev "+bgpSideCable+" nodad",
		"link set "+bgpSideCable+" up",
		"route replace "+bgpOverWireguardNet6+" via "+bgpSide6,
		"route replace 198.18.0.0/15 via "+bgpSide4,
		"route replace "+bgpLearnedPort+" via "+bgpSide4,
		"route replace "+bgpLearnedVLAN+" via "+bgpSide4,
		"route replace "+bgpStatic+" via "+bgpSide4)
}

// labFault turns a wait for the lab's own work into a run error: what the lab
// could not do is no verdict on Ze.
func labFault(err error) error { return errors.New(joined("the lab: ", err.Error())) }

// moveCable moves a device from the network namespace of VPP to that of another
// container. The helper joins the network of the first and the processes of the
// second, so process 1 names the namespace to move to. It needs NET_ADMIN and no
// right on the host.
func (l *bgpLab) moveCable(device, container string) error {
	_, err := l.borrow(joined("move ", device, " to ", container), interoplab.OneShotContainer{
		Image: l.Image, Network: joined(bgpContainerNetwork, l.vpp),
		Arguments: []string{dockerPlatformFlag, l.Platform, "--pid", joined(bgpContainerNetwork, container), entrypointFlag, "ip"},
		Command:   []string{ipLink, ipSet, device, ipNetns, "1"},
	})
	return err
}

// borrow runs one command in a short-lived container that joins the network
// namespace of another one, for a tool that other one does not have. It answers
// what the command wrote. what names the work in the error.
func (l *bgpLab) borrow(what string, spec interoplab.OneShotContainer) (string, error) {
	spec.Arguments = append(spec.Arguments, "--cap-add", capabilityNetAdmin)
	spec.Timeout = vppctlTimeout
	result, err := l.Docker.RunOneShot(l.ctx, spec)
	if err != nil {
		return "", errors.New(joined(what, ": ", err.Error(), " ", strings.TrimSpace(result.Stderr)))
	}
	return result.Stdout, nil
}

// restartVPP ends VPP and starts it again with or without the Linux control
// plane plugins. Ze keeps running when it runs.
func (l *bgpLab) restartVPP(linuxCP bool) error {
	if err := l.run(l.vpp, "pkill", "-KILL", "-f", bgpVPPProcess); err != nil {
		return err
	}
	if err := l.await("VPP ends", func() string {
		if text, ok := l.containerText(l.vpp, "pgrep", "-f", bgpVPPProcess); ok {
			return joined("VPP still runs as process ", strings.TrimSpace(text))
		}
		return ""
	}); err != nil {
		return labFault(err)
	}
	// startVPP waits for the sockets, so those of the old VPP must go first.
	if err := l.run(l.vpp, "rm", "-f", bgpSocket, bgpSocketEarly, "/run/vpp/cli.sock", "/run/vpp/stats.sock"); err != nil {
		return err
	}
	if err := l.writeInput("startup.conf", bgpStartupConfig(linuxCP)); err != nil {
		return err
	}
	return l.startLab()
}

// startZe starts Ze on config, with a login for the questions of the proof.
func (l *bgpLab) startZe(config string) error {
	if l.login == "" {
		login, err := l.vppShowLogin(l.ze)
		if err != nil {
			return err
		}
		l.login = login
	}
	if err := l.writeConfig(l.work, bgpZeDirectory, config+l.login); err != nil {
		return err
	}
	// The address of an earlier Ze must not answer for this one.
	if err := l.run(l.ze, "rm", "-f", l.zeAddressFile()); err != nil {
		return err
	}
	daemon, seen, err := l.startEvidenceDaemonWithEnv(l.ze, bgpZeDirectory, 0,
		[]interoplab.EnvironmentVariable{{Name: vppSSHEphemeralEnv, Value: l.zeAddressFile()}})
	if err != nil {
		return &bgpUnmet{step: "Ze starts", pending: l.appendVPPFailureLogs(err.Error())}
	}
	l.daemon, l.seen = daemon, seen
	l.pass("Ze starts")
	return nil
}

func (l *bgpLab) zeAddressFile() string { return bgpAddressFile(bgpZeDirectory) }

// bgpAddressFile is where a Ze on that configuration directory writes the
// address its command line answers on.
func bgpAddressFile(directory string) string {
	return filepath.Join(zeRunDir, directory, "ssh.addr")
}

// commit replaces the configuration of the running Ze, which reloads it.
func (l *bgpLab) commit(config string) error {
	l.committed = l.seen.count()
	return l.reloadEvidenceConfig(l.ze, bgpZeDirectory, config+l.login, l.daemon)
}

// stopZe ends the running Ze, and keeps its last lines for a failure.
func (l *bgpLab) stopZe() {
	if l.daemon == nil {
		return
	}
	l.stopVPPProcess(l.daemon, l.seen)
	l.logTail = l.seen.tailLines()
	l.daemon = nil
}

// restartZe ends Ze and starts another on config, beside the running VPP.
func (l *bgpLab) restartZe(config string) error {
	l.stopZe()
	return l.startZe(config)
}

func (l *bgpLab) pass(step string) {
	l.done = append(l.done, joined("ok: ", step))
	l.note(joined(l.one.feature, ": ", step))
}
