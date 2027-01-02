//go:build integration && linux

// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- a group starts when the commit has ended
// Related: vppvrrp_enters_vpp_integration_linux_test.go -- the move the other way, which shares these helpers
// Related: vppifacestandalone.go -- the lab: a container with Ze and its VPP, and the container of a host

package testdeployment

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
	lepath "github.com/ze-software/ze/internal/le/le/path"
)

const (
	vrrpMoveConfigFile = "vrrp-move"
	// vrrpMoveHostPort is the other end of the cable of the card, in the container of a host.
	vrrpMoveHostPort = "host0"
	// vrrpMoveOtherCard is a Linux name that no configuration holds: `mac match` finds the card.
	vrrpMoveOtherCard = "enp3s0"
	// vrrpMoveCardMAC is the address of the card in VPP and in Linux.
	vrrpMoveCardMAC  = "02:00:00:5e:30:07"
	vrrpMoveByMAC    = "        mac { match " + vrrpMoveCardMAC + "; }\n"
	vrrpMoveCardIP   = "192.0.2.251"
	vrrpMoveCardCIDR = vrrpMoveCardIP + "/24"
	vrrpMoveVirtual  = "192.0.2.1"
	// vrrpMoveVMAC is the virtual MAC address of VRID 10 (RFC 9568 Section 7.3).
	vrrpMoveVMAC = "00:00:5e:00:01:0a"
)

// vrrpMoveConfig is `lan` with the group `gateway`, in VPP or on the kernel. selector is the
// line that finds the card, and is empty when the card has the name of the interface.
func vrrpMoveConfig(inVPP bool, selector string) string {
	var tb textbuf.Buffer
	backend := "kernel"
	if inVPP {
		backend = "vpp"
		tb.Str(vppManagedBlock(standalonePortsCLI, false, true, true))
	}
	return tb.Str("interface {\n    backend ").Str(backend).Str(";\n    ethernet lan {\n").Str(selector).Str(`        unit 0 {
            ipv4 {
                address [ `).Str(vrrpMoveCardCIDR).Str(` ];
                vrrp {
                    group gateway {
                        vrid 10;
                        virtual-address [ `).Str(vrrpMoveVirtual).Str(` ];
                        advertise-interval-milliseconds 1000;
                        checksum rfc5798-compatible;
                    }
                }
            }
        }
    }
}
`).String()
}

// TestVRRPFollowsTheCardBackToLinux runs the real ze with its own VPP and a VRRP group in
// that VPP. One commit removes the vpp block and moves the interfaces to the kernel. The
// group then has to run on the card in Linux, and the test makes no second commit.
//
// VPP drives the card through AF_PACKET, because a container has no PCI card to give away.
// Linux therefore sees the card the whole time. That a driver is bound back to a PCI card is
// not proven here.
//
// VALIDATES: spec-vrrp-follows-a-commit AC-7: after the commit the kernel has one device with
// the virtual MAC address, on the card, with the virtual address, and a host on the network
// gets the advertisements of the group.
// PREVENTS: a group that ends with VPP and does not run until a later commit.
func TestVRRPFollowsTheCardBackToLinux(t *testing.T) {
	proveVRRPMove(t, newVRRPMoveRun(t), "vrrp-leaves-vpp", (*standaloneLab).proveVRRPLeavesVPP)
}

// newVRRPMoveRun builds the daemon and loads the image, once for a test.
func newVRRPMoveRun(t *testing.T) *vppIface {
	t.Helper()
	root, err := lepath.Root()
	if err != nil {
		t.Fatal(err)
	}
	v := newVPPIface(root)
	v.ctx = t.Context()
	// A commit that adds VPP also starts it, so a wait gets the time of a first start.
	v.ScenarioWait = vppManagedReadyWait
	if err := v.Docker.Probe(v.ctx); err != nil {
		t.Fatalf("docker is required for %s: %v", t.Name(), err)
	}
	if err := v.prepareDaemon(); err != nil {
		t.Fatal(err)
	}
	return v
}

