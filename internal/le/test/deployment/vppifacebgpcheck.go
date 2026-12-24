// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the scenarios that wait for these states
// Related: vppifacebgplab.go -- the commands these states are read with
// Related: vppifacebgpread.go -- the readers of the answers
// Related: vppifacebgpproofs.go -- the steps that wait for these states

package testdeployment

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

// bgpWait bounds each wait for a state. It covers a BGP session that comes back
// after a restart: a hold time of 9 seconds, the connect retry of Ze and the
// start of VPP.
const bgpWait = 90 * time.Second

// The traffic of a check. Its size is far above what BGP and neighbor discovery
// send while a check runs, and a WireGuard tunnel, whose MTU is 1420, takes each
// packet whole.
const (
	bgpPingCount = 5
	bgpPingSize  = 1000
)

// bgpState answers what is still wrong, and nothing when the state is reached.
type bgpState func() string

// bgpStep is one claim of a scenario: an action, then the states it must reach.
type bgpStep struct {
	name   string
	act    func() error
	states []bgpState
}

// prove performs the steps in order and stops at the first that fails.
func (l *bgpLab) prove(steps ...bgpStep) error {
	for _, step := range steps {
		if step.act != nil {
			if err := step.act(); err != nil {
				return err
			}
		}
		if err := l.await(step.name, step.states...); err != nil {
			return err
		}
	}
	return nil
}

// await asks until every state is reached in one round. What is still wrong
// becomes the evidence when the bound passes.
func (l *bgpLab) await(step string, states ...bgpState) error {
	deadline := time.Now().Add(bgpWait)
	for {
		last := firstPending(states)
		if err := l.ctx.Err(); err != nil {
			return err
		}
		if last == "" {
			l.pass(step)
			return nil
		}
		if l.daemon != nil && l.daemon.exited() {
			return &bgpUnmet{step: step, pending: joined("Ze ended. Before that: ", last)}
		}
		if !time.Now().Before(deadline) {
			return &bgpUnmet{step: step, pending: last}
		}
		select {
		case <-l.ctx.Done():
			return l.ctx.Err()
		case <-time.After(vppQueryPoll):
		}
	}
}

func firstPending(states []bgpState) string {
	for _, state := range states {
		if pending := state(); pending != "" {
			return pending
		}
	}
	return ""
}

func (l *bgpLab) links() (map[string]linuxLink, error) {
	output, err := l.linux("ip", "-j", ipAddr, ipShow)
	if err != nil {
		return nil, err
	}
	return decodeLinuxLinks(output)
}

// linux runs a command where the Linux devices of VPP are, and answers what it
// wrote.
func (l *bgpLab) linux(argv ...string) (string, error) {
	if l.netns != "" {
		argv = append([]string{"nsenter", joined("--net=", bgpNetnsDirectory, l.netns), "--"}, argv...)
	}
	return l.output(l.ze, nil, argv...)
}

// linuxHolds wants a device with these addresses where Ze runs.
func (l *bgpLab) linuxHolds(device string, addresses ...string) bgpState {
	return func() string {
		links, err := l.links()
		if err != nil {
			return err.Error()
		}
		link, ok := links[device]
		if !ok {
			return joined("Linux has no device ", device)
		}
		for _, address := range addresses {
			if !link.holds(address) {
				return joined("the Linux device ", device, " does not hold ", address)
			}
		}
		return ""
	}
}

// linuxHoldsOnly also refuses an address beyond these and the link-local one.
func (l *bgpLab) linuxHoldsOnly(device string, addresses ...string) bgpState {
	holds := l.linuxHolds(device, addresses...)
	return func() string {
		if pending := holds(); pending != "" {
			return pending
		}
		links, err := l.links()
		if err != nil {
			return err.Error()
		}
		// The scope of an address that is valid on its own link only.
		const linkLocal = "link"
		for _, one := range links[device].Addresses {
			address := joined(one.Local, "/", strconv.Itoa(one.Length))
			if one.Scope != linkLocal && !slices.Contains(addresses, address) {
				return joined("the Linux device ", device, " also holds ", address)
			}
		}
		return ""
	}
}

