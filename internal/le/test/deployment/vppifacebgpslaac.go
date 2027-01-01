// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the table that names this proof

package testdeployment

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// bgpVLANVPP is the VPP sub-interface paired to port0.100.
	bgpVLANVPP = bgpPortVPP + ".100"

	// Distinct /64 SLAAC prefixes advertised by FRR on each link so learned
	// SLAAC addresses are unmistakable from static addresses.
	bgpSLAACPrefixPort    = "2001:db8:a1::/64"
	bgpSLAACPrefixVLAN    = "2001:db8:a2::/64"
	bgpSLAACPrefixCtl     = "2001:db8:a3::/64"
	bgpSLAACPrefixCtlVLAN = "2001:db8:a4::/64"

	// Same-container kernel control veth pair (ctl0 in FRR, ctl1 in Ze).
	bgpSLAACCtlFRR      = "ctl0"
	bgpSLAACCtlFRRVLAN  = "ctl0.100"
	bgpSLAACCtlZe       = "ctl1"
	bgpSLAACCtlZeVLAN   = "ctl1.100"
	bgpSLAACCtlFRR6     = "2001:db8:87::9/64"
	bgpSLAACCtlFRRVLAN6 = "2001:db8:89::9/64"

	// SNMP6 keys and VPP error node checked during the SLAAC measurement.
	snmp6Icmp6InRAs     = "Icmp6InRouterAdvertisements"
	snmp6Icmp6OutRAs    = "Icmp6OutRouterAdvertisements"
	vppNodeIP6ICMPInput = "ip6-icmp-input"

	// Minimum counter deltas required during the Phase A observation window.
	slaacMinFRRRADelta   = 4
	slaacMinVPPRADelta   = 4
	slaacMinVLANRxDelta  = 2
	slaacTraceLineBudget = 60
)

// bgpSLAACFRRConfig appends distinct SLAAC prefix advertisements on the VPP
// parent port, VPP VLAN 100 sub-interface, and same-container kernel controls.
const bgpSLAACFRRConfig = `!
interface cable0
 no ipv6 nd suppress-ra
 ipv6 nd ra-interval 3
 ipv6 nd prefix ` + bgpSLAACPrefixPort + `
!
interface cable0.100
 no ipv6 nd suppress-ra
 ipv6 nd ra-interval 3
 ipv6 nd prefix ` + bgpSLAACPrefixVLAN + `
!
interface ` + bgpSLAACCtlFRR + `
 no ipv6 nd suppress-ra
 ipv6 nd ra-interval 3
 ipv6 nd prefix ` + bgpSLAACPrefixCtl + `
!
interface ` + bgpSLAACCtlFRRVLAN + `
 no ipv6 nd suppress-ra
 ipv6 nd ra-interval 3
 ipv6 nd prefix ` + bgpSLAACPrefixCtlVLAN + `
!
`

var (
	// errVPPRACountMissing indicates VPP printed a valid `show errors` table
	// with no `ip6-icmp-input` router advertisements received row yet.
	errVPPRACountMissing = errors.New("VPP show errors table has no router advertisements received row")
	// errVPPRxPacketsMissing indicates VPP listed the interface in `show interface`
	// with no `rx packets` counter row yet.
	errVPPRxPacketsMissing = errors.New("VPP show interface has no rx packets counter")
)

// parseVPPRACount parses VPP `show errors` output for the `ip6-icmp-input`
// "router advertisements received" count, summing separate worker-thread rows
// when present. Missing or non-numeric counts return an error.
func parseVPPRACount(showErrorsOutput string) (uint64, error) {
	hasHeader := false
	found := false
	var total uint64
	for line := range strings.SplitSeq(showErrorsOutput, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if slices.Equal(fields, []string{"Count", "Node", "Reason", "Severity"}) {
			hasHeader = true
			continue
		}
		if !strings.Contains(line, bgpAdvertsSeen) {
			continue
		}
		if len(fields) < 5 {
			return 0, errors.New(joined("VPP show errors RA line is incomplete: ", strings.TrimSpace(line)))
		}
		if fields[1] != vppNodeIP6ICMPInput {
			continue
		}
		count, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse VPP RA count %q: %w", fields[0], err)
		}
		total += count
		found = true
	}
	if found {
		return total, nil
	}
	if hasHeader {
		return 0, errVPPRACountMissing
	}
	return 0, errors.New("VPP show errors output is missing router advertisements received")
}

