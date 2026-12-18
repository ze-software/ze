// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- end-to-end functional fixture for dynamic policy address groups.
// Related: register_firewall_dynamic_group.go -- registers firewall/dynamic-group.
// Related: netfilter_fixture_address_group_url_server.go -- isolated daemon and SSH CLI helpers.
// Related: netfilter_fixture_address_group.go -- shared address-group constants and nftables helpers.

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	dynGroupTable        = "dyn_e2e"
	dynGroupRecent       = "recent"
	dynGroupDstSeen      = "dst_seen"
	dynGroupRecentSize   = 1
	dynGroupDstSeenSize  = 4
	dynGroupTimeoutSec   = 60
	dynHelperChainPrefix = "_ze_dyn_"

	dynChainDetect  = "detect"
	dynChainFilter  = "filter"
	dynChainRefresh = "refresh"

	dynTermLearnAccept   = "learn-accept"
	dynTermLearnDrop     = "learn-drop"
	dynTermLearnDst      = "learn-dst"
	dynTermDropRecent    = "drop-recent"
	dynTermRefreshRecent = "refresh-recent"
	dynTermAllowExtra    = "allow-extra"

	dynAddrLocal    = "127.0.0.1"
	dynAddrSenderA  = "127.0.0.2"
	dynAddrSenderB  = "127.0.0.3"
	dynAddrDestOnly = "127.0.0.20"

	dynPortLearnAccept = "24801"
	dynPortFilterDrop  = "24802"
	dynPortRefresh     = "24803"
	dynPortLearnDrop   = "24804"
	dynPortLearnDst    = "24805"
	dynPortAllowExtra  = "24806"

	dynUDPWaitAccept = 500 * time.Millisecond
	dynUDPWaitDrop   = 250 * time.Millisecond

	dynShowGroupCmd        = "show firewall group"
	dynShowGroupRecentCmd  = "show firewall group | limit name recent"
	dynShowRulesetCmd      = "show firewall ruleset | limit name dyn_e2e"
	dynShowDoctorCmd       = "show doctor"
	dynShowDriftCmd        = "show system drift | limit subsystem firewall"
	dynReloadOutcomeOK     = "applied"
	dynDriftStatusClean    = "clean"
	dynCodeDataplaneDrift  = "doctor-dataplane-drift"
	dynCodeFirewallDrift   = "firewall-drift"
	dynCodeFirewallStale   = "firewall-stale-table"
	dynTypeIPv4Addr        = "ipv4_addr"
	dynUDPNet              = "udp4"
	dynProbePayload        = "ze-dyn-e2e-probe"
	dynNFTCommand          = "nft"
	dynNFTFamilyInet       = "inet"
	dynExpectedChainCount  = 3
	dynFilterTermsReloaded = 2

	dynErrNewlineRaw  = "\nraw:\n"
	dynErrColonNL     = ":\n"
	dynErrShowGroup   = "show firewall group recent "
	dynErrRulesetSet  = "show firewall ruleset set "
	dynErrWantOne     = ", want 1\n"
	dynErrWantTimeout = ", want 60\n"
)

// dynShowGroupSummaryRow mirrors one element returned by `show firewall group | json`.
type dynShowGroupSummaryRow struct {
	Name    string   `json:"name"`
	Tables  []string `json:"tables"`
	Members int      `json:"members"`
	Dynamic bool     `json:"dynamic"`
	Size    uint32   `json:"size"`
	Timeout uint32   `json:"timeout"`
	Count   int      `json:"count"`
}

// dynShowGroupSummaryEnvelope wraps the group list when not unwrapped by `| json`.
type dynShowGroupSummaryEnvelope struct {
	Groups []dynShowGroupSummaryRow `json:"groups"`
}

// dynShowGroupElement mirrors one live learned entry in `show firewall group <g> | json`.
type dynShowGroupElement struct {
	Address string `json:"address"`
	Expires string `json:"expires"`
}

// dynShowGroupDetail mirrors `show firewall group | limit name <g> | json` for a dynamic group.
type dynShowGroupDetail struct {
	Name     string                `json:"name"`
	Table    string                `json:"table"`
	Type     string                `json:"type"`
	Dynamic  bool                  `json:"dynamic"`
	Size     uint32                `json:"size"`
	Timeout  uint32                `json:"timeout"`
	Count    int                   `json:"count"`
	Elements []dynShowGroupElement `json:"elements"`
}

// dynShowRulesetTerm mirrors one term row returned by `show firewall ruleset | json`.
type dynShowRulesetTerm struct {
	Name    string `json:"name"`
	Packets uint64 `json:"packets"`
	Bytes   uint64 `json:"bytes"`
}

// dynShowRulesetChain mirrors one chain row returned by `show firewall ruleset | json`.
type dynShowRulesetChain struct {
	Name  string               `json:"name"`
	Terms []dynShowRulesetTerm `json:"terms"`
}

// dynShowRulesetSetElement mirrors one set element returned by `show firewall ruleset | json`.
type dynShowRulesetSetElement struct {
	Value   string `json:"value"`
	Expires string `json:"expires"`
}

// dynShowRulesetSet mirrors one set entry returned by `show firewall ruleset | json`.
type dynShowRulesetSet struct {
	Name     string                     `json:"name"`
	Type     string                     `json:"type"`
	Group    string                     `json:"group"`
	Dynamic  bool                       `json:"dynamic"`
	Size     uint32                     `json:"size"`
	Timeout  uint32                     `json:"timeout"`
	Count    int                        `json:"count"`
	Elements []dynShowRulesetSetElement `json:"elements"`
}

