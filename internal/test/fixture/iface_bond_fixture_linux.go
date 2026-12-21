//go:build linux

// Design: docs/architecture/iface/management.md -- real-kernel bond and LACP functional test drivers
// Related: register_iface_bond_linux.go -- fixture name registrations
// Related: iface_bond_helpers_linux.go -- shared pure-netlink helpers and daemon lifecycle

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	bondShowTriggerFile = "bond-lacp-check"
	bondShowResultFile  = "bond-lacp-show.json"
	bondShowStopFile    = "bond-lacp-stop"

	bondDevZBA0  = "zba0"
	bondDevZBA1  = "zba1"
	bondDevZBM0  = "zbm0"
	bondDevZBM1  = "zbm1"
	bondDevZBM3  = "zbm3"
	bondDevZBV0  = "zbv0"
	bondDevZBV1  = "zbv1"
	bondDevZBR0  = "zbr0"
	bondDevZBR1  = "zbr1"
	bondDevZBRB0 = "zbrb0"
)

// ifaceBondLACPApply validates AC-1, AC-2, and AC-3 on a real kernel:
// 802.3ad fast negotiation against a peer netns bond, show interface JSON
// readback with zero fabricated LACPDU counters, static bond modes, and
// carrier drop/recovery under min-links 2.
func ifaceBondLACPApply(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/iface-bond-lacp-apply takes no arguments")
	}
	peerNS, err := newBondPeerNS()
	if err != nil {
		return err
	}
	defer peerNS.Close()
	defer bondCleanupLinks("zbab0", "zbab1", "zbab2", "zbab3", "zbab4", bondDevZBA0, bondDevZBA1, "zbas0", "zbas1")

	for _, pair := range [][2]string{{bondDevZBA0, "zba0p"}, {bondDevZBA1, "zba1p"}} {
		if err := addBondVethPair(pair[0], pair[1], nil, peerNS, false); err != nil {
			return err
		}
	}
	for _, pair := range [][2]string{{"zbas0", "zbas0p"}, {"zbas1", "zbas1p"}} {
		if err := addBondVethPair(pair[0], pair[1], nil, peerNS, true); err != nil {
			return err
		}
	}
	if err := createPeerBond(peerNS.handle, "zbapb0", netlink.BOND_LACP_RATE_FAST, "zba0p", "zba1p"); err != nil {
		return err
	}

	const conf = `bus {
	endpoint bond-lacp-observer {
		external {
			run "le test fixture plugin/iface-bond-lacp-apply-observer";
		}
		encoding json;
	}
}
interface {
	backend kernel;
	ethernet zba0 {}
	ethernet zba1 {}
	ethernet zbas0 {}
	ethernet zbas1 {}
	bond zbab0 {
		mode 802.3ad;
		lacp {
			rate fast;
			mode active;
		}
		min-links 2;
		member [ zba0 zba1 ];
		unit 0 {
			ipv4 {
				address [ 198.51.100.193/28 ];
			}
		}
	}
	bond zbab1 {
		mode active-backup;
		primary zbas0;
		primary-reselect failure;
		miimon 100;
		member [ zbas0 zbas1 ];
	}
	bond zbab2 {
		mode balance-xor;
		hash-policy layer3+4;
	}
	bond zbab3 {
		mode broadcast;
	}
	bond zbab4 {
		mode balance-rr;
	}
}
`
	attempts := WaitAttempts(50, bondPollDelay, 250)
	daemon, err := startBondDaemon(ctx, "bond-lacp-", conf, attempts)
	if err != nil {
		return err
	}
	// External plugins inherit daemon.configDir as their working directory
	// (cmd/ze/hub/declared_plugins.go:37), so keep IPC files there.
	triggerPath := filepath.Join(daemon.configDir, bondShowTriggerFile)
	resultPath := filepath.Join(daemon.configDir, bondShowResultFile)
	stopPath := filepath.Join(daemon.configDir, bondShowStopFile)
	defer func() {
		_ = os.WriteFile(stopPath, []byte("done\n"), 0o600)
		daemon.stopAfterShutdown(5 * time.Second)
	}()

	if err := waitBondMembersCD(ctx, "zbab0", []string{bondDevZBA0, bondDevZBA1}, attempts); err != nil {
		return err
	}
	if err := os.WriteFile(triggerPath, []byte("check\n"), 0o600); err != nil {
		return err
	}
	if !waitForFile(ctx, resultPath, attempts, bondPollDelay) {
		return fmt.Errorf("observer wrote no %s: %s", bondShowResultFile, daemon.process.output.String())
	}
	raw, err := os.ReadFile(resultPath) //nolint:gosec // resultPath is created inside this fixture's own temp workDir
	if err != nil {
		return err
	}
	if err := verifyBondShowJSON(raw, "zbab0", []string{bondDevZBA0, bondDevZBA1}); err != nil {
		return err
	}
	if err := verifyStaticBondModes(); err != nil {
		return err
	}

	cidrs, err := linkIPv4CIDRs("zbab0")
	if err != nil {
		return err
	}
	if !slices.Contains(cidrs, "198.51.100.193/28") {
		return fmt.Errorf("zbab0 addresses = %v, want 198.51.100.193/28", cidrs)
	}
	if err := bondReport("BOND-LACP-UP zbab0"); err != nil {
		return err
	}

	if err := setPeerLinkDown(peerNS.handle, "zba1p"); err != nil {
		return err
	}
	if !Poll(ctx, attempts, bondPollDelay, func() bool {
		up, err := linkHasCarrier("zbab0")
		return err == nil && !up
	}) {
		return errors.New("zbab0 kept carrier up after zba1p went down under min-links 2")
	}
	if err := bondReport("BOND-LACP-CARRIER-DOWN zbab0"); err != nil {
		return err
	}

	if err := setPeerLinkUp(peerNS.handle, "zba1p"); err != nil {
		return err
	}
	if !Poll(ctx, attempts, bondPollDelay, func() bool {
		up, err := linkHasCarrier("zbab0")
		return err == nil && up
	}) {
		return errors.New("zbab0 never regained carrier after zba1p came back up")
	}
	return bondReport("BOND-LACP-CARRIER-RECOVERED zbab0")
}

