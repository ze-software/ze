// Design: docs/architecture/diagnostics/packet-capture.md -- BPF filter host-name refusal
// Related: capture_interface_linux.go -- handleCaptureInterface and compileBPF call validateCaptureFilterNoHostNames

package cmd

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

type filterExpect uint8

const (
	expectNone filterExpect = iota
	expectHost
	expectNet
	expectGateway
	expectMask
	expectPort
	expectPortRange
	expectProto
	expectNumber
	expectTypeWord
)

type filterScope struct {
	inherited filterExpect
	inExpr    bool
}

const defaultCaptureFilterFixIface = "eth0"

// validateCaptureFilterNoHostNames inspects a tcpdump/BPF filter expression
// before it is handed to the vendored go-pcap compiler and refuses any word
// standing where BPF expects a host, network, or gateway target.
//
// IPv4/IPv6 addresses, CIDR prefixes, partial IPv4 network prefixes, hardware
// MAC addresses, port numbers and IANA port names (such as "tcp port bgp"),
// port ranges, protocol keywords, packet slice/comparison expressions, and
// boolean operators are accepted. Any hostname token returns the Section 3
// *opererr.Error refusal naming the host and showing the numeric address form.
func validateCaptureFilterNoHostNames(iface, expr string) error {
	tokens := tokenizeCaptureFilter(expr)
	if len(tokens) == 0 {
		return nil
	}

	var (
		expect    filterExpect
		lastType  filterExpect
		inherited filterExpect
		inExpr    bool
		dirSeen   bool
		stack     []filterScope
	)

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		lower := strings.ToLower(tok)

		if tok == "[" {
			i = skipBracketSlice(tokens, i)
			inExpr = true
			dirSeen = false
			continue
		}

		if tok == "(" {
			subInherited := inherited
			if expect != expectNone {
				subInherited = expect
				expect = expectNone
			}
			stack = append(stack, filterScope{inherited: lastType, inExpr: inExpr})
			inherited = subInherited
			lastType = expectNone
			dirSeen = false
			continue
		}

		if tok == ")" {
			expect = expectNone
			dirSeen = false
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				lastType = top.inherited
				inherited = top.inherited
				inExpr = top.inExpr
			}
			continue
		}

		if isExprOperator(tok) {
			inExpr = true
			expect = expectNone
			dirSeen = false
			continue
		}

		if isNegationToken(lower) {
			dirSeen = false
			continue
		}

		if isBooleanCombinator(lower) {
			if dirSeen && isCompoundDirNext(tokens, i+1) {
				continue
			}
			expect = expectNone
			inExpr = false
			dirSeen = false
			inherited = lastType
			continue
		}

		if inExpr {
			continue
		}

		if expect != expectNone {
			if err := checkExpectedFilterToken(iface, tok, expect); err != nil {
				return err
			}
			if isInheritableExpect(expect) {
				lastType = expect
			}
			expect = expectNone
			dirSeen = false
			continue
		}

		if nextExpect, isType := filterTypeKeyword(lower); isType {
			expect = nextExpect
			inherited = expectNone
			dirSeen = false
			continue
		}

		if isOptionalNumericKeyword(lower) {
			inherited = expectNone
			lastType = expectNone
			dirSeen = false
			if i+1 < len(tokens) && isFilterNumber(tokens[i+1]) {
				i++
			}
			continue
		}

		if isDirectionKeyword(lower) {
			dirSeen = true
			inherited = expectNone
			continue
		}

		if isStandaloneOrProtoKeyword(lower) {
			inherited = expectNone
			lastType = expectNone
			dirSeen = false
			continue
		}

		// No explicit type keyword preceded tok: apply an inherited qualifier
		// from the left side of an and/or, or treat as an implicit host target.
		if inherited != expectNone {
			if err := checkInheritedFilterToken(iface, tok, inherited); err != nil {
				return err
			}
			lastType = inherited
			dirSeen = false
			continue
		}

		if isCaptureHostTarget(tok) {
			dirSeen = false
			continue
		}
		if isFilterNumber(tok) {
			dirSeen = false
			continue
		}
		if isBPFFlagConstant(lower) {
			dirSeen = false
			continue
		}

		return captureFilterHostRefusal(iface, tok)
	}
	return nil
}

func captureFilterHostRefusal(iface, host string) *opererr.Error {
	targetIface := iface
	if targetIface == "" {
		targetIface = defaultCaptureFilterFixIface
	}
	var problem textbuf.Buffer
	problem.Str(cmdCaptureInterface).Str(": the filter names the host ").Quoted(host)
	var fix textbuf.Buffer
	fix.Str(cmdCaptureInterface).Byte(' ').Str(targetIface).Str(" host 192.0.2.1")
	return opererr.New(
		problem.String(),
		"a capture filter compares addresses, and Ze looks up no name for it",
		fix.String(),
	)
}