// dynShowRuleset mirrors `show firewall ruleset | limit name <table> | json`.
type dynShowRuleset struct {
	Table  string                `json:"table"`
	Family string                `json:"family"`
	Chains []dynShowRulesetChain `json:"chains"`
	Sets   []dynShowRulesetSet   `json:"sets"`
}

// dynDoctorFinding mirrors one diagnostic entry returned by `show doctor | json`.
type dynDoctorFinding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// dynDoctorAnswer mirrors the JSON envelope returned by `show doctor | json`.
type dynDoctorAnswer struct {
	Diagnostics []dynDoctorFinding `json:"diagnostics"`
}

// dynDriftAnswer mirrors `show system drift | limit subsystem firewall | json`.
type dynDriftAnswer struct {
	Status       string `json:"status"`
	DriftedCount int    `json:"drifted-count"`
}

// dynUDPListeners groups the dedicated high-port UDP loopback sockets bound for
// the dynamic address-group packet probes.
type dynUDPListeners struct {
	learnAccept net.PacketConn
	filterDrop  net.PacketConn
	refresh     net.PacketConn
	learnDrop   net.PacketConn
	learnDst    net.PacketConn
}

// close releases every open UDP listener socket.
func (l *dynUDPListeners) close() {
	if l == nil {
		return
	}
	if l.learnAccept != nil {
		_ = l.learnAccept.Close() //nolint:errcheck // test fixture listener cleanup
	}
	if l.filterDrop != nil {
		_ = l.filterDrop.Close() //nolint:errcheck // test fixture listener cleanup
	}
	if l.refresh != nil {
		_ = l.refresh.Close() //nolint:errcheck // test fixture listener cleanup
	}
	if l.learnDrop != nil {
		_ = l.learnDrop.Close() //nolint:errcheck // test fixture listener cleanup
	}
	if l.learnDst != nil {
		_ = l.learnDst.Close() //nolint:errcheck // test fixture listener cleanup
	}
}

// firewallDynamicGroup proves spec-firewall-dynamic-address-group end-to-end
// against a real ze daemon and Linux kernel nftables: multi-chain learning and
// read-only matching in one inet table, destination-field learning, full-set
// drop verdict preservation with strictly single-counted operator terms, live
// `show firewall group` and `show firewall ruleset` readback without synthetic
// `_ze_dyn_` helper chain leakage, drift-free `show doctor` and `show system
// drift`, and in-place reload retention of learned entries and remaining
// timeouts.
func firewallDynamicGroup(ctx context.Context, args []string) error {
	sshPort, err := parseSSHPortArg(args, 0, "usage: firewall/dynamic-group <ssh-port>")
	if err != nil {
		return err
	}

	workDir, err := filepath.Abs("firewall-dynamic-group")
	if err != nil {
		return err
	}
	initialCfg := buildDynGroupConfig(sshPort, false)
	d, err := startAddressGroupURLDaemon(ctx, workDir, "dyn-group.conf", initialCfg, sshPort, nil)
	if err != nil {
		return err
	}
	defer d.stop()

	recentSet, _ := policygroup.SetNames(dynGroupRecent)
	dstSet, _ := policygroup.SetNames(dynGroupDstSeen)
	if err := waitDynTableReady(ctx, d, recentSet, dstSet); err != nil {
		return err
	}

	listeners, err := bindDynUDPListeners(ctx)
	if err != nil {
		return err
	}
	defer listeners.close()

	// 1. Multi-chain learning: detect learns 127.0.0.2 into pg4_recent; filter drops 127.0.0.2 and accepts 127.0.0.3.
	if err := verifyDynMultiChainLearning(ctx, listeners); err != nil {
		return err
	}

	// 2. Destination-field learning: detect learns 127.0.0.20 (not 127.0.0.2) into pg4_dst_seen.
	dstSetOut, err := verifyDynDestinationField(ctx, listeners)
	if err != nil {
		return err
	}

	// 3. Refresh at capacity via chain refresh and full-set saturation with drop verdict on detect.
	recentSetOut, err := verifyDynFullSetDropAndRefresh(ctx, listeners)
	if err != nil {
		return err
	}

	// 4. Verify show firewall group, show firewall group recent, and show firewall ruleset dyn_e2e.
	rawGroupDetail, groupDetailBefore, rawRulesetBefore, err := verifyDynShowReadback(ctx, d, recentSet, dstSet)
	if err != nil {
		return err
	}
	beforeReloadExpiry, err := time.ParseDuration(groupDetailBefore.Elements[0].Expires)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("parse pre-reload expires ").Quoted(groupDetailBefore.Elements[0].Expires).Str(": ").Err(err)
		return errors.New(tb.String())
	}

	// 5. Verify show doctor and show system drift report zero firewall drift before reload.
	if err := verifyDynZeroDrift(ctx, d, "before-reload"); err != nil {
		return err
	}

	// 6. Live reload adding an unrelated term to dyn_e2e preserves 127.0.0.2 and remaining timeout.
	rawGroupAfter, err := verifyDynReloadRetention(ctx, d, sshPort, listeners, beforeReloadExpiry)
	if err != nil {
		return err
	}

	// 7. Verify show doctor and show system drift still report zero firewall drift after reload.
	if err := verifyDynZeroDrift(ctx, d, "after-reload"); err != nil {
		return err
	}

	var out textbuf.Buffer
	out.Str(recentSetOut).Byte('\n')
	out.Str(dstSetOut).Byte('\n')
	out.Str(rawGroupDetail).Byte('\n')
	out.Str(rawRulesetBefore).Byte('\n')
	out.Str(rawGroupAfter).Byte('\n')
	out.Str("OK: firewall-dynamic-group verified multi-chain learning, destination field, full-set verdict, show readback, drift-free audit, and in-place reload retention\n")
	return out.StdOut()
}

