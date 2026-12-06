// Design: docs/architecture/core-design.md -- AC-11 oversized OPEN peer isolation fixture
// Related: internal/component/bgp/reactor/register_doctor_open_size.go -- CodeDoctorBGPOpenTooLarge
package fixture

import (
	"context"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const openOver4096TriggerDescription = "inject-oversized-open"

func init() {
	Register("plugin/bgp-open-over-4096-caps", bgpOpenOver4096CapsFixture)
}

// bgpOpenOver4096CapsFixture declares 16 x 255-byte private capabilities
// (exceeding RFC 8654 Section 6's 4096-octet OPEN ceiling) for any BGP peer
// whose description leaf equals "inject-oversized-open". Clearing that
// description on commit shrinks the declaration to zero capabilities so the
// corrective commit retries the previously held peer.
func bgpOpenOver4096CapsFixture(ctx context.Context, _ []string) error {
	reg := &sdk.Registration{WantsConfig: []string{namespaceBGP}}
	if declared, err := answerQuery(reg); declared {
		return err
	}
	p, err := newObserver("plugin/bgp-open-over-4096-caps")
	if err != nil {
		return err
	}
	defer p.Close() //nolint:errcheck // fixture teardown

	p.DeclareCapabilitiesFrom(configjson.BGPCapabilityExtractor(extractOpenOver4096Capabilities))
	p.DeclareAppliesNothing("fixture declares per-peer capabilities from peer descriptions only")

	return p.Run(ctx, reg)
}

func extractOpenOver4096Capabilities(jsonStr string) ([]sdk.CapabilityDecl, error) {
	bgpSubtree, ok := configjson.ParseBGPSubtree(jsonStr)
	// refuse-by-default: guards configjson.BGPCapabilityExtractor -- a config snapshot without a bgp subtree declares zero BGP capabilities.
	if !ok {
		return nil, nil
	}
	var decls []sdk.CapabilityDecl
	payloadHex := strings.Repeat("aa", 255)
	configjson.ForEachPeer(bgpSubtree, func(peerAddr string, peerMap, _ map[string]any, origin configjson.PeerOrigin) {
		desc, _ := peerMap["description"].(string)
		if desc != openOver4096TriggerDescription {
			return
		}
		selector := configjson.CapabilitySelector(peerAddr, origin)
		for i := range 16 {
			decls = append(decls, sdk.CapabilityDecl{
				Code:     uint8(128 + i),
				Encoding: sdk.CapEncodingHex,
				Payload:  payloadHex,
				Peers:    []string{selector},
			})
		}
	})
	return decls, nil
}
