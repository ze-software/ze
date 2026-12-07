// Design: docs/architecture/testing/interop.md -- Link-Local-only multihop withdrawal checker.
// Related: check_linklocal_multihop.go -- checkLinkLocalOnlyMultihopWithdraw under test.

package bgp

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	linkLocalTestNetwork       = "172.30.0.0/24"
	linkLocalTestZeAddr        = "172.30.0.2"
	linkLocalTestFRRAddr       = "172.30.0.3"
	linkLocalTestSubjectPrefix = "2001:db8:5701::/48"
	linkLocalTestControlPrefix = "2001:db8:5702::/48"
	linkLocalTestGlobalNextHop = "2001:db8:9::9"
	linkLocalTestLLNextHop     = "fe80::9"
)

type linkLocalExecCall struct {
	peer    string
	command []string
}

type linkLocalMultihopLab struct {
	recordingLab
	frrLog         string
	execErr        error
	execs          []linkLocalExecCall
	subjectQueries int
}

func (lab *linkLocalMultihopLab) Exec(_ context.Context, peer string, command []string, _ []interoplab.EnvironmentVariable) (interoplab.CommandResult, error) {
	lab.execs = append(lab.execs, linkLocalExecCall{
		peer:    peer,
		command: slices.Clone(command),
	})
	if lab.execErr != nil {
		return interoplab.CommandResult{}, lab.execErr
	}
	return interoplab.CommandResult{}, nil
}

func (lab *linkLocalMultihopLab) Query(_ context.Context, peer string, command []string, _ []interoplab.EnvironmentVariable) (string, error) {
	if peer != peerFRR {
		return "", errors.New("unexpected peer query: " + peer)
	}
	if len(command) == 2 {
		if command[0] == cmdCat {
			if command[1] == frrLogPath {
				return lab.frrLog, nil
			}
		}
	}
	if len(command) == 3 {
		if command[0] == cmdVtysh {
			if command[1] == "-c" {
				switch command[2] {
				case "show bgp neighbor " + linkLocalTestZeAddr:
					return frrSessionEstablished, nil
				case "show bgp ipv6 unicast " + linkLocalTestSubjectPrefix:
					lab.subjectQueries++
					if lab.subjectQueries == 1 {
						return linkLocalTestSubjectPrefix + " " + linkLocalTestGlobalNextHop, nil
					}
					return "% Network not in table", nil
				}
			}
		}
	}
	return "", errors.New("unexpected FRR query: " + strings.Join(command, " "))
}

func linkLocalCheckContext(lab interoplab.CheckerLab) *interoplab.CheckContext {
	return &interoplab.CheckContext{
		Lab: lab,
		Network: interoplab.Network{
			IPv4: netip.MustParsePrefix(linkLocalTestNetwork),
		},
	}
}

func linkLocalDecodeAnnounce(prefix string) string {
	return linkLocalTestZeAddr + "(Unknown) rcvd " + prefix + " IPv6 unicast"
}

func linkLocalDecodeWithdraw(prefix string) string {
	return linkLocalTestZeAddr + "(Unknown) rcvd UPDATE about " + prefix + " IPv6 unicast -- withdrawn"
}

func linkLocalValidFRRLog() string {
	return strings.Join([]string{
		linkLocalDecodeAnnounce(linkLocalTestSubjectPrefix),
		linkLocalDecodeWithdraw(linkLocalTestSubjectPrefix),
		linkLocalDecodeAnnounce(linkLocalTestControlPrefix),
	}, "\n") + "\n"
}

// VALIDATES: checkLinkLocalOnlyMultihopWithdraw installs the off-link FRR
// loopback host route once using idempotent `ip route replace` (never `add`)
// and completes all multihop Link-Local withdrawal assertions.
// PREVENTS: `ip route add` failing with `RTNETLINK answers: File exists` on a
// pre-existing host route, or double-running route setup.
func TestCheckLinkLocalOnlyMultihopWithdrawUsesIdempotentRouteReplace(t *testing.T) {
	lab := &linkLocalMultihopLab{frrLog: linkLocalValidFRRLog()}
	if err := checkLinkLocalOnlyMultihopWithdraw(t.Context(), linkLocalCheckContext(lab)); err != nil {
		t.Fatalf("checkLinkLocalOnlyMultihopWithdraw failed on valid state: %v", err)
	}
	if len(lab.execs) != 1 {
		t.Fatalf("exec count = %d, want 1: %+v", len(lab.execs), lab.execs)
	}
	wantCommand := []string{"ip", ipObjectRoute, ipActionReplace, frrMultihopLoopback + "/32", "via", linkLocalTestFRRAddr}
	if lab.execs[0].peer != "ze" {
		t.Fatalf("route setup peer = %q, want %q", lab.execs[0].peer, "ze")
	}
	if !slices.Equal(lab.execs[0].command, wantCommand) {
		t.Fatalf("route setup command = %q, want %q", lab.execs[0].command, wantCommand)
	}
}

// VALIDATES: checkLinkLocalOnlyMultihopWithdraw rejects missing withdrawals,
// duplicate subject announcements, any decoded `fe80::9` Link-Local next hop,
// and route-replace failures.
// PREVENTS: weakening any multihop Link-Local withdrawal or absent-`fe80::9`
// assertion alongside the idempotent route-setup change.
func TestCheckLinkLocalOnlyMultihopWithdrawRejectsViolations(t *testing.T) {
	cases := []struct {
		name    string
		frrLog  string
		execErr error
		wantErr string
	}{
		{
			name:    "route replace fails",
			frrLog:  linkLocalValidFRRLog(),
			execErr: errors.New("netlink call permission denied"),
			wantErr: "assertion 1",
		},
		{
			name:    "missing withdrawal of subject",
			frrLog:  linkLocalDecodeAnnounce(linkLocalTestSubjectPrefix) + "\n" + linkLocalDecodeAnnounce(linkLocalTestControlPrefix) + "\n",
			wantErr: "decoded no withdrawal",
		},
		{
			name: "second announcement of subject relayed",
			frrLog: strings.Join([]string{
				linkLocalDecodeAnnounce(linkLocalTestSubjectPrefix),
				linkLocalDecodeAnnounce(linkLocalTestSubjectPrefix),
				linkLocalDecodeWithdraw(linkLocalTestSubjectPrefix),
				linkLocalDecodeAnnounce(linkLocalTestControlPrefix),
			}, "\n") + "\n",
			wantErr: "expected 1 (generation 1 only)",
		},
		{
			name:    "leaked link-local next hop decoded",
			frrLog:  linkLocalValidFRRLog() + linkLocalTestZeAddr + "(Unknown) rcvd UPDATE w/ attr: nexthop " + linkLocalTestLLNextHop + "\n",
			wantErr: "decoded the Link-Local next hop " + linkLocalTestLLNextHop,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lab := &linkLocalMultihopLab{
				frrLog:  tc.frrLog,
				execErr: tc.execErr,
			}
			err := checkLinkLocalOnlyMultihopWithdraw(t.Context(), linkLocalCheckContext(lab))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}
