// Design: docs/architecture/testing/interop.md -- Stage 8B real-VPP FRR 10.7.1 interop scenarios.
// Related: frr_lab.go -- shared real-VPP + FRR 10.7.1 Docker harness and parsers.

package vpplifecycle

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	frrConvergeTimeout = 90 * time.Second
	frrVPPPortsCLI     = "create host-interface name eth1\n"
	frrZeRouterID      = "10.255.0.1"
	frrZeVPPTransport  = "10.100.1.10"
	frrZeISISName      = "ze-vpp"
	frrZeOSPFLoopV4    = "10.255.1.1/32"
	frrZeOSPFLoopV6    = "fd00:255:1::1/128"
	frrZeISISLoopV4    = "10.255.2.1/32"
	frrZeISISLoopV6    = "fd00:255:2::1/128"
)

func runIGPAdjacencyFRRScenario(ctx context.Context, root string, progress func(string)) (ScenarioReport, error) {
	artifacts, err := prepareArtifacts(ctx, root, true, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioIGPAdjacencyFRR, Error: err.Error()}, err
	}
	return runIGPAdjacencyFRRWithArtifacts(ctx, root, artifacts, progress)
}

func runIGPAdjacencyFRRWithArtifacts(ctx context.Context, root string, artifacts *builtArtifacts, progress func(string)) (report ScenarioReport, runErr error) {
	lab, err := newFRRLab(ctx, root, artifacts, ScenarioIGPAdjacencyFRR, progress)
	if err != nil {
		return ScenarioReport{Scenario: ScenarioIGPAdjacencyFRR, Error: err.Error()}, err
	}
	report.Scenario = ScenarioIGPAdjacencyFRR
	cleanup, err := lab.startContainers(buildIGPAdjacencyFRRConfig(), 1)
	defer func() {
		if cleanup != nil {
			report.CleanupError = cleanup()
		}
	}()
	defer func() {
		if runErr != nil {
			report.Error += lab.diagnosticContext()
			runErr = errors.New(report.Error)
			return
		}
		if !report.Passed {
			report.Error += lab.diagnosticContext()
		}
	}()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}

	zeConf := lab.buildIGPAdjacencyZeConfig()
	if err := lab.startZe(zeConf, frrVPPPortsCLI); err != nil {
		report.Error = err.Error()
		return report, err
	}
	pid, err := lab.awaitZeReady()
	if err != nil {
		report.Error = err.Error()
		return report, err
	}

	checks := make([]CheckReport, 0, 6)
	if err := lab.await("LCP TAP port0 present in VPP container", 30*time.Second, func() (bool, string) {
		out, execErr := lab.containerExec(lab.vpp, "ip", "-d", "link", "show", "dev", "port0")
		if execErr != nil {
			return false, out
		}
		if !strings.Contains(out, "UP") {
			return false, out
		}
		return true, ""
	}); err != nil {
		checks = append(checks, failCheck("lcp-tap-present", err.Error()))
		return finishScenario(ScenarioIGPAdjacencyFRR, checks, ""), nil
	}
	checks = append(checks, passCheck("lcp-tap-present", "VPP LCP TAP port0 is up in Linux kernel"))

	if err := lab.await("FRR OSPFv2 Full + route", frrConvergeTimeout, func() (bool, string) {
		nbrOut, nErr := lab.vtysh(lab.frr, "show ip ospf neighbor")
		if nErr != nil {
			return false, nErr.Error()
		}
		full, pErr := frrOSPFNeighborFull(nbrOut)
		if pErr != nil {
			return false, pErr.Error()
		}
		if !full {
			return false, nbrOut
		}
		rtOut, rErr := lab.vtysh(lab.frr, "show ip route "+frrZeOSPFLoopV4+" json")
		if rErr != nil {
			return false, rErr.Error()
		}
		hasRoute, rpErr := frrRouteInstalledByProtocol(rtOut, frrZeOSPFLoopV4, "ospf")
		if rpErr != nil {
			return false, rpErr.Error()
		}
		return hasRoute, ""
	}); err != nil {
		checks = append(checks, failCheck("ospfv2-full-and-route", err.Error()))
		return finishScenario(ScenarioIGPAdjacencyFRR, checks, ""), nil
	}
	checks = append(checks, passCheck("ospfv2-full-and-route", "FRR OSPFv2 neighbor Full and installed "+frrZeOSPFLoopV4))

	if err := lab.await("FRR OSPFv3 Full + route", frrConvergeTimeout, func() (bool, string) {
		nbrOut, nErr := lab.vtysh(lab.frr, "show ipv6 ospf6 neighbor")
		if nErr != nil {
			return false, nErr.Error()
		}
		full, pErr := frrOSPF6NeighborFull(nbrOut)
		if pErr != nil {
			return false, pErr.Error()
		}
		if !full {
			return false, nbrOut
		}
		rtOut, rErr := lab.vtysh(lab.frr, "show ipv6 route "+frrZeOSPFLoopV6+" json")
		if rErr != nil {
			return false, rErr.Error()
		}
		hasRoute, rpErr := frrRouteInstalledByProtocol(rtOut, frrZeOSPFLoopV6, "ospf6")
		if rpErr != nil {
			return false, rpErr.Error()
		}
		return hasRoute, ""
	}); err != nil {
		checks = append(checks, failCheck("ospfv3-full-and-route", err.Error()))
		return finishScenario(ScenarioIGPAdjacencyFRR, checks, ""), nil
	}
	checks = append(checks, passCheck("ospfv3-full-and-route", "FRR OSPFv3 neighbor Full and installed "+frrZeOSPFLoopV6))

	if err := lab.await("FRR IS-IS Up + IPv4/IPv6 routes", frrConvergeTimeout, func() (bool, string) {
		nbrOut, nErr := lab.vtysh(lab.frr, "show isis neighbor detail")
		if nErr != nil {
			return false, nErr.Error()
		}
		up, pErr := frrISISNeighborUp(nbrOut)
		if pErr != nil {
			return false, pErr.Error()
		}
		if !up {
			return false, nbrOut
		}
		rt4Out, r4Err := lab.vtysh(lab.frr, "show ip route "+frrZeISISLoopV4+" json")
		if r4Err != nil {
			return false, r4Err.Error()
		}
		has4, p4Err := frrRouteInstalledByProtocol(rt4Out, frrZeISISLoopV4, "isis")
		if p4Err != nil {
			return false, p4Err.Error()
		}
		if !has4 {
			return false, rt4Out
		}
		rt6Out, r6Err := lab.vtysh(lab.frr, "show ipv6 route "+frrZeISISLoopV6+" json")
		if r6Err != nil {
			return false, r6Err.Error()
		}
		has6, p6Err := frrRouteInstalledByProtocol(rt6Out, frrZeISISLoopV6, "isis")
		if p6Err != nil {
			return false, p6Err.Error()
		}
		return has6, ""
	}); err != nil {
		checks = append(checks, failCheck("isis-up-and-routes", err.Error()))
		return finishScenario(ScenarioIGPAdjacencyFRR, checks, ""), nil
	}
	checks = append(checks, passCheck("isis-up-and-routes", "FRR IS-IS neighbor Up and installed "+frrZeISISLoopV4+" + "+frrZeISISLoopV6))

	if err := lab.await("FRR LDP operational + label binding", frrConvergeTimeout, func() (bool, string) {
		nbrOut, nErr := lab.vtysh(lab.frr, "show mpls ldp neighbor json")
		if nErr != nil {
			return false, nErr.Error()
		}
		state, pErr := frrLDPNeighborState(nbrOut, frrZeVPPTransport)
		if pErr != nil {
			return false, pErr.Error()
		}
		if state != frrStateOperational {
			return false, "LDP state = " + state
		}
		bindOut, bErr := lab.vtysh(lab.frr, "show mpls ldp ipv4 binding")
		if bErr != nil {
			return false, bErr.Error()
		}
		if !strings.Contains(bindOut, "10.255.0.1/32") {
			return false, bindOut
		}
		return true, ""
	}); err != nil {
		checks = append(checks, failCheck("ldp-operational-and-binding", err.Error()))
		return finishScenario(ScenarioIGPAdjacencyFRR, checks, ""), nil
	}
	checks = append(checks, passCheck("ldp-operational-and-binding", "FRR LDP neighbor OPERATIONAL with 10.255.0.1/32 label binding"))

	if err := lab.await("FRR BFD peer up", frrConvergeTimeout, func() (bool, string) {
		bfdOut, bErr := lab.vtysh(lab.frr, "show bfd peers json")
		if bErr != nil {
			return false, bErr.Error()
		}
		status, pErr := frrBFDPeerStatus(bfdOut)
		if pErr != nil {
			return false, pErr.Error()
		}
		if status != "up" {
			return false, "BFD status = " + status
		}
		return true, ""
	}); err != nil {
		checks = append(checks, failCheck("bfd-peer-up", err.Error()))
		return finishScenario(ScenarioIGPAdjacencyFRR, checks, ""), nil
	}
	checks = append(checks, passCheck("bfd-peer-up", "FRR BFD peer 10.100.1.10 is up over VPP LCP TAP"))

	// Log FRR detail formats for Stage 8B Iteration 2 parser verification.
	if ospf6Detail, dErr := lab.vtysh(lab.frr, "show ipv6 ospf6 neighbor detail"); dErr == nil {
		if progress != nil {
			progress("=== FRR show ipv6 ospf6 neighbor detail ===\n" + ospf6Detail)
		}
	}
	if isisDetail, dErr := lab.vtysh(lab.frr, "show isis neighbor detail"); dErr == nil {
		if progress != nil {
			progress("=== FRR show isis neighbor detail ===\n" + isisDetail)
		}
	}

	var summary textbuf.Buffer
	summary.Str("pid=").Int(int64(pid)).Str(" OSPFv2/OSPFv3 Full, IS-IS Up, LDP OPERATIONAL, BFD up over VPP LCP TAP")
	report = finishScenario(ScenarioIGPAdjacencyFRR, checks, summary.String())
	return report, nil
}

