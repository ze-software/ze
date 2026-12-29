package announce

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/selector"
)

// overlappingReactor has a peer at agreedAddr in the default instance and in red.
type overlappingReactor struct {
	agreementReactor
}

func (r *overlappingReactor) PeersInInstance(instance string) []plugin.PeerInfo {
	return []plugin.PeerInfo{{Address: agreedAddr, Name: "edge", NetworkInstance: instance}}
}

// VALIDATES: the BLACKHOLE agreement of a peer is read from the bgp block of the network
// instance the command runs in (RFC 7999 Section 3.1).
// PREVENTS: a peer of one VRF is sent 65535:666 because a peer of another instance, at
// the same address and with the same name, agreed to it.
func TestBlackholeAgreementIsOfTheCommandInstance(t *testing.T) {
	bgpBlock := func(agreed bool) map[string]any {
		peer := map[string]any{"connection": map[string]any{"remote": map[string]any{"ip": agreedAddr.String()}}}
		if agreed {
			peer["blackhole"] = map[string]any{"communities": []string{"blackhole"}}
		}
		return map[string]any{"peer": map[string]any{"edge": peer}}
	}
	for _, tt := range []struct {
		name       string
		defaultHas bool
		redHas     bool
		instance   string
		wantAgreed bool
	}{
		{"red did not agree, default did", true, false, "red", false},
		{"red agreed, default did not", false, true, "red", true},
		{"default agreed, red did not", true, false, "", true},
		{"default did not agree, red did", false, true, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rctr := &overlappingReactor{agreementReactor{tree: map[string]any{
				"bgp":     bgpBlock(tt.defaultHas),
				"network": map[string]any{"instance": map[string]any{"red": map[string]any{"bgp": bgpBlock(tt.redHas)}}},
			}}}
			server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, rctr)
			require.NoError(t, err)

			sel, err := agreedSelector(&plugindispatch.CommandContext{Server: server, Instance: tt.instance}, selector.All(), "send bgp blackhole")
			if !tt.wantAgreed {
				require.ErrorIs(t, err, errNoAgreedPeer)
				return
			}
			require.NoError(t, err)
			assert.True(t, sel.Matches(agreedAddr))
		})
	}
}
