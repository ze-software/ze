// Design: docs/architecture/config/syntax.md -- EVPN route fields.
// Related: encode.go -- compact route types and encoder spellings.

package evpn

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/evpn/yang"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/internal/row"
	"github.com/ze-software/ze/internal/component/config"
)

var routeFields = row.Fields{
	Node:    row.Payload(yang.ZeEvpnConf),
	Leading: "route-type",
	Aliases: map[string]string{"etag": fieldEthernetTag, "gw": fieldGateway, "label1": fieldLabel},
}

// The encoder accepts upper-case keywords and short route names. Store their
// canonical spelling so set and brace input address the same field.
func parsePayload(words []string) (*config.Tree, error) {
	if len(words) == 0 {
		return nil, errMissingRouteType
	}
	kind, err := routeTypeName(words[0])
	if err != nil {
		return nil, err
	}
	args := slices.Clone(words)
	args[0] = kind
	for i := 1; i+1 < len(args); i += 2 {
		args[i] = strings.ToLower(args[i])
		switch args[i] {
		case fieldRedundancyMode, fieldOverlayIndex:
			args[i+1] = strings.ToLower(args[i+1])
		}
	}
	return routeFields.Parse(args)
}
