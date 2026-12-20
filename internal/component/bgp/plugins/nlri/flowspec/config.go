// Design: docs/architecture/config/syntax.md -- FlowSpec config route parsing
// RFC: standards/rfc/short/rfc8955.md -- FlowSpec NLRI + Traffic Filtering Action communities
// Related: config_builder.go -- buildFlowSpecComponents (match-criteria -> NLRI bytes)

package flowspec

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/nlri/flowspec"
)

// FlowSpec path attribute wire constants.
const (
	attrCodeExtComm       uint8 = 16   // EXTENDED_COMMUNITIES (RFC 4360) -- actions.
	flowFlagOptTransitive uint8 = 0xC0 // Optional, Transitive.
)

var errFlowSpecMissingCriteria = errors.New("flowspec nlri requires match criteria")

// flowSpecCodec wraps fields with family-specific RD and AFI validation so both
// compact syntax and named YANG blocks reject mismatched fields and RD usage.
func flowSpecCodec(fields nlriconfig.Fields, famName string, isIPv6, isVPN bool) (func([]string) (*config.Tree, error), func(*config.Tree) ([]string, error)) {
	parse := func(words []string) (*config.Tree, error) {
		tree, err := fields.Parse(words)
		if err != nil {
			return nil, err
		}
		if err := validateFlowSpecTree(tree, fields.Node, famName, isIPv6, isVPN); err != nil {
			return nil, err
		}
		return tree, nil
	}
	format := func(tree *config.Tree) ([]string, error) {
		words, err := fields.Format(tree)
		if err != nil {
			return nil, err
		}
		if err := validateFlowSpecTree(tree, fields.Node, famName, isIPv6, isVPN); err != nil {
			return nil, err
		}
		return words, nil
	}
	return parse, format
}

