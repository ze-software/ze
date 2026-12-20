// Design: docs/architecture/config/syntax.md -- NLRI grammar.
// Package nlriconfig binds compact BGP update rows to their YANG fields.
// The config tree is the common representation for the editor, migration,
// plugins and the peer loader. Only the text boundaries deal in words.
package nlriconfig

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
)

// Route is the checked view of one family row. Payload holds the arguments
// of a registered family's route encoder. Prefix families need no encoder.
type Route struct {
	Operation string
	Prefixes  []netip.Prefix
	RD        string
	Label     string
	Payload   []string
}

type familyCodec struct {
	container string
	parse     func([]string) (*config.Tree, error)
	format    func(*config.Tree) ([]string, error)
}

// Written at plugin initialization, before any configuration is read.
var codecs = make(map[string]familyCodec)

// Register binds a family's YANG case to its compact syntax.
func Register(families []string, container string, parse func([]string) (*config.Tree, error), format func(*config.Tree) ([]string, error)) {
	if len(families) == 0 || container == "" || parse == nil || format == nil {
		panic("BUG: nlriconfig: incomplete family registration")
	}
	for _, family := range families {
		if _, exists := codecs[family]; exists || family == "" {
			panic("BUG: nlriconfig: empty or duplicate family " + family)
		}
		codecs[family] = familyCodec{container, parse, format}
	}
}

const (
	ipv4Prefix = "ipv4-prefix"
	ipv6Prefix = "ipv6-prefix"
	operation  = "operation"
)

func prefixField(family string) (string, error) {
	afi, safi, ok := strings.Cut(family, "/")
	if ok && (afi == "ipv4" || afi == "ipv6") {
		// These are the prefix grammars read by the static route loader.
		// Other families must declare their payload through Register.
		switch safi {
		case "unicast", "multicast", "mpls-label", "mpls-vpn":
			return afi + "-prefix", nil
		}
	}
	return "", fmt.Errorf("family %q has no configuration for static routes", family)
}

// splitOperation accepts qualifiers before the operation as well as after
// it. Words inside a family payload can never select another operation.
// Pre-operation qualifiers are returned separately from post-operation body
// words so positional-route-type plugins keep their route type at index 0.
func splitOperation(words []string) (op string, preQuals, postBody []string, err error) {
	i := 0
	for i+1 < len(words) && (words[i] == "rd" || words[i] == "label") {
		i += 2
	}
	if i < len(words) {
		switch words[i] {
		case textparse.KWAdd, textparse.KWDel, textparse.KWEOR:
			return words[i], words[:i], words[i+1:], nil
		}
	}
	return "", nil, nil, errors.New("missing operation keyword (add/del/eor) after the family or qualifiers")
}