// parseSNMP6Counter parses `/proc/net/snmp6` for the named counter key,
// returning an error when the key is missing or its value is non-numeric.
func parseSNMP6Counter(snmp6Output, key string) (uint64, error) {
	if key == "" {
		return 0, errors.New("snmp6 counter key is empty")
	}
	for line := range strings.SplitSeq(snmp6Output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if fields[0] != key {
			continue
		}
		if len(fields) != 2 {
			return 0, errors.New(joined("/proc/net/snmp6 line for ", key, " is malformed: ", strings.TrimSpace(line)))
		}
		count, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse /proc/net/snmp6 %s value %q: %w", key, fields[1], err)
		}
		return count, nil
	}
	return 0, errors.New(joined("/proc/net/snmp6 has no key ", key))
}

// parseVPPInterfaceRxPackets parses VPP `show interface <ifName>` output for
// the `rx packets <N>` counter of ifName, returning an error when the interface
// or counter is missing or non-numeric.
func parseVPPInterfaceRxPackets(showIntfOutput, ifName string) (uint64, error) {
	count, err := parseVPPInterfacePackets(showIntfOutput, ifName, "rx")
	if errors.Is(err, errVPPPacketsMissing) {
		return 0, fmt.Errorf("%w: %s", errVPPRxPacketsMissing, ifName)
	}
	return count, err
}

// errVPPPacketsMissing says that VPP printed no row for a packet counter, which is
// how it shows a counter of zero.
var errVPPPacketsMissing = errors.New("VPP show interface has no such packets counter")

// parseVPPInterfacePackets reads the packet counter of ifName in a direction, rx or
// tx, from the output of `show interface`.
func parseVPPInterfacePackets(showIntfOutput, ifName, direction string) (uint64, error) {
	if ifName == "" {
		return 0, errors.New("VPP interface name is empty")
	}
	foundInterface := false
	inInterface := false
	for line := range strings.SplitSeq(showIntfOutput, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if isVPPInterfaceHeader(fields) {
			continue
		}
		startsAtCol0 := line[0] != ' ' && line[0] != '\t'
		if startsAtCol0 {
			if fields[0] != ifName {
				inInterface = false
				continue
			}
			foundInterface = true
			inInterface = true
		}
		if !inInterface {
			continue
		}
		searchFields := fields
		if startsAtCol0 {
			if len(fields) <= 4 {
				continue
			}
			searchFields = fields[4:]
		}
		count, matched, err := parseVPPPacketsFields(searchFields, ifName, direction)
		if err != nil {
			return 0, err
		}
		if matched {
			return count, nil
		}
	}
	if !foundInterface {
		return 0, errors.New(joined("VPP show interface output does not list ", ifName))
	}
	return 0, fmt.Errorf("%w: %s %s", errVPPPacketsMissing, ifName, direction)
}

// vppNameColumn heads the first column of a table that VPP prints.
const vppNameColumn = "Name"

func isVPPInterfaceHeader(fields []string) bool {
	return len(fields) >= 2 && fields[0] == vppNameColumn && fields[1] == "Idx"
}

func parseVPPPacketsFields(fields []string, ifName, direction string) (uint64, bool, error) {
	if len(fields) < 2 {
		return 0, false, nil
	}
	if fields[0] != direction {
		return 0, false, nil
	}
	if fields[1] != "packets" {
		return 0, false, nil
	}
	if len(fields) < 3 {
		return 0, false, errors.New(joined("VPP show interface ", ifName, " ", direction, " packets has no count"))
	}
	count, err := strconv.ParseUint(fields[2], 10, 64)
	if err != nil {
		return 0, false, fmt.Errorf("parse VPP %s %s packets %q: %w", ifName, direction, fields[2], err)
	}
	return count, true, nil
}

