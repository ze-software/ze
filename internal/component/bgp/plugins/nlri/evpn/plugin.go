// Design: docs/architecture/wire/nlri-evpn.md — EVPN NLRI plugin
// RFC: standards/rfc/short/rfc7432.md
//
// Package evpn implements an EVPN family plugin for ze.
// It handles decoding of EVPN NLRI (RFC 7432, 9136) for the decode mode protocol.
package evpn

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	errNoValidEvpnRoutesDecoded = errors.New("no valid EVPN routes decoded")
	errEmptyArgs                = errors.New("empty args")
	errRdRequiredForEvpn        = errors.New("rd required for EVPN")
)

// evpnLogger is the package-level logger, disabled by default.
var evpnLogger = slogutil.DiscardLogger()

// setEVPNLogger sets the package-level logger.
// Called by cmd/ze/bgp/plugin_evpn.go with slogutil.PluginLogger().
// The two members an EVPN route writes when Ze could not read its body: what it
// is, and the octets it was. They are named here because goconst counts the
// literals and because the pair must stay together, so a reader always gets the
// bytes beside the verdict rather than a bare false.
const (
	jsonKeyParsed = "parsed"
	jsonKeyRaw    = "raw"
)

func setEVPNLogger(l *slog.Logger) {
	if l != nil {
		evpnLogger = l
	}
}

// runEVPNPlugin runs the EVPN plugin using the SDK RPC protocol.
// This is the in-process entry point called via InternalPluginRunner.
func runEVPNPlugin(conn net.Conn) int {
	evpnLogger.Debug("evpn plugin starting (RPC)")

	p := sdk.NewWithConn("bgp-nlri-evpn", conn)
	defer func() { _ = p.Close() }()

	p.OnDecodeNLRI(DecodeNLRIHex)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	err := p.Run(ctx, &sdk.Registration{
		Families: []sdk.FamilyDecl{
			{Name: familyNameEVPN, Mode: "decode", AFI: 25, SAFI: 70},
		},
	})
	if err != nil {
		evpnLogger.Error("evpn plugin failed", "error", err)
		return 1
	}

	return 0
}

// DecodeNLRIHex decodes EVPN NLRI from hex bytes, returning a data structure.
// This is the in-process fast path registered in the plugin registry.
// Same logic as the OnDecodeNLRI SDK callback but callable without RPC.
// addPath states whether each NLRI in the section carries a 4-octet Path
// Identifier ahead of it (RFC 7911 Section 3). The hex alone cannot say.
func DecodeNLRIHex(family, hexStr string, addPath, _ bool) (any, error) {
	if !isValidEVPNFamily(family) {
		return nil, fmt.Errorf("unsupported family: %s", family)
	}

	data, err := hex.DecodeString(hexStr)
	if err != nil {
		return nil, fmt.Errorf("invalid hex: %w", err)
	}

	results := decodeEVPNNLRI(data, addPath)
	if len(results) == 0 {
		return nil, errNoValidEvpnRoutesDecoded
	}

	return results, nil
}

// EncodeNLRIHex encodes EVPN NLRI from text args, returning hex bytes.
// Args format: <route-type> followed by key-value pairs:
//
//	"type2" "rd" <rd> "esi" <esi> "ethernet-tag" <tag> "mac" <mac> ["ip" <ip>] ["label" <l>]...
//	"type3" "rd" <rd> "ethernet-tag" <tag> "ip" <ip>
//	"type5" "rd" <rd> ["esi" <esi>] "ethernet-tag" <tag> "prefix" <pfx> ["gateway" <gw>]
//	        ["overlay-index" none|esi|gateway-ip] ["label" <l>]...
//
// This is the in-process fast path registered in the plugin registry.
func EncodeNLRIHex(family string, args []string) (string, error) {
	if !isValidEVPNFamily(family) {
		return "", fmt.Errorf("unsupported family: %s", family)
	}
	if len(args) == 0 {
		return "", errEmptyArgs
	}

	routeType := args[0]
	params, err := parseEVPNEncodeArgs(args[1:])
	if err != nil {
		return "", err
	}

	evpnNLRI, err := buildEVPNFromParams(routeType, params)
	if err != nil {
		return "", err
	}

	buf := make([]byte, evpnNLRI.Len())
	evpnNLRI.WriteTo(buf, 0)
	return textbuf.StringHexUpper(buf), nil
}