func ifaceBondLACPApplyObserver(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/iface-bond-lacp-apply-observer takes no arguments")
	}
	return Observe(ctx, "bond-lacp-observer", &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
		attempts := WaitAttempts(50, bondPollDelay, 250)
		if !waitForFile(ctx, bondShowTriggerFile, attempts, bondPollDelay) {
			return fmt.Errorf("missing %s trigger file", bondShowTriggerFile)
		}
		raw, err := requireDone08(ctx, p, "show interface zbab0 | json")
		if err != nil {
			return fmt.Errorf("show interface zbab0 | json: %w", err)
		}
		if err := os.WriteFile(bondShowResultFile, raw, 0o600); err != nil {
			return err
		}
		if !waitForFile(ctx, bondShowStopFile, attempts, bondPollDelay) {
			return fmt.Errorf("missing %s stop file", bondShowStopFile)
		}
		return nil
	})
}

func verifyBondShowJSON(raw json.RawMessage, bondName string, wantMembers []string) error {
	rows, err := interfacesEnvelope08(raw)
	if err != nil {
		return fmt.Errorf("decode show interface %s: %w (raw=%.300s)", bondName, err, raw)
	}
	if len(rows) != 1 {
		return fmt.Errorf("show interface %s returned %d rows, want 1: %s", bondName, len(rows), raw)
	}
	bondObj, ok := rows[0]["bond"].(map[string]any)
	if !ok {
		return fmt.Errorf("show interface %s missing bond object: %s", bondName, raw)
	}
	if bondObj["mode"] != "802.3ad" {
		return fmt.Errorf("%s bond.mode = %v, want 802.3ad", bondName, bondObj["mode"])
	}
	if bondObj["lacp-rate"] != "fast" {
		return fmt.Errorf("%s bond.lacp-rate = %v, want fast", bondName, bondObj["lacp-rate"])
	}
	if number08(bondObj["aggregator-id"]) <= 0 {
		return fmt.Errorf("%s bond.aggregator-id = %v, want > 0", bondName, bondObj["aggregator-id"])
	}
	if number08(bondObj["actor-key"]) <= 0 {
		return fmt.Errorf("%s bond.actor-key = %v, want > 0", bondName, bondObj["actor-key"])
	}
	if number08(bondObj["partner-key"]) <= 0 {
		return fmt.Errorf("%s bond.partner-key = %v, want > 0", bondName, bondObj["partner-key"])
	}
	partnerMAC, _ := bondObj["partner-mac"].(string)
	if partnerMAC == "" {
		return fmt.Errorf("%s bond.partner-mac is empty: %+v", bondName, bondObj)
	}
	rawMembers, ok := bondObj["members"].([]any)
	if !ok {
		return fmt.Errorf("%s bond.members missing: %+v", bondName, bondObj)
	}
	seen := make(map[string]bool, len(rawMembers))
	for _, item := range rawMembers {
		m, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("%s member entry is not an object: %T", bondName, item)
		}
		name, _ := m["name"].(string)
		seen[name] = true
		actor, _ := m["actor-state"].(string)
		partner, _ := m["partner-state"].(string)
		if !lacpStateStringHas(actor, lacpTokenCollecting) {
			return fmt.Errorf("%s member %s actor-state %q lacks %s", bondName, name, actor, lacpTokenCollecting)
		}
		if !lacpStateStringHas(actor, lacpTokenDistributing) {
			return fmt.Errorf("%s member %s actor-state %q lacks %s", bondName, name, actor, lacpTokenDistributing)
		}
		if !lacpStateStringHas(partner, lacpTokenCollecting) {
			return fmt.Errorf("%s member %s partner-state %q lacks %s", bondName, name, partner, lacpTokenCollecting)
		}
		if !lacpStateStringHas(partner, lacpTokenDistributing) {
			return fmt.Errorf("%s member %s partner-state %q lacks %s", bondName, name, partner, lacpTokenDistributing)
		}
		if _, has := m["lacpdu-rx"]; has {
			return fmt.Errorf("%s member %s unexpectedly exposes lacpdu-rx: %+v", bondName, name, m)
		}
		if _, has := m["lacpdu-tx"]; has {
			return fmt.Errorf("%s member %s unexpectedly exposes lacpdu-tx: %+v", bondName, name, m)
		}
	}
	for _, want := range wantMembers {
		if !seen[want] {
			return fmt.Errorf("%s bond.members missing %s (got %v)", bondName, want, seen)
		}
	}
	return nil
}