func buildDynGroupConfig(sshPort string, includeExtraTerm bool) string {
	var tb textbuf.Buffer
	tb.Str(agBaseSystemAndSSH(sshPort, false))
	tb.Str("policy {\n")
	tb.Str("\taddress-group ").Str(dynGroupRecent).Str(" {\n")
	tb.Str("\t\tdynamic {\n\t\t\tfamily ipv4;\n\t\t\ttimeout ").Int(dynGroupTimeoutSec).
		Str(";\n\t\t\tsize ").Int(dynGroupRecentSize).Str(";\n\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("\taddress-group ").Str(dynGroupDstSeen).Str(" {\n")
	tb.Str("\t\tdynamic {\n\t\t\tfamily ipv4;\n\t\t\ttimeout ").Int(dynGroupTimeoutSec).
		Str(";\n\t\t\tsize ").Int(dynGroupDstSeenSize).Str(";\n\t\t}\n")
	tb.Str("\t}\n")
	tb.Str("}\n")
	tb.Str("firewall {\n\tbackend kernel;\n\ttable ").Str(dynGroupTable).Str(" {\n\t\tfamily inet;\n")
	tb.Str("\t\tchain ").Str(dynChainDetect).Str(" {\n")
	tb.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 0;\n\t\t\tpolicy accept;\n")
	tb.Str("\t\t\tterm ").Str(dynTermLearnAccept).Str(" {\n")
	tb.Str("\t\t\t\twhen { protocol udp; destination-port ").Str(dynPortLearnAccept).Str("; }\n")
	tb.Str("\t\t\t\tthen { add-to-group { group @").Str(dynGroupRecent).Str("; field source; } accept; }\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t\tterm ").Str(dynTermLearnDrop).Str(" {\n")
	tb.Str("\t\t\t\twhen { protocol udp; destination-port ").Str(dynPortLearnDrop).Str("; }\n")
	tb.Str("\t\t\t\tthen { add-to-group { group @").Str(dynGroupRecent).Str("; field source; } drop; }\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t\tterm ").Str(dynTermLearnDst).Str(" {\n")
	tb.Str("\t\t\t\twhen { protocol udp; destination-port ").Str(dynPortLearnDst).Str("; }\n")
	tb.Str("\t\t\t\tthen { add-to-group { group @").Str(dynGroupDstSeen).Str("; field destination; } accept; }\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t}\n")
	tb.Str("\t\tchain ").Str(dynChainFilter).Str(" {\n")
	tb.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 10;\n\t\t\tpolicy accept;\n")
	tb.Str("\t\t\tterm ").Str(dynTermDropRecent).Str(" {\n")
	tb.Str("\t\t\t\twhen { protocol udp; destination-port ").Str(dynPortFilterDrop).
		Str("; source-address @").Str(dynGroupRecent).Str("; }\n")
	tb.Str("\t\t\t\tthen { drop; }\n")
	tb.Str("\t\t\t}\n")
	if includeExtraTerm {
		tb.Str("\t\t\tterm ").Str(dynTermAllowExtra).Str(" {\n")
		tb.Str("\t\t\t\twhen { protocol udp; destination-port ").Str(dynPortAllowExtra).Str("; }\n")
		tb.Str("\t\t\t\tthen { accept; }\n")
		tb.Str("\t\t\t}\n")
	}
	tb.Str("\t\t}\n")
	tb.Str("\t\tchain ").Str(dynChainRefresh).Str(" {\n")
	tb.Str("\t\t\ttype filter;\n\t\t\thook input;\n\t\t\tpriority 20;\n\t\t\tpolicy accept;\n")
	tb.Str("\t\t\tterm ").Str(dynTermRefreshRecent).Str(" {\n")
	tb.Str("\t\t\t\twhen { protocol udp; destination-port ").Str(dynPortRefresh).Str("; }\n")
	tb.Str("\t\t\t\tthen { add-to-group { group @").Str(dynGroupRecent).Str("; field source; } accept; }\n")
	tb.Str("\t\t\t}\n")
	tb.Str("\t\t}\n")
	tb.Str("\t}\n}\n")
	return tb.String()
}

func waitDynTableReady(ctx context.Context, d *addressGroupURLDaemon, recentSet, dstSet string) error {
	kernelTable := addressGroupTablePrefix + dynGroupTable
	var lastOut string
	var lastErr error
	if !Poll(ctx, agURLPollAttempts, agURLPollDelay, func() bool {
		out, err := netfilterCommandOutput(ctx, dynNFTCommand, "list", "table", dynNFTFamilyInet, kernelTable)
		// refuse-by-default: guards Poll -- an unreadable table cannot prove firewall startup applied the dynamic sets.
		if err != nil {
			lastErr = err
			return false
		}
		lastOut = out
		if !strings.Contains(out, recentSet) {
			return false
		}
		return strings.Contains(out, dstSet)
	}) {
		var tb textbuf.Buffer
		tb.Str("kernel table ").Str(kernelTable).Str(" never held ").Str(recentSet).Str(" and ").Str(dstSet)
		if lastErr != nil {
			tb.Str(": ").Err(lastErr)
		}
		tb.Str("\nlast nft output:\n").Str(lastOut).Str("\ndaemon log:\n").Str(d.logContents())
		return errors.New(tb.String())
	}
	return nil
}

func bindDynUDPListeners(ctx context.Context) (*dynUDPListeners, error) {
	lc := net.ListenConfig{}
	l := &dynUDPListeners{}
	var err error
	l.learnAccept, err = lc.ListenPacket(ctx, dynUDPNet, net.JoinHostPort(dynAddrLocal, dynPortLearnAccept))
	if err != nil {
		return nil, err
	}
	l.filterDrop, err = lc.ListenPacket(ctx, dynUDPNet, net.JoinHostPort(dynAddrLocal, dynPortFilterDrop))
	if err != nil {
		l.close()
		return nil, err
	}
	l.refresh, err = lc.ListenPacket(ctx, dynUDPNet, net.JoinHostPort(dynAddrLocal, dynPortRefresh))
	if err != nil {
		l.close()
		return nil, err
	}
	l.learnDrop, err = lc.ListenPacket(ctx, dynUDPNet, net.JoinHostPort(dynAddrLocal, dynPortLearnDrop))
	if err != nil {
		l.close()
		return nil, err
	}
	l.learnDst, err = lc.ListenPacket(ctx, dynUDPNet, net.JoinHostPort(dynAddrDestOnly, dynPortLearnDst))
	if err != nil {
		l.close()
		return nil, err
	}
	return l, nil
}

func sendDynUDPProbe(ctx context.Context, listener net.PacketConn, srcIP, dstHost, dstPort string, wait time.Duration) (bool, error) {
	dialer := net.Dialer{
		LocalAddr: &net.UDPAddr{IP: net.ParseIP(srcIP)},
	}
	target := net.JoinHostPort(dstHost, dstPort)
	conn, err := dialer.DialContext(ctx, dynUDPNet, target)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("dial udp4 ").Str(srcIP).Str(" -> ").Str(target).Str(": ").Err(err)
		return false, errors.New(tb.String())
	}
	defer conn.Close() //nolint:errcheck // test probe socket cleanup

	if _, err := conn.Write([]byte(dynProbePayload)); err != nil {
		var tb textbuf.Buffer
		tb.Str("write udp4 ").Str(srcIP).Str(" -> ").Str(target).Str(": ").Err(err)
		return false, errors.New(tb.String())
	}
	if err := listener.SetReadDeadline(time.Now().Add(wait)); err != nil {
		return false, err
	}
	buf := make([]byte, 64)
	_, _, err = listener.ReadFrom(buf)
	if err == nil {
		return true, nil
	}
	if netErr, ok := errors.AsType[net.Error](err); ok {
		if netErr.Timeout() {
			return false, nil
		}
	}
	var tb textbuf.Buffer
	tb.Str("read udp4 on ").Str(target).Str(": ").Err(err)
	return false, errors.New(tb.String())
}

func verifyDynMultiChainLearning(ctx context.Context, l *dynUDPListeners) error {
	delivered, err := sendDynUDPProbe(ctx, l.learnAccept, dynAddrSenderA, dynAddrLocal, dynPortLearnAccept, dynUDPWaitAccept)
	if err != nil {
		return err
	}
	if !delivered {
		return errors.New("packet from 127.0.0.2 to detect learn-accept (24801) was not delivered")
	}

	recentOut, err := addressGroupSetRead(ctx, dynGroupTable, dynGroupRecent)
	if err != nil {
		return err
	}
	if !dynSetContainsIP(recentOut, dynAddrSenderA) {
		var tb textbuf.Buffer
		tb.Str("kernel set pg4_recent missing 127.0.0.2 after detect learn-accept:\n").Str(recentOut)
		return errors.New(tb.String())
	}

	blocked, err := sendDynUDPProbe(ctx, l.filterDrop, dynAddrSenderA, dynAddrLocal, dynPortFilterDrop, dynUDPWaitDrop)
	if err != nil {
		return err
	}
	if blocked {
		return errors.New("learned 127.0.0.2 was accepted by read-only chain filter (24802) instead of dropped")
	}

	unlearnedAccepted, err := sendDynUDPProbe(ctx, l.filterDrop, dynAddrSenderB, dynAddrLocal, dynPortFilterDrop, dynUDPWaitAccept)
	if err != nil {
		return err
	}
	if !unlearnedAccepted {
		return errors.New("unlearned 127.0.0.3 was dropped by read-only chain filter (24802)")
	}
	return nil
}

// dynSetContainsIP reports whether `nft list set` output contains ip as an exact token,
// preventing prefix collisions such as "127.0.0.2" matching "127.0.0.20".
func dynSetContainsIP(nftOut, ip string) bool {
	tokens := strings.FieldsFunc(nftOut, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', ',', '{', '}':
			return true
		default:
			return false
		}
	})
	return slices.Contains(tokens, ip)
}