// evpnEncodeParams holds parsed EVPN encode parameters.
type evpnEncodeParams struct {
	rd          nlri.RouteDistinguisher
	esi         [10]byte
	ethernetTag uint32
	mac         [6]byte
	ip          netip.Addr
	prefix      netip.Prefix
	gateway     netip.Addr
	labels      []uint32
	hasRD       bool
	// overlayIndex is the Overlay Index a type5 route was asked to carry.
	overlayIndex overlayIndex
}

// evpnEncodeKeys is the set of valid keys for EVPN encoding.
var evpnEncodeKeys = map[string]bool{
	fieldRD: true, fieldESI: true, fieldEthernetTag: true, fieldMAC: true,
	fieldIP: true, fieldPrefix: true, fieldGateway: true, fieldLabel: true,
	fieldOverlayIndex: true,
}

// parseEVPNEncodeArgs parses key-value pairs for EVPN encoding.
// Returns error on unknown keys (fail-on-unknown).
func parseEVPNEncodeArgs(kvArgs []string) (*evpnEncodeParams, error) {
	p := &evpnEncodeParams{}
	for i := 0; i < len(kvArgs); i++ {
		key := kvArgs[i]
		if !evpnEncodeKeys[key] {
			return nil, fmt.Errorf("unknown EVPN key: %s", key)
		}
		i++
		if i >= len(kvArgs) {
			return nil, fmt.Errorf("key %q requires value", key)
		}
		if err := p.setField(key, kvArgs[i]); err != nil {
			return nil, err
		}
	}
	if !p.hasRD {
		return nil, errRdRequiredForEvpn
	}
	return p, nil
}

// setField sets a single field from a key-value pair.
func (p *evpnEncodeParams) setField(key, value string) error {
	switch key {
	case fieldRD:
		parsed, err := nlri.ParseRDString(value)
		if err != nil {
			return fmt.Errorf("invalid rd: %w", err)
		}
		p.rd = parsed
		p.hasRD = true
	case fieldESI:
		parsed, err := parseESIString(value)
		if err != nil {
			return fmt.Errorf("invalid esi: %w", err)
		}
		p.esi = [10]byte(parsed)
	case fieldEthernetTag:
		v, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return fmt.Errorf("invalid ethernet-tag: %w", err)
		}
		p.ethernetTag = uint32(v)
	case fieldMAC:
		parsed, err := evpnParseMAC(value)
		if err != nil {
			return fmt.Errorf("invalid mac: %w", err)
		}
		p.mac = parsed
	case fieldIP:
		parsed, err := netip.ParseAddr(value)
		if err != nil {
			return fmt.Errorf("invalid ip: %w", err)
		}
		p.ip = parsed
	case fieldPrefix:
		parsed, err := netip.ParsePrefix(value)
		if err != nil {
			return fmt.Errorf("invalid prefix: %w", err)
		}
		p.prefix = parsed
	case fieldGateway:
		parsed, err := netip.ParseAddr(value)
		if err != nil {
			return fmt.Errorf("invalid gateway: %w", err)
		}
		p.gateway = parsed
	case fieldLabel:
		v, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return fmt.Errorf("invalid label: %w", err)
		}
		p.labels = append(p.labels, uint32(v))
	case fieldOverlayIndex:
		index, err := parseOverlayIndex(value)
		if err != nil {
			return err
		}
		p.overlayIndex = index
	}
	return nil
}

// evpnRouteTypes is the set of valid EVPN route types for encoding.
var evpnRouteTypes = map[string]bool{
	routeTypeToken1: true, routeTypeToken2: true, routeTypeToken3: true, routeTypeToken4: true, routeTypeToken5: true,
}