// linuxLacks wants none of the devices where Ze runs.
func (l *bgpLab) linuxLacks(devices ...string) bgpState {
	return func() string {
		links, err := l.links()
		if err != nil {
			return err.Error()
		}
		for _, device := range devices {
			if _, ok := links[device]; ok {
				return joined("Linux has a device ", device)
			}
		}
		return ""
	}
}

// linuxKeeps records the devices now and answers the state in which each is the
// same one, with the same link state and addresses.
func (l *bgpLab) linuxKeeps(devices ...string) (bgpState, error) {
	before, err := l.links()
	if err != nil {
		return nil, err
	}
	return func() string {
		after, err := l.links()
		if err != nil {
			return err.Error()
		}
		for _, device := range devices {
			was, now := before[device], after[device]
			if was.Index == 0 {
				return joined("Linux had no device ", device, " to keep")
			}
			if now.Index != was.Index {
				return joined("the Linux device ", device, " had the index ", strconv.Itoa(was.Index),
					" and now ", strconv.Itoa(now.Index))
			}
			if !slices.Equal(now.Flags, was.Flags) {
				return joined("the link state of the Linux device ", device, " was ", strings.Join(was.Flags, ","),
					" and is now ", strings.Join(now.Flags, ","))
			}
			if !slices.Equal(now.Addresses, was.Addresses) {
				return joined("the addresses of the Linux device ", device, " changed")
			}
		}
		return ""
	}, nil
}

// paired wants the interface in VPP, with or without a pair.
func (l *bgpLab) paired(name string, want bool) bgpState {
	return func() string {
		view, err := l.readDeleteView(l.vpp)
		if err != nil {
			return err.Error()
		}
		if _, ok := view.index[name]; !ok {
			return joined("VPP has no interface ", name)
		}
		for linux, pair := range view.pairs {
			if pair.phy != name {
				continue
			}
			if want {
				return ""
			}
			return joined("VPP has the pair ", linux, " on ", name)
		}
		if want {
			return joined("VPP has no pair on ", name)
		}
		return ""
	}
}

// vppLacks wants no such interface in VPP.
func (l *bgpLab) vppLacks(name string) bgpState {
	return func() string {
		view, err := l.readDeleteView(l.vpp)
		if err != nil {
			return err.Error()
		}
		if _, ok := view.index[name]; ok {
			return joined("VPP has an interface ", name)
		}
		return ""
	}
}

// refused wants Ze to have answered the last commit with a line that names the
// word. A state that did not change proves nothing before that answer. Once
// seen, the answer stays seen: more lines can push it out of the tail.
func (l *bgpLab) refused(word string) bgpState {
	seen := false
	return func() string {
		lines := l.seen.tailLines()
		lines = lines[max(0, len(lines)-(l.seen.count()-l.committed)):]
		seen = seen || strings.Contains(strings.Join(lines, "\n"), word)
		if !seen {
			return joined("Ze did not answer the commit with a line that names ", word)
		}
		return ""
	}
}

// established wants every session up, as FRR sees it.
func (l *bgpLab) established(peers ...bgpPeer) bgpState {
	return func() string {
		output, err := l.output(l.neighbor, nil, "vtysh", "-c", "show bgp neighbors json")
		if err != nil {
			return err.Error()
		}
		states, err := decodeFRRStates(output)
		if err != nil {
			return err.Error()
		}
		for _, peer := range peers {
			if state := states[peer.local]; state != "Established" {
				return joined("FRR has the session with ", peer.local, " in the state ", strconv.Quote(state))
			}
		}
		return ""
	}
}

// announce has FRR announce the prefix of the port session, or withdraw it.
func (l *bgpLab) announce(on bool) error {
	network := "network " + bgpLearnedPort
	if !on {
		network = "no " + network
	}
	return l.run(l.neighbor, "vtysh", "-c", "configure terminal", "-c", "router bgp 65002",
		"-c", "address-family ipv4 unicast", "-c", network)
}

// fib answers what the main table of VPP has for prefix. Without a table VPP
// lists the prefix in every one.
func (l *bgpLab) fib(prefix string) (string, error) {
	command := vppShowIPFIBCommand
	if strings.Contains(prefix, ":") {
		command = "show ip6 fib"
	}
	output, ok := l.vppctl(l.vpp, joined(command, " table 0 ", prefix))
	if !ok {
		return "", errors.New(joined("VPP does not list ", prefix, ": ", strings.TrimSpace(output)))
	}
	return output, nil
}

