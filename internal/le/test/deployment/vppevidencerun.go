// Design: docs/architecture/testing/interop.md -- the twelve real VPP proof scenarios
// Overview: vppevidence.go -- the shared container and ordered scenario dispatch
//
// Each function below is the Go producer for one legacy scenario function.
// Each query failure is an operating error. A successful query that does not
// contain the required state is a failed check in the structured report.
package testdeployment

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/le/interoplab"
)

type ipsecProbeIDs struct {
	SPD      string
	SAD      string
	CloseSPI string
	CloseSPD string
}

func (i ipsecProbeIDs) complete() bool {
	if i.SPD == "" {
		return false
	}
	if i.SAD == "" {
		return false
	}
	if i.CloseSPI == "" {
		return false
	}
	return i.CloseSPD != ""
}

func parseIPsecProbe(output string) (ipsecProbeIDs, error) {
	if strings.Contains(output, "SKIP") {
		return ipsecProbeIDs{}, errors.New("the IPsec probe skipped; it must program VPP")
	}
	values := make(map[string]string, 4)
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.HasPrefix(line, VPPIPsecReportPrefix) {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, VPPIPsecReportPrefix)), "=")
		if ok {
			values[key] = value
		}
	}
	ids := ipsecProbeIDs{
		SPD:      values["spd-id"],
		SAD:      values["sad-id"],
		CloseSPI: values["close-removed-spi"],
		CloseSPD: values["close-removed-spd-id"],
	}
	if !ids.complete() {
		var tb textbuf.Buffer
		return ipsecProbeIDs{}, errors.New(tb.Str("the IPsec probe reported incomplete ids: ").Str(output).String())
	}
	return ids, nil
}

// What the probe's outbound SPD chain is owed, as `show ipsec all` prints it.
// vppIPsecLocalEndpoint is the tunnel source of the probe's outbound PROTECT policy
// (realVPPLocal, internal/component/ike/dataplane/vpp_real_integration_test.go), the
// address the backend's IKE BYPASS entries exempt, and vppIKEBypassHead holds the VPP
// priority the backend gives those entries (vppIKEBypassPriority,
// dataplane/vpp_policy.go). Each changes with its source.
const (
	vppIPsecLocalEndpoint = "192.0.2.1"
	vppIPsecWANAddress    = vppIPsecLocalEndpoint + "/24"
	vppIPsecAltAddress    = "100.64.44.1/24"
	vppIKEBypassHead      = "priority 2147483647 action bypass"
)

type ipsecProbeExtended struct {
	SwIfIndex           int
	OperatorSPDVerified bool
	RekeyVerified       bool
	RebindVerified      bool
}

func parseIPsecProbeExtended(output string) (ipsecProbeExtended, error) {
	values := make(map[string]string, 4)
	for line := range strings.SplitSeq(output, "\n") {
		if !strings.HasPrefix(line, VPPIPsecReportPrefix) {
			continue
		}
		key, value, ok := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, VPPIPsecReportPrefix)), "=")
		if ok {
			values[key] = value
		}
	}
	swIfIndex, err := strconv.Atoi(values["sw-if-index"])
	if err != nil {
		return ipsecProbeExtended{}, errors.New(tbDetail("the IPsec probe reported no valid sw-if-index: ", output))
	}
	if swIfIndex <= 0 {
		return ipsecProbeExtended{}, errors.New(tbDetail("the IPsec probe reported non-positive sw-if-index: ", values["sw-if-index"]))
	}
	const probeBoolTrue = "true"
	return ipsecProbeExtended{
		SwIfIndex:           swIfIndex,
		OperatorSPDVerified: values["operator-spd-verified"] == probeBoolTrue,
		RekeyVerified:       values["rekey-verified"] == probeBoolTrue,
		RebindVerified:      values["rebind-verified"] == probeBoolTrue,
	}, nil
}

// prepareIPsecInterfaces assigns the probe's WAN address (192.0.2.1/24) to
// v.iface so SetPolicyInterface installs pre-PROTECT IKE UDP 500/4500 bypass
// entries for it, and creates a temporary second loopback with its own subnet
// for AC-7 WAN rebind verification. The returned cleanup removes both.
func (v *VPP) prepareIPsecInterfaces(container string) (alt string, cleanup func() error, err error) {
	setAddr := func(command string) error {
		text, qerr := v.query(container, vppCommand(command, v.iface, vppIPsecWANAddress))
		if qerr != nil {
			return qerr
		}
		if refusal := strings.TrimSpace(text); refusal != "" {
			return errors.New(tbDetail("VPP refused ", command, " for ", vppIPsecWANAddress, " on ", v.iface, ": ", refusal))
		}
		return nil
	}
	const delAddrCmd = "set interface ip address del"
	if err := setAddr("set interface ip address"); err != nil {
		return "", nil, err
	}
	text, err := v.query(container, "create loopback interface")
	if err != nil {
		return "", nil, errors.Join(err, setAddr(delAddrCmd))
	}
	alt = parseVPPInterface(text)
	if alt == v.iface {
		return "", nil, errors.Join(errors.New("VPP returned the primary loopback when creating the rebind loopback"),
			setAddr(delAddrCmd))
	}
	cleanupAlt := func() error {
		_, cerr := v.query(container, vppCommand("delete loopback interface intfc", alt))
		return cerr
	}
	for _, cmd := range []string{
		vppCommand("set interface state", alt, "up"),
		vppCommand("set interface ip address", alt, vppIPsecAltAddress),
	} {
		out, qerr := v.query(container, cmd)
		if qerr != nil {
			return "", nil, errors.Join(qerr, cleanupAlt(), setAddr(delAddrCmd))
		}
		if refusal := strings.TrimSpace(out); refusal != "" {
			return "", nil, errors.Join(errors.New(tbDetail("VPP refused ", cmd, ": ", refusal)),
				cleanupAlt(), setAddr(delAddrCmd))
		}
	}
	return alt, func() error {
		return errors.Join(cleanupAlt(), setAddr(delAddrCmd))
	}, nil
}