// buildEVPNFromParams creates an EVPN NLRI from parsed parameters.
// Returns error for unknown route types (fail-on-unknown).
func buildEVPNFromParams(routeType string, p *evpnEncodeParams) (EVPN, error) {
	if !evpnRouteTypes[routeType] {
		return nil, fmt.Errorf("unsupported EVPN route type: %s", routeType)
	}
	for _, label := range p.labels {
		if label > 0xfffff {
			return nil, errors.New("EVPN label exceeds 20 bits")
		}
	}
	if p.overlayIndex != overlayIndexUnspecified {
		// The Overlay Index belongs to the IP Prefix route alone (RFC 9136 Section 3.2).
		if routeType != routeTypeToken5 {
			return nil, errors.New("overlay-index applies only to a type5 (ip-prefix) route; remove it")
		}
	}
	switch routeType {
	case routeTypeToken1:
		if len(p.labels) > 1 {
			return nil, errors.New("an Ethernet A-D route requires exactly one label field")
		}
		var label uint32
		if len(p.labels) == 1 {
			label = p.labels[0]
		}
		// RFC 7432 Section 7.1 requires the field even when no label is assigned.
		return NewEVPNType1(p.rd, p.esi, p.ethernetTag, label), nil
	case routeTypeToken2:
		if len(p.labels) > 2 {
			return nil, errors.New("MAC/IP advertisement permits at most two labels")
		}
		if len(p.labels) == 0 {
			p.labels = []uint32{0}
		}
		return NewEVPNType2(p.rd, p.esi, p.ethernetTag, p.mac, p.ip, p.labels), nil
	case routeTypeToken3:
		if !p.ip.IsValid() {
			return nil, errors.New("multicast route requires an originating router IP")
		}
		return NewEVPNType3(p.rd, p.ethernetTag, p.ip), nil
	case routeTypeToken4:
		if !p.ip.IsValid() {
			return nil, errors.New("an Ethernet Segment route requires an originating router IP")
		}
		return NewEVPNType4(p.rd, p.esi, p.ip), nil
	case routeTypeToken5:
		if !p.prefix.IsValid() {
			return nil, errMissingPrefix
		}
		if p.gateway.IsValid() {
			if p.gateway.Is4() != p.prefix.Addr().Is4() {
				return nil, errors.New("EVPN gateway and prefix address families differ")
			}
		}
		if len(p.labels) > 1 {
			return nil, errors.New("IP Prefix route requires one label field")
		}
		if len(p.labels) == 0 {
			p.labels = []uint32{0}
		}
		// RFC 9136 Section 3.1
		if err := checkOverlayIndex(p.overlayIndex, p.esi, p.gateway); err != nil {
			return nil, err
		}
		p.prefix = p.prefix.Masked()
		return newEVPNType5(p.rd, p.esi, p.ethernetTag, p.prefix, p.gateway, p.labels), nil
	}
	return nil, fmt.Errorf("unsupported EVPN route type: %s", routeType)
}

// evpnParseMAC parses a MAC address string like "00:11:22:33:44:55".
func evpnParseMAC(s string) ([6]byte, error) {
	var mac [6]byte
	parts := strings.Split(s, ":")
	if len(parts) != 6 {
		return mac, fmt.Errorf("invalid MAC format: %s", s)
	}
	for i, p := range parts {
		v, err := strconv.ParseUint(p, 16, 8)
		if err != nil {
			return mac, fmt.Errorf("invalid MAC byte %q: %w", p, err)
		}
		mac[i] = byte(v)
	}
	return mac, nil
}

// Protocol constants.
const (
	cmdDecode       = "decode"
	objTypeNLRI     = "nlri"
	fmtJSON         = "json"
	fmtText         = "text"
	respDecodedUnk  = "decoded unknown"
	respDecodedJSON = "decoded json "
)

// getEVPNYANG returns empty because the compiled ze-evpn-conf YANG module
// registers directly via internal/component/plugin/all/all_ze_bgp.go rather
// than through the legacy CLI YANG text hook.
func getEVPNYANG() string {
	return ""
}