func verifyStaticBondModes() error {
	zbas0, err := netlink.LinkByName("zbas0")
	if err != nil {
		return err
	}
	ab, err := readBondLinkInfo("zbab1")
	if err != nil {
		return err
	}
	if ab.bond.Mode != netlink.BOND_MODE_ACTIVE_BACKUP {
		return fmt.Errorf("zbab1 mode = %v, want active-backup", ab.bond.Mode)
	}
	if ab.bond.Primary != zbas0.Attrs().Index {
		return fmt.Errorf("zbab1 primary = %d, want zbas0 (%d)", ab.bond.Primary, zbas0.Attrs().Index)
	}
	if ab.bond.PrimaryReselect != netlink.BOND_PRIMARY_RESELECT_FAILURE {
		return fmt.Errorf("zbab1 primary-reselect = %v, want failure", ab.bond.PrimaryReselect)
	}
	if ab.bond.Miimon != 100 {
		return fmt.Errorf("zbab1 miimon = %d, want 100", ab.bond.Miimon)
	}
	xor, err := readBondLinkInfo("zbab2")
	if err != nil {
		return err
	}
	if xor.bond.Mode != netlink.BOND_MODE_BALANCE_XOR {
		return fmt.Errorf("zbab2 mode = %v, want balance-xor", xor.bond.Mode)
	}
	if xor.bond.XmitHashPolicy != netlink.BOND_XMIT_HASH_POLICY_LAYER3_4 {
		return fmt.Errorf("zbab2 hash-policy = %v, want layer3+4", xor.bond.XmitHashPolicy)
	}
	bc, err := readBondLinkInfo("zbab3")
	if err != nil {
		return err
	}
	if bc.bond.Mode != netlink.BOND_MODE_BROADCAST {
		return fmt.Errorf("zbab3 mode = %v, want broadcast", bc.bond.Mode)
	}
	rr, err := readBondLinkInfo("zbab4")
	if err != nil {
		return err
	}
	if rr.bond.Mode != netlink.BOND_MODE_BALANCE_RR {
		return fmt.Errorf("zbab4 mode = %v, want balance-rr", rr.bond.Mode)
	}
	return nil
}

