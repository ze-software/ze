// Design: docs/exabgp/exabgp-migration.md -- ExaBGP 4.2/5.0/6.0 neighbor options and boolean parsing
// Overview: migrate.go -- migrateSingleNeighbor invokes applyNeighborOptions
// Related: migrate_md5_ip.go -- md5-ip local-address resolution
// Related: migrate_receive_policy.go -- ExaBGP 6.0 receive-policy leaves
// RFC: standards/rfc/short/rfc9234.md

package migration

import (
	"encoding/base64"
	"net/netip"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ExaBGP neighbor option keywords declared in exabgp.yang and handled here.
const (
	peerAddressLeaf       = "peer-address"
	connectLeaf           = "connect"
	listenLeaf            = "listen"
	outgoingTTLLeaf       = "outgoing-ttl"
	incomingTTLLeaf       = "incoming-ttl"
	md5Base64Leaf         = "md5-base64"
	md5PasswordLeaf       = "md5-password"
	rateLimitLeaf         = "rate-limit"
	adjRIBInLeaf          = "adj-rib-in"
	adjRIBOutLeaf         = "adj-rib-out"
	sourceInterfaceLeaf   = "source-interface"
	flowValidationLeaf    = "flow-validation"
	routeTargetFilterLeaf = "route-target-filter"
	roleContainer         = "role"
	roleLocalLeaf         = "local"
	roleStrictLeaf        = "strict"
	connectionContainer   = "connection"
	confederationBlock    = "confederation"
	tcpAOBlock            = "tcp-ao"
	passiveLeaf           = "passive"
)

// Option spelling constants shared across ExaBGP neighbor option checks.
const (
	exabgpEnableWord   = "enable"
	exabgpDisabledWord = "disabled"
	exabgpRelaxedWord  = "relaxed"
	gtsmSendingTTL     = "255"
	maxMD5PasswordLen  = 80
	minTCPPort         = 1
	maxTCPPort         = 65535
	maxTTLValue        = 255
)

// parseExaBGPBool parses one ExaBGP neighbor boolean spelling. ExaBGP 6.0
// accepts BOOLEAN_TRUE (`true`, `enable`, `enabled`, `yes`, `1`),
// BOOLEAN_FALSE (`false`, `disable`, `disabled`, `no`, `0`), and a bare flag
// (stored as `"true"` by the flex parser) case-insensitively.
func parseExaBGPBool(leaf, raw string) (bool, error) {
	cleaned := strings.ToLower(strings.TrimSpace(strings.Trim(raw, `"'`)))
	switch cleaned {
	case configTrue, exabgpEnableWord, "enabled", "yes", "1":
		return true, nil
	case configFalse, capabilityDisable, exabgpDisabledWord, "no", "0":
		return false, nil
	default:
		var what, fix textbuf.Buffer
		what.Str(leaf).Str(` "`).Str(raw).Str(`" is not a valid ExaBGP boolean value`)
		fix.Str("set ").Str(leaf).Str(" to true, enable, enabled, yes, 1, false, disable, disabled, no, or 0 and run `ze exabgp migrate` again")
		return false, opererr.New(
			what.String(),
			"ExaBGP neighbor boolean options accept only those spellings (or a bare flag for true)",
			fix.String(),
		)
	}
}

// readExaBGPBool reads one flex-typed boolean neighbor option, marks it
// consumed in ledger when present, and parses it with parseExaBGPBool.
func readExaBGPBool(tree *config.Tree, leaf string, ledger *consumptionLedger) (val, present bool, err error) {
	if tree.GetContainer(leaf) != nil {
		var what, fix textbuf.Buffer
		what.Str(leaf).Str(" must be a boolean value, not a block")
		fix.Str("replace the ").Str(leaf).Str(" { ... } block with `").Str(leaf).Str(" true;` or `").Str(leaf).Str(" false;` and run `ze exabgp migrate` again")
		return false, true, opererr.New(
			what.String(),
			"ExaBGP declares this neighbor option as a boolean flag or value, not a nested block",
			fix.String(),
		)
	}
	raw, ok := tree.GetFlex(leaf)
	if !ok {
		return false, false, nil
	}
	ledger.markValue(tree, leaf)
	parsed, err := parseExaBGPBool(leaf, raw)
	if err != nil {
		return false, true, err
	}
	return parsed, true, nil
}

// neighborIsPassive reports whether an ExaBGP neighbor tree enables `passive`.
// Invalid spellings return false here because copySimpleFields already refuses
// them before any caller asks.
func neighborIsPassive(neighbor *config.Tree) bool {
	raw, ok := neighbor.GetFlex(passiveLeaf)
	if !ok {
		return false
	}
	v, err := parseExaBGPBool(passiveLeaf, raw)
	return err == nil && v
}

// peerRemoteEndpoint returns the peer's connection > remote container,
// creating it when absent.
func peerRemoteEndpoint(peer *config.Tree) *config.Tree {
	return peer.GetOrCreateContainer(connectionContainer).GetOrCreateContainer("remote")
}

// resolvePeerAddress parses an ExaBGP `peer-address` (`<ip>` or `<ip>/<mask>`)
// into the single remote IP Ze writes to `connection > remote > ip`.
func resolvePeerAddress(raw string) (string, error) {
	cleaned := strings.TrimSpace(strings.Trim(raw, `"'`))
	if addr, err := netip.ParseAddr(cleaned); err == nil {
		return addr.String(), nil
	}
	if pfx, err := netip.ParsePrefix(cleaned); err == nil {
		if pfx.Bits() == pfx.Addr().BitLen() {
			return pfx.Addr().String(), nil
		}
		var what, fix textbuf.Buffer
		what.Str("peer-address ").Str(cleaned).Str(" specifies a prefix range, which cannot be migrated to a static peer")
		fix.Str("replace peer-address with a single IP address, or configure a Ze dynamic group (`connection { remote { ip dynamic; range [ ").Str(cleaned).Str(" ]; } }`) after migration")
		return "", opererr.New(
			what.String(),
			"Ze's `connection remote ip` takes one IP address; dynamic neighbor ranges live on a dynamic group",
			fix.String(),
		)
	}
	var what, fix textbuf.Buffer
	what.Str("peer-address ").Str(cleaned).Str(" is not an IP address or host prefix")
	fix.Str("set peer-address to one IPv4 or IPv6 address (or /32, /128 host prefix) and run `ze exabgp migrate` again")
	return "", opererr.New(
		what.String(),
		"ExaBGP peer-address requires a valid IPv4 or IPv6 address",
		fix.String(),
	)
}

// applyNeighborOptions translates or refuses by name every ExaBGP 4.2, 5.0,
// and 6.0 neighbor option beyond the core fields handled in copySimpleFields,
// applyMD5IP, and applyReceivePolicy.
//
// MUST be called after copySimpleFields and applyMD5IP so `connection local ip`
// and `connection md5 password` are already populated.
func applyNeighborOptions(neighbor, peer *config.Tree, peerName string, result *MigrateResult, ledger *consumptionLedger) error {
	if err := applyConnectAndListen(neighbor, peer, peerName, result, ledger); err != nil {
		return err
	}
	if err := applyTTLOptions(neighbor, peer, ledger); err != nil {
		return err
	}
	if err := applyMD5Base64(neighbor, peer, ledger); err != nil {
		return err
	}
	if err := applyRoleOption(neighbor, peer, ledger); err != nil {
		return err
	}
	if err := checkRateLimitOption(neighbor, ledger); err != nil {
		return err
	}
	if err := checkAdjRIBOptions(neighbor, ledger); err != nil {
		return err
	}
	if err := checkUnsupportedNeighborOptions(neighbor, ledger); err != nil {
		return err
	}
	return nil
}

func applyConnectAndListen(neighbor, peer *config.Tree, peerName string, result *MigrateResult, ledger *consumptionLedger) error {
	if raw, ok := neighbor.Get(connectLeaf); ok {
		ledger.markValue(neighbor, connectLeaf)
		port, err := parseExaBGPPort(connectLeaf, raw)
		if err != nil {
			return err
		}
		peerRemoteEndpoint(peer).Set("port", strconv.Itoa(port))
	}
	if raw, ok := neighbor.Get(listenLeaf); ok {
		ledger.markValue(neighbor, listenLeaf)
		port, err := parseExaBGPPort(listenLeaf, raw)
		if err != nil {
			return err
		}
		peerLocalEndpoint(peer).Set("port", strconv.Itoa(port))
		if warn := listenMD5IPWarning(neighbor, peer, peerName); warn != "" {
			result.Warnings = append(result.Warnings, warn)
		}
	}
	return nil
}

func parseExaBGPPort(leaf, raw string) (int, error) {
	cleaned := strings.TrimSpace(strings.Trim(raw, `"'`))
	port, err := strconv.Atoi(cleaned)
	if err != nil {
		return 0, invalidPortRefusal(leaf, cleaned)
	}
	if port < minTCPPort {
		return 0, invalidPortRefusal(leaf, cleaned)
	}
	if port > maxTCPPort {
		return 0, invalidPortRefusal(leaf, cleaned)
	}
	return port, nil
}

func invalidPortRefusal(leaf, value string) error {
	var what, fix textbuf.Buffer
	what.Str(leaf).Byte(' ').Str(value).Str(" is outside the TCP port range 1..65535")
	fix.Str("set ").Str(leaf).Str(" to an integer from 1 to 65535 and run `ze exabgp migrate` again")
	return opererr.New(
		what.String(),
		"ExaBGP and Ze accept TCP ports from 1 through 65535",
		fix.String(),
	)
}

// listenMD5IPWarning warns when `listen` is set on a non-passive neighbor
// whose `md5-ip` and `local-address` differ: ExaBGP binds `listen` on `md5-ip`
// and accepts on `local-address`, whereas Ze listens on its single
// `connection local ip`.
func listenMD5IPWarning(neighbor, peer *config.Tree, peerName string) string {
	if neighborIsPassive(neighbor) {
		return ""
	}
	md5Text, hasMD5 := neighbor.Get(md5IPLeaf)
	localText, hasLocal := neighbor.Get(localAddressLeaf)
	// refuse-by-default: guards applyConnectAndListen -- absent md5-ip cannot conflict with local-address
	if !hasMD5 {
		return ""
	}
	// refuse-by-default: guards applyConnectAndListen -- absent local-address uses auto, which applyMD5IP already warns on
	if !hasLocal {
		return ""
	}
	md5IP, errMD5 := netip.ParseAddr(strings.Trim(md5Text, `"'`))
	localIP, errLocal := netip.ParseAddr(strings.Trim(localText, `"'`))
	if errMD5 != nil {
		return ""
	}
	if errLocal != nil {
		return ""
	}
	if md5IP == localIP {
		return ""
	}
	effectiveLocal, _ := peerLocalEndpoint(peer).Get("ip")
	var tb textbuf.Buffer
	tb.Str("peer ").Str(peerName).Str(": listen is set while md5-ip (").Str(md5IP.String()).
		Str(") and local-address (").Str(localIP.String()).
		Str(") differ. ExaBGP binds listen on md5-ip and accepts connections on local-address, whereas a Ze peer has one local address and listens on connection local ip ").
		Str(effectiveLocal).
		Str(". Remove md5-ip or align local-address if inbound sessions arrive on ").Str(localIP.String())
	return tb.String()
}

func applyTTLOptions(neighbor, peer *config.Tree, ledger *consumptionLedger) error {
	var (
		hasOutgoing bool
		outgoingVal int
		outgoingSet bool
	)
	if raw, ok := neighbor.Get(outgoingTTLLeaf); ok {
		ledger.markValue(neighbor, outgoingTTLLeaf)
		val, enabled, err := parseExaBGPTTL(outgoingTTLLeaf, raw)
		if err != nil {
			return err
		}
		hasOutgoing = true
		outgoingVal = val
		outgoingSet = enabled
	}

	var (
		incomingVal int
		incomingSet bool
	)
	if raw, ok := neighbor.Get(incomingTTLLeaf); ok {
		ledger.markValue(neighbor, incomingTTLLeaf)
		val, enabled, err := parseExaBGPTTL(incomingTTLLeaf, raw)
		if err != nil {
			return err
		}
		incomingVal = val
		incomingSet = enabled && val > 0
	}

	if hasOutgoing && outgoingSet {
		peerTTLContainer(peer).Set("set", strconv.Itoa(outgoingVal))
	}
	if incomingSet {
		ttl := peerTTLContainer(peer)
		ttl.Set("min", strconv.Itoa(incomingVal))
		// Match ExaBGP 5.0/6.0 sending_ttl GTSM behavior: non-zero incoming-ttl
		// sends TTL 255 whenever outgoing-ttl is unset, zero, or disabled.
		if !outgoingSet || outgoingVal == 0 {
			ttl.Set("set", gtsmSendingTTL)
		}
	}
	return nil
}

func peerTTLContainer(peer *config.Tree) *config.Tree {
	return peer.GetOrCreateContainer(connectionContainer).GetOrCreateContainer("ttl")
}

func parseExaBGPTTL(leaf, raw string) (val int, enabled bool, err error) {
	cleaned := strings.ToLower(strings.TrimSpace(strings.Trim(raw, `"'`)))
	switch cleaned {
	case configFalse, capabilityDisable, exabgpDisabledWord:
		return 0, false, nil
	}
	n, convErr := strconv.Atoi(cleaned)
	if convErr != nil {
		return 0, false, invalidTTLRefusal(leaf, raw)
	}
	if n < 0 {
		return 0, false, invalidTTLRefusal(leaf, raw)
	}
	if n > maxTTLValue {
		return 0, false, invalidTTLRefusal(leaf, raw)
	}
	return n, true, nil
}

func invalidTTLRefusal(leaf, raw string) error {
	var what, fix textbuf.Buffer
	what.Str(leaf).Str(` "`).Str(raw).Str(`" is not a valid ExaBGP TTL value`)
	fix.Str("set ").Str(leaf).Str(" to an integer from 0 to 255, or false, disable, or disabled, and run `ze exabgp migrate` again")
	return opererr.New(
		what.String(),
		"ExaBGP accepts an IP TTL / Hop Limit from 0 through 255 or false/disable/disabled",
		fix.String(),
	)
}

func applyMD5Base64(neighbor, peer *config.Tree, ledger *consumptionLedger) error {
	if neighbor.GetContainer(md5Base64Leaf) != nil {
		return opererr.New(
			"md5-base64 must be a boolean value, not a block",
			"ExaBGP declares md5-base64 as a boolean flag or value, not a nested block",
			"set `md5-base64 true;` or `md5-base64 false;` and run `ze exabgp migrate` again",
		)
	}
	raw, ok := neighbor.GetFlex(md5Base64Leaf)
	// refuse-by-default: guards applyNeighborOptions -- absent md5-base64 leaves plain md5-password unchanged
	if !ok {
		return nil
	}
	ledger.markValue(neighbor, md5Base64Leaf)

	cleaned := strings.ToLower(strings.TrimSpace(strings.Trim(raw, `"'`)))
	if cleaned == addressAuto {
		return opererr.New(
			"md5-base64 auto cannot be migrated (MD5_BASE64_AUTO_REMOVED)",
			"ExaBGP 6.0 removed `md5-base64 auto` because guessing whether md5-password is base64 is ambiguous and can install the wrong TCP MD5 key",
			"write `md5-base64 true;` (if md5-password is base64-encoded) or `md5-base64 false;` (if it is plain text) and run `ze exabgp migrate` again",
		)
	}

	enabled, err := parseExaBGPBool(md5Base64Leaf, raw)
	if err != nil {
		return err
	}
	if !enabled {
		return nil
	}

	rawPass, hasPass := neighbor.Get(md5PasswordLeaf)
	// refuse-by-default: guards applyNeighborOptions -- md5-base64 without md5-password has no key to decode
	if !hasPass {
		return nil
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.Trim(rawPass, `"'`))
	if err != nil {
		return opererr.New(
			"md5-password is not valid base64 while md5-base64 is enabled",
			"ExaBGP decodes md5-password with standard base64 when md5-base64 is true",
			"fix the base64 encoding of md5-password or set `md5-base64 false;` and run `ze exabgp migrate` again",
		)
	}
	if len(decoded) > maxMD5PasswordLen {
		return opererr.New(
			"decoded md5-password exceeds 80 octets (RFC 2385 MAX_MD5_PASSWORD_LENGTH)",
			"RFC 2385 and Ze limit TCP MD5 passwords to 80 octets",
			"shorten the MD5 password to at most 80 octets before base64 encoding and run `ze exabgp migrate` again",
		)
	}
	if !isPrintableUTF8Text(decoded) {
		return opererr.New(
			"decoded md5-password contains non-printable or non-UTF-8 bytes",
			"Ze's `connection md5 password` configuration leaf stores printable UTF-8 text and cannot represent raw binary, NUL, or control bytes",
			"use a printable UTF-8 TCP MD5 password (or configure it directly after migration) and run `ze exabgp migrate` again",
		)
	}
	peer.GetOrCreateContainer(connectionContainer).GetOrCreateContainer("md5").Set("password", string(decoded))
	return nil
}

func isPrintableUTF8Text(b []byte) bool {
	if !utf8.Valid(b) {
		return false
	}
	for _, r := range string(b) {
		if r < 0x20 {
			return false
		}
		if r == 0x7f {
			return false
		}
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func applyRoleOption(neighbor, peer *config.Tree, ledger *consumptionLedger) error {
	roleBlock := neighbor.GetContainer(roleContainer)
	if roleBlock == nil {
		return nil
	}
	ledger.markContainer(neighbor, roleContainer)

	// RFC 9234 Section 5: "The operator MUST NOT have the ability to modify
	// the procedures defined in this section." ExaBGP 6.0 refuses `role otc`
	// via ROLE_OTC_REMOVED.
	if _, hasOTC := roleBlock.Get("otc"); hasOTC {
		return opererr.New(
			"role otc cannot be migrated (ROLE_OTC_REMOVED)",
			"RFC 9234 Section 5 forbids operator overrides of Only-to-Customer (OTC) procedures, and ExaBGP 6.0 removed `role otc`",
			"remove `otc` from the `role` block and run `ze exabgp migrate` again",
		)
	}

	if addMetaRaw, hasAddMeta := roleBlock.Get("add-meta"); hasAddMeta {
		ledger.markValue(roleBlock, "add-meta")
		switch strings.ToLower(strings.TrimSpace(strings.Trim(addMetaRaw, `"'`))) {
		case capabilityDisable:
			// Accepted no-op.
		case exabgpEnableWord:
			return opererr.New(
				"role add-meta enable cannot be migrated",
				"Ze does not attach BGP role metadata to ExaBGP API events",
				"remove `add-meta` or set `add-meta disable;` inside the `role` block and run `ze exabgp migrate` again",
			)
		default:
			var what textbuf.Buffer
			what.Str(`role add-meta "`).Str(addMetaRaw).Str(`" is not valid`)
			return opererr.New(
				what.String(),
				"ExaBGP 6.0 `role add-meta` accepts only `enable` or `disable`",
				"remove `add-meta` or set `add-meta disable;` inside the `role` block and run `ze exabgp migrate` again",
			)
		}
	}

	localRaw, hasLocal := roleBlock.Get(roleLocalLeaf)
	if !hasLocal {
		return opererr.New(
			"role block is missing required `local` role",
			"RFC 9234 and Ze require a declared local role whenever a `role` block is configured",
			"add `local <provider|rs|rs-client|customer|peer>;` inside `role { ... }` (or remove the `role` block) and run `ze exabgp migrate` again",
		)
	}
	ledger.markValue(roleBlock, roleLocalLeaf)
	localRole := strings.ToLower(strings.TrimSpace(strings.Trim(localRaw, `"'`)))
	switch localRole {
	case "provider", "rs", "rs-client", "customer", "peer":
	default:
		var what textbuf.Buffer
		what.Str(`role local "`).Str(localRaw).Str(`" is not a valid RFC 9234 BGP role`)
		return opererr.New(
			what.String(),
			"RFC 9234 and ExaBGP 6.0 accept only provider, rs, rs-client, customer, or peer",
			"set `local` to provider, rs, rs-client, customer, or peer and run `ze exabgp migrate` again",
		)
	}

	peerRole := peer.GetOrCreateContainer(roleContainer)
	peerRole.Set("import", localRole)

	if strictRaw, hasStrict := roleBlock.Get(roleStrictLeaf); hasStrict {
		ledger.markValue(roleBlock, roleStrictLeaf)
		switch strings.ToLower(strings.TrimSpace(strings.Trim(strictRaw, `"'`))) {
		case exabgpEnableWord:
			peerRole.Set(roleStrictLeaf, configTrue)
		case capabilityDisable:
			peerRole.Set(roleStrictLeaf, configFalse)
		default:
			var what textbuf.Buffer
			what.Str(`role strict "`).Str(strictRaw).Str(`" is not valid`)
			return opererr.New(
				what.String(),
				"ExaBGP 6.0 `role strict` accepts only `enable` or `disable`",
				"set `strict enable;` or `strict disable;` inside the `role` block and run `ze exabgp migrate` again",
			)
		}
	}

	return nil
}

func checkRateLimitOption(neighbor *config.Tree, ledger *consumptionLedger) error {
	raw, ok := neighbor.Get(rateLimitLeaf)
	// refuse-by-default: guards applyNeighborOptions -- absent rate-limit imposes no rate limit
	if !ok {
		return nil
	}
	ledger.markValue(neighbor, rateLimitLeaf)
	cleaned := strings.ToLower(strings.TrimSpace(strings.Trim(raw, `"'`)))
	switch cleaned {
	case "0", capabilityDisable, exabgpDisabledWord:
		return nil
	}
	n, err := strconv.ParseUint(cleaned, 10, 64)
	if err == nil && n > 0 {
		var what textbuf.Buffer
		what.Str("rate-limit ").Str(cleaned).Str(" cannot be migrated")
		return opererr.New(
			what.String(),
			"Ze has no per-peer UPDATE send rate limit",
			"remove `rate-limit` or set `rate-limit 0;` / `rate-limit disable;` and run `ze exabgp migrate` again",
		)
	}
	var what textbuf.Buffer
	what.Str(`rate-limit "`).Str(raw).Str(`" is not a valid ExaBGP rate-limit value`)
	return opererr.New(
		what.String(),
		"ExaBGP `rate-limit` accepts 0, disable, disabled, or a positive integer",
		"remove `rate-limit` or set `rate-limit 0;` / `rate-limit disable;` and run `ze exabgp migrate` again",
	)
}

func checkAdjRIBOptions(neighbor *config.Tree, ledger *consumptionLedger) error {
	inEnabled, inPresent, err := readExaBGPBool(neighbor, adjRIBInLeaf, ledger)
	if err != nil {
		return err
	}
	if inPresent && inEnabled {
		return opererr.New(
			"adj-rib-in true cannot be migrated",
			"migrated peers emit `rib { to disable; }` to keep ExaBGP's non-forwarding behavior and do not retain an incoming Adj-RIB-In",
			"remove `adj-rib-in` (or set `adj-rib-in false;`), migrate, and configure `bgp-rib` / `rib { to enable; }` after migration if incoming RIB retention is wanted",
		)
	}

	// adj-rib-out false is an accepted no-op; adj-rib-out true is accepted and
	// causes needsRIBPlugin to load bgp-rib.
	_, _, err = readExaBGPBool(neighbor, adjRIBOutLeaf, ledger)
	return err
}

func checkUnsupportedNeighborOptions(neighbor *config.Tree, ledger *consumptionLedger) error {
	if _, ok := neighbor.Get(sourceInterfaceLeaf); ok {
		return opererr.New(
			"source-interface cannot be migrated",
			"Ze does not support per-peer SO_BINDTODEVICE interface binding",
			"remove `source-interface` and bind via `local-address` (or a scoped IPv6 link-local address with zone) and run `ze exabgp migrate` again",
		)
	}

	if neighbor.GetContainer(confederationBlock) != nil {
		return opererr.New(
			"confederation cannot be migrated",
			"Ze does not support RFC 5065 BGP confederations",
			"remove the `confederation` block and run `ze exabgp migrate` again",
		)
	}

	if raw, ok := neighbor.Get(flowValidationLeaf); ok {
		ledger.markValue(neighbor, flowValidationLeaf)
		switch strings.ToLower(strings.TrimSpace(strings.Trim(raw, `"'`))) {
		case capabilityDisable:
			// Accepted no-op.
		case exabgpEnableWord, exabgpRelaxedWord:
			var what textbuf.Buffer
			what.Str("flow-validation ").Str(raw).Str(" cannot be migrated")
			return opererr.New(
				what.String(),
				"migrated peers run with `rib { to disable; }` and Ze has no per-peer FlowSpec validation mode there (Ze validates FlowSpec in bgp-rib/bgp-adj-rib-in when RIB is enabled)",
				"remove `flow-validation` or set `flow-validation disable;` and run `ze exabgp migrate` again",
			)
		default:
			var what textbuf.Buffer
			what.Str(`flow-validation "`).Str(raw).Str(`" is not valid`)
			return opererr.New(
				what.String(),
				"ExaBGP 6.0 `flow-validation` accepts only `disable`, `enable`, or `relaxed`",
				"remove `flow-validation` or set `flow-validation disable;` and run `ze exabgp migrate` again",
			)
		}
	}

	rtfEnabled, rtfPresent, err := readExaBGPBool(neighbor, routeTargetFilterLeaf, ledger)
	if err != nil {
		return err
	}
	if rtfPresent && rtfEnabled {
		return opererr.New(
			"route-target-filter true cannot be migrated",
			"Ze has no per-peer Route Target Constraint (RTC) outbound filter toggle",
			"remove `route-target-filter` or set `route-target-filter false;` and run `ze exabgp migrate` again",
		)
	}

	if neighbor.GetContainer(tcpAOBlock) != nil {
		return opererr.New(
			"tcp-ao cannot be migrated",
			"Ze does not support TCP-AO (RFC 5925) yet; see plan/post-release/features/spec-tcp-ao-rfc5925.md",
			"switch to `md5-password` or remove the `tcp-ao` block and run `ze exabgp migrate` again",
		)
	}

	return nil
}