// RunCLIDecode decodes EVPN NLRI from hex string for CLI mode.
// This is for direct CLI invocation: ze plugin evpn --nlri <hex>
// Output is plain JSON array or text (no "decoded json" prefix).
// Errors go to errOut (typically stderr), results go to output (typically stdout).
func RunCLIDecode(hexData, family string, textOutput bool, output, errOut io.Writer) int {
	writeErr := func(format string, args ...any) {
		_, e := fmt.Fprintf(errOut, format, args...) //nolint:errcheck // output
		_ = e                                        // CLI output - pipe failure is unrecoverable
	}
	writeOut := func(s string) {
		_, e := fmt.Fprintln(output, s) //nolint:errcheck // output
		_ = e                           // CLI output - pipe failure is unrecoverable
	}

	if !isValidEVPNFamily(family) {
		writeErr("error: invalid family: %s (expected l2vpn/evpn)\n", family)
		return 1
	}

	data, err := hex.DecodeString(hexData)
	if err != nil {
		writeErr("error: invalid hex: %v\n", err)
		return 1
	}

	// The CLI and the plugin text command both hand over NLRI octets with no
	// negotiation behind them, so no Path Identifier precedes them
	// (RFC 7911 Section 3 puts one there only when ADD-PATH is negotiated).
	results := decodeEVPNNLRI(data, false)
	if len(results) == 0 {
		writeErr("error: no valid EVPN routes decoded\n")
		return 1
	}

	if textOutput {
		for _, r := range results {
			writeOut(formatEVPNTextSingle(r))
		}
		return 0
	}

	// JSON output (default)
	jsonBytes, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		writeErr("error: JSON encoding failed: %v\n", err)
		return 1
	}
	writeOut(string(jsonBytes))
	return 0
}

// runEVPNDecode runs the plugin in decode mode for ze bgp decode (engine protocol).
func runEVPNDecode(input io.Reader, output io.Writer) int {
	write := func(s string) error {
		_, err := fmt.Fprintln(output, s)
		return err
	}
	writeUnknown := func() error { return write(respDecodedUnk) }

	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			continue
		}

		parts := strings.Fields(line)
		if len(parts) < 3 {
			if err := writeUnknown(); err != nil {
				return 1
			}
			continue
		}

		cmd := parts[0]
		objType := parts[1]

		// Handle format specifier
		format := fmtJSON
		if objType == fmtJSON || objType == fmtText {
			format = objType
			if len(parts) < 4 {
				if err := writeUnknown(); err != nil {
					return 1
				}
				continue
			}
			objType = parts[2]
			parts = append([]string{cmd, objType}, parts[3:]...)
		}

		if cmd == cmdDecode && objType == objTypeNLRI {
			if err := handleDecodeNLRI(parts, format, write, writeUnknown); err != nil {
				return 1
			}
		} else if cmd == cmdDecode {
			if err := writeUnknown(); err != nil {
				return 1
			}
		}
	}
	// bufio.Scanner reports a read failure and an over-long line through Err(),
	// never through Scan(). Without this the caller sees a clean, complete decode.
	if err := scanner.Err(); err != nil {
		var eb textbuf.Buffer
		_ = write(eb.Str("decoded error ").Err(err).String())
		return 1
	}
	return 0
}

// handleDecodeNLRI handles: decode nlri <family> <hex>.
func handleDecodeNLRI(parts []string, format string, write func(string) error, writeUnknown func() error) error {
	if len(parts) < 4 {
		return writeUnknown()
	}

	fam := strings.ToLower(parts[2])
	hexData := parts[3]

	if !isValidEVPNFamily(fam) {
		return writeUnknown()
	}

	data, err := hex.DecodeString(hexData)
	if err != nil {
		return writeUnknown()
	}

	// The CLI and the plugin text command both hand over NLRI octets with no
	// negotiation behind them, so no Path Identifier precedes them
	// (RFC 7911 Section 3 puts one there only when ADD-PATH is negotiated).
	results := decodeEVPNNLRI(data, false)
	if len(results) == 0 {
		return writeUnknown()
	}

	if format == fmtText {
		var texts []string
		for _, r := range results {
			texts = append(texts, formatEVPNTextSingle(r))
		}
		return write("decoded text " + textbuf.Join(texts, "; "))
	}

	jsonBytes, err := json.Marshal(results)
	if err != nil {
		return writeUnknown()
	}
	return write(respDecodedJSON + string(jsonBytes))
}

