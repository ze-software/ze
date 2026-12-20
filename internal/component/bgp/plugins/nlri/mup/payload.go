// Design: docs/architecture/config/syntax.md -- mobile user plane route fields.
// Related: encode.go -- route type and TEID grammar.

package mup

import (
	"fmt"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	"github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mup/yang"
	"github.com/ze-software/ze/internal/component/config"
)

var routeSchema = nlriconfig.Payload(yang.ZeMupConf)

const (
	tunnelID    = "teid"
	tunnelWidth = "teid-length"
)

// The second positional word is an address for direct and type 2 routes,
// and a prefix for interwork and type 1 routes.
func destinationField(kind string) (string, error) {
	route, err := parseMUPRouteType(kind)
	if err != nil {
		return "", err
	}
	switch route {
	case MUPISD, MUPT1ST:
		return kwPrefix, nil
	case MUPDSD, MUPT2ST:
		return kwAddress, nil
	}
	return "", fmt.Errorf("unknown MUP route type %q", kind)
}

func parsePayload(words []string) (*config.Tree, error) {
	if len(words) < 2 {
		return nil, fmt.Errorf("MUP requires a route type and a prefix or address")
	}
	destination, err := destinationField(words[0])
	if err != nil {
		return nil, err
	}
	tree := config.NewTree()
	if err := nlriconfig.Set(tree, routeSchema, kwRouteType, words[0]); err != nil {
		return nil, err
	}
	if err := nlriconfig.Set(tree, routeSchema, destination, words[1]); err != nil {
		return nil, err
	}
	for i := 2; i < len(words); i += 2 {
		key := words[i]
		if i+1 >= len(words) {
			return nil, fmt.Errorf("missing value for %s", key)
		}
		value := words[i+1]
		if key == tunnelID {
			id, bits, hasBits := strings.Cut(value, "/")
			if hasBits {
				if err := nlriconfig.Set(tree, routeSchema, tunnelWidth, bits); err != nil {
					return nil, err
				}
			}
			value = id
		}
		if err := nlriconfig.Set(tree, routeSchema, key, value); err != nil {
			return nil, err
		}
	}
	return tree, nil
}

// Keep the TEID width separate in the tree even though the compact form
// gives the identifier and its width as one slash-separated argument.
func formatPayload(tree *config.Tree) ([]string, error) {
	if err := nlriconfig.CheckChildren(tree, routeSchema); err != nil {
		return nil, err
	}
	kind, ok := tree.Get(kwRouteType)
	if !ok {
		return nil, errMUPMissingRouteType
	}
	field, err := destinationField(kind)
	if err != nil {
		return nil, err
	}
	destination, ok := tree.Get(field)
	if !ok {
		return nil, fmt.Errorf("%s requires %s", kind, field)
	}
	bits, hasBits := tree.Get(tunnelWidth)
	if hasBits {
		if _, exists := tree.Get(tunnelID); !exists {
			return nil, fmt.Errorf("%s requires %s", tunnelWidth, tunnelID)
		}
	}
	args := []string{kind, destination}
	for child := range routeSchema.DataChildren() {
		key := child.Name
		value, found := tree.Get(key)
		if !found {
			continue
		}
		switch key {
		case kwRouteType, tunnelWidth, field:
			continue
		case kwPrefix, kwAddress:
			return nil, fmt.Errorf("%s takes %s instead of %s", kind, field, key)
		case tunnelID:
			if hasBits {
				value += "/" + bits
			}
		}
		args = append(args, key, value)
	}
	return args, nil
}