// vppSPDEntry is one SPD entry of `show ipsec all`: the line that carries its priority,
// action, type and protocol, and the line after it, which carries its local address and
// port ranges (format_ipsec_policy, src/vnet/ipsec/ipsec_format.c).
type vppSPDEntry struct {
	head  string
	local string
}

// outboundSPDEntries returns the ip4-outbound entries of `show ipsec all`, in the order
// VPP stores and searches them.
func outboundSPDEntries(all string) []vppSPDEntry {
	lines := strings.Split(all, "\n")
	entries := make([]vppSPDEntry, 0, 5)
	for i, line := range lines {
		if !strings.Contains(line, "type ip4-outbound") {
			continue
		}
		entry := vppSPDEntry{head: strings.TrimSpace(line)}
		if i+1 < len(lines) {
			entry.local = strings.TrimSpace(lines[i+1])
		}
		entries = append(entries, entry)
	}
	return entries
}

// outboundSPDFault answers what the probe's outbound chain lacks, or "" when it is as
// owed: the two IKE BYPASS entries (UDP from the local tunnel endpoint, port 500 and
// port 4500) and the outbound tunnel ESP encap BYPASS entry searched first, then the
// probe's own bypass at Ze priority 100, then the PROTECT entry for every protocol.
//
// RFC 4301 Section 5.2: "(This implies that IKE traffic MUST have an explicit BYPASS entry in
// the SPD.)"
//
// A PROTECT entry listed ahead of an IKE or ESP encap bypass is the fault this exists
// for: VPP takes the first match, so that entry would hand Ze's own IKE to ESP or drop
// already-encrypted ESP with "IPSec policy (no match)".
func outboundSPDFault(entries []vppSPDEntry) string {
	if len(entries) != 5 {
		return tbDetail("the outbound chain holds ", strconv.Itoa(len(entries)),
			" entries, want 5: two IKE bypass entries, one outbound ESP encap bypass, the probe's bypass and its protect entry")
	}
	ports := make(map[string]bool, 2)
	sawEncap := false
	for _, entry := range entries[:3] {
		if !strings.Contains(entry.head, vppIKEBypassHead) {
			return tbDetail("the first three outbound entries must be IKE/encap bypass entries, and one reads ", entry.head)
		}
		if strings.Contains(entry.head, "protocol IPSEC_ESP") {
			owedEncap := tbDetail("local addr range ", vppIPsecLocalEndpoint, " - ", vppIPsecLocalEndpoint,
				" port range 0 - 65535")
			if entry.local == owedEncap {
				sawEncap = true
			}
			continue
		}
		if !strings.Contains(entry.head, "protocol UDP") {
			return tbDetail("an IKE bypass entry must match UDP alone, and it reads ", entry.head)
		}
		for _, port := range []string{"500", "4500"} {
			owed := tbDetail("local addr range ", vppIPsecLocalEndpoint, " - ", vppIPsecLocalEndpoint,
				" port range ", port, " - ", port)
			if entry.local == owed {
				ports[port] = true
			}
		}
	}
	if !ports["500"] {
		return tbDetail("no IKE bypass entry for UDP port 500 at ", vppIPsecLocalEndpoint, " leads the outbound chain")
	}
	if !ports["4500"] {
		return tbDetail("no IKE bypass entry for UDP port 4500 at ", vppIPsecLocalEndpoint, " leads the outbound chain")
	}
	if !sawEncap {
		return tbDetail("no outbound ESP encap bypass entry at ", vppIPsecLocalEndpoint, " leads the outbound chain")
	}
	if !strings.Contains(entries[3].head, "priority -100 action bypass") {
		return tbDetail("the fourth outbound entry must be the probe's bypass at VPP priority -100, and it reads ", entries[3].head)
	}
	if !strings.Contains(entries[4].head, "priority -2000 action protect") {
		return tbDetail("the last outbound entry must be the protect entry at VPP priority -2000, and it reads ", entries[4].head)
	}
	if !strings.Contains(entries[4].head, "protocol any") {
		return tbDetail("the protect entry must match every protocol, and it reads ", entries[4].head)
	}
	return ""
}

