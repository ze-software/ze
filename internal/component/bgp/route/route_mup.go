// Design: docs/architecture/route-types.md — MUP route parsing
// Overview: route.go — core route types and attribute parsing

package route

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errMissingMupRouteType             = errors.New("missing MUP route type")
	errMissingPrefixAddressForMupRoute = errors.New("missing prefix/address for MUP route")
	errMissingRdValue                  = errors.New("missing rd value")
	errMissingNextHopValue             = errors.New("missing next-hop value")
	errMissingTeidValue                = errors.New("missing teid value")
	errMissingQfiValue                 = errors.New("missing qfi value")
	errMissingEndpointValue            = errors.New("missing endpoint value")
	errMissingSourceValue              = errors.New("missing source value")
	errMissingBgpPrefixSidSrv6Value    = errors.New("missing bgp-prefix-sid-srv6 value")
)

// MUP route type constants. They are the words a configured row's route-type
// leaf holds, so `./le arch enumeration check` holds the two sets equal.
// enumeration: yang ze-bgp-conf/bgp/update/nlri/payload/mup/mup/route-type
const (
	MUPRouteTypeISD  = "mup-isd"  // Interwork Segment Discovery
	MUPRouteTypeDSD  = "mup-dsd"  // Direct Segment Discovery
	MUPRouteTypeT1ST = "mup-t1st" // Type 1 Session Transformed
	MUPRouteTypeT2ST = "mup-t2st" // Type 2 Session Transformed
)

// validMUPRouteTypes is the set of valid MUP route types.
var validMUPRouteTypes = map[string]bool{
	MUPRouteTypeISD:  true,
	MUPRouteTypeDSD:  true,
	MUPRouteTypeT1ST: true,
	MUPRouteTypeT2ST: true,
}

// ParseMUPArgs parses MUP route arguments.
// Format: <route-type> <prefix/addr> rd <RD> next-hop <NH> [extended-community [...]] [bgp-prefix-sid-srv6 (...)].
// Route types: mup-isd, mup-dsd, mup-t1st, mup-t2st.
func ParseMUPArgs(args []string, isIPv6 bool) (bgptypes.MUPRouteSpec, error) {
	spec := bgptypes.MUPRouteSpec{
		IsIPv6: isIPv6,
	}

	if len(args) < 1 {
		return spec, errMissingMupRouteType
	}

	// First arg is route type
	routeType := strings.ToLower(args[0])
	if !validMUPRouteTypes[routeType] {
		return spec, fmt.Errorf("invalid MUP route type: %s (expected: mup-isd, mup-dsd, mup-t1st, mup-t2st)", args[0])
	}
	spec.RouteType = routeType

	if len(args) < 2 {
		return spec, errMissingPrefixAddressForMupRoute
	}

	// Second arg is prefix or address depending on route type
	switch routeType {
	case MUPRouteTypeISD, MUPRouteTypeT1ST:
		spec.Prefix = args[1]
	case MUPRouteTypeDSD, MUPRouteTypeT2ST:
		spec.Address = args[1]
	}

	// Use wire-first Builder for attribute parsing
	builder := attribute.NewBuilder()

	// Parse remaining args as key-value pairs
	for i := 2; i < len(args); i++ {
		key := strings.ToLower(args[i])

		// Handle MUP-specific attributes BEFORE common attribute parsing.
		// These must be set in bgptypes.MUPRouteSpec fields, not just in the builder.
		switch key {
		case "rd":
			if i+1 >= len(args) {
				return spec, errMissingRdValue
			}
			spec.RD = args[i+1]
			i++
			continue

		case keywordNextHop:
			if i+1 >= len(args) {
				return spec, errMissingNextHopValue
			}
			spec.NextHop = args[i+1]
			i++
			continue

		case "teid":
			if i+1 >= len(args) {
				return spec, errMissingTeidValue
			}
			spec.TEID = args[i+1]
			i++
			continue

		case "qfi":
			if i+1 >= len(args) {
				return spec, errMissingQfiValue
			}
			qfi, err := strconv.ParseUint(args[i+1], 10, 8)
			if err != nil {
				return spec, fmt.Errorf("invalid qfi value: %s", args[i+1])
			}
			spec.QFI = uint8(qfi)
			i++
			continue

		case "endpoint":
			if i+1 >= len(args) {
				return spec, errMissingEndpointValue
			}
			spec.Endpoint = args[i+1]
			i++
			continue

		case keywordSource:
			if i+1 >= len(args) {
				return spec, errMissingSourceValue
			}
			spec.Source = args[i+1]
			i++
			continue

		case "extended-community":
			if i+1 >= len(args) {
				return spec, errMissingExtendedCommunityValue
			}
			// Collect bracketed value - must set spec.ExtCommunity for MUP
			tokens, consumed := attribute.ParseBracketedList(args[i+1:])
			spec.ExtCommunity = "[" + textbuf.Join(tokens, " ") + "]"
			i += consumed
			continue

		case "bgp-prefix-sid-srv6":
			if i+1 >= len(args) {
				return spec, errMissingBgpPrefixSidSrv6Value
			}
			// Parse parenthesized value
			value, consumed, err := ParseParenthesizedValue(args[i+1:])
			if err != nil {
				return spec, fmt.Errorf("invalid bgp-prefix-sid-srv6: %w", err)
			}
			spec.PrefixSID = value
			i += consumed
			continue
		}

		// Try common attribute parsing with Builder (wire-first)
		// for attributes that are NOT MUP-specific (origin, local-preference, etc.)
		consumed, err := parseCommonAttributeBuilder(key, args, i, builder)
		if err != nil {
			return spec, err
		}
		if consumed > 0 {
			i += consumed
			continue
		}

		// Unknown keyword - could be future extension, skip silently
	}

	// Build wire-format attributes
	wireBytes := builder.Build()
	if len(wireBytes) > 0 {
		spec.Wire = attribute.NewAttributesWire(wireBytes, context.APIContextID)
	}

	return spec, nil
}