func (l *frrLab) buildIGPAdjacencyZeConfig() string {
	return l.buildZeHeader(
		"recovery { alive-time 10; verify-time 20; deadline 120; long-read-time 60; }") +
		`interface {
    backend vpp;
    ethernet port0 {
        os-name host-eth1;
        unit default {
            ipv4 { address [ 10.100.1.10/24 ]; }
            ipv6 { address [ fd00:100:1::10/64 ]; }
            mpls { enabled true; }
        }
    }
    dummy lo0 {
        unit default {
            ipv4 { address [ 10.255.0.1/32 ]; }
            ipv6 { address [ fd00:255::1/128 ]; }
        }
    }
    dummy loospf {
        unit default {
            ipv4 { address [ 10.255.1.1/32 ]; }
            ipv6 { address [ fd00:255:1::1/128 ]; }
        }
    }
    dummy loisis {
        unit default {
            ipv4 { address [ 10.255.2.1/32 ]; }
            ipv6 { address [ fd00:255:2::1/128 ]; }
        }
    }
}
ospf {
    router-id 10.255.0.1
    areas {
        area 0.0.0.0 {
            area-type normal
        }
    }
    interfaces {
        interface port0 {
            area 0.0.0.0
            network-type point-to-point
            cost 10
        }
        interface lo0 {
            area 0.0.0.0
            passive true
        }
        interface loospf {
            area 0.0.0.0
            passive true
        }
    }
    address-family ipv6 {
        areas {
            area 0.0.0.0 {
                area-type normal
            }
        }
        interfaces {
            interface port0 {
                area 0.0.0.0
                network-type point-to-point
                cost 10
            }
            interface lo0 {
                area 0.0.0.0
                passive true
            }
            interface loospf {
                area 0.0.0.0
                passive true
            }
        }
    }
}
isis {
    net 49.0001.0000.0000.0000.0001.00
    level l1-l2
    hostname ze-vpp
    interfaces {
        interface port0 {
            level l1-l2
            circuit-type point-to-point
            address-family ipv4-unicast {
            }
            address-family ipv6-unicast {
            }
        }
        interface loisis {
            passive true
            address-family ipv4-unicast {
            }
            address-family ipv6-unicast {
            }
        }
    }
}
ldp {
    lsr-id 10.255.0.1;
    transport-address 10.100.1.10;
    interfaces [ port0 ];
}
bfd {
    enabled true;
    profile fast {
        detect-multiplier 3;
        desired-min-tx 300000;
        required-min-rx 300000;
    }
    single-hop-session 10.100.1.3 {
        interface port0;
        local 10.100.1.10;
        profile fast;
    }
}
` + l.login
}