func checkExpectedFilterToken(iface, tok string, expect filterExpect) error {
	switch expect {
	case expectHost, expectGateway:
		if isCaptureHostTarget(tok) {
			return nil
		}
		return captureFilterHostRefusal(iface, tok)
	case expectNet:
		if isCaptureNetTarget(tok) {
			return nil
		}
		return captureFilterHostRefusal(iface, tok)
	case expectMask:
		if isCaptureIP(tok) {
			return nil
		}
		if isFilterNumber(tok) {
			return nil
		}
		return captureFilterHostRefusal(iface, tok)
	case expectNone, expectPort, expectPortRange, expectProto, expectNumber, expectTypeWord:
		// port, portrange, proto, length numbers, and 802.11 type/subtype words do not query DNS.
		return nil
	default:
		panic("BUG: capture filter: unknown filter expectation")
	}
}

func checkInheritedFilterToken(iface, tok string, inherited filterExpect) error {
	if inherited == expectPort {
		if isCapturePort(tok) {
			return nil
		}
		return captureFilterHostRefusal(iface, tok)
	}
	return checkExpectedFilterToken(iface, tok, inherited)
}

func isCapturePort(tok string) bool {
	if port, err := strconv.ParseUint(tok, 10, 16); err == nil && port > 0 {
		return true
	}
	ctx := context.Background()
	if _, err := network.LookupPort(ctx, "tcp", tok); err == nil {
		return true
	}
	if _, err := network.LookupPort(ctx, "udp", tok); err == nil {
		return true
	}
	return false
}

func isInheritableExpect(expect filterExpect) bool {
	// Only qualifier types that BPF abbreviates across and/or are inherited.
	//exhaustive:ignore
	switch expect {
	case expectHost, expectNet, expectGateway, expectPort, expectPortRange, expectProto:
		return true
	default:
		return false
	}
}