func verifyDynDestinationField(ctx context.Context, l *dynUDPListeners) (string, error) {
	delivered, err := sendDynUDPProbe(ctx, l.learnDst, dynAddrSenderA, dynAddrDestOnly, dynPortLearnDst, dynUDPWaitAccept)
	if err != nil {
		return "", err
	}
	if !delivered {
		return "", errors.New("packet from 127.0.0.2 to 127.0.0.20:24805 (field destination) was not delivered")
	}

	dstOut, err := addressGroupSetRead(ctx, dynGroupTable, dynGroupDstSeen)
	if err != nil {
		return "", err
	}
	if !dynSetContainsIP(dstOut, dynAddrDestOnly) {
		var tb textbuf.Buffer
		tb.Str("kernel set pg4_dst_seen missing destination 127.0.0.20:\n").Str(dstOut)
		return "", errors.New(tb.String())
	}
	if dynSetContainsIP(dstOut, dynAddrSenderA) {
		var tb textbuf.Buffer
		tb.Str("kernel set pg4_dst_seen unexpectedly learned source 127.0.0.2:\n").Str(dstOut)
		return "", errors.New(tb.String())
	}
	return dstOut, nil
}

func verifyDynFullSetDropAndRefresh(ctx context.Context, l *dynUDPListeners) (string, error) {
	// Refresh existing key 127.0.0.2 through separate writer chain refresh while set is at size 1.
	refreshed, err := sendDynUDPProbe(ctx, l.refresh, dynAddrSenderA, dynAddrLocal, dynPortRefresh, dynUDPWaitAccept)
	if err != nil {
		return "", err
	}
	if !refreshed {
		return "", errors.New("refresh packet from 127.0.0.2 to chain refresh (24803) was not accepted")
	}

	// Send new sender 127.0.0.3 to learn-drop (24804) while pg4_recent is saturated at size 1.
	delivered, err := sendDynUDPProbe(ctx, l.learnDrop, dynAddrSenderB, dynAddrLocal, dynPortLearnDrop, dynUDPWaitDrop)
	if err != nil {
		return "", err
	}
	if delivered {
		return "", errors.New("full-set saturation skipped drop verdict on detect learn-drop (24804) for 127.0.0.3")
	}

	recentOut, err := addressGroupSetRead(ctx, dynGroupTable, dynGroupRecent)
	if err != nil {
		return "", err
	}
	if !dynSetContainsIP(recentOut, dynAddrSenderA) {
		var tb textbuf.Buffer
		tb.Str("full-set saturation displaced existing 127.0.0.2 from pg4_recent:\n").Str(recentOut)
		return "", errors.New(tb.String())
	}
	if dynSetContainsIP(recentOut, dynAddrSenderB) {
		var tb textbuf.Buffer
		tb.Str("saturated size-1 pg4_recent unexpectedly admitted 127.0.0.3:\n").Str(recentOut)
		return "", errors.New(tb.String())
	}
	return recentOut, nil
}