func buildIGPAdjacencyFRRConfig() string {
	return `frr defaults traditional
hostname frr-vpp-life
log file /tmp/frr.log informational
!
interface lo
 ip address 10.255.0.3/32
 ipv6 address fd00:255::3/128
 ip router isis ZE
 ipv6 router isis ZE
 isis passive
exit
!
interface eth1
 ip ospf area 0.0.0.0
 ip ospf network point-to-point
 ipv6 ospf6 area 0.0.0.0
 ipv6 ospf6 network point-to-point
 ip router isis ZE
 ipv6 router isis ZE
 isis circuit-type level-1-2
 isis network point-to-point
exit
!
router ospf
 ospf router-id 10.255.0.3
exit
!
router ospf6
 ospf6 router-id 10.255.0.3
exit
!
router isis ZE
 net 49.0001.0000.0000.0000.0003.00
 is-type level-1-2
 metric-style wide
exit
!
mpls ldp
 router-id 10.255.0.3
 !
 address-family ipv4
  discovery hello interval 1
  discovery transport-address 10.100.1.3
  interface eth1
 exit-address-family
exit
!
bfd
 peer 10.100.1.10 local-address 10.100.1.3 interface eth1
  detect-multiplier 3
  receive-interval 300
  transmit-interval 300
  no shutdown
 exit
exit
!
`
}