// Parse constructs a row from the words following the family key.
func Parse(family string, words []string) (*config.Tree, error) {
	op, preQuals, postBody, err := splitOperation(words)
	if err != nil {
		return nil, err
	}
	entry := config.NewTree()
	entry.Set(operation, op)
	switch {
	case op == textparse.KWEOR:
		// A VPN marker may be scoped by the RD written before eor.
		if len(postBody) != 0 {
			return nil, errors.New("eor takes no routes; remove the payload")
		}
		if len(preQuals) != 0 {
			if len(preQuals) != 2 {
				return nil, errors.New("eor takes no routes; remove the payload")
			}
			if preQuals[0] != "rd" {
				return nil, errors.New("eor takes no routes; remove the payload")
			}
			entry.Set("rd", preQuals[1])
		}
	case len(postBody) == 0:
		return nil, fmt.Errorf("%s needs a route for %s", op, family)
	default:
		if codec, ok := codecs[family]; ok {
			body := postBody
			if len(preQuals) != 0 {
				// Append pre-operation qualifiers after post-operation words so
				// positional-route-type plugins (evpn, mup, mvpn) still find the
				// route type at index 0, while key-value codecs (vpls, flowspec)
				// accept the qualifier at any position and sr-policy refuses it.
				body = slices.Concat(postBody, preQuals)
			}
			payload, err := codec.parse(body)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", family, err)
			}
			entry.SetContainer(codec.container, payload)
		} else {
			body := postBody
			if len(preQuals) != 0 {
				body = slices.Concat(preQuals, postBody)
			}
			if err := parsePrefixes(family, body, entry); err != nil {
				return nil, err
			}
		}
	}
	if _, err := Read(family, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

func parsePrefixes(family string, words []string, entry *config.Tree) error {
	field, err := prefixField(family)
	if err != nil {
		return err
	}
	for len(words) > 0 && (words[0] == "rd" || words[0] == "label") {
		if len(words) < 2 {
			return fmt.Errorf("supply a value after %s", words[0])
		}
		if _, seen := entry.Get(words[0]); seen {
			return fmt.Errorf("duplicate %s in %s row", words[0], family)
		}
		entry.Set(words[0], words[1])
		words = words[2:]
	}
	if len(words) >= 2 && words[0] == "[" && words[len(words)-1] == "]" {
		words = words[1 : len(words)-1]
	}
	if len(words) == 0 {
		return fmt.Errorf("supply at least one prefix for %s", family)
	}
	entry.SetLeafListMembers(field, words)
	return nil
}

// Read checks both inline rows and rows assembled from individual named
// leaves (set, API, migration). The address in a route must agree with the
// configured family even when its address alone would be a valid route.
func Read(family string, entry *config.Tree) (Route, error) {
	var r Route
	r.Operation, _ = entry.Get(operation)
	r.RD, _ = entry.Get("rd")
	r.Label, _ = entry.Get("label")
	switch r.Operation {
	case textparse.KWAdd, textparse.KWDel, textparse.KWEOR:
	default:
		return Route{}, fmt.Errorf("missing or invalid operation %q for %s; use add, del or eor", r.Operation, family)
	}
	if r.RD != "" {
		if _, err := nlri.ParseRDString(r.RD); err != nil {
			return Route{}, fmt.Errorf("invalid route distinguisher %q: %w", r.RD, err)
		}
	}
	if r.Label != "" {
		if _, err := strconv.ParseUint(r.Label, 10, 20); err != nil {
			return Route{}, fmt.Errorf("invalid label %q; use 0 through 1048575: %w", r.Label, err)
		}
	}
	v4, v6 := entry.GetSlice(ipv4Prefix), entry.GetSlice(ipv6Prefix)
	prefixCount := len(v4) + len(v6)
	containers := entry.ContainerNames()
	if r.Operation == textparse.KWEOR {
		// A marker has no payload to select and check its family.
		if _, known := config.LookupConfigFamily(family); !known {
			return Route{}, fmt.Errorf("invalid family: %s", family)
		}
		if r.Label != "" {
			return Route{}, errors.New("eor takes no label")
		}
		if prefixCount+len(containers) > 0 {
			return Route{}, errors.New("eor takes no payload")
		}
		if r.RD != "" && !strings.HasSuffix(family, "-vpn") && family != "l2vpn/vpls" {
			return Route{}, fmt.Errorf("%s eor takes no route distinguisher", family)
		}
		return r, nil
	}
	if codec, ok := codecs[family]; ok {
		payload := entry.GetContainer(codec.container)
		if r.RD != "" {
			return Route{}, fmt.Errorf("%s does not take a prefix route distinguisher", family)
		}
		if r.Label != "" {
			return Route{}, fmt.Errorf("%s does not take a prefix label", family)
		}
		if prefixCount+len(containers) != 1 {
			return Route{}, fmt.Errorf("%s requires exactly one %s payload", family, codec.container)
		}
		if payload == nil {
			return Route{}, fmt.Errorf("%s requires a %s payload", family, codec.container)
		}
		words, err := codec.format(payload)
		if err != nil {
			return Route{}, fmt.Errorf("%s: %w", family, err)
		}
		if len(words) == 0 {
			return Route{}, fmt.Errorf("empty %s payload", family)
		}
		// The VPLS encoder and VPN flow reader take an RD before the
		// operation. Other encoders receive only the route arguments.
		if words[0] == "rd" && len(words) >= 2 {
			words = slices.Insert(slices.Clone(words), 2, r.Operation)
		}
		r.Payload = words
		return r, nil
	}
	field, err := prefixField(family)
	if err != nil {
		return Route{}, err
	}
	if r.RD != "" && !strings.HasSuffix(family, "/mpls-vpn") {
		return Route{}, fmt.Errorf("%s does not carry a route distinguisher", family)
	}
	if r.Label != "" && !strings.HasSuffix(family, "/mpls-vpn") && !strings.HasSuffix(family, "/mpls-label") {
		return Route{}, fmt.Errorf("%s does not carry an MPLS label", family)
	}
	if len(containers) != 0 {
		return Route{}, fmt.Errorf("%s requires %s instead of %s", family, field, containers[0])
	}
	members := v4
	if field == ipv6Prefix {
		members = v6
	}
	if len(members) != prefixCount {
		return Route{}, fmt.Errorf("%s accepts only %s values", family, field)
	}
	if len(members) == 0 {
		return Route{}, fmt.Errorf("%s %s needs one or more matching %s values", family, r.Operation, field)
	}
	for _, value := range members {
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			addr, addrErr := netip.ParseAddr(value)
			if addrErr != nil {
				return Route{}, fmt.Errorf("invalid prefix %q: %w", value, err)
			}
			if addr.Zone() != "" {
				return Route{}, fmt.Errorf("invalid host %q: remove the zone", value)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		if prefix.Addr().Is4() != (field == ipv4Prefix) {
			return Route{}, fmt.Errorf("prefix %s does not belong to %s", value, family)
		}
		r.Prefixes = append(r.Prefixes, prefix)
	}
	return r, nil
}

// Format writes the compact syntax from named fields in their grammar order.
func Format(family string, entry *config.Tree) ([]string, error) {
	r, err := Read(family, entry)
	if err != nil {
		return nil, err
	}
	if len(r.Payload) != 0 {
		if r.Payload[0] == "rd" {
			return r.Payload, nil
		}
		return append([]string{r.Operation}, r.Payload...), nil
	}
	if r.Operation == textparse.KWEOR && r.RD != "" {
		return []string{"rd", r.RD, textparse.KWEOR}, nil
	}
	words := []string{r.Operation}
	if r.RD != "" {
		words = append(words, "rd", r.RD)
	}
	if r.Label != "" {
		words = append(words, "label", r.Label)
	}
	if len(r.Prefixes) > 0 {
		field, err := prefixField(family)
		if err != nil {
			return nil, err
		}
		values := entry.GetSlice(field)
		if len(values) > 1 {
			words = append(words, "[")
			words = append(words, values...)
			words = append(words, "]")
		} else {
			words = append(words, values...)
		}
	}
	return words, nil
}