// ifaceBondMemberMTUMAC validates AC-5, AC-6, AC-7, AC-8, AC-9, AC-11, AC-13,
// and AC-21 on a real kernel: link-local flush on enslave, inherited and
// explicit MAC preservation, MTU propagation, hitless restart adoption, and
// bond deletion releasing members.
func ifaceBondMemberMTUMAC(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/iface-bond-member-mtu-mac takes no arguments")
	}
	defer bondCleanupLinks("zbmb0", "zbmb1", bondDevZBM0, bondDevZBM1, "zbm2", bondDevZBM3)

	macs := []struct{ local, peer, mac string }{
		{bondDevZBM0, "zbm0p", "02:5a:45:00:b2:01"},
		{bondDevZBM1, "zbm1p", "02:5a:45:00:b2:02"},
		{"zbm2", "zbm2p", "02:5a:45:00:b2:03"},
		{bondDevZBM3, "zbm3p", "02:5a:45:00:b2:04"},
	}
	for _, m := range macs {
		if err := addBondVethPair(m.local, m.peer, mustParseBondMAC(m.mac), nil, true); err != nil {
			return err
		}
	}
	if err := setBondLinkUp(bondDevZBM0); err != nil {
		return err
	}
	ipv6LLAttempts := WaitAttempts(30, bondPollDelay, 30)
	hadLL := Poll(ctx, ipv6LLAttempts, bondPollDelay, func() bool {
		has, err := linkHasIPv6LinkLocal(bondDevZBM0)
		return err == nil && has
	})
	if !hadLL {
		fmt.Fprintln(os.Stderr, "INFO: kernel assigned no fe80::/64 to zbm0 before enslave (IPv6 disabled)")
	}

	const conf1 = `interface {
	backend kernel;
	ethernet zbm0 { mac { match 02:5a:45:00:b2:01; } }
	ethernet zbm1 { mac { match 02:5a:45:00:b2:02; } }
	ethernet zbm2 { mac { match 02:5a:45:00:b2:03; } }
	ethernet zbm3 { mac { match 02:5a:45:00:b2:04; } }
	bond zbmb0 {
		mode active-backup;
		mtu 9000;
		member [ zbm0 zbm1 ];
	}
	bond zbmb1 {
		mode active-backup;
		mac { address 02:5a:45:00:b2:99; }
		member [ zbm2 ];
	}
}
`
	const conf2 = `interface {
	backend kernel;
	ethernet zbm0 { mac { match 02:5a:45:00:b2:01; } }
	ethernet zbm1 { mac { match 02:5a:45:00:b2:02; } }
	ethernet zbm2 { mac { match 02:5a:45:00:b2:03; } }
	ethernet zbm3 { mac { match 02:5a:45:00:b2:04; } }
	bond zbmb0 {
		mode active-backup;
		mtu 9000;
		member [ zbm0 zbm1 zbm3 ];
	}
	bond zbmb1 {
		mode active-backup;
		mac { address 02:5a:45:00:b2:99; }
		member [ zbm2 ];
	}
}
`
	const conf3 = `interface {
	backend kernel;
	ethernet zbm0 { mac { match 02:5a:45:00:b2:01; } }
	ethernet zbm1 { mac { match 02:5a:45:00:b2:02; } }
	ethernet zbm2 { mac { match 02:5a:45:00:b2:03; } }
	ethernet zbm3 { mac { match 02:5a:45:00:b2:04; } }
	bond zbmb1 {
		mode active-backup;
		mac { address 02:5a:45:00:b2:99; }
		member [ zbm2 ];
	}
}
`
	attempts := WaitAttempts(50, bondPollDelay, 250)
	daemon, err := startBondDaemon(ctx, "bond-mtumac-", conf1, attempts)
	if err != nil {
		return err
	}
	daemonStopped := false
	defer func() {
		if !daemonStopped {
			daemon.stop()
		}
	}()

	if err := waitBondMTUMACState(ctx, attempts, "zbmb0", "02:5a:45:00:b2:01", 9000, []string{bondDevZBM0, bondDevZBM1}); err != nil {
		return err
	}
	if err := waitBondMTUMACState(ctx, attempts, "zbmb1", "02:5a:45:00:b2:99", 0, []string{"zbm2"}); err != nil {
		return err
	}
	hasLL, err := linkHasIPv6LinkLocal(bondDevZBM0)
	if err != nil {
		return err
	}
	if hasLL {
		return errors.New("zbm0 retained fe80::/64 link-local address while enslaved to zbmb0 (AC-21)")
	}
	if err := bondReport("BOND-MTU-MAC-INITIAL zbmb0 zbmb1"); err != nil {
		return err
	}

	if err := daemon.reload(ctx, conf2, attempts); err != nil {
		return err
	}
	if err := waitBondMTUMACState(ctx, attempts, "zbmb0", "02:5a:45:00:b2:01", 9000, []string{bondDevZBM0, bondDevZBM1, bondDevZBM3}); err != nil {
		return err
	}
	bondBefore, err := netlink.LinkByName("zbmb0")
	if err != nil {
		return err
	}
	idxBefore := bondBefore.Attrs().Index
	if err := bondReport("BOND-MTU-MAC-APPENDED zbmb0"); err != nil {
		return err
	}

	daemon.stop()
	daemonStopped = true
	if err := assertBondPreserved("zbmb0", idxBefore, []string{bondDevZBM0, bondDevZBM1, bondDevZBM3}); err != nil {
		return fmt.Errorf("after ze stop: %w", err)
	}
	daemon2, err := startBondDaemon(ctx, "bond-mtumac-restart-", conf2, attempts)
	if err != nil {
		return err
	}
	defer daemon2.stop()
	if err := assertBondPreserved("zbmb0", idxBefore, []string{bondDevZBM0, bondDevZBM1, bondDevZBM3}); err != nil {
		return fmt.Errorf("after ze restart (AC-13): %w", err)
	}
	if err := bondReport("BOND-MTU-MAC-ADOPTED zbmb0"); err != nil {
		return err
	}

	if err := daemon2.reload(ctx, conf3, attempts); err != nil {
		return err
	}
	if !Poll(ctx, attempts, bondPollDelay, func() bool {
		_, err := netlink.LinkByName("zbmb0")
		if _, notFound := errors.AsType[netlink.LinkNotFoundError](err); !notFound {
			return false
		}
		for _, member := range []string{bondDevZBM0, bondDevZBM1, bondDevZBM3} {
			m, err := linkMasterName(member)
			if err != nil {
				return false
			}
			if m != "" {
				return false
			}
		}
		return true
	}) {
		return errors.New("zbmb0 removal did not delete bond and release zbm0/zbm1/zbm3 (AC-9/AC-11)")
	}
	return bondReport("BOND-MTU-MAC-REMOVED zbmb0")
}