func verifyDynShowReadback(ctx context.Context, d *addressGroupURLDaemon, recentSet, dstSet string) (rawGroupDetail string, detail dynShowGroupDetail, rawRuleset string, err error) {
	summaryRows, rawSummary, err := fetchDynGroupSummary(ctx, d)
	if err != nil {
		return "", dynShowGroupDetail{}, "", err
	}
	if err := assertDynGroupSummary(summaryRows, rawSummary); err != nil {
		return "", dynShowGroupDetail{}, "", err
	}

	detail, rawGroupDetail, err = fetchDynGroupDetail(ctx, d)
	if err != nil {
		return "", dynShowGroupDetail{}, "", err
	}
	if err := assertDynGroupDetail(detail, rawGroupDetail); err != nil {
		return "", dynShowGroupDetail{}, "", err
	}

	ruleset, rawRuleset, err := fetchDynRuleset(ctx, d)
	if err != nil {
		return "", dynShowGroupDetail{}, "", err
	}
	if err := assertDynRulesetBeforeReload(ruleset, rawRuleset, recentSet, dstSet); err != nil {
		return "", dynShowGroupDetail{}, "", err
	}
	return rawGroupDetail, detail, rawRuleset, nil
}

func fetchDynGroupSummary(ctx context.Context, d *addressGroupURLDaemon) ([]dynShowGroupSummaryRow, string, error) {
	raw, err := d.cli(ctx, dynShowGroupCmd+addressGroupJSONPipe)
	if err != nil {
		return nil, "", err
	}
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "[") {
		var rows []dynShowGroupSummaryRow
		if err := json.Unmarshal([]byte(trimmed), &rows); err != nil {
			var tb textbuf.Buffer
			tb.Str("decode show firewall group array: ").Err(err).Str(dynErrNewlineRaw).Str(raw)
			return nil, raw, errors.New(tb.String())
		}
		return rows, raw, nil
	}
	var env dynShowGroupSummaryEnvelope
	if err := json.Unmarshal([]byte(trimmed), &env); err != nil {
		var tb textbuf.Buffer
		tb.Str("decode show firewall group envelope: ").Err(err).Str(dynErrNewlineRaw).Str(raw)
		return nil, raw, errors.New(tb.String())
	}
	return env.Groups, raw, nil
}

