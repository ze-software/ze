package reactor

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/peer"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/capability"
)

// TestPeerPathsLimitOutputAbsence defends the operator distinction between an
// enforced maximum and no limit. Real negotiation is projected through the peer
// fact producer, both peer inspection views, and the standard text/JSON
// renderers. The positive, different-valued directions are exercised over live
// SSH by fixture plugin/paths-limit-live before its independent receiver exits.
func TestPeerPathsLimitOutputAbsence(t *testing.T) {
	for _, state := range []string{"absent", "zero", "disconnected"} {
		t.Run(state, func(t *testing.T) {
			caps := []capability.Capability{capIPv4(), capAddPathIPv4Both()}
			if state != "absent" {
				var limit uint16
				if state == "disconnected" {
					limit = 3
				}
				caps = append(caps, &capability.PathsLimit{Entries: []capability.PathsLimitEntry{{
					AFI: capability.AFIIPv4, SAFI: capability.SAFIUnicast, Limit: limit,
				}}})
			}
			p := NewPeer(negotiationSettings(caps...))
			p.negotiated.Store(NewNegotiatedCapabilities(capability.Negotiate(caps, caps, capability.PeerIdentity{LocalASN: 65001, PeerASN: 65002})))
			if state == "disconnected" {
				// The peer lifecycle clears this published snapshot on teardown.
				p.negotiated.Store(nil)
			}
			r := newTestReactor(t)
			r.peers[p.Settings().PeerKey()] = p
			srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, &reactorAPIAdapter{r: r})
			require.NoError(t, err)
			ctx := &pluginserver.CommandContext{Server: srv, Sender: plugin.OperatorSender()}

			for _, surface := range []struct {
				name string
				pipe string
			}{
				{name: "capabilities", pipe: "capabilities"},
				{name: "detail", pipe: "extensive"},
			} {
				t.Run(surface.name, func(t *testing.T) {
					var handler pluginserver.Handler
					for _, reg := range pluginserver.AllBuiltinRPCs() {
						if reg.WireMethod == "ze-bgp:overview" {
							handler = reg.Handler
							break
						}
					}
					require.NotNil(t, handler)
					args := commandtest.Args().WithPipeOperations([]command.PipeOperation{
						{Name: "limit", Args: []string{"peer", p.Settings().Address.String()}},
						{Name: surface.pipe},
					})
					response, err := handler(ctx, args)
					require.NoError(t, err)
					require.Equal(t, plugin.StatusDone, response.Status)
					payload, err := json.Marshal(response.Data)
					require.NoError(t, err)

					for _, format := range []string{"json", "text"} {
						_, render, refusal := command.ProcessPipesDefaultFormatChecked(
							"show bgp | limit peer "+p.Settings().Address.String()+" | "+surface.pipe+" | "+format,
							"",
						)
						require.Empty(t, refusal)
						answer := render(string(payload))
						assert.NotContains(t, answer, "paths-limit", "%s must not look enforced in %s", state, format)
						if format == "json" {
							var row map[string]any
							if surface.pipe == "capabilities" {
								var decoded struct {
									Peers []map[string]any `json:"peers"`
								}
								require.NoError(t, json.Unmarshal([]byte(answer), &decoded))
								require.Len(t, decoded.Peers, 1)
								row = decoded.Peers[0]
							} else {
								var decoded struct {
									Peers []struct {
										Address      string         `json:"address"`
										Capabilities map[string]any `json:"capabilities"`
									} `json:"peers"`
								}
								require.NoError(t, json.Unmarshal([]byte(answer), &decoded))
								require.Len(t, decoded.Peers, 1)
								assert.Equal(t, p.Settings().Address.String(), decoded.Peers[0].Address)
								row = decoded.Peers[0].Capabilities
							}
							assert.Equal(t, state != "disconnected", row["negotiation-complete"])
						}
					}
				})
			}
		})
	}
}