func waitBondMTUMACState(ctx context.Context, attempts int, bondName, wantMAC string, wantMTU int, members []string) error {
	last := ""
	ok := Poll(ctx, attempts, bondPollDelay, func() bool {
		bond, err := netlink.LinkByName(bondName)
		if err != nil {
			last = err.Error()
			return false
		}
		gotMAC := strings.ToLower(bond.Attrs().HardwareAddr.String())
		if gotMAC != wantMAC {
			last = bondName + " mac=" + gotMAC + " want=" + wantMAC
			return false
		}
		for _, member := range members {
			link, err := netlink.LinkByName(member)
			if err != nil {
				last = member + ": " + err.Error()
				return false
			}
			if link.Attrs().MasterIndex != bond.Attrs().Index {
				last = member + " not enslaved to " + bondName
				return false
			}
			if wantMTU > 0 && link.Attrs().MTU != wantMTU {
				var tb textbuf.Buffer
				last = tb.Str(member).Str(" mtu=").Int(int64(link.Attrs().MTU)).Str(" want=").Int(int64(wantMTU)).String()
				return false
			}
		}
		return true
	})
	if !ok {
		return fmt.Errorf("%s never reached expected MTU/MAC/member state (last: %s)", bondName, last)
	}
	return nil
}

func assertBondPreserved(bondName string, wantIdx int, members []string) error {
	bond, err := netlink.LinkByName(bondName)
	if err != nil {
		return err
	}
	if bond.Attrs().Index != wantIdx {
		return fmt.Errorf("%s ifindex changed %d -> %d", bondName, wantIdx, bond.Attrs().Index)
	}
	for _, member := range members {
		link, err := netlink.LinkByName(member)
		if err != nil {
			return err
		}
		if link.Attrs().MasterIndex != wantIdx {
			return fmt.Errorf("%s MasterIndex = %d, want %d", member, link.Attrs().MasterIndex, wantIdx)
		}
	}
	return nil
}