// linuxLinkAddrInPrefix returns the first non-link-local IPv6 address on link
// contained in prefix as "addr/len", or ("", false) when none matches.
func linuxLinkAddrInPrefix(link linuxLink, prefix netip.Prefix) (string, bool) {
	if !prefix.IsValid() {
		return "", false
	}
	if !prefix.Addr().Is6() {
		return "", false
	}
	const scopeLink = "link"
	for _, one := range link.Addresses {
		if one.Scope == scopeLink {
			continue
		}
		addr, err := netip.ParseAddr(one.Local)
		if err != nil {
			continue
		}
		if !addr.Is6() {
			continue
		}
		if addr.IsLinkLocalUnicast() {
			continue
		}
		if addr.IsLinkLocalMulticast() {
			continue
		}
		if prefix.Contains(addr) {
			return joined(one.Local, "/", strconv.Itoa(one.Length)), true
		}
	}
	return "", false
}

// proveSLAACTap measures whether real VPP v26.06 delivers IPv6 Router
// Advertisements to LCP taps (parent port0 and VLAN port0.100) with
// accept_ra=2 and autoconf=1 explicitly enabled, beside a same-container
// kernel control (ctl1 and ctl1.100).
func (l *bgpLab) proveSLAACTap() error {
	prefixA1 := netip.MustParsePrefix(bgpSLAACPrefixPort)
	prefixA2 := netip.MustParsePrefix(bgpSLAACPrefixVLAN)
	prefixA3 := netip.MustParsePrefix(bgpSLAACPrefixCtl)
	prefixA4 := netip.MustParsePrefix(bgpSLAACPrefixCtlVLAN)

	if err := l.setupSLAACControlPeer(); err != nil {
		return err
	}

	config := joined(bgpManagedVPPBlock(""), bgpInterfaces(bgpFullPort, bgpSideEntry))
	if err := l.startManagedLab(config); err != nil {
		return err
	}
	if err := l.await("the port and its VLAN have LCP taps with static addresses", l.portHolds(), l.vlanHolds()); err != nil {
		return err
	}

	// Phase A: VPP parent port0 + VLAN port0.100 alone in l.ze (ctl1 stays DOWN).
	linuxRAAfter, err := l.runSLAACPhaseA(prefixA1, prefixA2)
	if err != nil {
		return err
	}

	// Phase B: Same-container kernel control ctl1 + ctl1.100 in l.ze.
	return l.runSLAACPhaseB(linuxRAAfter, prefixA1, prefixA2, prefixA3, prefixA4)
}

func (l *bgpLab) setupSLAACControlPeer() error {
	if err := l.ip(l.ze, joined("link add ", bgpSLAACCtlFRR, " type veth peer name ", bgpSLAACCtlZe)); err != nil {
		return err
	}
	if err := l.moveCable(bgpSLAACCtlFRR, l.neighbor); err != nil {
		return err
	}
	return l.ip(l.neighbor,
		joined("addr replace ", bgpSLAACCtlFRR6, " dev ", bgpSLAACCtlFRR, " nodad"),
		ipLinkUpCommand(bgpSLAACCtlFRR),
		joined("link add link ", bgpSLAACCtlFRR, " name ", bgpSLAACCtlFRRVLAN, " type vlan id 100"),
		joined("addr replace ", bgpSLAACCtlFRRVLAN6, " dev ", bgpSLAACCtlFRRVLAN, " nodad"),
		ipLinkUpCommand(bgpSLAACCtlFRRVLAN),
	)
}

func ipLinkUpCommand(device string) string {
	return joined(ipLink, " ", ipSet, " ", device, " up")
}

