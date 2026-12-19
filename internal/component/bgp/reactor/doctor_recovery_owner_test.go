// Design: docs/architecture/doctor-and-health-checks.md -- recovery owner bus-grant remedies.
package reactor

import (
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	_ "github.com/ze-software/ze/internal/component/plugin/yang"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func buildRecoveryGrantTestGraph(
	t *testing.T,
	editor *cli.Editor,
	peer *Peer,
	endpoint *pluginserver.BusParticipantInput,
) *pluginserver.DeliveryGraph {
	t.Helper()
	root := editor.Tree().ToMap()
	var peerBus plugin.BusBlock
	if bgpMap, ok := root["bgp"].(map[string]any); ok {
		if peersMap, ok := bgpMap["peer"].(map[string]any); ok {
			if peerMap, ok := peersMap[peer.settings.Name].(map[string]any); ok {
				if busMap, ok := peerMap["bus"].(map[string]any); ok {
					var err error
					peerBus, err = plugin.ParseBusBlockFromMap(busMap, "/bgp/peer/"+peer.settings.Name+" > bus")
					require.NoError(t, err)
				}
			}
		}
	}
	var busCfg plugin.BusConfig
	if busMap, ok := root["bus"].(map[string]any); ok {
		var err error
		busCfg, err = plugin.ParseBusConfigFromMap(busMap)
		require.NoError(t, err)
	}
	settings := *peer.settings
	settings.Bus = peerBus
	if !peerBus.IsEmpty() {
		settings.BusOrigin = pluginserver.BusOriginWritten
		settings.BusSource = "/bgp/peer/" + settings.Name + " > bus"
	}
	otherPeer := NewPeerSettings(netip.MustParseAddr("192.0.2.99"), 65000, 65099, 0x01020399)
	otherPeer.Name = "other"
	otherEndpoint := testBusEndpointAll("other")
	graph, err := pluginserver.BuildDeliveryGraph(
		bgpevents.Namespace,
		deliveryPeersFromSettings([]*PeerSettings{&settings, otherPeer}),
		busCfg,
		[]pluginserver.BusParticipantInput{*endpoint, otherEndpoint},
	)
	require.NoError(t, err)
	return graph
}

// VALIDATES: every CLI command emitted by recoveryGrantFix parses against the
// real YANG schema, avoids Refusal 6 same-rank conflicts, removes per-message
// exclusive none even when block-level none is also set, and restores
// bgp:update delivery on the received direction.
// PREVENTS: doctor proposing uncommittable CLI edits (missing tag value
// keyword, single-source edits under dual-source same-rank blocks, or leaving
// per-message none alongside a new target).
func TestRecoveryGrantFixEmitsCommittableCLIEdits(t *testing.T) {
	restoreTargets := configyang.ResetBusParticipantTargetsForTest()
	t.Cleanup(restoreTargets)
	configyang.RegisterBusParticipantTarget("/bgp/peer")

	previousRegistry := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(previousRegistry) })
	require.NoError(t, registry.Register(registry.Registration{
		Name:        "test-recovery-rib",
		Description: "Test provider of route recovery",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
	}))

	nsID := events.LookupNamespaceID(bgpevents.Namespace)
	updateID := events.LookupEventTypeID(bgpevents.EventUpdate)
	require.NotZero(t, nsID)
	require.NotZero(t, updateID)

	const peerAddr = "192.0.2.40"
	const peerHeader = `
bgp {
    router-id 192.0.2.254;
    session { asn { local 65000; } }
    peer edge {
        connection {
            remote { ip ` + peerAddr + `; }
            local { ip 192.0.2.254; }
        }
        session { asn { remote 65001; } }
`

	cases := []struct {
		name     string
		seed     string
		wantSub  []string
		wantHold func(t *testing.T, g *pluginserver.DeliveryGraph)
	}{
		{
			name: "direction tag edits include value keyword",
			seed: peerHeader + `
        bus {
            send {
                message bgp:update {
                    tag direction { value [ sent ]; }
                }
            }
        }
    }
}
bus {
    endpoint rib {
        internal test-recovery-rib;
        receive {
            message bgp:update {
                tag direction { value [ sent ]; }
            }
        }
    }
}`,
			wantSub: []string{
				"set bgp peer edge bus send message bgp:update tag direction value received",
				"set bus endpoint rib receive message bgp:update tag direction value received",
			},
		},
		{
			name: "dual-source same-rank allow rules edit both sources",
			seed: peerHeader + `
        bus {
            send {
                allow [ bgp:state ];
            }
        }
    }
}
bus {
    endpoint rib {
        internal test-recovery-rib;
        receive {
            allow [ bgp:state ];
        }
    }
    participant /bgp/peer/edge {
        send {
            allow [ bgp:state ];
        }
    }
    participant /bus/endpoint/rib {
        receive {
            allow [ bgp:state ];
        }
    }
}`,
			wantSub: []string{
				"set bgp peer edge bus send allow bgp:update",
				"set bus participant /bgp/peer/edge send allow bgp:update",
				"set bus endpoint rib receive allow bgp:update",
				"set bus participant /bus/endpoint/rib receive allow bgp:update",
			},
		},
		{
			name: "dual-source same-rank target and direction tag rules edit both sources",
			seed: peerHeader + `
        bus {
            send {
                message bgp:update {
                    to [ /bus/endpoint/other ];
                    tag direction { value [ sent ]; }
                }
            }
        }
    }
}
bus {
    endpoint rib {
        internal test-recovery-rib;
        receive {
            message bgp:update {
                from [ /bgp/peer/other ];
                tag direction { value [ sent ]; }
            }
        }
    }
    participant /bgp/peer/edge {
        send {
            message bgp:update {
                to [ /bus/endpoint/other ];
                tag direction { value [ sent ]; }
            }
        }
    }
    participant /bus/endpoint/rib {
        receive {
            message bgp:update {
                from [ /bgp/peer/other ];
                tag direction { value [ sent ]; }
            }
        }
    }
}`,
			wantSub: []string{
				"set bgp peer edge bus send message bgp:update to /bus/endpoint/rib",
				"set bus participant /bgp/peer/edge send message bgp:update to /bus/endpoint/rib",
				"set bgp peer edge bus send message bgp:update tag direction value received",
				"set bus participant /bgp/peer/edge send message bgp:update tag direction value received",
				"set bus endpoint rib receive message bgp:update from /bgp/peer/edge",
				"set bus participant /bus/endpoint/rib receive message bgp:update from /bgp/peer/edge",
				"set bus endpoint rib receive message bgp:update tag direction value received",
				"set bus participant /bus/endpoint/rib receive message bgp:update tag direction value received",
			},
		},
		{
			name: "block-level none plus per-message none deletes message none",
			seed: peerHeader + `
        bus {
            send {
                to [ none ];
                message bgp:update {
                    to [ none ];
                }
            }
        }
    }
}
bus {
    endpoint rib {
        internal test-recovery-rib;
        receive {
            from [ none ];
            message bgp:update {
                from [ none ];
            }
        }
    }
}`,
			wantSub: []string{
				"delete bgp peer edge bus send message bgp:update to none",
				"set bgp peer edge bus send message bgp:update to /bus/endpoint/rib",
				"delete bus endpoint rib receive message bgp:update from none",
				"set bus endpoint rib receive message bgp:update from /bgp/peer/edge",
			},
			wantHold: func(t *testing.T, g *pluginserver.DeliveryGraph) {
				t.Helper()
				assert.True(t, g.Compiled().Filter("/bgp/peer/edge").SendToNone, "block-level send to none must stay in force")
				assert.True(t, g.Compiled().Filter("/bus/endpoint/rib").ReceiveFromNone, "block-level receive from none must stay in force")
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := NewPeerSettings(netip.MustParseAddr(peerAddr), 65000, 65001, 0x01020304)
			settings.Name = "edge"
			peer := NewPeer(settings)
			endpoint := testBusEndpointAll("rib")

			editor, err := cli.NewEditorFromContent([]byte(tc.seed), "-")
			require.NoError(t, err)

			before := buildRecoveryGrantTestGraph(t, editor, peer, &endpoint)
			require.NotContains(t, before.Receivers(nsID, updateID, events.DirReceived, peerAddr), "rib",
				"seed config must initially block received UPDATEs to rib")

			fix := recoveryGrantFix(before, peer, "rib")
			for _, want := range tc.wantSub {
				assert.Contains(t, fix, want)
			}

			for line := range strings.SplitSeq(fix, "\n") {
				_, execErr := editor.ExecuteConfigCommand(contract.ConfigCommandRequest{Line: line})
				require.NoError(t, execErr, "generated CLI edit failed YANG editor validation: %s", line)
			}

			after := buildRecoveryGrantTestGraph(t, editor, peer, &endpoint)
			assert.Contains(t, after.Receivers(nsID, updateID, events.DirReceived, peerAddr), "rib",
				"applying all generated CLI edits must restore received UPDATE delivery to rib")
			if tc.wantHold != nil {
				tc.wantHold(t, after)
			}
		})
	}
}