// ifaceBondMinLinksPartnerRefused validates AC-14 on a real kernel: a silent
// carrier-up partner on zbp1 keeps zbpb0 carrier-down under min-links 2 until
// zbp1p joins zbppb0.
func ifaceBondMinLinksPartnerRefused(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/iface-bond-min-links-partner-refused takes no arguments")
	}
	peerNS, err := newBondPeerNS()
	if err != nil {
		return err
	}
	defer peerNS.Close()
	defer bondCleanupLinks("zbpb0", "zbp0", "zbp1")

	if err := addBondVethPair("zbp0", "zbp0p", nil, peerNS, false); err != nil {
		return err
	}
	if err := addBondVethPair("zbp1", "zbp1p", nil, peerNS, true); err != nil {
		return err
	}
	if err := createPeerBond(peerNS.handle, "zbppb0", netlink.BOND_LACP_RATE_FAST, "zbp0p"); err != nil {
		return err
	}

	const conf = `interface {
	backend kernel;
	ethernet zbp0 {}
	ethernet zbp1 {}
	bond zbpb0 {
		mode 802.3ad;
		lacp {
			rate fast;
			mode active;
		}
		min-links 2;
		member [ zbp0 zbp1 ];
	}
}
`
	attempts := WaitAttempts(50, bondPollDelay, 250)
	daemon, err := startBondDaemon(ctx, "bond-minlinks-", conf, attempts)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := waitBondMemberCDOnly(ctx, "zbp0", attempts); err != nil {
		return err
	}
	carrier, err := linkHasCarrier("zbpb0")
	if err != nil {
		return err
	}
	if carrier {
		return errors.New("zbpb0 raised carrier with only 1 collecting+distributing member under min-links 2 (AC-14)")
	}
	if err := bondReport("BOND-MIN-LINKS-HELD-DOWN zbpb0"); err != nil {
		return err
	}

	peerBond, err := peerNS.handle.LinkByName("zbppb0")
	if err != nil {
		return err
	}
	if err := enslavePeerMember(peerNS.handle, peerBond, "zbp1p"); err != nil {
		return err
	}
	if err := waitBondMembersCD(ctx, "zbpb0", []string{"zbp0", "zbp1"}, attempts); err != nil {
		return err
	}
	return bondReport("BOND-MIN-LINKS-UP zbpb0")
}