// isValidEVPNFamily checks if family is an EVPN family.
func isValidEVPNFamily(family string) bool {
	return family == familyNameEVPN
}

// decodeEVPNNLRI decodes EVPN NLRI wire bytes to array of JSON maps.
// MP_REACH/MP_UNREACH can contain multiple packed NLRIs.
func decodeEVPNNLRI(data []byte, addPath bool) []map[string]any {
	var results []map[string]any
	remaining := data

	for len(remaining) >= 2 {
		// RFC 7911 Section 3: "the NLRI encoding MUST be extended by prepending
		// the Path Identifier field, which is of four octets." Split it first,
		// so the route type and length octets are read at the right offset.
		_, body, err := nlri.SplitPathID(remaining, addPath)
		if err != nil {
			results = append(results, map[string]any{
				jsonKeyParsed: false,
				jsonKeyRaw:    textbuf.StringHexUpper(remaining),
			})
			break
		}
		if len(body) < 2 {
			results = append(results, map[string]any{
				jsonKeyParsed: false,
				jsonKeyRaw:    textbuf.StringHexUpper(remaining),
			})
			break
		}

		routeType := body[0]
		routeLen := int(body[1])

		if len(body) < 2+routeLen {
			// Truncated - add as unparsed
			results = append(results, map[string]any{
				"code":        int(routeType),
				jsonKeyParsed: false,
				jsonKeyRaw:    textbuf.StringHexUpper(remaining),
			})
			break
		}

		// routeData holds the path identifier and the route, which is what
		// ParseEVPN reads. routeBody holds the route alone, which is what the
		// "raw" field publishes: the identifier is transport level and reaches
		// JSON as its own key.
		routeBody := body[:2+routeLen]
		routeData := remaining[:len(remaining)-len(body)+2+routeLen]

		// Parse single NLRI
		evpn, _, err := ParseEVPN(routeData, addPath)
		// refuse-by-default: guards DecodeNLRIHex -- unparseable EVPN NLRI is explicitly emitted with parsed:false and raw hex per the decode JSON contract
		if err != nil {
			evpnLogger.Debug("parse evpn failed", "err", err)
			results = append(results, map[string]any{
				"code":        int(routeType),
				jsonKeyParsed: false,
				jsonKeyRaw:    textbuf.StringHexUpper(routeBody),
			})
		} else {
			results = append(results, evpnToJSON(evpn, routeBody))
		}

		remaining = body[2+routeLen:]
	}

	return results
}

// evpnToJSON converts EVPN route to JSON representation.
// rawData is included in output as "raw" field for debugging.
func evpnToJSON(e EVPN, rawData []byte) map[string]any {
	result := make(map[string]any)

	// For unparsed routes (EVPNGeneric), only output code, parsed, raw
	if _, ok := e.(*eVPNGeneric); ok {
		result["code"] = int(e.RouteType())
		result[jsonKeyParsed] = false
		result[jsonKeyRaw] = textbuf.StringHexUpper(rawData)
		return result
	}

	// Match expected format: code, parsed, raw, name, rd, etc.
	result["code"] = int(e.RouteType())
	result[jsonKeyParsed] = true
	result[jsonKeyRaw] = textbuf.StringHexUpper(rawData)
	result["name"] = evpnRouteName(e.RouteType())
	result["rd"] = e.RD().String()

	// RFC 7911 Section 3: the Path Identifier rides in front of the NLRI rather
	// than inside it, so it reaches JSON under its own key.
	if e.HasAddPath() {
		result["path-id"] = e.PathID()
	}

	switch v := e.(type) {
	case *EVPNType1:
		result[fieldESI] = formatESIForJSON(v.ESI())
		result["ethernet-tag"] = v.EthernetTag()
		result["label"] = formatLabelsForJSON(v.Labels())

	case *EVPNType2:
		result[fieldESI] = formatESIForJSON(v.ESI())
		result["ethernet-tag"] = v.EthernetTag()
		result["mac"] = formatMACUpper(v.MAC())
		if v.IP().IsValid() {
			result["ip"] = v.IP().String()
		}
		result["label"] = formatLabelsForJSON(v.Labels())

	case *evpnType3:
		result["ethernet-tag"] = v.EthernetTag()
		result["originator"] = v.OriginatorIP().String()

	case *evpnType4:
		result[fieldESI] = formatESIForJSON(v.ESI())
		result["originator"] = v.OriginatorIP().String()

	case *EVPNType5:
		result[fieldESI] = formatESIForJSON(v.ESI())
		result["ethernet-tag"] = v.EthernetTag()
		result["prefix"] = v.Prefix().String()
		if v.Gateway().IsValid() && !v.Gateway().IsUnspecified() {
			result[fieldGateway] = v.Gateway().String()
		}
		result["label"] = formatLabelsForJSON(v.Labels())
	}

	return result
}