// VALIDATES: when the recovery owner's compiled registration restricts
// bgp:update to direction=[sent], recoveryGrantFix falls back to inspection
// instead of proposing a config edit that would fail commit with an empty tag
// intersection.
// PREVENTS: emitting an uncommittable "tag direction value received" edit
// against a registered sent-only direction filter.
func TestRecoveryGrantFixSkipsRegisteredSentOnlyDirection(t *testing.T) {
	const peerAddr = "192.0.2.41"
	settings := NewPeerSettings(netip.MustParseAddr(peerAddr), 65000, 65001, 0x01020305)
	settings.Name = "edge"
	peer := NewPeer(settings)

	endpoint := pluginserver.BusParticipantInput{
		Path:         plugin.EndpointPath("rib"),
		EndpointName: "rib",
		Receives: []rpc.MessageReceiveDecl{{
			Message: bgpUpdateBusMessage,
			Tags: []rpc.MessageTagDecl{{
				Name:   events.TagDirection,
				Values: []string{events.DirectionSent},
			}},
		}},
	}
	graph, err := pluginserver.BuildDeliveryGraph(
		bgpevents.Namespace,
		deliveryPeersFromSettings([]*PeerSettings{settings}),
		plugin.BusConfig{},
		[]pluginserver.BusParticipantInput{endpoint},
	)
	require.NoError(t, err)

	recvRule := graph.Compiled().Filter(endpoint.Path).ReceiveRules[bgpUpdateBusMessage]
	require.NotNil(t, recvRule)
	require.Equal(t, events.DirSent, recvRule.Direction)
	require.Equal(t, pluginserver.BusOriginRegistered, recvRule.TagOrigins[events.TagDirection].Origin)

	fix := recoveryGrantFix(graph, peer, "rib")
	assert.Equal(t, "ze show system subsystem list", fix)
	assert.NotContains(t, fix, "tag direction")
}