func skipBracketSlice(tokens []string, openIdx int) int {
	depth := 1
	for i := openIdx + 1; i < len(tokens); i++ {
		switch tokens[i] {
		case "[":
			depth++
		case "]":
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(tokens) - 1
}

func isCompoundDirNext(tokens []string, idx int) bool {
	if idx >= len(tokens) {
		return false
	}
	return isDirectionKeyword(strings.ToLower(tokens[idx]))
}

func isNegationToken(lower string) bool {
	return lower == "not" || lower == "!"
}

func isBooleanCombinator(lower string) bool {
	switch lower {
	case "and", "or", "&&", "||":
		return true
	default:
		return false
	}
}

func isExprOperator(tok string) bool {
	switch tok {
	case "==", "!=", "<=", ">=", "<<", ">>",
		"<", ">", "=", "+", "-", "*", "/", "%", "&", "|", "^":
		return true
	default:
		return false
	}
}

func filterTypeKeyword(lower string) (filterExpect, bool) {
	switch lower {
	case "host":
		return expectHost, true
	case "net":
		return expectNet, true
	case "gateway":
		return expectGateway, true
	case "mask":
		return expectMask, true
	case "port":
		return expectPort, true
	case "portrange":
		return expectPortRange, true
	case "proto", "protochain":
		return expectProto, true
	case "less", "greater", "netmask":
		return expectNumber, true
	case "type", "subtype", "dir":
		return expectTypeWord, true
	default:
		return expectNone, false
	}
}

func isOptionalNumericKeyword(lower string) bool {
	switch lower {
	case "vlan", "mpls", "vxlan", "geneve", "pppoed", "pppoes":
		return true
	default:
		return false
	}
}

func isDirectionKeyword(lower string) bool {
	switch lower {
	case "src", "dst", "ra", "ta", "addr1", "addr2", "addr3", "addr4":
		return true
	default:
		return false
	}
}

func isStandaloneOrProtoKeyword(lower string) bool {
	switch lower {
	case "ether", "fddi", "tr", "wlan", "link",
		"ip", "ip6", "arp", "rarp", "decnet",
		"tcp", "udp", "icmp", "icmp6", "igmp", "igrp", "pim", "ah", "esp", "vrrp", "sctp",
		"stp", "isis", "l1", "l2", "iih", "lsp", "snp", "csnp", "psnp", "clnp", "esis", "iso", "llc",
		"atalk", "aarp", "lat", "moprc", "mopdl", "sca", "ipx", "netbeui",
		"broadcast", "multicast", "inbound", "outbound", "len":
		return true
	default:
		return false
	}
}

func isBPFFlagConstant(lower string) bool {
	switch lower {
	case "tcp-fin", "tcp-syn", "tcp-rst", "tcp-push", "tcp-ack", "tcp-urg", "tcp-ece", "tcp-cwr",
		"tcpflags", "icmptype", "icmpcode",
		"icmp-echoreply", "icmp-unreach", "icmp-sourcequench", "icmp-redirect", "icmp-echo",
		"icmp-routeradvert", "icmp-routersolicit", "icmp-timxceed", "icmp-paramprob",
		"icmp-tstamp", "icmp-tstampreply", "icmp-ireq", "icmp-ireqreply",
		"icmp-maskreq", "icmp-maskreply",
		"icmp6-destinationunreach", "icmp6-packettoobig", "icmp6-timeexceeded",
		"icmp6-parameterproblem", "icmp6-echo", "icmp6-echoreply",
		"icmp6-multicastlistenerquery", "icmp6-multicastlistenerreportv1",
		"icmp6-multicastlistenerdone", "icmp6-routersolicit", "icmp6-routeradvert",
		"icmp6-neighborsolicit", "icmp6-neighboradvert", "icmp6-redirect",
		"icmp6-routerrenum", "icmp6-nodeinformationquery", "icmp6-nodeinformationresponse",
		"icmp6-ineighbordiscoverysolicit", "icmp6-ineighbordiscoveryadvert",
		"icmp6-multicastlistenerreportv2", "icmp6-homeagentdiscoveryrequest",
		"icmp6-homeagentdiscoveryreply", "icmp6-mobileprefixsolicit",
		"icmp6-mobileprefixadvert", "icmp6-certpathsolicit", "icmp6-certpathadvert",
		"icmp6-multicastrouteradvert", "icmp6-multicastroutersolicit",
		"icmp6-multicastrouterterm":
		return true
	default:
		return false
	}
}

func isCaptureIP(tok string) bool {
	_, err := netip.ParseAddr(tok)
	return err == nil
}

func isCaptureMAC(tok string) bool {
	_, err := net.ParseMAC(tok)
	return err == nil
}

func isCaptureHostTarget(tok string) bool {
	if isCaptureIP(tok) {
		return true
	}
	return isCaptureMAC(tok)
}

func isCaptureNetTarget(tok string) bool {
	if isCaptureIP(tok) {
		return true
	}
	if _, err := netip.ParsePrefix(tok); err == nil {
		return true
	}
	return isPartialIPv4Net(tok)
}

func isPartialIPv4Net(tok string) bool {
	prefix := tok
	if body, maskStr, hasSlash := strings.Cut(tok, "/"); hasSlash {
		maskLen, err := strconv.Atoi(maskStr)
		if err != nil {
			return false
		}
		if maskLen < 0 {
			return false
		}
		if maskLen > 32 {
			return false
		}
		prefix = body
	}
	if prefix == "" {
		return false
	}
	parts := strings.Split(prefix, ".")
	if len(parts) > 4 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		val, err := strconv.Atoi(part)
		if err != nil {
			return false
		}
		if val < 0 {
			return false
		}
		if val > 255 {
			return false
		}
	}
	return true
}

func isFilterNumber(tok string) bool {
	if tok == "" {
		return false
	}
	_, err := strconv.ParseUint(tok, 0, 64)
	return err == nil
}

func tokenizeCaptureFilter(expr string) []string {
	var tokens []string
	i := 0
	for i < len(expr) {
		ch := expr[i]
		if isFilterSpace(ch) {
			i++
			continue
		}
		if i+1 < len(expr) {
			two := expr[i : i+2]
			if isFilterTwoCharOp(two) {
				tokens = append(tokens, two)
				i += 2
				continue
			}
		}
		if isFilterSinglePunct(ch) {
			tokens = append(tokens, expr[i:i+1])
			i++
			continue
		}
		start := i
		for i < len(expr) {
			c := expr[i]
			if isFilterSpace(c) {
				break
			}
			if isFilterSinglePunct(c) {
				break
			}
			if i+1 < len(expr) {
				if isFilterTwoCharOp(expr[i : i+2]) {
					break
				}
			}
			i++
		}
		tokens = append(tokens, expr[start:i])
	}
	return tokens
}

func isFilterSpace(ch byte) bool {
	switch ch {
	case ' ', '\t', '\r', '\n':
		return true
	default:
		return false
	}
}

func isFilterTwoCharOp(two string) bool {
	switch two {
	case "&&", "||", "==", "!=", "<=", ">=", "<<", ">>":
		return true
	default:
		return false
	}
}

func isFilterSinglePunct(ch byte) bool {
	switch ch {
	case '(', ')', '!', '[', ']', '+', '*', '%', '&', '|', '^', '<', '>', '=', ',':
		return true
	default:
		return false
	}
}