func (v *VPP) runIPsec(container, work string) (report VPPScenarioReport, failure error) {
	checks := make([]VPPCheck, 0, 9+1+len(vppCleartextProbeFrames)+len(vppDualFormProbeFrames)+len(vppAC10ProbeFrames))
	altIface, cleanupIfaces, err := v.prepareIPsecInterfaces(container)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer func() { failure = errors.Join(failure, cleanupIfaces()) }()

	interfaces, err := v.query(container, "show interface")
	if err != nil {
		return VPPScenarioReport{}, err
	}
	wantIndex, err := parseVPPInterfaceIndex(interfaces, v.iface)
	if err != nil {
		return VPPScenarioReport{}, err
	}

	var tb textbuf.Buffer
	probe := tb.Str("/src/").Str(filepath.ToSlash(vppIPsecProbeRel(v.Goarch))).String()
	output, ok := v.containerTextWith(container, []interoplab.EnvironmentVariable{
		{Name: "ZE_VPP_IPSEC_API_SOCKET", Value: "/run/vpp/api.sock"},
		{Name: "ZE_VPP_IPSEC_INTERFACE", Value: v.iface},
		{Name: "ZE_VPP_IPSEC_ALT_INTERFACE", Value: altIface},
	}, probe, "-test.run", "TestVPPRealDataplaneInstalls", "-test.v")
	if !ok {
		checks = append(checks, failVPPCheck("probe", "the IKE dataplane backend could not program a real VPP", output, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	ids, err := parseIPsecProbe(output)
	if err != nil {
		checks = append(checks, failVPPCheck("probe-report", err.Error(), output, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	ext, err := parseIPsecProbeExtended(output)
	if err != nil {
		checks = append(checks, failVPPCheck("probe-report", err.Error(), output, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	if ext.SwIfIndex != wantIndex {
		checks = append(checks, failVPPCheck("wan-interface-resolve",
			tbDetail("VPP backend resolved ", v.iface, " to sw_if_index ", strconv.Itoa(ext.SwIfIndex),
				", want ", strconv.Itoa(wantIndex)), output, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	if !ext.OperatorSPDVerified {
		checks = append(checks, failVPPCheck("operator-spd",
			"the IPsec probe did not verify pre-PROTECT IKE bypass and operator BYPASS/DISCARD in the WAN SPD", output, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	if !ext.RebindVerified {
		checks = append(checks, failVPPCheck("wan-rebind",
			tbDetail("the IPsec probe did not verify SPD rebind between ", v.iface, " and ", altIface), output, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	if !ext.RekeyVerified {
		checks = append(checks, failVPPCheck("rekey-make-before-break",
			"the IPsec probe did not verify make-before-break Child SA rekey and RemoveSA retirement", output, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	checks = append(checks,
		passVPPCheck("wan-interface-resolve",
			tbDetail("VPP backend resolved named WAN interface ", v.iface,
				" via iface.ResolveVPPIndex to sw_if_index ", strconv.Itoa(ext.SwIfIndex))),
		passVPPCheck("operator-spd",
			"pre-PROTECT IKE UDP 500/4500 bypass and operator BYPASS/DISCARD entries landed in the bound WAN SPD"),
		passVPPCheck("wan-rebind",
			tbDetail("SetPolicyInterface rebound Ze's SPD from ", v.iface, " to ", altIface,
				" and back, unbinding the old interface each time")),
		passVPPCheck("rekey-make-before-break",
			"make-before-break Child SA rekey upserted outbound PROTECT, kept inbound PROTECT coexistent, and RemoveSA retired SA #1 cleanly"),
		passVPPCheck("close-cleanup",
			tb.Reset().Str("Close removed the SA ").Str(ids.CloseSPI).Str(" and SPD ").Str(ids.CloseSPD).
				Str(" it installed, so a restart leaves no orphan").String()),
	)

	summary, err := v.query(container, vppShowIPsecSACmd)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	for _, needle := range []string{
		tb.Reset().Str("spi ").Uint(VPPIPsecSPI).String(),
		tb.Reset().Str("spi ").Uint(VPPIPsecInboundSPI).String(),
		"protocol:esp", tunnelObjectName,
	} {
		if strings.Contains(summary, needle) {
			continue
		}
		checks = append(checks, failVPPCheck("sa-list",
			tb.Reset().Str("real VPP SA list does not report ").Quoted(needle).String(), summary, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	inbound := make([]string, 0, 1)
	for line := range strings.SplitSeq(summary, "\n") {
		if strings.Contains(line, "inbound") {
			inbound = append(inbound, line)
		}
	}
	inboundSPI := tb.Reset().Str("spi ").Uint(VPPIPsecInboundSPI).String()
	if len(inbound) != 1 {
		checks = append(checks, failVPPCheck("sa-direction",
			tb.Reset().Str("exactly one SA must carry the inbound flag, and it must be spi ").
				Uint(VPPIPsecInboundSPI).String(), summary, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	if !strings.Contains(inbound[0], inboundSPI) {
		checks = append(checks, failVPPCheck("sa-direction",
			tb.Reset().Str("exactly one SA must carry the inbound flag, and it must be spi ").
				Uint(VPPIPsecInboundSPI).String(), summary, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	checks = append(checks, passVPPCheck("sa-list",
		"real VPP holds both SAs ze installed, and flags one of them inbound", tailLines(summary)...))

	saIndex := ""
	outboundSPI := tb.Reset().Str("spi ").Uint(VPPIPsecSPI).String()
	for line := range strings.SplitSeq(summary, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		if !strings.Contains(line, outboundSPI) {
			continue
		}
		end := strings.IndexByte(line, ']')
		if end > 1 {
			saIndex = line[1:end]
			break
		}
	}
	if saIndex == "" {
		checks = append(checks, failVPPCheck("sa-index",
			tb.Reset().Str("no runtime index for spi ").Uint(VPPIPsecSPI).String(), summary, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	detail, err := v.query(container, vppCommand(vppShowIPsecSACmd, saIndex))
	if err != nil {
		return VPPScenarioReport{}, err
	}
	for _, needle := range []string{
		tb.Reset().Str("salt ").Str(VPPIPsecSalt).String(),
		"aes-gcm-256", VPPIPsecCipherKey, "integrity alg none", "encap-copy-ecn", "decap-copy-ecn",
	} {
		if strings.Contains(detail, needle) {
			continue
		}
		checks = append(checks, failVPPCheck("sa-detail",
			tb.Reset().Str("real VPP SA does not report ").Quoted(needle).String(), detail, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	checks = append(checks,
		passVPPCheck("aead-key", "real VPP reports the AEAD cipher key and its salt in their own fields"),
		passVPPCheck("ecn-flags", "real VPP holds the ECN copy flags RFC 7296 Section 2.24 requires", tailLines(detail)...),
	)

	spd, err := v.query(container, "show ipsec all")
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !strings.Contains(spd, tb.Reset().Str("spd ").Str(ids.SPD).String()) {
		checks = append(checks, failVPPCheck("spd", tb.Reset().Str("real VPP holds no SPD ").Str(ids.SPD).String(), spd, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	iface := v.iface
	if !strings.Contains(spd, tb.Reset().Str(ids.SPD).Str(" -> ").Str(iface).String()) {
		checks = append(checks, failVPPCheck("spd-binding",
			tb.Reset().Str("SPD ").Str(ids.SPD).Str(" is not bound to ").Str(iface).String(), spd, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	if fault := outboundSPDFault(outboundSPDEntries(spd)); fault != "" {
		checks = append(checks, failVPPCheck("spd-policies", fault, spd, nil))
		return finishVPPScenario(VPPScenarioIPsec, checks), nil
	}
	checks = append(checks, passVPPCheck("spd-policies",
		tb.Reset().Str("real VPP holds SPD ").Str(ids.SPD).Str(" bound to ").Str(iface).
			Str(", with the IKE bypass for UDP 500 and 4500 at ").Str(vppIPsecLocalEndpoint).
			Str(" ahead of both policies").String(), tailLines(spd)...))

	// The cleartext probe measures VPP's inbound processing on a second interface
	// (vppevidencecleartext.go). It runs last, so the checks above read only what
	// TestVPPRealDataplaneInstalls left.
	cleartext, err := v.runCleartextProbe(container, work)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks = append(checks, cleartext...)
	return finishVPPScenario(VPPScenarioIPsec, checks), nil
}

func (v *VPP) runIPv4FIB(container, work string) (VPPScenarioReport, error) {
	return v.runFIB(container, work, false)
}

func (v *VPP) runMPLSFIB(container, work string) (VPPScenarioReport, error) {
	return v.runFIB(container, work, true)
}

// connectNextHop puts the network of VPPNextHop on VPP's loopback, and answers
// the call that takes it off again. BGP uses only a route whose next hop
// resolves (RFC 4271 Section 9.1.2), so the router needs a route to 10.0.0.1:
// Ze reads the address from VPP and has a connected route to its network.
//
// The caller MUST make the returned call after Ze stopped. ipv4-fib and mpls-fib
// use the same address, and mpls-label-pop runs next on a VPP without it.
func (v *VPP) connectNextHop(container string) (func() error, error) {
	set := func(command string) error {
		text, err := v.query(container, vppCommand(command, v.iface, VPPNextHopLoopAddress))
		if err != nil {
			return err
		}
		// vppctl exits with status zero for a command that VPP refused. VPP
		// prints nothing when it accepted this one.
		if refusal := strings.TrimSpace(text); refusal != "" {
			var tb textbuf.Buffer
			return errors.New(tb.Str("VPP refused ").Quoted(command).Str(" for ").Str(VPPNextHopLoopAddress).
				Str(" on ").Str(v.iface).Str(": ").Str(refusal).String())
		}
		return nil
	}
	if err := set("set interface ip address"); err != nil {
		return nil, err
	}
	return func() error { return set("set interface ip address del") }, nil
}

// runFIB proves that a route of an iBGP peer reaches VPP's FIB, and leaves it
// when the session ends.
//
// MUTATION: remove the call of connectNextHop; no route covers the next hop, BGP
// excludes the peer's route, and the "installed" check fails.
func (v *VPP) runFIB(container, work string, mpls bool) (report VPPScenarioReport, failure error) {
	disconnect, err := v.connectNextHop(container)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	// Deferred first, so it runs after the deferred stop of Ze.
	defer func() { failure = errors.Join(failure, disconnect()) }()

	scenario := VPPScenarioIPv4FIB
	peerFile := "peer-script"
	configFile := "fib.conf"
	prefix := VPPFIBPrefix
	label := 0
	if mpls {
		scenario = VPPScenarioMPLSFIB
		peerFile = "mpls-peer-script"
		configFile = "mpls-fib.conf"
		prefix = VPPMPLSPrefix
		label = VPPMPLSLabel
	}
	port, err := v.freePort()
	if err != nil {
		return VPPScenarioReport{}, err
	}
	var tb textbuf.Buffer
	peerBody := tb.Str("option=tcp_connections:value=1\noption=update:value=send-route:prefix=").
		Str(prefix).Str(":next-hop=").Str(VPPNextHop).Str(":origin-as=65001")
	if mpls {
		peerBody.Str(":label=").Int(int64(label))
	}
	peerBody.Byte('\n')
	if err := os.WriteFile(filepath.Join(work, peerFile), peerBody.Bytes(), 0o644); err != nil { //nolint:gosec // a scratch script the compiled peer reads
		return VPPScenarioReport{}, err
	}
	if err := v.writeConfig(work, configFile, vppFIBConfig(mpls)); err != nil {
		return VPPScenarioReport{}, err
	}

	peerSeen := newCollector(vppPeerReadyLine)
	peer, err := startWatchedExec(v.ctx, v.Docker, interoplab.ContainerExec{
		Container: container,
		Command: []string{
			tb.Reset().Str("/src/").Str(filepath.ToSlash(vppLeRel(v.Goarch))).String(),
			leTestArea, "peer", "--mode", "sink", "--port", tb.Reset().Int(int64(port)).String(),
			tb.Reset().Str(vppMount).Byte('/').Str(peerFile).String(),
		},
	}, "peer> ", peerSeen, v.Progress)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.stopVPPProcess(peer, peerSeen)
	if !await(peerSeen, vppPeerReadyLine, peer, vppPeerWait) {
		return VPPScenarioReport{}, errors.New("the le test peer did not start")
	}

	daemon, daemonSeen, err := v.startEvidenceDaemon(container, configFile, port)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.stopVPPProcess(daemon, daemonSeen)

	query := vppCommand("show ip fib", prefix)
	present := func(text string) bool {
		if !strings.Contains(text, prefix) {
			return false
		}
		if !mpls {
			return true
		}
		if !strings.Contains(strings.ToLower(text), "label") {
			return false
		}
		return strings.Contains(text, tb.Reset().Int(int64(label)).String())
	}
	ok, last, err := v.awaitQuery(container, query, true, vppApplyWait, present)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	checks := make([]VPPCheck, 0, 2)
	if !ok {
		detail := "real VPP FIB route not observed"
		if mpls {
			detail = "real VPP MPLS label push route not observed"
		}
		checks = append(checks, failVPPCheck("installed", detail, last, daemonSeen))
		return finishVPPScenario(scenario, checks), nil
	}
	installDetail := tb.Reset().Str("real VPP FIB contains ").Str(prefix)
	if mpls {
		installDetail.Str(" with MPLS label ").Int(int64(label))
	}
	checks = append(checks, passVPPCheck("installed", installDetail.String()))

	if _, ok := v.containerText(container, "pkill", "-TERM", "-f", vppPeerCommand(v.Goarch)); !ok {
		return VPPScenarioReport{}, errors.New("failed to stop the le test peer")
	}
	waitForExit(peer, vppPeerWait)

	ok, last, err = v.awaitQuery(container, query, false, vppWithdrawWait, present)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !ok {
		detail := "real VPP FIB route was not withdrawn"
		if mpls {
			detail = "real VPP MPLS route was not withdrawn"
		}
		checks = append(checks, failVPPCheck("withdrawn", detail, last, daemonSeen))
		return finishVPPScenario(scenario, checks), nil
	}
	withdrawDetail := tb.Reset().Str("real VPP FIB withdrew ").Str(prefix)
	if mpls {
		withdrawDetail.Reset().Str("real VPP FIB withdrew MPLS route ").Str(prefix)
	}
	checks = append(checks, passVPPCheck("withdrawn", withdrawDetail.String()))
	return finishVPPScenario(scenario, checks), nil
}

func waitForExit(proc *running, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for {
		if proc.exited() {
			return
		}
		if !time.Now().Before(deadline) {
			return
		}
		time.Sleep(pollInterval)
	}
}

func (v *VPP) runTrafficInterface(container, work string) (VPPScenarioReport, error) {
	iface := v.iface
	name := vppPolicerName(iface, VPPTrafficPolicerClass)
	file := "traffic.conf"
	if err := v.writeConfig(work, file, vppTrafficConfig(iface, VPPScenarioTrafficInterface, true)); err != nil {
		return VPPScenarioReport{}, err
	}
	checks := make([]VPPCheck, 0, 3)

	daemon, seen, err := v.startEvidenceDaemon(container, file, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !v.waitDaemonLine(seen, daemon, vppTrafficLogLine) {
		checks = append(checks, failVPPCheck("applied", "traffic-control apply log not observed", "", seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioTrafficInterface, checks), nil
	}
	ok, text, err := v.awaitPolicer(container, name, true, vppQueryWait)
	if err != nil {
		v.stopVPPProcess(daemon, seen)
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("applied", vppMissingPolicer(name, "not observed after apply"), text, seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioTrafficInterface, checks), nil
	}
	ok, text, err = v.awaitQuery(container, vppCommand("show interface features", iface), true, vppQueryWait,
		func(value string) bool { return strings.Contains(strings.ToLower(value), "policer") })
	if err != nil {
		v.stopVPPProcess(daemon, seen)
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("bound", tbDetail("real VPP policer feature not observed on ", iface), text, seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioTrafficInterface, checks), nil
	}
	checks = append(checks, passVPPCheck("applied", vppPolicerDetail(name, "exists and is bound to", iface)))
	v.stopVPPProcess(daemon, seen)

	daemon, seen, err = v.startEvidenceDaemon(container, file, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	ok, text, err = v.awaitPolicer(container, name, true, vppApplyWait)
	if err != nil {
		v.stopVPPProcess(daemon, seen)
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("restart", vppMissingPolicer(name, "missing after ze restart with same config"), text, seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioTrafficInterface, checks), nil
	}
	ok, text, err = v.awaitQuery(container, vppCommand("show interface features", iface), true, vppQueryWait,
		func(value string) bool { return strings.Contains(strings.ToLower(value), "policer") })
	if err != nil {
		v.stopVPPProcess(daemon, seen)
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("restart-bound", tbDetail("real VPP policer feature not observed on ", iface, " after ze restart"), text, seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioTrafficInterface, checks), nil
	}
	checks = append(checks, passVPPCheck("restart", tbDetail("real VPP traffic policer ", name, " survived ze restart with same config")))
	v.stopVPPProcess(daemon, seen)

	if err := v.writeConfig(work, file, vppTrafficConfig(iface, VPPScenarioTrafficInterface, false)); err != nil {
		return VPPScenarioReport{}, err
	}
	daemon, seen, err = v.startEvidenceDaemon(container, file, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.stopVPPProcess(daemon, seen)
	ok, text, err = v.awaitPolicer(container, name, false, vppReconcileWait)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("cleanup", vppMissingPolicer(name, "orphan survived ze restart cleanup"), text, seen))
		return finishVPPScenario(VPPScenarioTrafficInterface, checks), nil
	}
	checks = append(checks, passVPPCheck("cleanup", tbDetail("real VPP startup cleanup removed orphan traffic policer ", name)))
	return finishVPPScenario(VPPScenarioTrafficInterface, checks), nil
}

func (v *VPP) runTrafficProtocol(container, work string) (VPPScenarioReport, error) {
	return v.runTrafficClassify(container, work, VPPScenarioTrafficProtocol, "traffic-proto.conf",
		[]string{VPPTrafficProtocolClass})
}

func (v *VPP) runTrafficDSCP(container, work string) (VPPScenarioReport, error) {
	return v.runTrafficClassify(container, work, VPPScenarioTrafficDSCP, "traffic-dscp.conf",
		[]string{VPPTrafficDSCPClass})
}

func (v *VPP) runTrafficMultiClass(container, work string) (VPPScenarioReport, error) {
	return v.runTrafficClassify(container, work, VPPScenarioTrafficMultiClass, "traffic-mc.conf",
		[]string{VPPTrafficMultiClassA, VPPTrafficMultiClassB})
}

func (v *VPP) runTrafficClassify(container, work, scenario, file string, classes []string) (VPPScenarioReport, error) {
	iface := v.iface
	names := make([]string, 0, len(classes))
	for _, class := range classes {
		names = append(names, vppPolicerName(iface, class))
	}
	if err := v.writeConfig(work, file, vppTrafficConfig(iface, scenario, true)); err != nil {
		return VPPScenarioReport{}, err
	}
	checks := make([]VPPCheck, 0, 2)
	daemon, seen, err := v.startEvidenceDaemon(container, file, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !v.waitDaemonLine(seen, daemon, vppTrafficLogLine) {
		checks = append(checks, failVPPCheck("applied", vppTrafficApplyMissing(scenario), "", seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(scenario, checks), nil
	}
	for _, name := range names {
		ok, text, queryErr := v.awaitPolicer(container, name, true, vppQueryWait)
		if queryErr != nil {
			v.stopVPPProcess(daemon, seen)
			return VPPScenarioReport{}, queryErr
		}
		if !ok {
			checks = append(checks, failVPPCheck("applied", vppClassifyPolicerMissing(scenario, name), text, seen))
			v.stopVPPProcess(daemon, seen)
			return finishVPPScenario(scenario, checks), nil
		}
	}
	if scenario != VPPScenarioTrafficMultiClass {
		ok, text, queryErr := v.awaitQuery(container, "show classify tables", true, vppQueryWait,
			func(value string) bool { return !strings.Contains(value, "No classifier tables configured") })
		if queryErr != nil {
			v.stopVPPProcess(daemon, seen)
			return VPPScenarioReport{}, queryErr
		}
		if !ok {
			checks = append(checks, failVPPCheck("classify-tables", vppClassifyTablesMissing(scenario), text, seen))
			v.stopVPPProcess(daemon, seen)
			return finishVPPScenario(scenario, checks), nil
		}
	}
	ok, text, queryErr := v.awaitQuery(container, vppCommand("show interface features", iface), true, vppQueryWait,
		func(value string) bool { return strings.Contains(strings.ToLower(value), "policer-classify") })
	if queryErr != nil {
		v.stopVPPProcess(daemon, seen)
		return VPPScenarioReport{}, queryErr
	}
	if !ok {
		checks = append(checks, failVPPCheck("classify-binding", vppClassifyBindingMissing(scenario, iface), text, seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(scenario, checks), nil
	}
	checks = append(checks, passVPPCheck("applied", vppClassifyApplied(scenario, iface, names)))
	v.stopVPPProcess(daemon, seen)

	if err := v.writeConfig(work, file, vppTrafficConfig(iface, scenario, false)); err != nil {
		return VPPScenarioReport{}, err
	}
	daemon, seen, err = v.startEvidenceDaemon(container, file, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.stopVPPProcess(daemon, seen)
	for _, name := range names {
		ok, text, queryErr = v.awaitPolicer(container, name, false, vppReconcileWait)
		if queryErr != nil {
			return VPPScenarioReport{}, queryErr
		}
		if !ok {
			checks = append(checks, failVPPCheck("cleanup", vppClassifyCleanupMissing(scenario, name), text, seen))
			return finishVPPScenario(scenario, checks), nil
		}
	}
	checks = append(checks, passVPPCheck("cleanup", vppClassifyCleanup(scenario, names)))
	return finishVPPScenario(scenario, checks), nil
}

func (v *VPP) awaitPolicer(container, name string, want bool, timeout time.Duration) (bool, string, error) {
	return v.awaitQuery(container, "show policer", want, timeout,
		func(text string) bool { return strings.Contains(text, name) })
}

func (v *VPP) runFirewall(container, work string) (VPPScenarioReport, error) {
	iface := v.iface
	file := "firewall.conf"
	if err := v.writeConfig(work, file, vppFirewallConfig(true)); err != nil {
		return VPPScenarioReport{}, err
	}
	checks := make([]VPPCheck, 0, 3)
	daemon, seen, err := v.startEvidenceDaemon(container, file, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !v.waitDaemonLine(seen, daemon, vppFirewallLine) {
		checks = append(checks, failVPPCheck("applied", "firewall config apply log not observed", "", seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioFirewall, checks), nil
	}
	ok, text, err := v.awaitACL(container, true, vppQueryWait)
	if err != nil {
		v.stopVPPProcess(daemon, seen)
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("applied", tbDetail("expected exactly one real VPP ACL with tag ", VPPFirewallACLTag, " after apply"), text, seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioFirewall, checks), nil
	}
	ok, text, err = v.awaitQuery(container, vppCommand("show acl-plugin interface", iface), true, vppQueryWait,
		vppACLBound)
	if err != nil {
		v.stopVPPProcess(daemon, seen)
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("bound", tbDetail("real VPP ACL not bound to interface ", iface), text, seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioFirewall, checks), nil
	}
	checks = append(checks, passVPPCheck("applied", tbDetail("real VPP firewall ACL ", VPPFirewallACLTag, " exists and is bound to ", iface)))
	v.stopVPPProcess(daemon, seen)

	daemon, seen, err = v.startEvidenceDaemon(container, file, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !v.waitDaemonLine(seen, daemon, vppFirewallLine) {
		checks = append(checks, failVPPCheck("restart", "firewall config apply log not observed after restart", "", seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioFirewall, checks), nil
	}
	ok, text, err = v.awaitACL(container, true, vppApplyWait)
	if err != nil {
		v.stopVPPProcess(daemon, seen)
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("restart", tbDetail("expected exactly one real VPP ACL with tag ", VPPFirewallACLTag, " after ze restart with same config"), text, seen))
		v.stopVPPProcess(daemon, seen)
		return finishVPPScenario(VPPScenarioFirewall, checks), nil
	}
	checks = append(checks, passVPPCheck("restart", tbDetail("real VPP firewall ACL ", VPPFirewallACLTag, " survived ze restart with same config")))
	v.stopVPPProcess(daemon, seen)

	if err := v.writeConfig(work, file, vppFirewallConfig(false)); err != nil {
		return VPPScenarioReport{}, err
	}
	daemon, seen, err = v.startEvidenceDaemon(container, file, 0)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	defer v.stopVPPProcess(daemon, seen)
	ok, text, err = v.awaitACL(container, false, vppReconcileWait)
	if err != nil {
		return VPPScenarioReport{}, err
	}
	if !ok {
		checks = append(checks, failVPPCheck("cleanup", tbDetail("real VPP orphan ACL ", VPPFirewallACLTag, " survived ze restart cleanup"), text, seen))
		return finishVPPScenario(VPPScenarioFirewall, checks), nil
	}
	checks = append(checks, passVPPCheck("cleanup", tbDetail("real VPP startup cleanup removed orphan firewall ACL ", VPPFirewallACLTag)))
	return finishVPPScenario(VPPScenarioFirewall, checks), nil
}

func (v *VPP) awaitACL(container string, want bool, timeout time.Duration) (bool, string, error) {
	return v.awaitQuery(container, "show acl-plugin acl", want, timeout,
		func(text string) bool {
			if want {
				return strings.Count(text, "tag {"+VPPFirewallACLTag+"}") == 1
			}
			return strings.Contains(text, VPPFirewallACLTag)
		})
}

func vppACLBound(text string) bool {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "input acl") {
		return true
	}
	return strings.Contains(lower, "inbound")
}

func tbDetail(parts ...string) string {
	var tb textbuf.Buffer
	for _, part := range parts {
		tb.Str(part)
	}
	return tb.String()
}

func vppMissingPolicer(name, suffix string) string {
	return tbDetail("real VPP policer ", name, " ", suffix)
}

func vppPolicerDetail(name, action, iface string) string {
	return tbDetail("real VPP traffic policer ", name, " ", action, " ", iface)
}

func vppTrafficApplyMissing(scenario string) string {
	switch scenario {
	case VPPScenarioTrafficProtocol:
		return "traffic-control protocol apply log not observed"
	case VPPScenarioTrafficDSCP:
		return "traffic-control dscp apply log not observed"
	case VPPScenarioTrafficMultiClass:
		return "traffic-control multi-class apply log not observed"
	}
	return "traffic-control apply log not observed"
}

func vppClassifyPolicerMissing(scenario, name string) string {
	kind := "multi-class"
	if scenario == VPPScenarioTrafficProtocol {
		kind = "protocol-filter"
	}
	if scenario == VPPScenarioTrafficDSCP {
		kind = "dscp-filter"
	}
	return tbDetail("real VPP ", kind, " policer ", name, " not observed")
}

func vppClassifyTablesMissing(scenario string) string {
	if scenario == VPPScenarioTrafficDSCP {
		return "real VPP dscp classify tables not observed"
	}
	return "real VPP classify tables not observed after apply"
}

func vppClassifyBindingMissing(scenario, iface string) string {
	if scenario == VPPScenarioTrafficProtocol {
		return tbDetail("policer-classify feature not bound on ", iface, " (R-1: table never attached)")
	}
	if scenario == VPPScenarioTrafficDSCP {
		return tbDetail("policer-classify feature not bound on ", iface, " for dscp (R-1)")
	}
	return tbDetail("policer-classify feature not bound on ", iface, " for multi-class")
}

const vppClassJoin = " + "

func vppClassifyApplied(scenario, iface string, names []string) string {
	if scenario == VPPScenarioTrafficProtocol {
		return tbDetail("real VPP protocol filter programmed classify tables bound to ", iface,
			" steering to policer ", names[0])
	}
	if scenario == VPPScenarioTrafficDSCP {
		return tbDetail("real VPP dscp filter programmed classify tables bound to ", iface,
			" steering to policer ", names[0])
	}
	return tbDetail("real VPP multi-class steering: policers ", names[0], vppClassJoin, names[1],
		" exist, classify bound to ", iface)
}

func vppClassifyCleanupMissing(scenario, name string) string {
	kind := "multi-class"
	if scenario == VPPScenarioTrafficProtocol {
		kind = "protocol-filter"
	}
	if scenario == VPPScenarioTrafficDSCP {
		kind = "dscp-filter"
	}
	return tbDetail("real VPP ", kind, " policer ", name, " survived removal")
}

func vppClassifyCleanup(scenario string, names []string) string {
	if scenario == VPPScenarioTrafficProtocol {
		return tbDetail("real VPP protocol-filter policer ", names[0], " removed on reconcile")
	}
	if scenario == VPPScenarioTrafficDSCP {
		return tbDetail("real VPP dscp-filter policer ", names[0], " removed on reconcile")
	}
	return tbDetail("real VPP multi-class policers ", names[0], vppClassJoin, names[1], " removed on reconcile")
}