func (l *bgpLab) runSLAACPhaseA(prefixA1, prefixA2 netip.Prefix) (uint64, error) {
	for _, dev := range []string{bgpPort, bgpVLAN} {
		if err := l.setSLAACSysctls(dev); err != nil {
			return 0, err
		}
		if err := l.verifySLAACSysctls(dev); err != nil {
			return 0, &bgpUnmet{step: joined("Phase A sysctl readback on ", dev), pending: err.Error()}
		}
	}
	forwarding, err := l.readProcSys(l.ze, "/proc/sys/net/ipv6/conf/all/forwarding")
	if err != nil {
		return 0, err
	}

	frrRABefore, err := l.readSNMP6(l.neighbor, snmp6Icmp6OutRAs)
	if err != nil {
		return 0, err
	}
	vppRABefore, err := l.readVPPRACountBaseline()
	if err != nil {
		return 0, err
	}
	vlanRxBefore, err := l.readVPPInterfaceRxBaseline(bgpVLANVPP)
	if err != nil {
		return 0, err
	}
	linuxRABefore, err := l.readSNMP6(l.ze, snmp6Icmp6InRAs)
	if err != nil {
		return 0, err
	}

	var baseTB textbuf.Buffer
	l.note(baseTB.Str("vpp-slaac-tap Phase A baseline: all.forwarding=").Str(forwarding).
		Str(" frr_out_ra=").Uint(frrRABefore).
		Str(" vpp_ra=").Uint(vppRABefore).
		Str(" tap2_100_rx=").Uint(vlanRxBefore).
		Str(" linux_in_ra=").Uint(linuxRABefore).String())

	if err := l.configure("clear trace", "trace add virtio-input 50"); err != nil {
		return 0, err
	}

	if err := l.await("Phase A: FRR transmits RAs and VPP receives them on parent and VLAN",
		l.waitSNMP6Delta(l.neighbor, snmp6Icmp6OutRAs, frrRABefore, slaacMinFRRRADelta),
		l.waitVPPRADelta(vppRABefore, slaacMinVPPRADelta),
		l.waitVPPInterfaceRxDelta(bgpVLANVPP, vlanRxBefore, slaacMinVLANRxDelta),
	); err != nil {
		return 0, err
	}

	for _, dev := range []string{bgpPort, bgpVLAN} {
		if err := l.verifySLAACSysctls(dev); err != nil {
			return 0, &bgpUnmet{step: joined("Phase A post-window sysctl readback on ", dev), pending: err.Error()}
		}
	}

	frrRAAfter, err := l.readSNMP6(l.neighbor, snmp6Icmp6OutRAs)
	if err != nil {
		return 0, err
	}
	vppRAAfter, err := l.readVPPRACount()
	if err != nil {
		return 0, err
	}
	vlanRxAfter, err := l.readVPPInterfaceRx(bgpVLANVPP)
	if err != nil {
		return 0, err
	}
	linuxRAAfter, err := l.readSNMP6(l.ze, snmp6Icmp6InRAs)
	if err != nil {
		return 0, err
	}
	links, err := l.links()
	if err != nil {
		return 0, err
	}
	portLink, ok := links[bgpPort]
	if !ok {
		return 0, errors.New(joined("Phase A: Linux has no device ", bgpPort))
	}
	vlanLink, ok := links[bgpVLAN]
	if !ok {
		return 0, errors.New(joined("Phase A: Linux has no device ", bgpVLAN))
	}

	traceOut, err := l.query(l.vpp, "show trace")
	if err != nil {
		return 0, err
	}
	raIfaces, err := l.output(l.neighbor, nil, "vtysh", "-c", "show ipv6 nd ra-interfaces")
	if err != nil {
		return 0, err
	}
	l.note(joined("vpp-slaac-tap Phase A vtysh show ipv6 nd ra-interfaces:\n", strings.TrimSpace(raIfaces)))
	l.note(joined("vpp-slaac-tap Phase A vppctl show trace (first 60 lines):\n", firstLines(strings.TrimSpace(traceOut), slaacTraceLineBudget)))

	var summaryTB textbuf.Buffer
	summary := summaryTB.Str("Phase A measured: all.forwarding=").Str(forwarding).
		Str(" frr_out_ra=").Uint(frrRABefore).Str("->").Uint(frrRAAfter).
		Str(" vpp_ra=").Uint(vppRABefore).Str("->").Uint(vppRAAfter).
		Str(" tap2_100_rx=").Uint(vlanRxBefore).Str("->").Uint(vlanRxAfter).
		Str(" linux_in_ra=").Uint(linuxRABefore).Str("->").Uint(linuxRAAfter).
		Str(" ").Str(bgpPort).Str("=[").Str(formatLinkAddrs(portLink)).Str("]").
		Str(" ").Str(bgpVLAN).Str("=[").Str(formatLinkAddrs(vlanLink)).Str("]").String()
	l.note(joined("vpp-slaac-tap: ", summary))

	if portAddr, learned := linuxLinkAddrInPrefix(portLink, prefixA1); learned {
		return 0, slaacAC5LearnedUnmet("Phase A parent LCP tap SLAAC check", bgpPort, portAddr, bgpSLAACPrefixPort, linuxRAAfter)
	}
	if vlanAddr, learned := linuxLinkAddrInPrefix(vlanLink, prefixA2); learned {
		return 0, slaacAC5LearnedUnmet("Phase A VLAN LCP tap SLAAC check", bgpVLAN, vlanAddr, bgpSLAACPrefixVLAN, linuxRAAfter)
	}
	if linuxRAAfter > linuxRABefore {
		var tb textbuf.Buffer
		return 0, &bgpUnmet{
			step: "Phase A Linux RA counter check",
			pending: tb.Str("AC-5: Linux Icmp6InRouterAdvertisements rose from ").Uint(linuxRABefore).
				Str(" to ").Uint(linuxRAAfter).Str(" during Phase A with only VPP LCP taps active").String(),
		}
	}

	l.pass(summary)
	return linuxRAAfter, nil
}