// proveVRRPMove runs prove in a lab of its own, and fails the test with what ze said.
func proveVRRPMove(t *testing.T, v *vppIface, feature string, prove func(*standaloneLab) error) {
	t.Helper()
	work, err := scratchDir(v.Tree, "vpp-vrrp-move-")
	if err != nil {
		t.Fatal(err)
	}
	result, err := v.proveStandaloneScenario(&standaloneScenario{
		feature: feature,
		// VRRP writes ARP settings of the card.
		writable: true,
		proven:   "the group moved with one commit",
		missing:  "the group did not move with one commit",
		prove:    prove,
	}, filepath.Join(work, feature))
	if err != nil {
		t.Fatal(err)
	}
	if err := v.checkDaemonsStopped(); err != nil {
		t.Error(err)
	}
	if result.Outcome != OutcomePass {
		t.Fatalf("%s:\n%s\nze:\n%s", result.Detail,
			strings.Join(result.Evidence, "\n"), strings.Join(result.LogTail, "\n"))
	}
}

func (l *standaloneLab) proveVRRPLeavesVPP() error {
	if err := l.cableCard(vrrpMoveOtherCard); err != nil {
		return err
	}
	if err := l.startVRRP(vrrpMoveConfig(true, vrrpMoveByMAC)); err != nil {
		return err
	}
	if err := l.awaitCondition("the group runs in VPP", l.vrrpRunsInVPP); err != nil {
		return err
	}
	l.pass("the group runs in VPP, and Linux has neither its MAC address nor its address")

	if err := l.reloadZe(vrrpMoveConfigFile, vrrpMoveConfig(false, vrrpMoveByMAC)); err != nil {
		return err
	}
	return l.awaitVRRPInLinux(vrrpMoveOtherCard)
}

// cableCard connects the card, which Linux calls card, to the host, and writes the commands
// by which a VPP that starts takes it. more follows those commands.
func (l *standaloneLab) cableCard(card string, more ...string) error {
	if err := l.createVethToPeer(card, vrrpMoveHostPort, l.peerA); err != nil {
		return err
	}
	for _, argv := range [][]string{
		{"ip", ipLink, ipSet, ipDev, card, "down"},
		{"ip", ipLink, ipSet, ipDev, card, "address", vrrpMoveCardMAC},
		{"ip", ipLink, ipSet, ipDev, card, "up"},
	} {
		if err := l.run(l.vpp, argv...); err != nil {
			return err
		}
	}
	return l.writePortsCLI(append([]string{
		joined("create host-interface name ", card, " hw-addr ", vrrpMoveCardMAC),
		joined("set interface state host-", card, " up"),
	}, more...)...)
}

func (l *standaloneLab) startVRRP(config string) error {
	return l.startZeWithEnv(vrrpMoveConfigFile, config,
		interoplab.EnvironmentVariable{Name: "ZE_LOG_VRRP", Value: zeLogInfo})
}

// awaitVRRPInLinux waits until no VPP runs and the group is Active on card.
func (l *standaloneLab) awaitVRRPInLinux(card string) error {
	if err := l.awaitCondition("no VPP runs and the card has its address in Linux",
		func() (string, error) { return l.cardIsInLinux(card), nil }); err != nil {
		return err
	}
	if err := l.awaitCondition("the group runs on the card in Linux",
		func() (string, error) { return l.vrrpRunsOnTheCard(card), nil }); err != nil {
		return err
	}
	l.pass(joined("no VPP runs, and the group runs on ", card, " in Linux"))
	return nil
}

// vrrpRunsInVPP answers what is missing for a group that runs in VPP and has left Linux.
//
// Linux is read first: an advertisement that comes while it has no device with the virtual
// MAC address is from VPP. It is read again after it.
func (l *standaloneLab) vrrpRunsInVPP() (string, error) {
	if pending := l.groupLeftInLinux(); pending != "" {
		return pending, nil
	}
	processes, pending := l.vppProcesses()
	if pending != "" {
		return pending, nil
	}
	// This also shows that the name by which cardIsInLinux looks for VPP is right.
	if processes == "" {
		return "no VPP process runs", nil
	}
	if pending := l.hostHearsTheGroup(); pending != "" {
		return pending, nil
	}
	return l.groupLeftInLinux(), nil
}