// ifaceBondMemberMove validates AC-15 on a real kernel: single-commit moves
// across bond<->bond and bridge<->bond run release-before-enslave with zero
// EBUSY errors.
func ifaceBondMemberMove(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/iface-bond-member-move takes no arguments")
	}
	defer bondCleanupLinks("zbvb0", "zbvb1", "zbvbr0", bondDevZBV0, bondDevZBV1)

	for _, pair := range [][2]string{{bondDevZBV0, "zbv0p"}, {bondDevZBV1, "zbv1p"}} {
		if err := addBondVethPair(pair[0], pair[1], nil, nil, true); err != nil {
			return err
		}
	}

	const conf1 = `interface {
	backend kernel;
	ethernet zbv0 {}
	ethernet zbv1 {}
	bond zbvb0 {
		mode active-backup;
		member [ zbv0 ];
	}
	bond zbvb1 {
		mode active-backup;
	}
	bridge zbvbr0 {
		member [ zbv1 ];
	}
}
`
	const conf2 = `interface {
	backend kernel;
	ethernet zbv0 {}
	ethernet zbv1 {}
	bond zbvb0 {
		mode active-backup;
		member [ zbv1 ];
	}
	bond zbvb1 {
		mode active-backup;
		member [ zbv0 ];
	}
	bridge zbvbr0 {
	}
}
`
	const conf3 = `interface {
	backend kernel;
	ethernet zbv0 {}
	ethernet zbv1 {}
	bond zbvb0 {
		mode active-backup;
	}
	bond zbvb1 {
		mode active-backup;
		member [ zbv0 ];
	}
	bridge zbvbr0 {
		member [ zbv1 ];
	}
}
`
	attempts := WaitAttempts(50, bondPollDelay, 250)
	daemon, err := startBondDaemon(ctx, "bond-move-", conf1, attempts)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := waitMasters(ctx, attempts, map[string]string{bondDevZBV0: "zbvb0", bondDevZBV1: "zbvbr0"}); err != nil {
		return err
	}
	if err := bondReport("BOND-MOVE-STEP1"); err != nil {
		return err
	}

	if err := daemon.reload(ctx, conf2, attempts); err != nil {
		return err
	}
	if err := waitMasters(ctx, attempts, map[string]string{bondDevZBV0: "zbvb1", bondDevZBV1: "zbvb0"}); err != nil {
		return err
	}
	if err := bondReport("BOND-MOVE-STEP2"); err != nil {
		return err
	}

	if err := daemon.reload(ctx, conf3, attempts); err != nil {
		return err
	}
	if err := waitMasters(ctx, attempts, map[string]string{bondDevZBV0: "zbvb1", bondDevZBV1: "zbvbr0"}); err != nil {
		return err
	}
	return bondReport("BOND-MOVE-STEP3")
}

func waitMasters(ctx context.Context, attempts int, want map[string]string) error {
	last := ""
	ok := Poll(ctx, attempts, bondPollDelay, func() bool {
		for member, target := range want {
			got, err := linkMasterName(member)
			if err != nil {
				last = member + ": " + err.Error()
				return false
			}
			if got != target {
				last = member + " master=" + got + " want=" + target
				return false
			}
		}
		return true
	})
	if !ok {
		return fmt.Errorf("masters never converged (last: %s)", last)
	}
	return nil
}