// routeWins wants VPP to forward the prefix by a route of this source.
func (l *bgpLab) routeWins(prefix, source string) bgpState {
	return func() string {
		output, err := l.fib(prefix)
		if err != nil {
			return err.Error()
		}
		if winner := vppFIBWinner(output, prefix); winner != source {
			return joined("VPP forwards ", prefix, " by a route of ", strconv.Quote(winner), ", want ", source)
		}
		return ""
	}
}

// routeHeld wants VPP to hold a route of this source, or not to when held is
// false, whichever route wins.
func (l *bgpLab) routeHeld(prefix, source string, held bool) bgpState {
	return func() string {
		output, err := l.fib(prefix)
		if err != nil {
			return err.Error()
		}
		if _, found := vppFIBSourceNextHops(output, prefix, source); found == held {
			return ""
		}
		if held {
			return joined("VPP holds no route of ", source, " for ", prefix)
		}
		return joined("VPP holds a route of ", source, " for ", prefix)
	}
}

// ping sends the packets of a check and answers what ping printed. A ping that
// printed no result did not run.
func (l *bgpLab) ping(container string, argv ...string) (string, error) {
	command := append([]string{pingProgram, "-c", strconv.Itoa(bgpPingCount), "-s", strconv.Itoa(bgpPingSize), "-W", "2"}, argv...)
	output, _ := l.containerText(container, command...)
	if !strings.Contains(output, "packet loss") {
		return "", errors.New(joined(strings.Join(command, " "), " did not run: ", strings.TrimSpace(output)))
	}
	return output, nil
}

// forwards wants the packets of the host to cross VPP and come back.
func (l *bgpLab) forwards(address string) bgpState { return l.pingLoses(address, " 0% packet loss") }

// drops wants no packet of the host to come back.
func (l *bgpLab) drops(address string) bgpState { return l.pingLoses(address, " 100% packet loss") }

func (l *bgpLab) pingLoses(address, want string) bgpState {
	return func() string {
		output, err := l.ping(l.host, address)
		if err != nil {
			return err.Error()
		}
		if !strings.Contains(output, want) {
			return joined("packets of the host to ", address, ": want", want, ", got ", strings.TrimSpace(output))
		}
		return ""
	}
}

// bgpCounter is a number the kernel keeps in one container. key is the word
// before it in a file of several. With no container, it is one of the namespace
// that holds the Linux devices of VPP.
type bgpCounter struct {
	container string
	file      string
	key       string
}

// encapsulated counts the bytes FRR received in IPv6 packets.
func (l *bgpLab) encapsulated() bgpCounter {
	return bgpCounter{container: l.neighbor, file: bgpIPv6Counters, key: "Ip6InOctets"}
}

// bgpIPv6Counters is the file of the IPv6 counters of a network namespace.
const bgpIPv6Counters = "/proc/net/snmp6"

// received counts the bytes a device of the container received.
func received(container, device string) bgpCounter {
	return bgpCounter{container: container, file: joined("/sys/class/net/", device, "/statistics/rx_bytes")}
}

func (l *bgpLab) read(counter bgpCounter) (uint64, error) {
	command := []string{"cat", counter.file}
	var output string
	var err error
	if counter.container == "" {
		output, err = l.linux(command...)
	} else {
		output, err = l.output(counter.container, nil, command...)
	}
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(output)
	at := 0
	if counter.key != "" {
		at = slices.Index(fields, counter.key) + 1
		if at == 0 {
			return 0, errors.New(joined(counter.file, " has no ", counter.key))
		}
	}
	if at >= len(fields) {
		return 0, errors.New(joined(counter.file, " has no number"))
	}
	return strconv.ParseUint(fields[at], 10, 64)
}

// counts wants the packets that ping sends with argv to raise the counter by
// their size, or not to when through is false. It does not ask for an answer.
func (l *bgpLab) counts(counter bgpCounter, through bool, from string, argv ...string) bgpState {
	return l.countsWhile(counter, through, joined(from, " to ", strings.Join(argv, " ")), func() error {
		_, err := l.ping(from, argv...)
		return err
	})
}