// validateFlowSpecTree enforces FlowSpec family invariants: flow-vpn families
// require rd, global flow families forbid rd, IPv4 families refuse IPv6-only
// match leaves, and IPv6 families refuse IPv4-only match leaves.
func validateFlowSpecTree(tree *config.Tree, node *model.Node, famName string, isIPv6, isVPN bool) error {
	_, hasRD := tree.Get("rd")
	if isVPN {
		if !hasRD {
			return fmt.Errorf("%s requires rd", famName)
		}
	} else if hasRD {
		return fmt.Errorf("%s does not take rd; use %s-vpn for a VPN FlowSpec route", famName, famName)
	}
	keys := tree.Values()
	for _, key := range tree.MultiValueNames() {
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	hasCriterion := false
	for _, key := range keys {
		if key == "rd" {
			continue
		}
		if child := node.DataChild(key); child != nil {
			if child.IsLeafList() {
				if len(tree.GetSlice(key)) == 0 {
					continue
				}
			}
		}
		hasCriterion = true
		if isIPv6 {
			switch key {
			case flowspec.KwDestinationIPv4, flowspec.KwSourceIPv4, flowspec.KwProtocol, flowspec.KwDSCP:
				return fmt.Errorf("%s is only valid for IPv4 FlowSpec families, not %s", key, famName)
			}
			continue
		}
		switch key {
		case flowspec.KwDestinationIPv6, flowspec.KwSourceIPv6, flowspec.KwNextHeader, flowspec.KwTrafficClass, flowspec.KwFlowLabel:
			return fmt.Errorf("%s is only valid for IPv6 FlowSpec families, not %s", key, famName)
		}
	}
	if !hasCriterion {
		return errFlowSpecMissingCriteria
	}
	return nil
}

// parseConfigRoute implements registry.InProcessConfigRouteParser for FlowSpec.
// It builds the RFC 8955 NLRI from the match-criteria tokens (wrapping with a
// length prefix + RD for the VPN variant) and emits the extended communities
// that carry its actions (RFC 8955 Section 7). Every other attribute of the
// update block, the IPv6 extended communities of an IPv6 redirect included, is
// encoded by the central config dispatcher.
func parseConfigRoute(req registry.ConfigRouteRequest) (registry.PluginRoute, error) {
	rd, criteria, err := flowSpecCriteriaFromContent(req.Content)
	if err != nil {
		return registry.PluginRoute{}, err
	}
	if len(criteria) == 0 {
		return registry.PluginRoute{}, errFlowSpecMissingCriteria
	}

	// Build the NLRI, rejecting any criterion that produced no component -- an
	// unrecognized key (typo) or a known key whose value(s) failed to parse. A
	// silently-dropped criterion would widen the filter (worst case: a zero-
	// component all-match rule). This makes the parser uniformly fail-loud.
	fs, dropped := buildFlowSpecComponents(criteria, req.IsIPv6)
	if len(dropped) > 0 {
		slices.Sort(dropped)
		return registry.PluginRoute{}, fmt.Errorf("flowspec: invalid or unrecognized match criteria: %s", strings.Join(dropped, ", "))
	}
	// RFC 8955 Section 4.2
	if err := fs.CheckMatchable(); err != nil {
		return registry.PluginRoute{}, err
	}

	forVPN := rd != ""
	var body []byte
	if forVPN {
		body = fs.ComponentBytes()
	} else {
		body = fs.Bytes()
	}

	var nlri []byte
	if forVPN {
		rdBytes, err := flowRDStringToBytes(rd)
		if err != nil {
			return registry.PluginRoute{}, fmt.Errorf("flowspec rd: %w", err)
		}
		nlri = wrapFlowSpecVPN(rdBytes, body)
	} else {
		nlri = body
	}

	var attrs []registry.PluginRouteAttr

	// EXTENDED_COMMUNITIES (code 16): actions; sorted by type (RFC 4360).
	if len(req.ExtCommunity) > 0 {
		attrs = append(attrs, registry.PluginRouteAttr{Code: attrCodeExtComm, Flags: flowFlagOptTransitive, Value: sortExtCommunities(req.ExtCommunity)})
	}

	return registry.PluginRoute{
		IsIPv6:  req.IsIPv6,
		NLRI:    nlri,
		NextHop: req.NextHop,
		Attrs:   attrs,
	}, nil
}

// flowSpecCriteriaFromContent splits the NLRI content tokens into the optional
// RD (VPN variant) and the match-criteria map. Layout (after the family name):
//
//	[rd RD] [add|del|eor] <criterion> <value|[ v1 v2 ... ]> ...
//
// source-ipv4/source-ipv6 and destination-ipv4/destination-ipv6 are normalized
// to the family-agnostic keys buildFlowSpecComponents expects.
func flowSpecCriteriaFromContent(content []string) (string, map[string][]string, error) {
	criteria := make(map[string][]string)
	rd := ""

	i := 0
	for i < len(content) {
		tok := content[i]
		switch {
		case tok == "rd" && i+1 < len(content):
			rd = content[i+1]
			i += 2
			continue
		case tok == textparse.KWAdd || tok == textparse.KWDel || tok == textparse.KWEOR:
			i++
			continue
		}

		key := tok
		// Bracketed list: criterion [ v1 v2 ... ]
		if i+1 < len(content) && content[i+1] == "[" {
			j := i + 2
			closed := false
			for ; j < len(content); j++ {
				if content[j] == "]" {
					closed = true
					break
				}
				criteria[key] = append(criteria[key], content[j])
			}
			if !closed {
				return "", nil, fmt.Errorf("flowspec criterion %q: unterminated '[' list", key)
			}
			if j == i+2 {
				return "", nil, fmt.Errorf("flowspec criterion %q: empty '[' list", key)
			}
			i = j + 1
			continue
		}
		// Single value.
		if i+1 < len(content) {
			criteria[key] = append(criteria[key], content[i+1])
			i += 2
			continue
		}
		return "", nil, fmt.Errorf("flowspec criterion %q: missing value", key)
	}

	return rd, criteria, nil
}

// wrapFlowSpecVPN wraps FlowSpec component bytes with the RFC 8955 Section 8 VPN
// NLRI envelope: Length + RD(8) + components. Length uses the 2-byte 0xfnnn form
// when the payload reaches 240 bytes.
func wrapFlowSpecVPN(rd [8]byte, components []byte) []byte {
	payloadLen := 8 + len(components)
	var nlri []byte
	if payloadLen < 240 {
		nlri = make([]byte, 0, 1+payloadLen)
		nlri = append(nlri, byte(payloadLen))
	} else {
		nlri = make([]byte, 0, 2+payloadLen)
		nlri = append(nlri, 0xF0|byte(payloadLen>>8), byte(payloadLen))
	}
	nlri = append(nlri, rd[:]...)
	nlri = append(nlri, components...)
	return nlri
}

// flowRDStringToBytes parses an RFC 4364 Route Distinguisher string into its
// 8-byte wire form via nlri.ParseRDString (supporting asplain, RFC 5396 asdot,
// IPv4, and explicit type-prefixed forms).
func flowRDStringToBytes(s string) ([8]byte, error) {
	parsed, err := nlri.ParseRDString(s)
	if err != nil {
		return [8]byte{}, err
	}
	var rd [8]byte
	parsed.WriteTo(rd[:], 0)
	return rd, nil
}

// sortExtCommunities sorts 8-byte extended communities by their 64-bit value for
// RFC 4360 compliance. Trailing partial communities are discarded.
func sortExtCommunities(data []byte) []byte {
	count := len(data) / 8
	if count < 2 {
		return data
	}
	if count*8 != len(data) {
		data = data[:count*8]
	}
	values := make([]uint64, count)
	for i := range count {
		o := i * 8
		values[i] = uint64(data[o])<<56 | uint64(data[o+1])<<48 | uint64(data[o+2])<<40 |
			uint64(data[o+3])<<32 | uint64(data[o+4])<<24 | uint64(data[o+5])<<16 |
			uint64(data[o+6])<<8 | uint64(data[o+7])
	}
	slices.Sort(values)
	out := make([]byte, len(data))
	for i, v := range values {
		o := i * 8
		out[o] = byte(v >> 56)
		out[o+1] = byte(v >> 48)
		out[o+2] = byte(v >> 40)
		out[o+3] = byte(v >> 32)
		out[o+4] = byte(v >> 24)
		out[o+5] = byte(v >> 16)
		out[o+6] = byte(v >> 8)
		out[o+7] = byte(v)
	}
	return out
}