func assertDynGroupSummary(rows []dynShowGroupSummaryRow, raw string) error {
	var recentRow, dstRow *dynShowGroupSummaryRow
	for i := range rows {
		if rows[i].Name == dynGroupRecent {
			recentRow = &rows[i]
		}
		if rows[i].Name == dynGroupDstSeen {
			dstRow = &rows[i]
		}
	}
	if recentRow == nil {
		return errors.New("show firewall group missing recent row" + dynErrColonNL + raw)
	}
	if !recentRow.Dynamic {
		return errors.New(dynErrShowGroup + "dynamic=false" + dynErrColonNL + raw)
	}
	if recentRow.Size != dynGroupRecentSize {
		var tb textbuf.Buffer
		tb.Str(dynErrShowGroup).Str("size=").Uint(uint64(recentRow.Size)).Str(dynErrWantOne).Str(raw)
		return errors.New(tb.String())
	}
	if recentRow.Timeout != dynGroupTimeoutSec {
		var tb textbuf.Buffer
		tb.Str(dynErrShowGroup).Str("timeout=").Uint(uint64(recentRow.Timeout)).Str(dynErrWantTimeout).Str(raw)
		return errors.New(tb.String())
	}
	if recentRow.Count < 1 {
		var tb textbuf.Buffer
		tb.Str(dynErrShowGroup).Str("count=").Int(int64(recentRow.Count)).Str(", want >= 1\n").Str(raw)
		return errors.New(tb.String())
	}
	if dstRow == nil {
		return errors.New("show firewall group missing dst_seen row" + dynErrColonNL + raw)
	}
	if !dstRow.Dynamic {
		return errors.New("show firewall group dst_seen dynamic=false" + dynErrColonNL + raw)
	}
	if dstRow.Count < 1 {
		var tb textbuf.Buffer
		tb.Str("show firewall group dst_seen count=").Int(int64(dstRow.Count)).Str(", want >= 1\n").Str(raw)
		return errors.New(tb.String())
	}
	return nil
}

func fetchDynGroupDetail(ctx context.Context, d *addressGroupURLDaemon) (dynShowGroupDetail, string, error) {
	raw, err := d.cli(ctx, dynShowGroupRecentCmd+addressGroupJSONPipe)
	if err != nil {
		return dynShowGroupDetail{}, "", err
	}
	var detail dynShowGroupDetail
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &detail); err != nil {
		var tb textbuf.Buffer
		tb.Str("decode ").Str(dynErrShowGroup).Str(": ").Err(err).Str(dynErrNewlineRaw).Str(raw)
		return dynShowGroupDetail{}, raw, errors.New(tb.String())
	}
	return detail, raw, nil
}

func assertDynGroupDetail(detail dynShowGroupDetail, raw string) error {
	if detail.Name != dynGroupRecent {
		return errors.New(dynErrShowGroup + "name mismatch" + dynErrColonNL + raw)
	}
	if detail.Table != dynGroupTable {
		return errors.New(dynErrShowGroup + "table mismatch" + dynErrColonNL + raw)
	}
	if detail.Type != dynTypeIPv4Addr {
		return errors.New(dynErrShowGroup + "type mismatch" + dynErrColonNL + raw)
	}
	if !detail.Dynamic {
		return errors.New(dynErrShowGroup + "dynamic=false" + dynErrColonNL + raw)
	}
	if detail.Size != dynGroupRecentSize {
		var tb textbuf.Buffer
		tb.Str(dynErrShowGroup).Str("size=").Uint(uint64(detail.Size)).Str(dynErrWantOne).Str(raw)
		return errors.New(tb.String())
	}
	if detail.Timeout != dynGroupTimeoutSec {
		var tb textbuf.Buffer
		tb.Str(dynErrShowGroup).Str("timeout=").Uint(uint64(detail.Timeout)).Str(dynErrWantTimeout).Str(raw)
		return errors.New(tb.String())
	}
	if detail.Count != 1 {
		var tb textbuf.Buffer
		tb.Str(dynErrShowGroup).Str("count=").Int(int64(detail.Count)).Str(dynErrWantOne).Str(raw)
		return errors.New(tb.String())
	}
	if len(detail.Elements) != 1 {
		var tb textbuf.Buffer
		tb.Str(dynErrShowGroup).Str("elements len=").Int(int64(len(detail.Elements))).Str(dynErrWantOne).Str(raw)
		return errors.New(tb.String())
	}
	if detail.Elements[0].Address != dynAddrSenderA {
		return errors.New(dynErrShowGroup + "element address mismatch" + dynErrColonNL + raw)
	}
	if detail.Elements[0].Expires == "" {
		return errors.New(dynErrShowGroup + "element missing expires" + dynErrColonNL + raw)
	}
	if detail.Elements[0].Expires == "0s" {
		return errors.New(dynErrShowGroup + "element expires=0s" + dynErrColonNL + raw)
	}
	return nil
}

func fetchDynRuleset(ctx context.Context, d *addressGroupURLDaemon) (dynShowRuleset, string, error) {
	raw, err := d.cli(ctx, dynShowRulesetCmd+addressGroupJSONPipe)
	if err != nil {
		return dynShowRuleset{}, "", err
	}
	var rs dynShowRuleset
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &rs); err != nil {
		var tb textbuf.Buffer
		tb.Str("decode show firewall ruleset dyn_e2e: ").Err(err).Str(dynErrNewlineRaw).Str(raw)
		return dynShowRuleset{}, raw, errors.New(tb.String())
	}
	return rs, raw, nil
}

func assertDynRulesetNoHelperChains(rs dynShowRuleset, raw string, wantChains int) error {
	if rs.Table != dynGroupTable {
		return errors.New("show firewall ruleset table mismatch" + dynErrColonNL + raw)
	}
	for _, ch := range rs.Chains {
		if strings.HasPrefix(ch.Name, dynHelperChainPrefix) {
			var tb textbuf.Buffer
			tb.Str("show firewall ruleset leaked synthetic helper chain ").Quoted(ch.Name).Str(dynErrColonNL).Str(raw)
			return errors.New(tb.String())
		}
	}
	if len(rs.Chains) != wantChains {
		var tb textbuf.Buffer
		tb.Str("show firewall ruleset chains len=").Int(int64(len(rs.Chains))).Str(", want ").Int(int64(wantChains)).Byte('\n').Str(raw)
		return errors.New(tb.String())
	}
	return nil
}