// ospfSender sends as many bytes as a ping of a check does, in packets of OSPF.
// VPP answers an echo request to a group on its own, so a ping says nothing
// about what reaches Linux.
const ospfSender = `import socket, sys
s = socket.socket(socket.AF_INET, socket.SOCK_RAW, 89)
s.setsockopt(socket.SOL_SOCKET, socket.SO_BINDTODEVICE, sys.argv[1].encode())
for _ in range(int(sys.argv[3])):
    s.sendto(bytes(int(sys.argv[4])), (sys.argv[2], 0))
`

// countsOSPF wants the packets of OSPF that the FRR container sends to group
// out of device to raise the counter by their size.
func (l *bgpLab) countsOSPF(counter bgpCounter, device, group string) bgpState {
	return l.countsWhile(counter, true, joined(l.neighbor, " to ", group), func() error {
		output, ok := l.containerText(l.neighbor, "python3", "-c", ospfSender, device, group,
			strconv.Itoa(bgpPingCount), strconv.Itoa(bgpPingSize))
		if !ok {
			return errors.New(joined("the OSPF packets were not sent: ", strings.TrimSpace(output)))
		}
		return nil
	})
}

// countsWhile wants send, which puts out bgpPingCount*bgpPingSize bytes on path,
// to raise the counter by that much, or not to when through is false.
func (l *bgpLab) countsWhile(counter bgpCounter, through bool, path string, send func() error) bgpState {
	return func() string {
		before, err := l.read(counter)
		if err != nil {
			return err.Error()
		}
		if err := send(); err != nil {
			return err.Error()
		}
		after, err := l.read(counter)
		if err != nil {
			return err.Error()
		}
		// A device that was made again in between starts at zero.
		if after < before {
			return joined(counter.file, " started again")
		}
		if (after-before >= bgpPingCount*bgpPingSize) == through {
			return ""
		}
		var tb textbuf.Buffer
		return tb.Str(counter.file).Byte(' ').Str(counter.key).Str(" rose by ").Uint(after - before).
			Str(" bytes while ").Int(bgpPingCount * bgpPingSize).Str(" went from ").Str(path).String()
	}
}

// leavesByVLAN wants the packets of the host to reach FRR by the VLAN, or by
// the untagged port when vlan is false.
func (l *bgpLab) leavesByVLAN(address string, vlan bool) bgpState {
	return l.counts(received(l.neighbor, bgpVLANCable), vlan, l.host, address)
}

// findings asks the running Ze for its findings of one code.
func (l *bgpLab) findings(code string) ([]zeDiagnostic, error) {
	output, err := l.ask(l.ze, bgpZeDirectory, "show doctor | json")
	if err != nil {
		return nil, err
	}
	return decodeFindings(output, code)
}

// ask gives one command to the Ze that runs in the container on that
// configuration directory, and answers what it printed.
func (l *bgpLab) ask(container, directory, command string) (string, error) {
	host, port, err := l.awaitContainerAddress(container, bgpAddressFile(directory), vppQueryWait)
	if err != nil {
		return "", err
	}
	return l.output(container, []interoplab.EnvironmentVariable{
		{Name: "ZE_SSH_HOST", Value: host},
		{Name: "ZE_SSH_PORT", Value: port},
		{Name: "ZE_SSH_USERNAME", Value: vppShowUser},
		{Name: "ZE_SSH_PASSWORD", Value: vppShowCredential},
		{Name: zeConfigDirVariable, Value: filepath.Join(zeRunDir, directory)},
	}, l.daemonBinary(), "cli", "-c", command)
}

// reports wants one finding like want about the subject, which names the words.
func (l *bgpLab) reports(want zeDiagnostic, subject string, words ...string) bgpState {
	return func() string {
		found, err := l.findings(want.Code)
		if err != nil {
			return err.Error()
		}
		return findingLacks(found, &want, subject, words...)
	}
}

// silent wants no finding of any of the codes.
func (l *bgpLab) silent(codes ...string) bgpState {
	return func() string {
		for _, code := range codes {
			found, err := l.findings(code)
			if err != nil {
				return err.Error()
			}
			if len(found) > 0 {
				return joined("Ze reports ", code, ": ", found[0].Message)
			}
		}
		return ""
	}
}