func (l *bgpLab) runSLAACPhaseB(linuxRAPhaseA uint64, prefixA1, prefixA2, prefixA3, prefixA4 netip.Prefix) error {
	if err := l.ip(l.ze, joined("link add link ", bgpSLAACCtlZe, " name ", bgpSLAACCtlZeVLAN, " type vlan id 100")); err != nil {
		return err
	}
	for _, dev := range []string{bgpSLAACCtlZe, bgpSLAACCtlZeVLAN} {
		if err := l.setSLAACSysctls(dev); err != nil {
			return err
		}
	}
	if err := l.ip(l.ze, ipLinkUpCommand(bgpSLAACCtlZe), ipLinkUpCommand(bgpSLAACCtlZeVLAN)); err != nil {
		return err
	}
	for _, dev := range []string{bgpSLAACCtlZe, bgpSLAACCtlZeVLAN} {
		if err := l.verifySLAACSysctls(dev); err != nil {
			return &bgpUnmet{step: joined("Phase B sysctl readback on ", dev), pending: err.Error()}
		}
	}

	if err := l.await("Phase B: same-container kernel controls learn SLAAC addresses",
		l.waitLinkPrefix(bgpSLAACCtlZe, prefixA3),
		l.waitLinkPrefix(bgpSLAACCtlZeVLAN, prefixA4),
		l.waitSNMP6Delta(l.ze, snmp6Icmp6InRAs, linuxRAPhaseA, 1),
	); err != nil {
		return err
	}

	linuxRAPhaseB, err := l.readSNMP6(l.ze, snmp6Icmp6InRAs)
	if err != nil {
		return err
	}
	links, err := l.links()
	if err != nil {
		return err
	}
	ctlLink, ok := links[bgpSLAACCtlZe]
	if !ok {
		return errors.New(joined("Phase B: Linux has no device ", bgpSLAACCtlZe))
	}
	ctlVLANLink, ok := links[bgpSLAACCtlZeVLAN]
	if !ok {
		return errors.New(joined("Phase B: Linux has no device ", bgpSLAACCtlZeVLAN))
	}
	ctlAddr, ok := linuxLinkAddrInPrefix(ctlLink, prefixA3)
	if !ok {
		return &bgpUnmet{step: "Phase B kernel control parent address", pending: joined(bgpSLAACCtlZe, " lost SLAAC address for ", bgpSLAACPrefixCtl)}
	}
	ctlVLANAddr, ok := linuxLinkAddrInPrefix(ctlVLANLink, prefixA4)
	if !ok {
		return &bgpUnmet{step: "Phase B kernel control VLAN address", pending: joined(bgpSLAACCtlZeVLAN, " lost SLAAC address for ", bgpSLAACPrefixCtlVLAN)}
	}

	portLink, ok := links[bgpPort]
	if !ok {
		return errors.New(joined("Phase B: Linux has no device ", bgpPort))
	}
	vlanLink, ok := links[bgpVLAN]
	if !ok {
		return errors.New(joined("Phase B: Linux has no device ", bgpVLAN))
	}
	if portAddr, learned := linuxLinkAddrInPrefix(portLink, prefixA1); learned {
		return slaacAC5LearnedUnmet("Phase B parent LCP tap re-check", bgpPort, portAddr, bgpSLAACPrefixPort, linuxRAPhaseB)
	}
	if vlanAddr, learned := linuxLinkAddrInPrefix(vlanLink, prefixA2); learned {
		return slaacAC5LearnedUnmet("Phase B VLAN LCP tap re-check", bgpVLAN, vlanAddr, bgpSLAACPrefixVLAN, linuxRAPhaseB)
	}

	var tb textbuf.Buffer
	l.pass(tb.Str("Phase B kernel control measured: linux_in_ra=").Uint(linuxRAPhaseA).Str("->").Uint(linuxRAPhaseB).
		Str(" ").Str(bgpSLAACCtlZe).Str("=").Str(ctlAddr).
		Str(" ").Str(bgpSLAACCtlZeVLAN).Str("=").Str(ctlVLANAddr).
		Str(" ").Str(bgpPort).Str("=[").Str(formatLinkAddrs(portLink)).Str("]").
		Str(" ").Str(bgpVLAN).Str("=[").Str(formatLinkAddrs(vlanLink)).Str("]").String())
	return nil
}