func findDynRulesetTerm(rs dynShowRuleset, chainName, termName string) (dynShowRulesetTerm, bool) {
	for _, ch := range rs.Chains {
		if ch.Name != chainName {
			continue
		}
		for _, term := range ch.Terms {
			if term.Name == termName {
				return term, true
			}
		}
	}
	return dynShowRulesetTerm{}, false
}

func assertDynRulesetBeforeReload(rs dynShowRuleset, raw, recentSet, dstSet string) error {
	if err := assertDynRulesetNoHelperChains(rs, raw, dynExpectedChainCount); err != nil {
		return err
	}

	for _, want := range []struct {
		chain   string
		term    string
		packets uint64
	}{
		{dynChainDetect, dynTermLearnAccept, 1},
		{dynChainDetect, dynTermLearnDrop, 1},
		{dynChainDetect, dynTermLearnDst, 1},
		{dynChainFilter, dynTermDropRecent, 1},
		{dynChainRefresh, dynTermRefreshRecent, 1},
	} {
		got, found := findDynRulesetTerm(rs, want.chain, want.term)
		if !found {
			var tb textbuf.Buffer
			tb.Str("show firewall ruleset missing ").Str(want.chain).Byte('/').Str(want.term).Str(dynErrColonNL).Str(raw)
			return errors.New(tb.String())
		}
		if got.Packets != want.packets {
			var tb textbuf.Buffer
			tb.Str("show firewall ruleset ").Str(want.chain).Byte('/').Str(want.term).Str(" packets=").
				Uint(got.Packets).Str(", want strictly ").Uint(want.packets).Byte('\n').Str(raw)
			return errors.New(tb.String())
		}
	}

	var recentRow, dstRow *dynShowRulesetSet
	for i := range rs.Sets {
		if rs.Sets[i].Name == recentSet {
			recentRow = &rs.Sets[i]
		}
		if rs.Sets[i].Name == dstSet {
			dstRow = &rs.Sets[i]
		}
	}
	if recentRow == nil {
		return errors.New("show firewall ruleset missing set " + recentSet + dynErrColonNL + raw)
	}
	if err := assertDynRulesetSet(recentRow, dynGroupRecent, dynGroupRecentSize, dynAddrSenderA, raw); err != nil {
		return err
	}
	if dstRow == nil {
		return errors.New("show firewall ruleset missing set " + dstSet + dynErrColonNL + raw)
	}
	return assertDynRulesetSet(dstRow, dynGroupDstSeen, dynGroupDstSeenSize, dynAddrDestOnly, raw)
}

func assertDynRulesetSet(setRow *dynShowRulesetSet, wantGroup string, wantSize uint32, wantAddr, raw string) error {
	if !setRow.Dynamic {
		return errors.New(dynErrRulesetSet + setRow.Name + " dynamic=false" + dynErrColonNL + raw)
	}
	if setRow.Group != wantGroup {
		return errors.New(dynErrRulesetSet + setRow.Name + " group mismatch" + dynErrColonNL + raw)
	}
	if setRow.Size != wantSize {
		var tb textbuf.Buffer
		tb.Str(dynErrRulesetSet).Str(setRow.Name).Str(" size=").Uint(uint64(setRow.Size)).
			Str(", want ").Uint(uint64(wantSize)).Byte('\n').Str(raw)
		return errors.New(tb.String())
	}
	if setRow.Timeout != dynGroupTimeoutSec {
		var tb textbuf.Buffer
		tb.Str(dynErrRulesetSet).Str(setRow.Name).Str(" timeout=").Uint(uint64(setRow.Timeout)).Str(dynErrWantTimeout).Str(raw)
		return errors.New(tb.String())
	}
	if setRow.Count != 1 {
		var tb textbuf.Buffer
		tb.Str(dynErrRulesetSet).Str(setRow.Name).Str(" count=").Int(int64(setRow.Count)).Str(dynErrWantOne).Str(raw)
		return errors.New(tb.String())
	}
	if len(setRow.Elements) != 1 {
		var tb textbuf.Buffer
		tb.Str(dynErrRulesetSet).Str(setRow.Name).Str(" elements len=").Int(int64(len(setRow.Elements))).Str(dynErrWantOne).Str(raw)
		return errors.New(tb.String())
	}
	if setRow.Elements[0].Value != wantAddr {
		return errors.New(dynErrRulesetSet + setRow.Name + " element value mismatch" + dynErrColonNL + raw)
	}
	if setRow.Elements[0].Expires == "" {
		return errors.New(dynErrRulesetSet + setRow.Name + " element missing expires" + dynErrColonNL + raw)
	}
	return nil
}