// groupLeftInLinux answers what Linux still has of the group, and nothing when it has none.
func (l *standaloneLab) groupLeftInLinux() string {
	devices, pending := l.devicesWithVirtualMAC()
	if pending != "" {
		return pending
	}
	if len(devices) != 0 {
		return joined("Linux has the virtual MAC address: ", strings.Join(devices, "; "))
	}
	out, ok := l.containerText(l.vpp, "ip", "-o", "-4", ipAddr, ipShow, "to", vrrpMoveVirtual+"/32")
	if !ok {
		return joined("ip address failed: ", strings.TrimSpace(out))
	}
	if out = strings.TrimSpace(out); out != "" {
		return joined("Linux has the virtual address: ", out)
	}
	return ""
}

// cardIsInLinux answers what is missing for a card that Ze runs on the kernel, with no VPP.
func (l *standaloneLab) cardIsInLinux(card string) string {
	processes, pending := l.vppProcesses()
	if pending != "" {
		return pending
	}
	if processes != "" {
		return joined("VPP runs as process ", processes)
	}
	return l.addressPending(card, vrrpMoveCardIP)
}

// vrrpRunsOnTheCard answers what is missing for a group that is Active on the card. Only an
// Active group has the virtual address on its device, and only such a group advertises.
func (l *standaloneLab) vrrpRunsOnTheCard(card string) string {
	devices, pending := l.devicesWithVirtualMAC()
	if pending != "" {
		return pending
	}
	if len(devices) != 1 {
		return joined("want one Linux device with the virtual MAC address, and found: ", strings.Join(devices, "; "))
	}
	// "7: zv4-3-10@enp3s0: <BROADCAST,...": the name of the device, and the card under it.
	fields := strings.Fields(devices[0])
	if len(fields) < 2 {
		return joined("ip answered a line with no device: ", devices[0])
	}
	device, parent, _ := strings.Cut(strings.TrimSuffix(fields[1], ":"), "@")
	if parent != card {
		return joined("the virtual device is not on ", card, ": ", devices[0])
	}
	if pending := l.addressPending(device, vrrpMoveVirtual); pending != "" {
		return pending
	}
	return l.hostHearsTheGroup()
}

// hostHearsTheGroup waits on the host for one advertisement of the group, sent from the
// virtual MAC address and the address of the card. It answers what tcpdump said without one.
func (l *standaloneLab) hostHearsTheGroup() string {
	filter := joined("ip proto 112 and ether src ", vrrpMoveVMAC, " and src host ", vrrpMoveCardIP)
	out, ok := l.containerText(l.peerA, "timeout", "5", tcpdumpProgram, "--immediate-mode", "-Z", "root",
		"-e", "-nn", "-c", "1", "-i", vrrpMoveHostPort, filter)
	if ok {
		return ""
	}
	return joined("the host got no advertisement of the group: ", strings.TrimSpace(out))
}

// vppProcesses answers the numbers of the VPP processes, and pending when it could not look.
func (l *standaloneLab) vppProcesses() (processes, pending string) {
	// pgrep exits 1 when nothing matches, and above 1 when it fails.
	out, ok := l.containerText(l.vpp, "sh", runScript, `pgrep -x vpp_main || [ $? -eq 1 ]`)
	if !ok {
		return "", joined("pgrep failed: ", strings.TrimSpace(out))
	}
	return strings.Join(strings.Fields(out), " "), ""
}

// devicesWithVirtualMAC answers the line of ip for each Linux device that has the virtual MAC
// address, and pending when ip failed.
func (l *standaloneLab) devicesWithVirtualMAC() (devices []string, pending string) {
	out, ok := l.containerText(l.vpp, "ip", "-o", ipLink, ipShow)
	if !ok {
		return nil, joined("ip link failed: ", strings.TrimSpace(out))
	}
	for line := range strings.Lines(out) {
		if strings.Contains(line, "link/ether "+vrrpMoveVMAC) {
			devices = append(devices, strings.TrimSpace(line))
		}
	}
	return devices, ""
}

// addressPending answers what is missing until the Linux device has the IPv4 address.
func (l *standaloneLab) addressPending(device, address string) string {
	out, ok := l.containerText(l.vpp, "ip", "-o", "-4", ipAddr, ipShow, ipDev, device, "to", address+"/32")
	if !ok {
		return joined("ip address failed for ", device, ": ", strings.TrimSpace(out))
	}
	if strings.TrimSpace(out) == "" {
		return joined(device, " does not have ", address)
	}
	return ""
}