func slaacAC5LearnedUnmet(step, device, addr, prefix string, linuxRA uint64) error {
	var tb textbuf.Buffer
	return &bgpUnmet{
		step: step,
		pending: tb.Str("AC-5: ").Str(device).Str(" learned SLAAC address ").Str(addr).
			Str(" in ").Str(prefix).
			Str(" (linux Icmp6InRouterAdvertisements=").Uint(linuxRA).Byte(')').String(),
	}
}

func (l *bgpLab) setSLAACSysctls(device string) error {
	base := joined("/proc/sys/net/ipv6/conf/", device, "/")
	script := joined("printf '2\\n' > ", base, "accept_ra && printf '1\\n' > ", base, "autoconf")
	return l.run(l.ze, "sh", runScript, script)
}

func (l *bgpLab) verifySLAACSysctls(device string) error {
	base := joined("/proc/sys/net/ipv6/conf/", device, "/")
	output, err := l.linux(catProgram, joined(base, "accept_ra"), joined(base, "autoconf"), joined(base, "disable_ipv6"))
	if err != nil {
		return err
	}
	got := strings.Fields(output)
	if !slices.Equal(got, []string{"2", "1", "0"}) {
		return errors.New(joined("accept_ra, autoconf, disable_ipv6 on ", device, " are ", strings.Join(got, " "), ", want 2 1 0"))
	}
	return nil
}

func (l *bgpLab) readProcSys(container, sysPath string) (string, error) {
	output, err := l.output(container, nil, catProgram, sysPath)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(output), nil
}