// ifaceBondReload validates AC-16 on a real kernel across live,
// BOND_OPTFLAG_IFDOWN, and BOND_OPTFLAG_NOSLAVES reload classes.
func ifaceBondReload(ctx context.Context, args []string) error {
	if len(args) != 0 {
		return errors.New("plugin/iface-bond-reload takes no arguments")
	}
	defer bondCleanupLinks(bondDevZBRB0, bondDevZBR0, bondDevZBR1)

	for _, pair := range [][2]string{{bondDevZBR0, "zbr0p"}, {bondDevZBR1, "zbr1p"}} {
		if err := addBondVethPair(pair[0], pair[1], nil, nil, true); err != nil {
			return err
		}
	}

	const conf1 = `interface {
	backend kernel;
	ethernet zbr0 {}
	ethernet zbr1 {}
	bond zbrb0 {
		mode 802.3ad;
		hash-policy layer2+3;
		min-links 0;
		miimon 100;
		lacp {
			rate slow;
			mode active;
			select stable;
		}
		member [ zbr0 zbr1 ];
	}
}
`
	const conf2 = `interface {
	backend kernel;
	ethernet zbr0 {}
	ethernet zbr1 {}
	bond zbrb0 {
		mode 802.3ad;
		hash-policy layer3+4;
		min-links 1;
		miimon 200;
		lacp {
			rate slow;
			mode active;
			system-priority 4096;
			select stable;
		}
		member [ zbr0 zbr1 ];
	}
}
`
	const conf3 = `interface {
	backend kernel;
	ethernet zbr0 {}
	ethernet zbr1 {}
	bond zbrb0 {
		mode 802.3ad;
		hash-policy layer3+4;
		min-links 1;
		miimon 200;
		lacp {
			rate fast;
			mode passive;
			system-priority 4096;
			select bandwidth;
		}
		member [ zbr0 zbr1 ];
	}
}
`
	const conf4 = `interface {
	backend kernel;
	ethernet zbr0 {}
	ethernet zbr1 {}
	bond zbrb0 {
		mode active-backup;
		fail-over-mac active;
		min-links 1;
		miimon 200;
		member [ zbr0 zbr1 ];
	}
}
`
	attempts := WaitAttempts(50, bondPollDelay, 250)
	daemon, err := startBondDaemon(ctx, "bond-reload-", conf1, attempts)
	if err != nil {
		return err
	}
	defer daemon.stop()

	if err := waitMasters(ctx, attempts, map[string]string{bondDevZBR0: bondDevZBRB0, bondDevZBR1: bondDevZBRB0}); err != nil {
		return err
	}
	if err := bondReport("BOND-RELOAD-BOOT zbrb0"); err != nil {
		return err
	}

	if err := daemon.reload(ctx, conf2, attempts); err != nil {
		return err
	}
	info2, err := readBondLinkInfo(bondDevZBRB0)
	if err != nil {
		return err
	}
	if info2.bond.XmitHashPolicy != netlink.BOND_XMIT_HASH_POLICY_LAYER3_4 {
		return fmt.Errorf("live reload hash-policy = %v, want layer3+4", info2.bond.XmitHashPolicy)
	}
	if info2.bond.MinLinks != 1 {
		return fmt.Errorf("live reload min-links = %d, want 1", info2.bond.MinLinks)
	}
	if info2.bond.Miimon != 200 {
		return fmt.Errorf("live reload miimon = %d, want 200", info2.bond.Miimon)
	}
	// Linux 7.3.0-ze omits IFLA_BOND_AD_ACTOR_SYS_PRIO (attr 24) in dumps.
	if info2.bond.AdActorSysPrio != 0 && info2.bond.AdActorSysPrio != 4096 {
		return fmt.Errorf("live reload system-priority = %d, want 0 (omitted) or 4096", info2.bond.AdActorSysPrio)
	}
	if err := waitMasters(ctx, attempts, map[string]string{bondDevZBR0: bondDevZBRB0, bondDevZBR1: bondDevZBRB0}); err != nil {
		return err
	}
	if err := bondReport("BOND-RELOAD-LIVE zbrb0"); err != nil {
		return err
	}

	if err := daemon.reload(ctx, conf3, attempts); err != nil {
		return err
	}
	info3, err := readBondLinkInfo(bondDevZBRB0)
	if err != nil {
		return err
	}
	if info3.bond.LacpRate != netlink.BOND_LACP_RATE_FAST {
		return fmt.Errorf("ifdown reload lacp-rate = %v, want fast", info3.bond.LacpRate)
	}
	if !info3.hasLACPActive {
		return errors.New("ifdown reload missing IFLA_BOND_AD_LACP_ACTIVE attribute")
	}
	if info3.lacpActive != 0 {
		return fmt.Errorf("ifdown reload lacp-active val=%d, want 0 (passive)", info3.lacpActive)
	}
	if info3.bond.AdSelect != netlink.BOND_AD_SELECT_BANDWIDTH {
		return fmt.Errorf("ifdown reload lacp-select = %v, want bandwidth", info3.bond.AdSelect)
	}
	if err := waitMasters(ctx, attempts, map[string]string{bondDevZBR0: bondDevZBRB0, bondDevZBR1: bondDevZBRB0}); err != nil {
		return err
	}
	if err := bondReport("BOND-RELOAD-IFDOWN zbrb0"); err != nil {
		return err
	}

	if err := daemon.reload(ctx, conf4, attempts); err != nil {
		return err
	}
	info4, err := readBondLinkInfo(bondDevZBRB0)
	if err != nil {
		return err
	}
	if info4.bond.Mode != netlink.BOND_MODE_ACTIVE_BACKUP {
		return fmt.Errorf("noslaves reload mode = %v, want active-backup", info4.bond.Mode)
	}
	if info4.bond.FailOverMac != netlink.BOND_FAIL_OVER_MAC_ACTIVE {
		return fmt.Errorf("noslaves reload fail-over-mac = %v, want active", info4.bond.FailOverMac)
	}
	if err := waitMasters(ctx, attempts, map[string]string{bondDevZBR0: bondDevZBRB0, bondDevZBR1: bondDevZBRB0}); err != nil {
		return err
	}
	return bondReport("BOND-RELOAD-NOSLAVES zbrb0")
}