func verifyDynZeroDrift(ctx context.Context, d *addressGroupURLDaemon, stage string) error {
	rawDoc, err := d.cli(ctx, dynShowDoctorCmd+addressGroupJSONPipe)
	if err != nil {
		return err
	}
	var doc dynDoctorAnswer
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawDoc)), &doc); err != nil {
		var tb textbuf.Buffer
		tb.Str(stage).Str(": decode show doctor: ").Err(err).Str(dynErrNewlineRaw).Str(rawDoc)
		return errors.New(tb.String())
	}
	for _, f := range doc.Diagnostics {
		if f.Code == dynCodeDataplaneDrift {
			var tb textbuf.Buffer
			tb.Str(stage).Str(": show doctor reported dataplane drift: ").Str(f.Message).Str(dynErrNewlineRaw).Str(rawDoc)
			return errors.New(tb.String())
		}
		if strings.Contains(f.Code, dynCodeFirewallDrift) {
			var tb textbuf.Buffer
			tb.Str(stage).Str(": show doctor reported firewall drift: ").Str(f.Message).Str(dynErrNewlineRaw).Str(rawDoc)
			return errors.New(tb.String())
		}
		if strings.Contains(f.Code, dynCodeFirewallStale) {
			var tb textbuf.Buffer
			tb.Str(stage).Str(": show doctor reported stale firewall table: ").Str(f.Message).Str(dynErrNewlineRaw).Str(rawDoc)
			return errors.New(tb.String())
		}
	}

	rawDrift, err := d.cli(ctx, dynShowDriftCmd+addressGroupJSONPipe)
	if err != nil {
		return err
	}
	var dr dynDriftAnswer
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawDrift)), &dr); err != nil {
		var tb textbuf.Buffer
		tb.Str(stage).Str(": decode show system drift firewall: ").Err(err).Str(dynErrNewlineRaw).Str(rawDrift)
		return errors.New(tb.String())
	}
	if dr.Status != dynDriftStatusClean {
		var tb textbuf.Buffer
		tb.Str(stage).Str(": show system drift firewall status=").Quoted(dr.Status).Str(", want clean").Str(dynErrNewlineRaw).Str(rawDrift)
		return errors.New(tb.String())
	}
	if dr.DriftedCount != 0 {
		var tb textbuf.Buffer
		tb.Str(stage).Str(": show system drift firewall drifted-count=").Int(int64(dr.DriftedCount)).Str(", want 0").Str(dynErrNewlineRaw).Str(rawDrift)
		return errors.New(tb.String())
	}
	return nil
}

func verifyDynReloadRetention(
	ctx context.Context,
	d *addressGroupURLDaemon,
	sshPort string,
	l *dynUDPListeners,
	beforeReloadExpiry time.Duration,
) (string, error) {
	updatedCfg := buildDynGroupConfig(sshPort, true)
	reloadSt, err := d.reloadConfig(ctx, updatedCfg)
	if err != nil {
		return "", err
	}
	if reloadSt.LastOutcome != dynReloadOutcomeOK {
		var tb textbuf.Buffer
		tb.Str("live reload adding unrelated term failed: outcome=").Quoted(reloadSt.LastOutcome).
			Str("\ndaemon log:\n").Str(d.logContents())
		return "", errors.New(tb.String())
	}

	// Verify kernel set pg4_recent still holds 127.0.0.2 directly after reload.
	recentAfter, err := addressGroupSetRead(ctx, dynGroupTable, dynGroupRecent)
	if err != nil {
		return "", err
	}
	if !dynSetContainsIP(recentAfter, dynAddrSenderA) {
		var tb textbuf.Buffer
		tb.Str("unrelated reload wiped 127.0.0.2 from kernel set pg4_recent:\n").Str(recentAfter)
		return "", errors.New(tb.String())
	}

	// Verify show firewall group recent reports 127.0.0.2 with preserved remaining timeout.
	afterDetail, rawAfterGroup, err := fetchDynGroupDetail(ctx, d)
	if err != nil {
		return "", err
	}
	if err := assertDynGroupDetail(afterDetail, rawAfterGroup); err != nil {
		return "", err
	}
	afterReloadExpiry, err := time.ParseDuration(afterDetail.Elements[0].Expires)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("parse post-reload expires ").Quoted(afterDetail.Elements[0].Expires).Str(": ").Err(err)
		return "", errors.New(tb.String())
	}
	if afterReloadExpiry > beforeReloadExpiry {
		var tb textbuf.Buffer
		tb.Str("unrelated reload reset remaining timeout: before=").Str(beforeReloadExpiry.String()).
			Str(" after=").Str(afterReloadExpiry.String()).Str("\n").Str(rawAfterGroup)
		return "", errors.New(tb.String())
	}

	// Verify show firewall ruleset now shows allow-extra in filter and zero _ze_dyn_ helper chains.
	rsAfter, rawAfterRuleset, err := fetchDynRuleset(ctx, d)
	if err != nil {
		return "", err
	}
	if err := assertDynRulesetNoHelperChains(rsAfter, rawAfterRuleset, dynExpectedChainCount); err != nil {
		return "", err
	}
	if _, found := findDynRulesetTerm(rsAfter, dynChainFilter, dynTermAllowExtra); !found {
		return "", errors.New("show firewall ruleset missing newly reloaded term allow-extra" + dynErrColonNL + rawAfterRuleset)
	}
	for _, ch := range rsAfter.Chains {
		if ch.Name != dynChainFilter {
			continue
		}
		if len(ch.Terms) != dynFilterTermsReloaded {
			var tb textbuf.Buffer
			tb.Str("show firewall ruleset filter terms after reload=").Int(int64(len(ch.Terms))).
				Str(", want ").Int(dynFilterTermsReloaded).Byte('\n').Str(rawAfterRuleset)
			return "", errors.New(tb.String())
		}
	}

	// Verify retained 127.0.0.2 is still actively dropped by read-only chain filter after reload.
	deliveredAfterReload, err := sendDynUDPProbe(ctx, l.filterDrop, dynAddrSenderA, dynAddrLocal, dynPortFilterDrop, dynUDPWaitDrop)
	if err != nil {
		return "", err
	}
	if deliveredAfterReload {
		return "", errors.New("retained 127.0.0.2 was accepted by chain filter (24802) after unrelated reload")
	}

	return rawAfterGroup, nil
}