func (l *bgpLab) readSNMP6(container, key string) (uint64, error) {
	output, err := l.output(container, nil, catProgram, bgpIPv6Counters)
	if err != nil {
		return 0, err
	}
	return parseSNMP6Counter(output, key)
}

func (l *bgpLab) readVPPRACount() (uint64, error) {
	output, err := l.query(l.vpp, "show errors")
	if err != nil {
		return 0, err
	}
	return parseVPPRACount(output)
}

func (l *bgpLab) readVPPRACountBaseline() (uint64, error) {
	count, err := l.readVPPRACount()
	if errors.Is(err, errVPPRACountMissing) {
		return 0, nil
	}
	return count, err
}

func (l *bgpLab) readVPPInterfaceRx(ifName string) (uint64, error) {
	output, err := l.query(l.vpp, joined("show interface ", ifName))
	if err != nil {
		return 0, err
	}
	return parseVPPInterfaceRxPackets(output, ifName)
}

func (l *bgpLab) readVPPInterfaceRxBaseline(ifName string) (uint64, error) {
	count, err := l.readVPPInterfaceRx(ifName)
	if errors.Is(err, errVPPRxPacketsMissing) {
		return 0, nil
	}
	return count, err
}

func formatCounterDeltaPending(subject string, delta, minDelta uint64) string {
	var tb textbuf.Buffer
	return tb.Str(subject).Str(" rose by ").Uint(delta).Str(", want >= ").Uint(minDelta).String()
}

func (l *bgpLab) waitSNMP6Delta(container, key string, before, minDelta uint64) bgpState {
	subject := joined(key, " in ", container)
	return func() string {
		now, err := l.readSNMP6(container, key)
		if err != nil {
			return err.Error()
		}
		if now < before {
			return joined(subject, " reset below baseline")
		}
		if now-before < minDelta {
			return formatCounterDeltaPending(subject, now-before, minDelta)
		}
		return ""
	}
}

func (l *bgpLab) waitVPPRADelta(before, minDelta uint64) bgpState {
	const subject = "VPP router advertisements received"
	return func() string {
		now, err := l.readVPPRACount()
		if err != nil {
			return err.Error()
		}
		if now < before {
			return subject + " counter reset below baseline"
		}
		if now-before < minDelta {
			return formatCounterDeltaPending(subject, now-before, minDelta)
		}
		return ""
	}
}

func (l *bgpLab) waitVPPInterfaceRxDelta(ifName string, before, minDelta uint64) bgpState {
	subject := joined("VPP ", ifName, " rx packets")
	return func() string {
		now, err := l.readVPPInterfaceRx(ifName)
		if err != nil {
			return err.Error()
		}
		if now < before {
			return joined(subject, " reset below baseline")
		}
		if now-before < minDelta {
			return formatCounterDeltaPending(subject, now-before, minDelta)
		}
		return ""
	}
}

func (l *bgpLab) waitLinkPrefix(device string, prefix netip.Prefix) bgpState {
	return func() string {
		links, err := l.links()
		if err != nil {
			return err.Error()
		}
		link, ok := links[device]
		if !ok {
			return joined("Linux has no device ", device)
		}
		if _, found := linuxLinkAddrInPrefix(link, prefix); !found {
			return joined(device, " has no SLAAC address for ", prefix.String(), " (holds: ", formatLinkAddrs(link), ")")
		}
		return ""
	}
}

func firstLines(output string, limit int) string {
	var tb textbuf.Buffer
	count := 0
	for line := range strings.SplitSeq(output, "\n") {
		if count >= limit {
			break
		}
		if count > 0 {
			tb.Byte('\n')
		}
		tb.Str(line)
		count++
	}
	return tb.String()
}

func formatLinkAddrs(link linuxLink) string {
	var tb textbuf.Buffer
	for i, one := range link.Addresses {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(one.Local).Byte('/').Int(int64(one.Length)).Byte('(').Str(one.Scope).Byte(')')
	}
	if tb.Len() == 0 {
		return "(none)"
	}
	return tb.String()
}
