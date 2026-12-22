// Design: docs/architecture/testing/interop.md -- independent AIGP source-cost proof.
// Related: check_aigp_source_cost.go -- checker-driven metric changes, never source UPDATEs.
package bgp

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	scenarioAIGPSourceCostFRR = "bgp-nexthop-self-local-auto-frr"
	aigpCostCommand           = "request interop aigp-cost"
	aigpReleaseCommand        = "request interop aigp-release"
	aigpModule                = "ze-interop-aigp-cmd"
	aigpNamespace             = "urn:ze:interop:aigp:cmd"
)

// interopReleaseLeaves are the two leaves of a release command, which
// releaseAIGPSource serves for the AIGP and the SRv6 helpers alike: the peer
// the readiness route goes to, then the next hop it carries.
const interopReleaseLeaves = `                leaf source {
                    type zt:ip-address;
                    mandatory true;
                    ze:positional-only;
                    description "The address of the peer the readiness route is sent to, and
only to it.";
                    ze:help "Address of the peer that receives the route.";
                }
                leaf next-hop {
                    type zt:ip-address;
                    mandatory true;
                    ze:positional-only;
                    description "The next hop the readiness route 10.255.233.0/24 carries.";
                    ze:help "Next hop of the readiness route.";
                }
`

// aigpYANG is the -cmd module whose nodes are aigpCostCommand and
// aigpReleaseCommand, each with a leaf for every word its handler reads.
const aigpYANG = "module " + aigpModule + ` {
    namespace "` + aigpNamespace + `";
    prefix interopaigpcmd;
` + interopModuleImports + `
    description "The commands the bgp-nexthop-self-local-auto-frr process helper declares
at Stage 1.";

    container request {
        config false;

        container interop {
            config false;
` + interopRequestText + `
            container aigp-cost {
                config false;
                ze:command "interop-aigp:cost";
                description "The helper installs a /32 OSPF route to the next hop in the system
RIB with the metric as its distance, through the route-install RPC a forked IGP
plugin uses. The answer carries the next hop, the metric and the number of
routes installed.";
                ze:help "Install an AIGP interop next-hop distance.";

                leaf next-hop {
                    type zt:ipv4-address;
                    mandatory true;
                    ze:positional-only;
                    description "The IPv4 next hop whose distance the metric sets.";
                    ze:help "IPv4 next hop to install a distance for.";
                }
                leaf metric {
                    type uint32;
                    mandatory true;
                    ze:positional-only;
                    description "The distance the installed route to the next hop carries, as
an IGP plugin would install it.";
                    ze:help "IGP distance of the next hop.";
                }
            }

            container aigp-release {
                config false;
                ze:command "interop-aigp:release";
                description "The helper sends one readiness route, 10.255.233.0/24, to the source
peer alone. It never advertises an AIGP subject prefix.";
                ze:help "Release the synchronized AIGP source.";

` + interopReleaseLeaves + `            }
        }
    }
}
`

// aigpSourceCostRegistration is the Stage 1 declaration of the AIGP helper:
// its two commands, the module that makes them nodes, and the UPDATE and
// route-install messages it sends.
func aigpSourceCostRegistration() sdk.Registration {
	return sdk.Registration{
		Schemas: []rpc.SchemaDecl{{Module: aigpModule, Namespace: aigpNamespace, YANGText: aigpYANG}},
		Commands: []rpc.CommandDecl{
			{Name: aigpCostCommand},
			{Name: aigpReleaseCommand},
		},
		Sends: []rpc.MessageSendDecl{
			{Message: bgpUpdateMessage},
			{Message: "system-rib:route-install"},
		},
	}
}

// runAIGPSourceCostProcess uses the same route-install RPC as a forked IGP plugin.
// The helper changes a next-hop distance or releases the synchronized source;
// it never advertises either AIGP subject NLRI.
func runAIGPSourceCostProcess(name string) error {
	registration := aigpSourceCostRegistration()
	var runErr error
	code := sdk.RunOrDeclare(&registration, func() int {
		plugin, err := sdk.NewFromEnv(name)
		if err != nil {
			runErr = err
			return 1
		}
		plugin.OnExecuteCommand(func(_ string, command string, args []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
			if command == aigpReleaseCommand {
				return releaseAIGPSource(plugin, args)
			}
			if command != aigpCostCommand {
				return rpc.StatusError, nil, errors.New("unexpected AIGP control command")
			}
			if len(args) != 2 {
				return rpc.StatusError, nil, errors.New("aigp-cost wants NEXT-HOP and METRIC")
			}
			hop, err := netip.ParseAddr(args[0])
			if err != nil {
				return rpc.StatusError, nil, err
			}
			if !hop.Is4() {
				return rpc.StatusError, nil, errors.New("AIGP control requires an IPv4 next hop")
			}
			metric, err := strconv.ParseUint(args[1], 10, 32)
			if err != nil {
				return rpc.StatusError, nil, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			installed, err := plugin.RouteInstall(ctx, []rpc.RouteInstallEntry{{
				TableID: networkinstance.DefaultTableID, Protocol: "ospf", AFI: 1, SAFI: 1, Prefix: netip.PrefixFrom(hop, 32).String(),
				Metric: uint32(metric),
			}})
			if err != nil {
				return rpc.StatusError, nil, err
			}
			if installed != 1 {
				return rpc.StatusError, nil, fmt.Errorf("installed %d next-hop metrics, want 1", installed)
			}
			return rpc.StatusDone, map[string]any{"next-hop": hop.String(), "metric": metric, "installed": installed}, nil
		})
		runErr = plugin.Run(context.Background(), &registration)
		if runErr != nil {
			return 1
		}
		return 0
	})
	if code != 0 && runErr == nil {
		return errors.New("AIGP control process declaration failed")
	}
	return runErr
}

func releaseAIGPSource(plugin *sdk.Plugin, args []string) (string, any, error) {
	if len(args) != 2 {
		return rpc.StatusError, nil, errors.New("aigp-release wants SOURCE and LOCAL-NEXT-HOP")
	}
	for _, address := range args {
		ip, err := netip.ParseAddr(address)
		if err != nil || !ip.Is4() {
			return rpc.StatusError, nil, errors.New("aigp-release requires IPv4 addresses")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	announced, withdrawn, err := plugin.UpdateRoute(ctx, args[0],
		"update text origin igp nhop "+args[1]+" nlri add 10.255.233.0/24")
	if err != nil {
		return rpc.StatusError, nil, err
	}
	if announced != 1 || withdrawn != 0 {
		return rpc.StatusError, nil, fmt.Errorf("readiness route counts %d/%d, want 1/0", announced, withdrawn)
	}
	return rpc.StatusDone, map[string]uint32{"announced": announced, frrWithdrawnMarker: withdrawn}, nil
}