// evpnRouteName returns the human-readable name for an EVPN route type.
func evpnRouteName(t EVPNRouteType) string {
	switch t {
	case EVPNRouteType1:
		return "Ethernet Auto-Discovery"
	case EVPNRouteType2:
		return "MAC/IP advertisement"
	case EVPNRouteType3:
		return "Inclusive Multicast"
	case EVPNRouteType4:
		return "Ethernet Segment"
	case EVPNRouteType5:
		return "IP Prefix"
	default:
		// The wire route-type registry is open; retain unknown numeric names.
		return textbuf.StrInt("EVPN Type ", int64(t))
	}
}

// formatESIForJSON formats ESI for JSON output ("-" if zero).
func formatESIForJSON(esi ESI) string {
	if esi.IsZero() {
		return "-"
	}
	return esi.String()
}

// formatMACUpper formats MAC address in uppercase.
func formatMACUpper(mac [6]byte) string {
	return strings.ToUpper(appendColonHex(nil, mac[:]))
}

// formatLabelsForJSON formats labels as nested array [[label1], [label2], ...].
func formatLabelsForJSON(labels []uint32) [][]int {
	if len(labels) == 0 {
		return [][]int{{0}}
	}
	result := make([][]int, len(labels))
	for i, l := range labels {
		result[i] = []int{int(l)}
	}
	return result
}

// formatMAC formats a MAC address as colon-separated hex.
func formatMAC(mac [6]byte) string {
	return appendColonHex(nil, mac[:])
}

// formatEVPNTextSingle formats a single EVPN route as human-readable text.
func formatEVPNTextSingle(result map[string]any) string {
	var b textbuf.Buffer
	n := 0
	field := func(prefix, val string) {
		if n > 0 {
			b.Byte(' ')
		}
		b.Str(prefix).Str(val)
		n++
	}

	if v, ok := result["name"].(string); ok {
		b.Str(v)
		n++
	}
	if v, ok := result["rd"].(string); ok {
		field("rd=", v)
	}
	if v, ok := result[fieldESI].(string); ok && v != "00:00:00:00:00:00:00:00:00:00" {
		field("esi=", v)
	}
	if v, ok := result["mac"].(string); ok {
		field("mac=", v)
	}
	if v, ok := result["ip"].(string); ok {
		field("ip=", v)
	}
	if v, ok := result["prefix"].(string); ok {
		field("prefix=", v)
	}
	if v, ok := result["originator"].(string); ok {
		field("originator=", v)
	}
	if v, ok := result[fieldGateway].(string); ok {
		field("gateway=", v)
	}
	if v, ok := result["ethernet-tag"].(uint32); ok && v != 0 {
		if n > 0 {
			b.Byte(' ')
		}
		b.Str("etag=").Uint32(v)
		n++
	}
	if v, ok := result["labels"].([]uint32); ok && len(v) > 0 {
		if n > 0 {
			b.Byte(' ')
		}
		b.Str("labels=")
		for i, l := range v {
			if i > 0 {
				b.Byte(',')
			}
			b.Uint32(l)
		}
		n++
	}

	if n == 0 {
		return "(empty)"
	}
	return b.String()
}
