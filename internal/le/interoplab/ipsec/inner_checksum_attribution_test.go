// Design: docs/architecture/testing/interop.md
// Related: checkers.go -- NAT-T checksum assertion numbering.
package ipsec

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
)

// TestInnerChecksumAssertionAttribution runs the registered checkers against
// scripted command output. It checks which counter evidence the checker may
// credit to a numbered assertion. The live interop scenarios exercise XFRM.
func TestInnerChecksumAssertionAttribution(t *testing.T) {
	for _, mode := range []string{"transport", "tunnel"} {
		scenario := "natt-" + mode + "-inner-checksum"
		for _, tc := range []struct {
			name       string
			protocol   string
			assertion  int
			diagnostic string
		}{
			{name: "conforming"},
			{name: "opposite UDP", protocol: "udp", assertion: 1},
			{name: "opposite TCP", protocol: "tcp", assertion: 2},
			{name: "wrong mode", diagnostic: "INBOUND state is not"},
			{name: "failed control", diagnostic: "correct inner checksum"},
			{name: "missing expected counter", diagnostic: "timed out"},
			{name: "missing forbidden counter", diagnostic: "carries no"},
			{name: "quiet counters", diagnostic: "timed out"},
			{name: "both counters", diagnostic: "on both counters"},
			{name: "counter reset", diagnostic: "timed out"},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					fake := scriptedLab()
					stateMode := mode
					if tc.name == "wrong mode" {
						stateMode = "unknown"
					}
					scriptInnerChecksumSetup(fake, stateMode)
					fake.answer(zePeer, []string{"cat", "/proc/net/snmp"}, innerChecksumSnapshots(mode, tc.name, tc.protocol)...)
					err := scenarioCheckers[scenario].run(t.Context(), checkerFixture(fake))
					if tc.name == "conforming" {
						if err != nil {
							t.Fatalf("conforming counters: %v", err)
						}
						return
					}
					if err == nil {
						t.Fatal("checker accepted the broken fixture")
					}
					if tc.assertion == 0 {
						if strings.Contains(err.Error(), " assertion ") || errors.Is(err, errUDPChecksumVerdict) || errors.Is(err, errTCPChecksumVerdict) {
							t.Fatalf("credited a numbered kernel verdict: %v", err)
						}
						if !strings.Contains(err.Error(), tc.diagnostic) {
							t.Fatalf("got %v, want diagnostic containing %q", err, tc.diagnostic)
						}
						return
					}
					want, other := errUDPChecksumVerdict, errTCPChecksumVerdict
					if tc.protocol == "tcp" {
						want, other = other, want
					}
					prefix := fmt.Sprintf("scenario %s assertion %d: ", scenario, tc.assertion)
					if !strings.HasPrefix(err.Error(), prefix) || !errors.Is(err, want) || errors.Is(err, other) {
						t.Fatalf("got %v, want %s with cause %v", err, prefix, want)
					}
				})
			})
		}
	}
}

func scriptInnerChecksumSetup(fake *fakeCheckerLab, mode string) {
	fake.answer(swanPeer, []string{cmdSwanctl, "--list-sas"}, "ze: ESTABLISHED\nze-child: INSTALLED")
	fake.answer(swanPeer, []string{"ip", xfrmCommand, "state"}, "proto esp")
	fake.answer(zePeer, []string{"ip", xfrmCommand, "state"}, "proto esp")
	fake.answer(zePeer, []string{"ip", xfrmCommand, "state", "list", "src", swanIP, "dst", zeIP},
		"proto esp mode "+mode+"\nencap type espinudp sport 4500 dport 4500")
	for protocol, port := range map[string]string{"udp": "5555", "tcp": "5556"} {
		fake.answer(zePeer, []string{"sh", "-c", "cat /run/ze-flow-" + protocol + ".txt 2>/dev/null; echo"}, nattMarker)
		fake.answer(swanPeer, []string{rawProbe, "-p", protocol, "-d", port, zeIP}, "")
		fake.answer(swanPeer, []string{rawProbe, "-p", protocol, "-d", port, "-b", zeIP}, "")
	}
}

// innerChecksumSnapshots ends the script at the broken probe, so subsequent
// polls see the same last measurement until the checker's virtual deadline.
func innerChecksumSnapshots(mode, outcome, oppositeProtocol string) []string {
	var snapshots []string
	for _, protocol := range []string{"tcp", "udp"} {
		stack, delivered := "Tcp: ", "OutRsts"
		if protocol == "udp" {
			stack, delivered = "Udp: ", "NoPorts"
		}
		header := stack + delivered + " InCsumErrors\n" + stack
		snapshots = append(snapshots, header+"10 10")
		if outcome == "failed control" {
			return append(snapshots, header+"10 11")
		}
		snapshots = append(snapshots, header+"11 10", header+"11 10")
		accepted, refused := "12 10", "11 11"
		expected, opposite := accepted, refused
		if mode == "tunnel" {
			expected, opposite = refused, accepted
		}
		switch {
		case protocol == oppositeProtocol:
			return append(snapshots, header+opposite)
		case outcome == "missing expected counter":
			if mode == "transport" {
				return append(snapshots, stack+"InCsumErrors\n"+stack+"11")
			}
			return append(snapshots, stack+delivered+"\n"+stack+"12")
		case outcome == "missing forbidden counter":
			if mode == "transport" {
				return append(snapshots, stack+delivered+"\n"+stack+"12")
			}
			return append(snapshots, stack+"InCsumErrors\n"+stack+"11")
		case outcome == "quiet counters":
			return append(snapshots, header+"11 10")
		case outcome == "both counters":
			return append(snapshots, header+"12 11")
		case outcome == "counter reset":
			if mode == "transport" {
				return append(snapshots, header+"0 11")
			}
			return append(snapshots, header+"12 0")
		}
		snapshots = append(snapshots, header+expected)
	}
	return snapshots
}
